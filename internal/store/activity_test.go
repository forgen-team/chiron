package store

import (
	"context"
	"errors"
	"testing"
)

// GitHub·Jira 활동과 되긁기(024). testNow = 2026-11-25 09:00 UTC = 서울 11/25 18:00.

func setActivity(t *testing.T, st *SQLiteStore) {
	t.Helper()
	if _, err := st.SetActivitySettings(context.Background(), ActivitySettings{
		GitHubScope: []string{"https://github.com/Acme-Pay/*", "other/app"}, JiraSite: "https://team.atlassian.net/", JiraProjects: []string{"pay"},
	}); err != nil {
		t.Fatal(err)
	}
}

func TestActivitySettingsNormalizeAndValidate(t *testing.T) {
	st := migrated(t)
	ctx := context.Background()
	setActivity(t, st)
	v, _ := st.ActivitySettings(ctx)
	if len(v.GitHubScope) != 2 || v.GitHubScope[0] != "acme-pay" || v.JiraSite != "team.atlassian.net" || v.JiraProjects[0] != "PAY" {
		t.Fatalf("settings %+v", v)
	}
	for _, bad := range []ActivitySettings{
		{GitHubScope: []string{"a b"}},
		{JiraSite: "evil.example.com"},
		{JiraProjects: []string{"PAY"}},
		{JiraSite: "team.atlassian.net", JiraProjects: []string{"1x"}},
	} {
		var inv *InvalidError
		if _, err := st.SetActivitySettings(ctx, bad); !errors.As(err, &inv) {
			t.Errorf("%+v: %v", bad, err)
		}
	}
}

func TestActivityTargetsAndReceive(t *testing.T) {
	st := migrated(t)
	ctx := context.Background()
	setActivity(t, st)
	gh := "jlee"
	_, _ = st.CreateMember(ctx, NewMember{DisplayName: "지은", MeetingCadenceDays: 14, FocusHoursPerDay: 5, GitHubLogin: &gh})
	mail := "dy@example.com"
	n, _ := st.CreateMember(ctx, NewMember{DisplayName: "도윤", MeetingCadenceDays: 14, FocusHoursPerDay: 5, CalendarEmail: &mail})
	if err := st.StartBackfill(ctx, n.ID); err != nil {
		t.Fatal(err)
	}
	// 짧은 확인은 기다리는 되긁기만: 도윤(이메일로 찾기, 56일).
	tg, err := st.ActivityTargets(ctx, true)
	if err != nil || len(tg.GitHub.Members) != 1 || tg.GitHub.Members[0].MemberID != n.ID || tg.GitHub.Members[0].Email != mail ||
		tg.GitHub.Members[0].Since != "2026-09-30" || !tg.GitHub.Members[0].Backfill || tg.Jira.Site != "team.atlassian.net" {
		t.Fatalf("backfill targets %+v %v", tg.GitHub, err)
	}
	// 정기 수집은 둘 다: 지은은 처음이라 7일.
	tg, _ = st.ActivityTargets(ctx, false)
	if len(tg.GitHub.Members) != 2 || tg.GitHub.Members[1].Account != "jlee" || tg.GitHub.Members[1].Since != "2026-11-18" {
		t.Fatalf("regular targets %+v", tg.GitHub.Members)
	}
	up := ActivityUpload{MemberID: n.ID, Source: "g", Resolved: "DYoon", Events: []ActivityIncoming{
		{ExtID: "acme-pay/api#7:pr_opened", Kind: "pr_opened", Key: "#7", Title: "재시도 추가", State: "open", Place: "acme-pay/api", At: "2026-11-20T01:00:00Z", URL: "https://github.com/acme-pay/api/pull/7"},
		{ExtID: "acme-pay/api#7:pr_merged", Kind: "pr_merged", Key: "#7", Title: "재시도 추가", State: "merged", Place: "acme-pay/api", At: "2026-11-21T01:00:00Z", URL: "https://github.com/acme-pay/api/pull/7"},
		{ExtID: "acme-pay/web#3:review", Kind: "review", Key: "#3", Title: "화면", Place: "acme-pay/web", At: "2026-11-22T01:00:00Z"},
		{ExtID: "x/y#1:review", Kind: "review", Key: "#1", Title: "범위 밖", Place: "x/y", At: "2026-11-22T01:00:00Z"},
		{ExtID: "acme-pay/api#8:pr_opened", Kind: "pr_opened", Key: "#8", Title: "링크가 다른 곳", Place: "acme-pay/api", At: "2026-11-22T01:00:00Z", URL: "https://evil.example.com/x"},
		{ExtID: "acme-pay/api#9:comment", Kind: "comment", Key: "#9", Title: "댓글", Place: "acme-pay/api", At: "2026-11-22T01:00:00Z"},
	}}
	rec, err := st.ReceiveActivity(ctx, up)
	if err != nil || rec.Kept != 3 || rec.Dropped != 3 {
		t.Fatalf("receipt %+v %v", rec, err)
	}
	if again, _ := st.ReceiveActivity(ctx, up); again.Kept != 3 {
		t.Fatal("again")
	}
	var rows int
	_ = st.DB().QueryRow(`SELECT COUNT(*) FROM activity_events WHERE member_id = ?`, n.ID).Scan(&rows)
	if got, _ := st.GetMember(ctx, n.ID); rows != 3 || got.GitHubLogin == nil || *got.GitHubLogin != "dyoon" {
		t.Fatalf("rows %d login %v", rows, got.GitHubLogin)
	}
	bf, _ := st.MemberBackfill(ctx, n.ID)
	if gh := bf.Steps[1]; gh.State != BackfillDone || gh.Count != 1 || gh.Reviews != 1 {
		t.Fatalf("github step %+v", gh)
	}
	// 받은 뒤에는 짧은 확인 대상이 아니고, 정기 수집도 3시간 안에는 다시 읽지 않는다.
	if tg, _ := st.ActivityTargets(ctx, true); len(tg.GitHub.Members) != 0 {
		t.Fatalf("still waiting %+v", tg.GitHub.Members)
	}
	if _, err := st.ReceiveActivity(ctx, ActivityUpload{MemberID: "nobody", Source: "g"}); !errors.Is(err, ErrActivityNotTarget) {
		t.Fatalf("unknown member: %v", err)
	}
	// Jira: 실패 코드로 닫히고, 끄면 읽은 것이 지워진다.
	if _, err := st.ReceiveActivity(ctx, ActivityUpload{MemberID: n.ID, Source: "j", Error: "jira_auth"}); err != nil {
		t.Fatal(err)
	}
	if bf, _ := st.MemberBackfill(ctx, n.ID); bf.Steps[2].State != BackfillFailed || bf.Steps[2].Error != "jira_auth" {
		t.Fatalf("jira step %+v", bf.Steps[2])
	}
	if _, err := st.SetActivitySettings(ctx, ActivitySettings{JiraSite: "team.atlassian.net"}); err != nil {
		t.Fatal(err)
	}
	_ = st.DB().QueryRow(`SELECT COUNT(*) FROM activity_events`).Scan(&rows)
	if _, err := st.ReceiveActivity(ctx, up); rows != 0 || !errors.Is(err, ErrActivityOff) {
		t.Fatalf("after github off: rows %d err %v", rows, err)
	}
}

