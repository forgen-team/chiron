package store

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"testing"
)

func cxStore(t *testing.T) *SQLiteStore {
	t.Helper()
	st := migrated(t)
	if _, err := st.SetCXSettings(context.Background(), CXSettings{Enabled: true, Channels: []string{"C0CXDESK1"}, Repos: []string{"acme/app"}, Days: 30}, true); err != nil {
		t.Fatal(err)
	}
	return st
}

func cxPR(n int, title string, mergedDaysAgo int, author string, co ...string) NewCXPR {
	return NewCXPR{Repo: "acme/app", Number: n, Title: title, URL: "https://github.com/acme/app/pull/" + strconv.Itoa(n), MergedAt: day(mergedDaysAgo), Author: author, Coauthors: co}
}

func cxMsg(ts string, daysAgo int, text string) NewCXFeedback {
	return NewCXFeedback{ChannelID: "C0CXDESK1", TS: ts, Permalink: "https://acme.slack.com/archives/C0CXDESK1/p" + strings.ReplaceAll(ts, ".", ""), Text: text, PostedAt: day(daysAgo)}
}

// 설정 › CX 피드백: 기본 꺼짐, 채널은 C… 만(DM·그룹 거절), 저장소는 owner/name(소문자로), 처음 켤 때 안내 확인, 변경은 tuning_log.
func TestCXSettings(t *testing.T) {
	st := migrated(t)
	ctx := context.Background()
	set, err := st.CXSettings(ctx)
	if err != nil || set.Enabled || set.Days != CXDefaultDays || len(set.Channels) != 0 || set.AckAt != nil {
		t.Fatalf("defaults %+v %v", set, err)
	}
	for _, bad := range []CXSettings{
		{Enabled: true, Days: 30},
		{Channels: []string{"D0DIRECT1"}, Days: 30},
		{Channels: []string{"G0GROUP01"}, Days: 30},
		{Repos: []string{"no-slash"}, Days: 30},
		{Days: 91},
	} {
		if _, err := st.SetCXSettings(ctx, bad, true); err == nil {
			t.Errorf("%+v accepted", bad)
		}
	}
	on := CXSettings{Enabled: true, Channels: []string{" c0cxdesk1 ", "C0CXDESK1"}, Repos: []string{"https://github.com/Acme/App.git"}, Days: 30}
	if _, err := st.SetCXSettings(ctx, on, false); err == nil {
		t.Fatal("switched on without the notice")
	}
	got, err := st.SetCXSettings(ctx, on, true)
	if err != nil || !got.Enabled || got.AckAt == nil || strings.Join(got.Channels, ",") != "C0CXDESK1" || strings.Join(got.Repos, ",") != "acme/app" {
		t.Fatalf("on %+v %v", got, err)
	}
	log, err := st.ListTuningLog(ctx, 0)
	if err != nil || len(log) != 1 || log[0].Target != TuningCX {
		t.Fatalf("tuning log %+v %v", log, err)
	}
}

