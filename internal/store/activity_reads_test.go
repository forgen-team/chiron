package store

import (
	"context"
	"database/sql"
	"io/fs"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/forgen-team/chiron/migrations"
)

// r7 N2: 읽는 범위만 저장하면 "범위만 정함"(waiting), 수집기가 그 뒤 읽어 와야 "읽음"(read).
func TestActivityReadsWaitUntilCollectorReads(t *testing.T) {
	st := migrated(t)
	ctx := context.Background()
	clock := testNow
	st.SetClock(func() time.Time { return clock })
	reads := func() ActivityReads {
		t.Helper()
		v, err := st.ActivityReads(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	if v := reads(); v.GitHub.State != ReadOff || v.GitLab.State != ReadOff || v.Jira.State != ReadOff {
		t.Fatalf("empty server %+v", v)
	}
	if _, err := st.SetActivitySettings(ctx, ActivitySettings{GitHubScope: []string{"example-team"}}); err != nil {
		t.Fatal(err)
	}
	if v := reads(); v.GitHub.State != ReadWaiting || v.GitHub.ReadAt != nil || v.GitLab.State != ReadOff {
		t.Fatalf("scope only %+v", v)
	}
	m := newMember(t, st, "Dana Fake", 14)
	// 토큰이 없어 실패만 했으면 failed(코드 그대로).
	clock = clock.Add(time.Minute)
	if _, err := st.ReceiveActivity(ctx, ActivityUpload{MemberID: m.ID, Source: "g", Error: "github_auth"}); err != nil {
		t.Fatal(err)
	}
	if v := reads(); v.GitHub.State != ReadFailed || v.GitHub.Error != "github_auth" {
		t.Fatalf("auth failure %+v", v.GitHub)
	}
	clock = clock.Add(time.Minute)
	if _, err := st.ReceiveActivity(ctx, ActivityUpload{MemberID: m.ID, Source: "g"}); err != nil {
		t.Fatal(err)
	}
	v := reads()
	if v.GitHub.State != ReadDone || v.GitHub.ReadAt == nil || *v.GitHub.ReadAt != formatTime(clock) {
		t.Fatalf("read %+v", v.GitHub)
	}
	// GitLab 을 새로 켜면 GitHub 이 읽힌 기록은 GitLab 몫이 아니다 — 다음 읽기(GitHub 오류만)부터 센다.
	clock = clock.Add(time.Minute)
	if _, err := st.SetActivitySettings(ctx, ActivitySettings{GitHubScope: []string{"example-team"}, GitLabScope: []string{"example-group"}}); err != nil {
		t.Fatal(err)
	}
	if v := reads(); v.GitLab.State != ReadWaiting || v.GitHub.State != ReadDone {
		t.Fatalf("gitlab added %+v", v)
	}
	clock = clock.Add(time.Minute)
	if _, err := st.ReceiveActivity(ctx, ActivityUpload{MemberID: m.ID, Source: "g", Error: "github_rate_limited"}); err != nil {
		t.Fatal(err)
	}
	if v := reads(); v.GitLab.State != ReadDone || v.GitHub.State != ReadFailed {
		t.Fatalf("other host's error %+v", v)
	}
	// 끄면 off, 다시 켜면 처음부터 기다림.
	if _, err := st.SetActivitySettings(ctx, ActivitySettings{}); err != nil {
		t.Fatal(err)
	}
	clock = clock.Add(time.Minute)
	if _, err := st.SetActivitySettings(ctx, ActivitySettings{JiraSite: "team.atlassian.net"}); err != nil {
		t.Fatal(err)
	}
	if v := reads(); v.GitHub.State != ReadOff || v.Jira.State != ReadWaiting {
		t.Fatalf("jira only %+v", v)
	}
}

// 033: 한 번 읽은 출처가 다음 실행에서 실패해도 마지막으로 읽은 때는 남는다(failed + ReadAt).
func TestActivityReadsKeepLastReadAfterFailure(t *testing.T) {
	st := migrated(t)
	ctx := context.Background()
	clock := testNow
	st.SetClock(func() time.Time { return clock })
	if _, err := st.SetActivitySettings(ctx, ActivitySettings{GitHubScope: []string{"example-team"}, JiraSite: "team.atlassian.net", JiraProjects: []string{"EX"}}); err != nil {
		t.Fatal(err)
	}
	m := newMember(t, st, "Robin Fake", 14)
	upload := func(up ActivityUpload) {
		t.Helper()
		up.MemberID = m.ID
		if _, err := st.ReceiveActivity(ctx, up); err != nil {
			t.Fatal(err)
		}
	}
	reads := func() ActivityReads {
		t.Helper()
		v, err := st.ActivityReads(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	clock = clock.Add(time.Minute)
	good := formatTime(clock)
	upload(ActivityUpload{Source: "g"})
	upload(ActivityUpload{Source: "j"})
	clock = clock.Add(time.Hour)
	upload(ActivityUpload{Source: "g", Error: "github_auth"})
	upload(ActivityUpload{Source: "j", Error: "jira_auth"})
	v := reads()
	if v.GitHub.State != ReadFailed || v.GitHub.Error != "github_auth" || v.GitHub.ReadAt == nil || *v.GitHub.ReadAt != good {
		t.Fatalf("github after a failed run %+v (want failed, read at %s)", v.GitHub, good)
	}
	if v.Jira.State != ReadFailed || v.Jira.Error != "jira_auth" || v.Jira.ReadAt == nil || *v.Jira.ReadAt != good {
		t.Fatalf("jira after a failed run %+v", v.Jira)
	}
	// 수집기 전체 오류도 그 전의 읽은 때를 지우지 않는다.
	clock = clock.Add(time.Hour)
	upload(ActivityUpload{Source: "g", Error: "something_new"})
	if v := reads(); v.GitHub.State != ReadFailed || v.GitHub.Error != "collector_error" || v.GitHub.ReadAt == nil || *v.GitHub.ReadAt != good {
		t.Fatalf("collector error %+v", v.GitHub)
	}
	// 다시 읽으면 읽음, 읽은 때는 새로.
	clock = clock.Add(time.Hour)
	upload(ActivityUpload{Source: "g"})
	if v := reads(); v.GitHub.State != ReadDone || v.GitHub.Error != "" || v.GitHub.ReadAt == nil || *v.GitHub.ReadAt != formatTime(clock) {
		t.Fatalf("read again %+v", v.GitHub)
	}
	// 범위를 다시 정하면(주소 바꿈) 그 전의 읽은 때는 새 범위 몫이 아니다.
	clock = clock.Add(time.Hour)
	if _, err := st.SetActivitySettings(ctx, ActivitySettings{GitHubScope: []string{"example-team"}, GitHubHost: "git.example.com", JiraSite: "team.atlassian.net", JiraProjects: []string{"EX"}}); err != nil {
		t.Fatal(err)
	}
	clock = clock.Add(time.Minute)
	upload(ActivityUpload{Source: "g", Error: "github_auth"})
	if v := reads(); v.GitHub.State != ReadFailed || v.GitHub.ReadAt != nil {
		t.Fatalf("new address, only failed %+v", v.GitHub)
	}
}

// 033: 한 실행에서 여러 호스트가 실패하면 호스트마다 제 코드로 실패한다. 옛 수집기의 코드 하나도 그대로 받는다.
func TestActivityUploadEveryHostError(t *testing.T) {
	st := migrated(t)
	ctx := context.Background()
	clock := testNow
	st.SetClock(func() time.Time { return clock })
	if _, err := st.SetActivitySettings(ctx, ActivitySettings{GitHubScope: []string{"example-team"}, GitLabScope: []string{"example-group"}, BitbucketScope: []string{"example-ws"}}); err != nil {
		t.Fatal(err)
	}
	if tg, err := st.ActivityTargets(ctx, false); err != nil || tg.Code == nil || !tg.Code.ErrorList {
		t.Fatalf("targets should say the server takes errors[]: %+v %v", tg.Code, err)
	}
	m := newMember(t, st, "Sam Fake", 14)
	reads := func() ActivityReads {
		t.Helper()
		v, err := st.ActivityReads(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	clock = clock.Add(time.Minute)
	if _, err := st.ReceiveActivity(ctx, ActivityUpload{MemberID: m.ID, Source: "g", Error: "github_auth",
		Errors: []string{"github_auth", "gitlab_rate_limited", "github_auth", " "}}); err != nil {
		t.Fatal(err)
	}
	v := reads()
	if v.GitHub.State != ReadFailed || v.GitHub.Error != "github_auth" || v.GitLab.State != ReadFailed || v.GitLab.Error != "gitlab_rate_limited" || v.Bitbucket.State != ReadDone {
		t.Fatalf("two hosts failed %+v", v)
	}
	var stored string
	if err := st.db.QueryRowContext(ctx, `SELECT error FROM activity_sync WHERE member_id = ? AND source = 'g'`, m.ID).Scan(&stored); err != nil || stored != "github_auth,gitlab_rate_limited" {
		t.Fatalf("stored codes %q %v", stored, err)
	}
	// 옛 수집기: error 하나만.
	clock = clock.Add(time.Minute)
	if _, err := st.ReceiveActivity(ctx, ActivityUpload{MemberID: m.ID, Source: "g", Error: "bitbucket_auth"}); err != nil {
		t.Fatal(err)
	}
	v = reads()
	if v.GitHub.State != ReadDone || v.GitLab.State != ReadDone || v.Bitbucket.State != ReadFailed || v.Bitbucket.Error != "bitbucket_auth" || v.Bitbucket.ReadAt == nil {
		t.Fatalf("old collector single code %+v", v)
	}
	// 모르는 코드는 수집기 오류로: 모든 호스트 실패.
	clock = clock.Add(time.Minute)
	if _, err := st.ReceiveActivity(ctx, ActivityUpload{MemberID: m.ID, Source: "g", Errors: []string{"made_up"}}); err != nil {
		t.Fatal(err)
	}
	if v := reads(); v.GitHub.Error != "collector_error" || v.GitLab.Error != "collector_error" || v.Bitbucket.Error != "collector_error" {
		t.Fatalf("unknown code %+v", v)
	}
	if got := uploadCodes(ActivityUpload{Errors: []string{"a1", "a2", "github_auth"}}); strings.Join(got, ",") != "collector_error,github_auth" {
		t.Fatalf("unknown codes are one collector_error: %v", got)
	}
	many := []string{"github_auth", "github_rate_limited", "github_not_found", "github_error", "gitlab_auth", "gitlab_error", "bitbucket_auth", "jira_auth", "jira_error"}
	if got := uploadCodes(ActivityUpload{Errors: many}); len(got) != maxUploadCodes || got[0] != "github_auth" {
		t.Fatalf("codes are bounded: %v", got)
	}
}

// 033: 있던 줄은 마지막 실행이 그 출처에서 실패하지 않았으면 그때를 읽은 때로 채운다(올린 뒤에도 배지가 그대로).
func TestActivityReadAtMigration(t *testing.T) {
	ctx := context.Background()
	before := fstest.MapFS{}
	entries, err := fs.ReadDir(migrations.Files, ".")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Name() < "033" {
			b, _ := fs.ReadFile(migrations.Files, e.Name())
			before[e.Name()] = &fstest.MapFile{Data: b}
		}
	}
	st, _ := open(t)
	if err := st.Migrate(ctx, before); err != nil {
		t.Fatal(err)
	}
	a, b := newMember(t, st, "Kim Fake", 14), newMember(t, st, "Lee Fake", 14)
	at := formatTime(testNow)
	exec(t, st, `INSERT INTO activity_sync (member_id, source, synced_at, error) VALUES (?, 'g', ?, 'gitlab_auth'), (?, 'j', ?, NULL),
		(?, 'g', ?, 'collector_error'), (?, 'j', ?, 'jira_auth')`, a.ID, at, a.ID, at, b.ID, at, b.ID, at)
	if err := st.Migrate(ctx, migrations.Files); err != nil {
		t.Fatal(err)
	}
	got := func(id, src string) string {
		t.Helper()
		var gh, gl, bb, jira sql.NullString
		if err := st.DB().QueryRow(`SELECT github_read_at, gitlab_read_at, bitbucket_read_at, jira_read_at FROM activity_sync WHERE member_id = ? AND source = ?`,
			id, src).Scan(&gh, &gl, &bb, &jira); err != nil {
			t.Fatal(err)
		}
		mark := func(v sql.NullString) string {
			if v.Valid && v.String == at {
				return "1"
			}
			return "0"
		}
		return mark(gh) + mark(gl) + mark(bb) + mark(jira)
	}
	for _, c := range []struct{ id, src, want string }{{a.ID, "g", "1010"}, {a.ID, "j", "0001"}, {b.ID, "g", "0000"}, {b.ID, "j", "0000"}} {
		if v := got(c.id, c.src); v != c.want {
			t.Errorf("%s %s read columns %s, want %s", c.id, c.src, v, c.want)
		}
	}
}