func TestMemberActivityTimelineAndGaps(t *testing.T) {
	st := migrated(t)
	ctx := context.Background()
	setActivity(t, st)
	m := newMember(t, st, "지은", 90)
	exec(t, st, `UPDATE members SET jira_account = 'abc:123' WHERE id = ?`, m.ID)
	exec(t, st, `INSERT INTO slack_pulls (id, run_id, member_id, trigger, days, started_at) VALUES ('p', 'r', ?, 'manual', 30, ?)`, m.ID, day(1))
	addSlack(t, st, m.ID, "p", "s1", "1.1", "https://x.slack.com/archives/C1/p1?thread_ts=1.0", strp("답했어요"), seoulAt("2026-11-24", 10, 0))
	addSlack(t, st, m.ID, "p", "s2", "2.1", "https://x.slack.com/archives/C1/p2", nil, seoulAt("2026-11-20", 10, 0))
	addSlack(t, st, m.ID, "p", "s3", "3.1", "https://x.slack.com/archives/C1/p3", strp("오래된 글"), seoulAt("2026-10-01", 10, 0))
	if _, err := st.ReceiveActivity(ctx, ActivityUpload{MemberID: m.ID, Source: "j", Events: []ActivityIncoming{
		{ExtID: "PAY-4:assigned", Kind: "assigned", Key: "PAY-4", Title: "결제 시간 초과", State: "진행 중", Place: "PAY", At: "2026-11-23T00:00:00Z", URL: "https://team.atlassian.net/browse/PAY-4"},
	}}); err != nil {
		t.Fatal(err)
	}
	exec(t, st, `INSERT INTO meetings (id, member_id, held_at, status, created_at, updated_at) VALUES ('mt', ?, ?, 'recorded', ?, ?)`, m.ID, day(3), day(3), day(3))
	v, err := st.MemberActivity(ctx, m.ID)
	if err != nil {
		t.Fatal(err)
	}
	got := ""
	for _, it := range v.Items {
		got += it.Source + ":" + it.Kind + " "
	}
	if got != "s:reply j:assigned m:meeting s:post " {
		t.Fatalf("items %q", got)
	}
	if v.Items[3].Title != nil || *v.Items[0].Title != "답했어요" || *v.Items[1].Key != "PAY-4" {
		t.Fatalf("items %+v", v.Items)
	}
	if v.Sources.Slack || v.Sources.GitHub || !v.Sources.Jira {
		t.Errorf("sources %+v", v.Sources)
	}
	if want := "dm,slack_off,github_account,others"; join(v.Gaps) != want {
		t.Errorf("gaps %v, want %s", v.Gaps, want)
	}
	if _, err := st.MemberActivity(ctx, "nobody"); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown member: %v", err)
	}
}