// PR 하나 = 기능 하나, 다시 받으면 갱신(기능 이름은 사람 것이라 그대로), 작성자 ↔ 팀원은 GitHub 로그인으로.
// 묶기·풀기는 merged_into 만 바꾸고, 셀 때 대표 기능으로 모인다.
func TestCXFeaturesFromPRs(t *testing.T) {
	st := cxStore(t)
	ctx := context.Background()
	m := newMember(t, st, "지은", 300)
	login := "jieun-dev"
	if _, err := st.UpdateMember(ctx, m.ID, MemberPatch{GitHubLogin: &login}); err != nil {
		t.Fatal(err)
	}
	other := newMember(t, st, "민수", 300)
	if _, err := st.UpdateMember(ctx, other.ID, MemberPatch{GitHubLogin: &login}); invalidKey(err) != "member.github_login_taken" {
		t.Fatalf("same login on two members: %v", err)
	}
	created, updated, err := st.UpsertCXPRs(ctx, []NewCXPR{cxPR(12, "예약 화면", 20, "jieun-dev", "minsu"), cxPR(13, "예약 알림", 18, "minsu")})
	if err != nil || created != 2 || updated != 0 {
		t.Fatalf("upsert %d %d %v", created, updated, err)
	}
	list, err := st.ListCXFeatures(ctx)
	if err != nil || len(list) != 2 || list[0].Title != "예약 알림" {
		t.Fatalf("features %+v %v", list, err)
	}
	reservation := list[1]
	if _, err := st.RenameCXFeature(ctx, reservation.ID, "예약 개편"); err != nil {
		t.Fatal(err)
	}
	if _, updated, err := st.UpsertCXPRs(ctx, []NewCXPR{cxPR(12, "예약 화면 (수정)", 20, "jieun-dev")}); err != nil || updated != 1 {
		t.Fatalf("update %d %v", updated, err)
	}
	f, err := st.GetCXFeature(ctx, reservation.ID)
	if err != nil || f.Title != "예약 개편" || f.PRs[0].Title != "예약 화면 (수정)" || len(f.PRs[0].Authors) != 1 {
		t.Fatalf("after update %+v %v", f, err)
	}
	if len(f.Members) != 1 || f.Members[0].ID != m.ID || *f.PRs[0].Authors[0].MemberName != "지은" {
		t.Fatalf("members %+v", f)
	}
	merged, err := st.MergeCXFeature(ctx, list[0].ID, reservation.ID)
	if err != nil || len(merged.PRs) != 2 || len(merged.Parts) != 1 || merged.ReleasedAt != day(20) {
		t.Fatalf("merge %+v %v", merged, err)
	}
	if _, err := st.MergeCXFeature(ctx, reservation.ID, list[0].ID); err == nil {
		t.Fatal("merged into a feature that is itself merged")
	}
	if all, _ := st.ListCXFeatures(ctx); len(all) != 1 {
		t.Fatalf("roots after merge %d", len(all))
	}
	if _, err := st.UnmergeCXFeature(ctx, list[0].ID); err != nil {
		t.Fatal(err)
	}
	if all, _ := st.ListCXFeatures(ctx); len(all) != 2 {
		t.Fatalf("roots after unmerge %d", len(all))
	}
}

