package collector

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"

	"github.com/forgen-team/chiron/internal/store"
)

// GitHub·Jira 활동(024): 짧은 확인은 기다리는 되긁기만 맡고, 읽는 범위로 묶은 검색만 부르며,
// 본문 칸 없이 메타데이터만 올린다. 토큰은 각 서비스의 Authorization 헤더에만 간다.

const (
	ghToken   = "ghp_fake-github-token-SECRET"
	jiraCreds = "lead@example.com:fake-jira-token-SECRET"
)

type fakeAPI struct {
	mu      sync.Mutex
	paths   []string
	queries []url.Values
	auth    []string
	answer  func(path string, q url.Values) (int, string)
}

func (f *fakeAPI) server(t *testing.T) string {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		if r.Method != http.MethodGet {
			t.Errorf("method %s", r.Method)
		}
		path := strings.TrimPrefix(r.URL.Path, "/")
		f.paths = append(f.paths, path)
		f.queries = append(f.queries, r.URL.Query())
		f.auth = append(f.auth, r.Header.Get("Authorization"))
		code, body := f.answer(path, r.URL.Query())
		w.WriteHeader(code)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

func activityTargets() *store.ActivityTargets {
	return &store.ActivityTargets{
		GitHub: &store.GitHubTargets{Scope: []string{"acme-pay", "other/app"}, Members: []store.ActivityTarget{
			{MemberID: "m1", Account: "jlee", Since: "2026-10-27", Backfill: true},
			{MemberID: "m2", Email: "dy@example.com", Since: "2026-10-27", Backfill: true},
		}},
		Jira: &store.JiraTargets{Site: "team.atlassian.net", Projects: []string{"PAY"}, Members: []store.ActivityTarget{
			{MemberID: "m1", Email: "jl@example.com", Since: "2026-10-27", Backfill: true},
		}},
	}
}

const ghPRs = `{"total_count":1,"items":[{"number":7,"title":"재시도 추가","html_url":"https://github.com/acme-pay/api/pull/7","state":"closed",
	"created_at":"2026-11-20T01:00:00Z","updated_at":"2026-11-21T01:00:00Z","closed_at":"2026-11-21T01:00:00Z","body":"본문은 올리지 않음",
	"repository_url":"https://api.github.com/repos/Acme-Pay/api","pull_request":{"merged_at":"2026-11-21T01:00:00Z"}}]}`

const jiraIssues = `{"issues":[{"key":"PAY-4","fields":{"summary":"결제 시간 초과","status":{"name":"진행 중","statusCategory":{"key":"indeterminate","name":"In Progress"}},"created":"2026-11-20T10:00:00.000+0900",
	"statuscategorychangedate":"2026-11-22T10:00:00.000+0900","project":{"key":"PAY"},"description":"올리지 않음"}}],"isLast":true}`

func TestActivityBackfillOnCheck(t *testing.T) {
	gh := &fakeAPI{answer: func(path string, q url.Values) (int, string) {
		switch {
		case path == "search/users":
			return 200, `{"total_count":1,"items":[{"login":"DYoon","type":"User"}]}`
		case strings.HasPrefix(q.Get("q"), "is:pr author:"):
			return 200, ghPRs
		}
		return 200, `{"total_count":0,"items":[]}`
	}}
	jira := &fakeAPI{answer: func(path string, _ url.Values) (int, string) {
		if path == "rest/api/3/user/search" {
			return 200, `[{"accountId":"5b10:abc","accountType":"atlassian"}]`
		}
		return 200, jiraIssues
	}}
	chiron := &fakeChiron{activity: activityTargets()}
	e := newEnv(t, "", chiron.server(t))
	e.takeSlackToken(t)
	e.o.GitHubAPI, e.o.JiraAPI = gh.server(t), jira.server(t)
	e.o.GitHubTokenPath, e.o.JiraTokenPath = t.TempDir()+"/none", t.TempDir()+"/none"
	e.o.Getenv = func(k string) string {
		return map[string]string{GitHubTokenEnv: ghToken, JiraTokenEnv: jiraCreds}[k]
	}
	code, out, errOut := e.run(t, "--check")
	if code != 0 {
		t.Fatalf("exit %d\n%s\n%s", code, out, errOut)
	}
	if strings.Join(chiron.activityQueries, ",") != "backfill=1" {
		t.Fatalf("targets asked %v", chiron.activityQueries)
	}
	for i, q := range gh.queries {
		if p := gh.paths[i]; p == "search/issues" && !strings.HasSuffix(q.Get("q"), " org:acme-pay repo:other/app") {
			t.Errorf("query without the scope: %q", q.Get("q"))
		}
		if gh.auth[i] != "Bearer "+ghToken {
			t.Errorf("github auth %q", gh.auth[i])
		}
	}
	for i, p := range jira.paths {
		if !jiraAllowed[p] || !strings.HasPrefix(jira.auth[i], "Basic ") {
			t.Errorf("jira call %s %q", p, jira.auth[i])
		}
		if p == "rest/api/3/search/jql" && (jira.queries[i].Get("fields") != jiraFields ||
			jira.queries[i].Get("jql") != `assignee = "5b10:abc" AND updated >= "2026-10-27" AND project in (PAY) ORDER BY updated DESC`) {
			t.Errorf("jql %v", jira.queries[i])
		}
	}
	if len(chiron.actUploads) != 3 {
		t.Fatalf("uploads %+v", chiron.actUploads)
	}
	g1, g2, j1 := chiron.actUploads[0], chiron.actUploads[1], chiron.actUploads[2]
	if len(g1.Events) != 2 || g1.Events[0].Kind != "pr_merged" || g1.Events[0].Place != "acme-pay/api" || g1.Events[1].ExtID != "acme-pay/api#7:pr_opened" {
		t.Fatalf("github m1 %+v", g1)
	}
	if g2.Resolved != "dyoon" || j1.Resolved != "5b10:abc" || len(j1.Events) != 2 || j1.Events[0].Kind != "status" || j1.Events[0].State != "진행 중" || j1.Events[0].Category != "wip" || j1.Events[1].Category != "wip" ||
		j1.Events[1].At != "2026-11-20T01:00:00Z" || j1.Events[1].URL != "https://team.atlassian.net/browse/PAY-4" {
		t.Fatalf("resolved/jira %+v %+v", g2, j1)
	}
	all := strings.Join(chiron.raw, "")
	for _, leak := range []string{ghToken, "fake-jira-token", "본문은 올리지 않음", "올리지 않음"} {
		if strings.Contains(all+out+errOut, leak) {
			t.Errorf("%q reached chiron or the log", leak)
		}
	}
}

// Jira 토큰이 없으면 Jira 를 부르지 않고 그 팀원은 jira_auth 로 닫힌다. 대상이 없으면 아무 서비스도 부르지 않는다.
func TestActivityWithoutJiraTokenOrTargets(t *testing.T) {
	jira := &fakeAPI{answer: func(string, url.Values) (int, string) { return 200, `{}` }}
	tg := activityTargets()
	tg.GitHub = nil
	chiron := &fakeChiron{activity: tg}
	e := newEnv(t, "", chiron.server(t))
	e.takeSlackToken(t)
	e.o.JiraAPI = jira.server(t)
	e.o.GitHubTokenPath, e.o.JiraTokenPath = t.TempDir()+"/none", t.TempDir()+"/none"
	e.o.Getenv = func(string) string { return "" }
	if code, _, _ := e.run(t, "--check"); code != 1 || len(jira.paths) != 0 || len(chiron.actUploads) != 1 || chiron.actUploads[0].Error != "jira_auth" {
		t.Fatalf("exit %d jira %v uploads %+v", code, jira.paths, chiron.actUploads)
	}
	empty := &fakeChiron{}
	e = newEnv(t, "", empty.server(t))
	e.takeSlackToken(t)
	e.o.JiraAPI = jira.server(t)
	if code, out, _ := e.run(t, "--check"); code != 0 || out != "" || len(empty.actUploads) != 0 {
		t.Fatalf("nothing waiting: exit %d %q", code, out)
	}
}

func TestJiraAndGitHubAllowlists(t *testing.T) {
	j := &Jira{Site: "evil.example.com"}
	if err := j.get(t.Context(), "rest/api/3/search/jql", url.Values{}, &struct{}{}); err == nil {
		t.Error("a site outside atlassian.net")
	}
	j.Site = "team.atlassian.net"
	if err := j.get(t.Context(), "rest/api/3/issue/PAY-1/comment", url.Values{}, &struct{}{}); err == nil {
		t.Error("comments path")
	}
	if _, err := jiraJQL(`x" OR assignee != "y`, "2026-11-01", nil); err == nil {
		t.Error("JQL injection")
	}
	g := &GitHub{}
	if err := g.search(t.Context(), "code", "x", 1, &struct{}{}); err == nil {
		t.Error("code search")
	}
	if got := scopeQualifiers([]string{"acme", "acme/api", "bad scope"}); got != "org:acme repo:acme/api" {
		t.Errorf("qualifiers %q", got)
	}
}
