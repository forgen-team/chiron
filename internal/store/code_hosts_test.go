package store

import (
	"context"
	"slices"
	"testing"
)

// 코드 호스트(027): GitHub·GitLab·Bitbucket 읽는 범위, 대상, 받기, 약속 키.

func setCodeHosts(t *testing.T, st *SQLiteStore, v ActivitySettings) ActivitySettings {
	t.Helper()
	got, err := st.SetActivitySettings(context.Background(), v)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func TestCodeHostSettings(t *testing.T) {
	st := migrated(t)
	ctx := context.Background()
	got := setCodeHosts(t, st, ActivitySettings{
		GitHubScope: []string{"acme"}, GitHubHost: "https://GitHub.com/",
		GitLabScope: []string{"https://git.acme.test/Grp/Sub/", "grp/tools/*"}, GitLabHost: "https://Git.Acme.Test/",
		BitbucketScope: []string{"bitbucket.org/acme-ws/api", "acme-ws"},
	})
	if got.GitHubHost != "" || got.GitLabHost != "git.acme.test" || got.BitbucketHost != "" {
		t.Fatalf("hosts %+v", got)
	}
	if len(got.GitLabScope) != 2 || got.GitLabScope[0] != "grp/sub" || got.GitLabScope[1] != "grp/tools" ||
		got.BitbucketScope[0] != "acme-ws/api" || got.BitbucketScope[1] != "acme-ws" {
		t.Fatalf("scopes %+v", got)
	}
	for v, key := range map[*ActivitySettings]string{
		{GitLabScope: []string{"grp//x"}}:                          "activity.bad_gitlab_scope",
		{GitLabScope: []string{"grp/../x"}}:                        "activity.bad_gitlab_scope",
		{BitbucketScope: []string{"ws/repo/extra"}}:                "activity.bad_bitbucket_scope",
		{GitLabScope: []string{"grp"}, GitLabHost: "git lab"}:      "activity.bad_host",
		{GitHubScope: []string{"acme"}, GitHubHost: "localhost/x"}: "activity.bad_host",
	} {
		if _, err := st.SetActivitySettings(ctx, *v); invalidKey(err) != key {
			t.Errorf("%+v → %v, want %s", *v, err, key)
		}
	}
}

func TestCodeHostTargets(t *testing.T) {
	st := migrated(t)
	ctx := context.Background()
	setCodeHosts(t, st, ActivitySettings{GitHubScope: []string{"acme"}, GitLabScope: []string{"grp"}})
	m := newMember(t, st, "지은", 30)
	if _, err := st.UpdateMember(ctx, m.ID, MemberPatch{GitHubLogin: new("jieun"), GitLabAccount: new("jieun.kim")}); err != nil {
		t.Fatal(err)
	}
	tg, err := st.ActivityTargets(ctx, false)
	if err != nil || tg.Code == nil || tg.GitHub == nil {
		t.Fatalf("targets %+v %v", tg, err)
	}
	if len(tg.Code.Hosts) != 2 || tg.Code.Hosts[1].Kind != HostGitLab || tg.Code.Hosts[1].Scope[0] != "grp" {
		t.Fatalf("hosts %+v", tg.Code.Hosts)
	}
	if mt := tg.Code.Members[0]; mt.Account != "jieun" || mt.Accounts[HostGitLab] != "jieun.kim" {
		t.Fatalf("member %+v", mt)
	}
	if tg.GitHub.Members[0].Account != "jieun" {
		t.Fatalf("옛 수집기용 GitHub 칸 %+v", tg.GitHub)
	}

	// GitHub Enterprise 는 새 수집기만(옛 수집기가 api.github.com 을 부르지 않게).
	setCodeHosts(t, st, ActivitySettings{GitHubScope: []string{"acme"}, GitHubHost: "ghe.acme.test"})
	if tg, _ = st.ActivityTargets(ctx, false); tg.GitHub != nil || tg.Code == nil || tg.Code.Hosts[0].Host != "ghe.acme.test" {
		t.Fatalf("GHE targets %+v", tg)
	}
	// GitLab 만 켜면 옛 GitHub 칸은 없다.
	setCodeHosts(t, st, ActivitySettings{GitLabScope: []string{"grp"}})
	if tg, _ = st.ActivityTargets(ctx, false); tg.GitHub != nil || tg.Code == nil || len(tg.Code.Members) != 1 {
		t.Fatalf("GitLab only %+v", tg)
	}
}

func mr(place, key, kind, state, at string) ActivityIncoming {
	return ActivityIncoming{Host: HostGitLab, ExtID: "gl:" + place + key + ":" + kind, Kind: kind, Key: key, Title: "MR", State: state,
		Place: place, At: at, URL: "https://gitlab.com/" + place + "/-/merge_requests/" + key[1:]}
}

func TestReceiveCodeHostActivity(t *testing.T) {
	st := migrated(t)
	ctx := context.Background()
	setCodeHosts(t, st, ActivitySettings{GitHubScope: []string{"acme"}, GitLabScope: []string{"grp/sub"}, BitbucketScope: []string{"ws"}})
	m := newMember(t, st, "지은", 30)
	gl := addLinked(t, st, m.ID, LinkGitHub, "gl:grp/sub/api!5")
	gh := addLinked(t, st, m.ID, LinkGitHub, "acme/api#5")
	if gl.Link.Key != "gl:grp/sub/api#5" {
		t.Fatalf("GitLab 키 %+v", gl.Link)
	}

	bad := mr("grp/sub/api", "#6", "pr_opened", "open", "2026-11-20T01:00:00Z")
	bad.URL = "https://github.com/grp/sub"
	rec, err := st.ReceiveActivity(ctx, ActivityUpload{MemberID: m.ID, Source: "g", Error: "bitbucket_auth",
		ResolvedAccounts: map[string]string{HostGitLab: "Jieun.Kim"},
		Events: []ActivityIncoming{
			mr("grp/sub/api", "#5", "pr_merged", "merged", "2026-11-22T01:00:00Z"),
			mr("grp/other/api", "#7", "pr_opened", "open", "2026-11-20T01:00:00Z"), // 범위 밖 그룹
			bad, // 다른 호스트 링크
			{Host: HostBitbucket, ExtID: "bb:ws/web#2:pr_opened", Kind: "pr_opened", Key: "#2", Title: "PR", State: "open", Place: "ws/web",
				At: "2026-11-20T01:00:00Z", URL: "https://bitbucket.org/ws/web/pull-requests/2"},
		}})
	if err != nil || rec.Kept != 2 || rec.Dropped != 2 {
		t.Fatalf("receive %+v %v", rec, err)
	}
	if got := promiseNow(t, st, gl.ID); got.State != PromiseStateCandidate {
		t.Fatalf("GitLab MR 머지 → 그 약속만 후보 %+v", got)
	}
	if got := promiseNow(t, st, gh.ID); got.Link.State != nil {
		t.Fatalf("같은 번호 GitHub 약속은 그대로 %+v", got)
	}
	var hosts string
	if err := st.db.QueryRowContext(ctx, `SELECT GROUP_CONCAT(COALESCE(host, '-'), ',') FROM (SELECT host FROM activity_events ORDER BY host)`).Scan(&hosts); err != nil || hosts != "bitbucket,gitlab" {
		t.Fatalf("host 칸 %q %v", hosts, err)
	}
	mem, _ := st.GetMember(ctx, m.ID)
	if mem.GitLabAccount == nil || *mem.GitLabAccount != "jieun.kim" {
		t.Fatalf("찾은 GitLab 계정 저장 %+v", mem.GitLabAccount)
	}
	var syncErr *string
	if err := st.db.QueryRowContext(ctx, `SELECT error FROM activity_sync WHERE member_id = ? AND source = 'g'`, m.ID).Scan(&syncErr); err != nil || syncErr == nil || *syncErr != "bitbucket_auth" {
		t.Fatalf("한 호스트 실패 코드 %v %v", syncErr, err)
	}
	repos, _ := st.PromiseRepos(ctx, m.ID)
	if len(repos) != 2 || repos[0] != "bb:ws/web" || repos[1] != "gl:grp/sub/api" {
		t.Fatalf("repos %v", repos)
	}

	view, err := st.MemberActivity(ctx, m.ID)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, it := range view.Items {
		if it.Source == "g" && it.Host != nil {
			got[*it.Key] = *it.Host
		}
	}
	if got["#5"] != HostGitLab || got["#2"] != HostBitbucket || !view.Sources.GitLab || view.Sources.Bitbucket ||
		!slices.Contains(view.Gaps, "bitbucket_account") || slices.Contains(view.Gaps, "github_off") {
		t.Fatalf("활동 탭 호스트 %v sources %+v gaps %v", got, view.Sources, view.Gaps)
	}

	// GitLab 을 끄면 GitLab 활동만 지운다.
	setCodeHosts(t, st, ActivitySettings{GitHubScope: []string{"acme"}, BitbucketScope: []string{"ws"}})
	var n int
	_ = st.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM activity_events WHERE host = 'gitlab'`).Scan(&n)
	var left int
	_ = st.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM activity_events WHERE host = 'bitbucket'`).Scan(&left)
	if n != 0 || left != 1 {
		t.Fatalf("gitlab %d bitbucket %d", n, left)
	}
}