// 피드백: (채널, ts) 중복은 건너뜀, AI 후보 → 승인·고쳐서 승인·버림·되돌리기. 확정만 센다.
// 출시(머지) 전에 쓴 글은 그 기능에 묶을 수 없다.
func TestCXFeedbackDecisions(t *testing.T) {
	st := cxStore(t)
	ctx := context.Background()
	if _, _, err := st.UpsertCXPRs(ctx, []NewCXPR{cxPR(12, "예약 화면", 20, "jieun-dev")}); err != nil {
		t.Fatal(err)
	}
	features, _ := st.ListCXFeatures(ctx)
	fid := features[0].ID
	n, err := st.SaveCXFeedback(ctx, []NewCXFeedback{cxMsg("1700000001.000001", 10, "예약이 빨라졌어요"), cxMsg("1700000002.000002", 9, "예약 저장 오류"),
		cxMsg("1700000003.000003", 25, "출시 전 글"), cxMsg("1700000001.000001", 10, "중복")})
	if err != nil || n != 3 {
		t.Fatalf("saved %d %v", n, err)
	}
	m, err := st.CXSuggestMaterial(ctx, 20, 60, 180)
	if err != nil || len(m.Feedback) != 3 || len(m.Features) != 1 || m.Features[0].PRTitles[0] != "예약 화면" {
		t.Fatalf("material %+v %v", m, err)
	}
	ids := map[string]string{}
	for _, f := range m.Feedback {
		ids[f.Text] = f.ID
	}
	reason := "예약이 빨라졌다는 말"
	err = st.SaveCXSuggestions(ctx, "call1", []string{ids["예약이 빨라졌어요"], ids["예약 저장 오류"], ids["출시 전 글"]}, []CXSuggestion{
		{FeedbackID: ids["예약이 빨라졌어요"], FeatureID: &fid, Kind: CXPraise, Confidence: 0.9, Reason: &reason},
		{FeedbackID: ids["예약 저장 오류"], FeatureID: &fid, Kind: CXComplaint, Confidence: 0.5},
		{FeedbackID: ids["출시 전 글"], FeatureID: &fid, Kind: CXBug, Confidence: 0.4},
	})
	if err != nil {
		t.Fatal(err)
	}
	if again, _ := st.CXSuggestMaterial(ctx, 20, 60, 180); len(again.Feedback) != 0 {
		t.Fatalf("sent messages offered again: %+v", again.Feedback)
	}
	pending, err := st.ListCXFeedback(ctx, CXFeedbackFilter{State: CXPending})
	if err != nil || len(pending) != 3 {
		t.Fatalf("pending %v %v", pending, err)
	}
	for _, p := range pending {
		if p.Suggestion == nil || p.Suggestion.Confidence == nil || len(p.Suggestion.PRLinks) != 1 || p.Suggestion.PRLinks[0] != "https://github.com/acme/app/pull/12" ||
			!strings.HasPrefix(p.Permalink, "https://acme.slack.com/archives/C0CXDESK1/p") {
			t.Fatalf("candidate without evidence links %+v", p)
		}
	}
	if f, _ := st.GetCXFeature(ctx, fid); f.Counts != (CXKindCounts{Pending: 3}) {
		t.Fatalf("candidates counted %+v", f.Counts)
	}
	if _, err := st.DecideCXFeedback(ctx, ids["출시 전 글"], CXDecision{Action: "approve"}); invalidKey(err) != "cx.before_release" {
		t.Fatalf("approved a message from before the release: %v", err)
	}
	if fb, err := st.DecideCXFeedback(ctx, ids["예약이 빨라졌어요"], CXDecision{Action: "approve"}); err != nil || fb.State != CXApproved || *fb.Kind != CXPraise || *fb.FeatureID != fid {
		t.Fatalf("approve %+v %v", fb, err)
	}
	bug := CXBug
	if fb, err := st.DecideCXFeedback(ctx, ids["예약 저장 오류"], CXDecision{Action: "edit", FeatureID: &fid, Kind: &bug}); err != nil || fb.State != CXEdited || *fb.Kind != CXBug {
		t.Fatalf("edit %+v %v", fb, err)
	}
	if _, err := st.DecideCXFeedback(ctx, ids["예약 저장 오류"], CXDecision{Action: "discard"}); err == nil {
		t.Fatal("decided twice without undo")
	}
	if _, err := st.DecideCXFeedback(ctx, ids["출시 전 글"], CXDecision{Action: "discard"}); err != nil {
		t.Fatal(err)
	}
	f, _ := st.GetCXFeature(ctx, fid)
	if f.Counts != (CXKindCounts{Praise: 1, Bug: 1}) {
		t.Fatalf("counts %+v", f.Counts)
	}
	if fb, err := st.DecideCXFeedback(ctx, ids["예약 저장 오류"], CXDecision{Action: "undo"}); err != nil || fb.State != CXPending || fb.Kind != nil || fb.Suggestion == nil {
		t.Fatalf("undo %+v %v", fb, err)
	}
	if f, _ := st.GetCXFeature(ctx, fid); f.Counts != (CXKindCounts{Praise: 1, Pending: 1}) {
		t.Fatalf("counts after undo %+v", f.Counts)
	}
	byFeature, err := st.ListCXFeedback(ctx, CXFeedbackFilter{FeatureID: fid})
	if err != nil || len(byFeature) != 1 {
		t.Fatalf("by feature %v %v", byFeature, err)
	}
	if _, err := st.DecideCXFeedback(ctx, "nope", CXDecision{Action: "discard"}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown id: %v", err)
	}
}