func join(v []string) string {
	out := ""
	for i, s := range v {
		if i > 0 {
			out += ","
		}
		out += s
	}
	return out
}

func TestBackfillSlackStepsFromPulls(t *testing.T) {
	st := migrated(t)
	ctx := context.Background()
	if _, err := st.SetSlackSettings(ctx, SlackSettings{Enabled: true, IntervalHours: 24, Days: 7, DailyCap: 20}, true); err != nil {
		t.Fatal(err)
	}
	slackID := "U0JIEUN01"
	m, _ := st.CreateMember(ctx, NewMember{DisplayName: "지은", MeetingCadenceDays: 14, FocusHoursPerDay: 5, SlackName: &slackID})
	if bf, _ := st.MemberBackfill(ctx, m.ID); bf.State != "none" {
		t.Fatalf("before %+v", bf)
	}
	if err := st.StartBackfill(ctx, m.ID); err != nil {
		t.Fatal(err)
	}
	bf, _ := st.MemberBackfill(ctx, m.ID)
	if bf.State != BackfillRunning || bf.Steps[0].State != BackfillPending || bf.Steps[1].State != BackfillOff || bf.Steps[3].State != BackfillPending {
		t.Fatalf("started %+v", bf)
	}
	if r, err := st.SlackResumeOf(ctx, m.ID); err != nil || r == nil || r.Reason != ResumeBackfill || r.Days != BackfillDays || r.ReadBefore != nil {
		t.Fatalf("slack resume %+v %v", r, err)
	}
	now := formatTime(testNow)
	exec(t, st, `INSERT INTO slack_pulls (id, run_id, member_id, trigger, days, fetched, new_count, called, started_at) VALUES ('bp', 'f1', ?, 'collector', 30, 12, 12, 1, ?)`, m.ID, now)
	if bf, _ := st.MemberBackfill(ctx, m.ID); bf.Steps[0].State != BackfillRunning || bf.Steps[0].Count != 12 {
		t.Fatalf("running %+v", bf.Steps[0])
	}
	exec(t, st, `UPDATE slack_pulls SET finished_at = ?, extraction_state = 'done' WHERE id = 'bp'`, now)
	// 첫 실행이 상한에 걸려 범위가 남았으면 아직 읽는 중이고, 수는 이어 받은 글까지 센다.
	exec(t, st, `INSERT INTO slack_pulls (id, run_id, member_id, trigger, days, fetched, new_count, called, started_at, finished_at) VALUES ('bq', 'c2', ?, 'collector', 56, 5, 5, 0, ?, ?)`, m.ID, now, now)
	if bf, _ := st.MemberBackfill(ctx, m.ID); bf.State != BackfillRunning || bf.Steps[0].State != BackfillRunning || bf.Steps[0].Count != 17 {
		t.Fatalf("resuming %+v", bf.Steps[0])
	}
	if err := st.CloseSlackResume(ctx, m.ID); err != nil {
		t.Fatal(err)
	}
	for i := range 3 {
		exec(t, st, `INSERT INTO evidence_candidates (id, member_id, source_kind, source_id, payload, created_at) VALUES (?, ?, 'slack', 'bp', '{}', ?)`, "c"+string(rune('a'+i)), m.ID, now)
	}
	bf, _ = st.MemberBackfill(ctx, m.ID)
	if bf.State != BackfillDone || bf.Steps[0].State != BackfillDone || bf.Steps[0].Count != 17 || bf.Steps[3].State != BackfillDone || bf.Steps[3].Count != 3 {
		t.Fatalf("done %+v", bf)
	}
	if r, _ := st.SlackResumeOf(ctx, m.ID); r != nil {
		t.Fatalf("slack resume after the close %+v", r)
	}
	// 수집기가 오지 않으면 2시간 반 뒤 실패로 보인다.
	n, _ := st.CreateMember(ctx, NewMember{DisplayName: "도윤", MeetingCadenceDays: 14, FocusHoursPerDay: 5, SlackName: strp("U0DOYUN01")})
	_ = st.StartBackfill(ctx, n.ID)
	exec(t, st, `UPDATE backfill_requests SET requested_at = ? WHERE member_id = ?`, day(1), n.ID)
	if bf, _ := st.MemberBackfill(ctx, n.ID); bf.State != BackfillDone || bf.Steps[0].Error != "collector_no_pickup" || bf.Steps[3].State != BackfillOff {
		t.Fatalf("expired %+v", bf)
	}
}