func TestParsePRLink(t *testing.T) {
	set := ActivitySettings{GitLabHost: "git.acme.test", BitbucketHost: "bb.acme.test"}
	for in, want := range map[string]string{
		"#12":              "#12",
		"Acme/API#12":      "acme/api#12",
		"gh:acme/api#12":   "acme/api#12",
		"gl:grp/sub/api#3": "gl:grp/sub/api#3",
		"grp/sub/api!3":    "gl:grp/sub/api#3",
		"bb:ws/web#2":      "bb:ws/web#2",
		"https://github.com/Acme/Web/pull/7/files":                              "acme/web#7",
		"github.com/acme/web/pull/8":                                            "acme/web#8",
		"https://gitlab.com/grp/sub/api/-/merge_requests/4":                     "gl:grp/sub/api#4",
		"https://git.acme.test/grp/api/-/merge_requests/9#note":                 "gl:grp/api#9",
		"https://bitbucket.org/ws/web/pull-requests/2/diff":                     "bb:ws/web#2",
		"https://bb.acme.test/projects/PAY/repos/api/pull-requests/11/overview": "bb:pay/api#11",
	} {
		if got, ok := ParsePRLink(in, set); !ok || got != want {
			t.Errorf("%s → %q %v, want %s", in, got, ok, want)
		}
	}
	for _, in := range []string{"acme/../x#1", "https://gitlab.com/a/b/pull/1", "acme/api#", "acme!3", "gh:grp/sub/api#3", "bb:ws#2",
		"https://evil.test/acme/web/pull/7", "https://user@github.com/acme/web/pull/7", "acme/api!3x"} {
		if got, ok := ParsePRLink(in, set); ok {
			t.Errorf("%s → %q, want refused", in, got)
		}
	}
}

func TestCodeAccountsUnique(t *testing.T) {
	st := migrated(t)
	ctx := context.Background()
	a, b := newMember(t, st, "지은", 30), newMember(t, st, "민수", 30)
	if _, err := st.UpdateMember(ctx, a.ID, MemberPatch{BitbucketAccount: new("557058:abc")}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.UpdateMember(ctx, b.ID, MemberPatch{BitbucketAccount: new("557058:abc")}); invalidKey(err) != "member.code_account_taken" {
		t.Fatalf("taken %v", err)
	}
	got, err := st.UpdateMember(ctx, a.ID, MemberPatch{BitbucketAccount: new("")})
	if err != nil || got.BitbucketAccount != nil {
		t.Fatalf("clear %+v %v", got.BitbucketAccount, err)
	}
}