// 팀원별: 그 팀원 GitHub 로그인이 작성·공동 작성한 PR 의 기능(묶인 기능 포함)에 확정된 피드백만.
func TestCXFeedbackByMember(t *testing.T) {
	st := cxStore(t)
	ctx := context.Background()
	m := newMember(t, st, "지은", 300)
	login := "minsu"
	if _, err := st.UpdateMember(ctx, m.ID, MemberPatch{GitHubLogin: &login}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := st.UpsertCXPRs(ctx, []NewCXPR{cxPR(12, "예약 화면", 20, "jieun-dev", "minsu"), cxPR(13, "문자", 20, "other")}); err != nil {
		t.Fatal(err)
	}
	features, _ := st.ListCXFeatures(ctx)
	byTitle := map[string]string{}
	for _, f := range features {
		byTitle[f.Title] = f.ID
	}
	if _, err := st.SaveCXFeedback(ctx, []NewCXFeedback{cxMsg("1700000001.000001", 5, "예약 좋아요"), cxMsg("1700000002.000002", 5, "문자 좋아요")}); err != nil {
		t.Fatal(err)
	}
	all, _ := st.ListCXFeedback(ctx, CXFeedbackFilter{})
	praise := CXPraise
	for _, fb := range all {
		target := byTitle["문자"]
		if strings.HasPrefix(*fb.Text, "예약") {
			target = byTitle["예약 화면"]
		}
		if _, err := st.DecideCXFeedback(ctx, fb.ID, CXDecision{Action: "edit", FeatureID: &target, Kind: &praise}); err != nil {
			t.Fatal(err)
		}
	}
	mine, err := st.ListCXFeedback(ctx, CXFeedbackFilter{MemberID: m.ID})
	if err != nil || len(mine) != 1 || *mine[0].Text != "예약 좋아요" {
		t.Fatalf("member feedback %+v %v", mine, err)
	}
}

// 보존: 면담 원문과 같은 규칙 — '승인 후 90일 뒤 원문 삭제'면 확정 90일 지난 글의 본문만 지우고 링크·확정은 남긴다.
// 팀원을 지우면 그 GitHub 로그인이 PR 작성자로 남지 않는다.
func TestCXRetentionAndMemberDelete(t *testing.T) {
	st := cxStore(t)
	ctx := context.Background()
	if _, err := st.SaveCXFeedback(ctx, []NewCXFeedback{cxMsg("1700000001.000001", 120, "오래된 확정"), cxMsg("1700000002.000002", 120, "오래된 대기")}); err != nil {
		t.Fatal(err)
	}
	exec(t, st, `UPDATE cx_feedback SET state = 'discarded', decided_at = ? WHERE ts = '1700000001.000001'`, day(100))
	if _, err := st.RunMaintenance(ctx); err != nil {
		t.Fatal(err)
	}
	var kept int
	if err := st.DB().QueryRow(`SELECT COUNT(*) FROM cx_feedback WHERE text IS NOT NULL`).Scan(&kept); err != nil || kept != 2 {
		t.Fatalf("keep policy removed texts: %d %v", kept, err)
	}
	if _, err := st.SetRawNotePolicy(ctx, RawNotePurge); err != nil {
		t.Fatal(err)
	}
	var gone string
	if err := st.DB().QueryRow(`SELECT ts FROM cx_feedback WHERE text IS NULL AND permalink != ''`).Scan(&gone); err != nil || gone != "1700000001.000001" {
		t.Fatalf("purged %q %v", gone, err)
	}
	m := newMember(t, st, "고은비", 300)
	login := "goeunbi"
	if _, err := st.UpdateMember(ctx, m.ID, MemberPatch{GitHubLogin: &login}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := st.UpsertCXPRs(ctx, []NewCXPR{cxPR(12, "예약 화면", 20, "goeunbi")}); err != nil {
		t.Fatal(err)
	}
	if err := st.DeleteMember(ctx, m.ID); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := st.DB().QueryRow(`SELECT COUNT(*) FROM cx_pr_authors WHERE login = 'goeunbi'`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("login left after delete: %d %v", n, err)
	}
	if prs, _ := st.cxPRs(ctx); len(prs) != 1 {
		t.Fatal("the team's PR went with the member")
	}
}

// 결과: 확정한 것만, 긍정 = 칭찬 / 부정 = 불만·버그(문의는 비율 밖), 표본 n 이 기준보다 적으면 판단 보류(nil).
// 지표마다 근거(슬랙 원문 링크·PR 링크)가 같이 온다. 한 사람 것은 그 사람이 만든 기능만.
func TestCXResults(t *testing.T) {
	st := cxStore(t)
	ctx := context.Background()
	m := newMember(t, st, "지은", 300)
	login := "jieun-dev"
	if _, err := st.UpdateMember(ctx, m.ID, MemberPatch{GitHubLogin: &login}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := st.UpsertCXPRs(ctx, []NewCXPR{cxPR(12, "예약 화면", 40, "jieun-dev"), cxPR(13, "문자", 40, "minsu")}); err != nil {
		t.Fatal(err)
	}
	features, _ := st.ListCXFeatures(ctx)
	ids := map[string]string{}
	for _, f := range features {
		ids[f.Title] = f.ID
	}
	kinds := []string{CXPraise, CXPraise, CXPraise, CXBug, CXQuestion}
	var msgs []NewCXFeedback
	for i := range kinds {
		msgs = append(msgs, cxMsg("17000000"+strconv.Itoa(10+i)+".000001", 5+i, "글"+strconv.Itoa(i)))
	}
	msgs = append(msgs, cxMsg("1700000099.000001", 3, "다른 기능"), cxMsg("1700000098.000001", 3, "대기"))
	if _, err := st.SaveCXFeedback(ctx, msgs); err != nil {
		t.Fatal(err)
	}
	list, _ := st.ListCXFeedback(ctx, CXFeedbackFilter{})
	for _, fb := range list {
		target, kind := ids["예약 화면"], ""
		switch *fb.Text {
		case "다른 기능":
			target, kind = ids["문자"], CXComplaint
		case "대기":
			continue
		default:
			n, _ := strconv.Atoi(strings.TrimPrefix(*fb.Text, "글"))
			kind = kinds[n]
		}
		if _, err := st.DecideCXFeedback(ctx, fb.ID, CXDecision{Action: "edit", FeatureID: &target, Kind: &kind}); err != nil {
			t.Fatal(err)
		}
	}
	res, err := st.CXMemberResult(ctx, m.ID)
	if err != nil {
		t.Fatal(err)
	}
	if res.Tally.N != 4 || res.Tally.Praise != 3 || res.Tally.Bug != 1 || res.Tally.Question != 1 || res.Tally.PositiveShare != nil || res.MinSample != CXDefaultMinSample {
		t.Fatalf("held tally %+v", res)
	}
	if len(res.Features) != 1 || res.Features[0].Title != "예약 화면" || len(res.Evidence) != 5 || len(res.Months) != CXMonths {
		t.Fatalf("result %+v", res)
	}
	for _, ev := range res.Evidence {
		if !strings.HasPrefix(ev.Permalink, "https://acme.slack.com/") || len(ev.PRLinks) != 1 {
			t.Fatalf("evidence without links %+v", ev)
		}
	}
	if _, err := st.SetCXSettings(ctx, CXSettings{Enabled: true, Channels: []string{"C0CXDESK1"}, Repos: []string{"acme/app"}, Days: 30, MinSample: 2}, false); err == nil {
		t.Fatal("min sample below 3 accepted")
	}
	if _, err := st.SetCXSettings(ctx, CXSettings{Enabled: true, Channels: []string{"C0CXDESK1"}, Repos: []string{"acme/app"}, Days: 30, MinSample: 4}, false); err != nil {
		t.Fatal(err)
	}
	res, _ = st.CXMemberResult(ctx, m.ID)
	if res.Tally.PositiveShare == nil || *res.Tally.PositiveShare != 0.75 {
		t.Fatalf("share %+v", res.Tally)
	}
	last := res.Months[len(res.Months)-1]
	var inMonths int
	for _, mo := range res.Months {
		inMonths += mo.N + mo.Question
	}
	if inMonths != 5 || last.Month != testNow.Local().Format("2006-01") {
		t.Fatalf("months %+v", res.Months)
	}
	fr, err := st.CXFeatureResult(ctx, ids["문자"])
	if err != nil || fr.Tally.Complaint != 1 || fr.Tally.PositiveShare != nil || len(fr.Evidence) != 1 {
		t.Fatalf("feature result %+v %v", fr, err)
	}
	other := newMember(t, st, "민수", 300)
	if r, err := st.CXMemberResult(ctx, other.ID); err != nil || r.Tally.N != 0 || len(r.Evidence) != 0 {
		t.Fatalf("member without a login %+v %v", r, err)
	}
}
