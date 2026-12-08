package collector

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/forgen-team/chiron/internal/store"
)

// 코드 호스트(027): GitHub(Enterprise 포함)·GitLab·Bitbucket(Cloud·Data Center) 을 허용 경로로만 읽고, 범위 밖 저장소는
// 올리지 않으며, 본문 칸은 디코드하지 않는다. 한 호스트가 실패해도 나머지 이벤트와 그 오류 코드를 함께 올린다.

const (
	glToken = "gltest-fake-gitlab-token-SECRET"
	bbToken = "lead@example.com:fake-bitbucket-token-SECRET"
)

// fakeHost records escaped paths (GitLab ids are URL-encoded) and answers per path.
type fakeHost struct {
	mu      sync.Mutex
	paths   []string
	queries []url.Values
	auth    []string
	answer  func(path string, q url.Values) (int, string)
}

func (f *fakeHost) server(t *testing.T) string {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		if r.Method != http.MethodGet {
			t.Errorf("method %s", r.Method)
		}
		path := strings.TrimPrefix(r.URL.EscapedPath(), "/")
		f.paths = append(f.paths, path)
		f.queries = append(f.queries, r.URL.Query())
		f.auth = append(f.auth, r.Header.Get("Authorization"))
		code, body := f.answer(path, r.URL.Query())
		w.WriteHeader(code)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return srv.URL + "/"
}

const glMRs = `[
 {"iid":12,"title":"재시도 추가","state":"merged","created_at":"2026-11-20T01:00:00.000Z","updated_at":"2026-11-21T01:00:00.000Z",
  "merged_at":"2026-11-21T01:00:00.000Z","closed_at":null,"web_url":"https://gitlab.com/acme/api/-/merge_requests/12",
  "references":{"full":"acme/api!12"},"author":{"username":"jlee"},"description":"MR 본문은 올리지 않음"},
 {"iid":3,"title":"범위 밖","state":"opened","created_at":"2026-11-20T01:00:00Z","updated_at":"2026-11-20T01:00:00Z",
  "web_url":"https://gitlab.com/other/x/-/merge_requests/3","references":{"full":"other/x!3"},"author":{"username":"jlee"}}]`

const glGroupMRs = `[
 {"iid":5,"title":"설정 정리","state":"opened","created_at":"2026-11-22T01:00:00Z","updated_at":"2026-11-23T01:00:00Z",
  "web_url":"https://gitlab.com/platform/infra/deploy/-/merge_requests/5","references":{"full":"platform/infra/deploy!5"},"author":{"username":"someone"}}]`

const bbWorkspacePRs = `{"values":[
 {"id":9,"title":"캐시 키","state":"MERGED","created_on":"2026-11-19T02:00:00.123456+00:00","updated_on":"2026-11-24T02:00:00+00:00",
  "links":{"html":{"href":"https://bitbucket.org/acme-ws/web/pull-requests/9"}},"destination":{"repository":{"full_name":"acme-ws/web"}},
  "author":{"account_id":"557058:aaa"},"description":"PR 본문은 올리지 않음"},
 {"id":4,"title":"남의 워크스페이스","state":"OPEN","created_on":"2026-11-19T02:00:00+00:00","updated_on":"2026-11-24T02:00:00+00:00",
  "links":{"html":{"href":"https://bitbucket.org/else/x/pull-requests/4"}},"destination":{"repository":{"full_name":"else/x"}}}]}`

const bbRepoPRs = `{"values":[
 {"id":21,"title":"리뷰 부탁","state":"OPEN","created_on":"2026-11-20T02:00:00+00:00","updated_on":"2026-11-25T02:00:00+00:00",
  "links":{"html":{"href":"https://bitbucket.org/acme-ws/web/pull-requests/21"}},"destination":{"repository":{"full_name":"acme-ws/web"}},
  "author":{"account_id":"557058:bbb"},"participants":[{"role":"REVIEWER","approved":false,"user":{"account_id":"557058:aaa"}}]}]}`

func codeTargets(hosts ...store.CodeHost) *store.ActivityTargets {
	return &store.ActivityTargets{
		// 옛 수집기용 칸: 새 수집기는 Code 가 있으면 읽지 않는다.
		GitHub: &store.GitHubTargets{Scope: []string{"acme"}, Members: []store.ActivityTarget{{MemberID: "m1", Account: "jlee", Since: "2026-10-27"}}},
		Code: &store.CodeTargets{Hosts: hosts, Members: []store.ActivityTarget{
			{MemberID: "m1", Account: "jlee", Accounts: map[string]string{"gitlab": "jlee", "bitbucket": "557058:aaa"}, Since: "2026-10-27", Backfill: true},
			{MemberID: "m2", Email: "dy@example.com", Since: "2026-10-27", Backfill: true},
		}},
	}
}

func codeEnv(t *testing.T, chiron *fakeChiron, gh, gl, bb *fakeHost, env map[string]string) env {
	t.Helper()
	e := newEnv(t, "", chiron.server(t))
	e.takeSlackToken(t)
	if gh != nil {
		e.o.GitHubAPI = gh.server(t)
	}
	if gl != nil {
		e.o.GitLabAPI = gl.server(t)
	}
	if bb != nil {
		e.o.BitbucketAPI = bb.server(t)
	}
	none := filepath.Join(t.TempDir(), "none")
	e.o.GitHubTokenPath, e.o.GitLabTokenPath, e.o.BitbucketTokenPath, e.o.JiraTokenPath = none, none, none, none
	e.o.Getenv = func(k string) string { return env[k] }
	return e
}

func TestCodeHostsCollect(t *testing.T) {
	gh := &fakeHost{answer: func(path string, q url.Values) (int, string) {
		if path == "search/issues" && strings.HasPrefix(q.Get("q"), "is:pr author:") {
			return 200, strings.ReplaceAll(ghPRs, "https://github.com/", "https://ghe.example.com/")
		}
		return 200, `{"total_count":0,"items":[]}`
	}}
	gl := &fakeHost{answer: func(path string, q url.Values) (int, string) {
		switch {
		case path == "users":
			return 200, `[{"username":"DYoon","bot":false}]`
		case path == "projects/acme%2Fapi/merge_requests" && q.Get("author_username") != "":
			return 200, glMRs
		case path == "projects/platform/merge_requests":
			return 404, `{"message":"404 Project Not Found"}`
		case path == "groups/platform/merge_requests" && q.Get("reviewer_username") != "":
			return 200, glGroupMRs
		}
		return 200, `[]`
	}}
	bb := &fakeHost{answer: func(path string, _ url.Values) (int, string) {
		switch path {
		case "workspaces/acme-ws/pullrequests/557058:aaa":
			return 200, bbWorkspacePRs
		case "repositories/acme-ws":
			return 200, `{"values":[{"full_name":"Acme-WS/web"},{"full_name":"else/x"}]}`
		case "repositories/acme-ws/web/pullrequests":
			return 200, bbRepoPRs
		}
		return 200, `{"values":[]}`
	}}
	chiron := &fakeChiron{activity: codeTargets(
		store.CodeHost{Kind: "github", Host: "ghe.example.com", Scope: []string{"acme-pay"}},
		store.CodeHost{Kind: "gitlab", Scope: []string{"acme/api", "platform"}},
		store.CodeHost{Kind: "bitbucket", Scope: []string{"acme-ws"}},
	)}
	e := codeEnv(t, chiron, gh, gl, bb, map[string]string{GitHubTokenEnv: ghToken, GitLabTokenEnv: glToken, BitbucketTokenEnv: bbToken})
	code, out, errOut := e.run(t, "--check")
	if code != 0 { // m2 has no Bitbucket account (Cloud cannot look one up by e-mail) — not a failure when other hosts were read
		t.Fatalf("exit %d\n%s\n%s", code, out, errOut)
	}
	for i, a := range gl.auth {
		if a != "Bearer "+glToken {
			t.Errorf("gitlab auth %q (%s)", a, gl.paths[i])
		}
	}
	for i, p := range gl.paths {
		q := gl.queries[i]
		if p != "users" && (q.Get("scope") != "all" || q.Get("per_page") != "100" || q.Get("updated_after") != "2026-10-26T15:00:00Z") {
			t.Errorf("gitlab query %s %v", p, q)
		}
	}
	for _, a := range bb.auth {
		if !strings.HasPrefix(a, "Basic ") {
			t.Errorf("bitbucket cloud auth %q", a)
		}
	}
	for i, p := range bb.paths {
		if p == "repositories/acme-ws/web/pullrequests" && !strings.HasPrefix(bb.queries[i].Get("q"), `reviewers.account_id="557058:aaa" AND updated_on >= `) {
			t.Errorf("bitbucket reviewer query %v", bb.queries[i])
		}
		if strings.Contains(bb.queries[i].Get("fields"), "description") || p == "repositories/else/x/pullrequests" {
			t.Errorf("bitbucket call %s %v", p, bb.queries[i])
		}
	}
	if len(chiron.actUploads) != 2 {
		t.Fatalf("uploads %+v", chiron.actUploads)
	}
	m1, m2 := chiron.actUploads[0], chiron.actUploads[1]
	byExt := map[string]store.ActivityIncoming{}
	for _, ev := range m1.Events {
		byExt[ev.ExtID] = ev
	}
	for _, want := range []string{"acme-pay/api#7:pr_merged", "gl:acme/api#12:pr_opened", "gl:acme/api#12:pr_merged",
		"gl:platform/infra/deploy#5:review_requested", "bb:acme-ws/web#9:pr_opened", "bb:acme-ws/web#9:pr_merged", "bb:acme-ws/web#21:review_requested"} {
		if _, ok := byExt[want]; !ok {
			t.Errorf("m1 lacks %s: %+v", want, m1.Events)
		}
	}
	if len(m1.Events) != 8 || m1.Error != "" || m1.Source != "g" {
		t.Errorf("m1 %+v", m1)
	}
	if ev := byExt["gl:acme/api#12:pr_merged"]; ev.Host != "gitlab" || ev.Key != "#12" || ev.Place != "acme/api" || ev.State != "merged" ||
		ev.At != "2026-11-21T01:00:00Z" || ev.URL != "https://gitlab.com/acme/api/-/merge_requests/12" {
		t.Errorf("gitlab event %+v", ev)
	}
	if ev := byExt["bb:acme-ws/web#9:pr_opened"]; ev.Host != "bitbucket" || ev.At != "2026-11-19T02:00:00Z" || ev.State != "merged" {
		t.Errorf("bitbucket event %+v", ev)
	}
	if ev := byExt["acme-pay/api#7:pr_merged"]; ev.URL != "https://ghe.example.com/acme-pay/api/pull/7" || ev.Host != "" {
		t.Errorf("github enterprise event %+v", ev)
	}
	// m2: GitHub·GitLab 은 이메일로 찾아 읽고, Bitbucket Cloud 는 찾을 길이 없다 — 다른 호스트를 읽었으니 실패로 치지 않는다.
	if m2.Error != "" || m2.ResolvedAccounts["gitlab"] != "dyoon" || len(m2.Events) == 0 {
		t.Errorf("m2 %+v", m2)
	}
	all := strings.Join(chiron.raw, "") + out + errOut
	for _, leak := range []string{ghToken, "fake-gitlab-token", "fake-bitbucket-token", "본문은 올리지 않음", "other/x", "else/x"} {
		if strings.Contains(all, leak) {
			t.Errorf("%q reached chiron or the log", leak)
		}
	}
}

// 한 호스트가 실패(GitLab 401)해도 GitHub·Bitbucket 이벤트는 그 오류 코드와 함께 올라간다.
func TestCodeHostOneFails(t *testing.T) {
	gh := &fakeHost{answer: func(_ string, q url.Values) (int, string) {
		if strings.HasPrefix(q.Get("q"), "is:pr author:") {
			return 200, ghPRs
		}
		return 200, `{"total_count":0,"items":[]}`
	}}
	gl := &fakeHost{answer: func(string, url.Values) (int, string) { return 401, `{"message":"401 Unauthorized"}` }}
	bb := &fakeHost{answer: func(path string, _ url.Values) (int, string) {
		if path == "workspaces/acme-ws/pullrequests/557058:aaa" {
			return 200, bbWorkspacePRs
		}
		return 200, `{"values":[]}`
	}}
	tg := codeTargets(
		store.CodeHost{Kind: "github", Scope: []string{"acme-pay"}},
		store.CodeHost{Kind: "gitlab", Scope: []string{"acme/api"}},
		store.CodeHost{Kind: "bitbucket", Scope: []string{"acme-ws/web"}},
	)
	tg.Code.Members = tg.Code.Members[:1]
	chiron := &fakeChiron{activity: tg}
	e := codeEnv(t, chiron, gh, gl, bb, map[string]string{GitHubTokenEnv: ghToken, GitLabTokenEnv: glToken, BitbucketTokenEnv: "bb-access-token"})
	if code, _, _ := e.run(t, "--check"); code != 1 || len(chiron.actUploads) != 1 {
		t.Fatalf("exit %d uploads %+v", code, chiron.actUploads)
	}
	up := chiron.actUploads[0]
	hosts := map[string]int{}
	for _, ev := range up.Events {
		hosts[store.EventHost(ev.Host)]++
	}
	if up.Error != "gitlab_auth" || hosts["github"] != 2 || hosts["bitbucket"] != 2 || hosts["gitlab"] != 0 {
		t.Fatalf("upload %+v", up)
	}
	for _, a := range bb.auth {
		if a != "Bearer bb-access-token" {
			t.Errorf("bitbucket access token auth %q", a)
		}
	}
	// GitLab 토큰이 없으면 GitLab 은 부르지 않고 gitlab_auth.
	chiron2 := &fakeChiron{activity: tg}
	gl2 := &fakeHost{answer: func(string, url.Values) (int, string) { return 200, `[]` }}
	e = codeEnv(t, chiron2, gh, gl2, bb, map[string]string{GitHubTokenEnv: ghToken, BitbucketTokenEnv: bbToken})
	if code, _, _ := e.run(t, "--check"); code != 1 || len(gl2.paths) != 0 || chiron2.actUploads[0].Error != "gitlab_auth" {
		t.Fatalf("no gitlab token: exit %d calls %v uploads %+v", code, gl2.paths, chiron2.actUploads)
	}
}

func TestBitbucketDataCenter(t *testing.T) {
	bb := &fakeHost{answer: func(path string, q url.Values) (int, string) {
		switch {
		case path == "users":
			return 200, `{"values":[{"slug":"dyoon","emailAddress":"DY@example.com"},{"slug":"dyoon2","emailAddress":"dy@example.com.evil"}]}`
		case path == "projects/PAY/repos":
			return 200, `{"values":[{"slug":"API"}],"isLastPage":true}`
		case path == "projects/PAY/repos/api/pull-requests" && q.Get("role.1") == "AUTHOR":
			return 200, `{"values":[{"id":31,"title":"정산 배치","state":"DECLINED","createdDate":1795226400000,"updatedDate":1795312800000,
				"closedDate":1795312800000,"description":"올리지 않음","author":{"user":{"slug":"jlee"}},
				"links":{"self":[{"href":"https://git.example.com/projects/PAY/repos/api/pull-requests/31"}]}},
				{"id":2,"title":"옛것","state":"MERGED","createdDate":1700000000000,"updatedDate":1700000000000}],"isLastPage":false,"nextPageStart":25}`
		case path == "projects/PAY/repos/api/pull-requests":
			return 200, `{"values":[{"id":40,"title":"검토","state":"MERGED","createdDate":1795226400000,"updatedDate":1795399200000,
				"author":{"user":{"slug":"other"}},"reviewers":[{"user":{"slug":"jlee"},"approved":true}],
				"links":{"self":[{"href":"https://git.example.com/projects/PAY/repos/api/pull-requests/40"}]}}],"isLastPage":true}`
		}
		return 200, `{"values":[],"isLastPage":true}`
	}}
	tg := codeTargets(store.CodeHost{Kind: "bitbucket", Host: "git.example.com", Scope: []string{"pay"}})
	tg.Code.Members[0].Accounts = map[string]string{"bitbucket": "jlee"}
	chiron := &fakeChiron{activity: tg}
	e := codeEnv(t, chiron, nil, nil, bb, map[string]string{BitbucketTokenEnv: "dc-http-token"})
	if code, out, errOut := e.run(t, "--check"); code != 0 {
		t.Fatalf("exit %d\n%s\n%s", code, out, errOut)
	}
	for i, p := range bb.paths {
		if bb.auth[i] != "Bearer dc-http-token" {
			t.Errorf("dc auth %q", bb.auth[i])
		}
		if q := bb.queries[i]; strings.HasSuffix(p, "/pull-requests") && (q.Get("state") != "ALL" || q.Get("username.1") == "") {
			t.Errorf("dc query %v", q)
		}
	}
	m1, m2 := chiron.actUploads[0], chiron.actUploads[1]
	got := []string{}
	for _, ev := range m1.Events {
		got = append(got, ev.ExtID+"="+ev.State)
	}
	if strings.Join(got, ",") != "bb:pay/api#40:review=merged,bb:pay/api#31:pr_closed=closed,bb:pay/api#31:pr_opened=closed" || m1.Error != "" {
		t.Errorf("m1 %v %+v", got, m1)
	}
	if m1.Events[0].URL != "https://git.example.com/projects/PAY/repos/api/pull-requests/40" || m1.Events[0].Place != "pay/api" {
		t.Errorf("dc event %+v", m1.Events[0])
	}
	if m2.ResolvedAccounts["bitbucket"] != "dyoon" || m2.Error != "" {
		t.Errorf("m2 %+v", m2)
	}
	if strings.Contains(strings.Join(chiron.raw, ""), "올리지 않음") {
		t.Error("PR text reached chiron")
	}
}

// 허용 경로 밖, 범위 밖 저장소·그룹은 부르지 않는다. 오류는 짧은 코드로만.
func TestCodeHostAllowlists(t *testing.T) {
	ctx := context.Background()
	g := &GitLab{Base: "http://127.0.0.1:1/", scope: []string{"acme/api", "platform"}}
	for _, p := range []string{"projects/other%2Fx/merge_requests", "projects/acme%2Fapi/repository/files", "projects/acme%2Fapi/merge_requests/1/notes",
		"groups/platform%2F..%2Fsecret/merge_requests", "projects/acme%2Fapix/merge_requests", "user"} {
		if _, err := g.get(ctx, p, url.Values{}, &struct{}{}); !errors.Is(err, ErrGitLabNotAllowed) {
			t.Errorf("gitlab %s: %v", p, err)
		}
	}
	cloud := &Bitbucket{Base: "http://127.0.0.1:1/", scope: []string{"acme-ws/web", "team"}}
	for _, p := range []string{"repositories/acme-ws/api/pullrequests", "repositories/else", "repositories/acme-ws/web/pullrequests/9/diff",
		"repositories/acme-ws/web/src", "users", "projects/TEAM/repos"} {
		if err := cloud.get(ctx, p, url.Values{}, &struct{}{}); !errors.Is(err, ErrBitbucketNotAllowed) {
			t.Errorf("bitbucket cloud %s: %v", p, err)
		}
	}
	dc := &Bitbucket{Base: "http://127.0.0.1:1/", DC: true, scope: []string{"pay/api"}}
	for _, p := range []string{"projects/PAY/repos/web/pull-requests", "projects/PAY/repos/api/pull-requests/1/diff", "projects/OPS/repos",
		"repositories/pay/api/pullrequests"} {
		if err := dc.get(ctx, p, url.Values{}, &struct{}{}); !errors.Is(err, ErrBitbucketNotAllowed) {
			t.Errorf("bitbucket dc %s: %v", p, err)
		}
	}
	if got := githubAPIFor("ghe.example.com", ""); got != "https://ghe.example.com/api/v3/" {
		t.Errorf("ghe base %q", got)
	}
	if githubAPIFor("", "") != DefaultGitHubAPI || gitlabAPIFor("git.example.com", "") != "https://git.example.com/api/v4/" ||
		bitbucketAPIFor("git.example.com", "") != "https://git.example.com/rest/api/1.0/" || bitbucketAPIFor("", "") != DefaultBitbucketAPI {
		t.Error("api bases")
	}
	// 상태 코드 → 짧은 코드.
	for status, want := range map[int]string{401: "_auth", 403: "_auth", 404: "_not_found", 429: "_rate_limited", 500: "_error"} {
		srv := (&fakeHost{answer: func(string, url.Values) (int, string) { return status, `{"message":"secret detail"}` }}).server(t)
		gl := &GitLab{Base: srv, scope: []string{"acme/api"}}
		_, err := gl.get(ctx, "projects/acme%2Fapi/merge_requests", url.Values{}, &[]glMR{})
		if code := activityErrorCode(err); code != "gitlab"+want {
			t.Errorf("gitlab %d → %s", status, code)
		}
		b := &Bitbucket{Base: srv, scope: []string{"acme-ws"}}
		if code := activityErrorCode(b.get(ctx, "repositories/acme-ws", url.Values{}, &struct{}{})); code != "bitbucket"+want {
			t.Errorf("bitbucket %d → %s", status, code)
		}
	}
	// 리디렉트는 따라가지 않는다(토큰이 다른 곳으로 가지 않게).
	moved := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "https://evil.example.com/", http.StatusFound)
	}))
	t.Cleanup(moved.Close)
	gl := &GitLab{Base: moved.URL, token: glToken, scope: []string{"acme/api"}}
	if _, err := gl.get(ctx, "projects/acme%2Fapi/merge_requests", url.Values{}, &[]glMR{}); activityErrorCode(err) != "gitlab_error" {
		t.Errorf("redirect: %v", err)
	}
}

// 토큰 출처 순서: 환경 변수 → 0600 파일 → CLI(gh·glab, Bitbucket 은 없음). 남이 읽을 수 있는 파일은 거절.
func TestCodeTokenOrder(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	glFile, bbFile := filepath.Join(dir, "gitlab-token"), filepath.Join(dir, "bitbucket-token")
	var calls []string
	cli := func(_ context.Context, name string, args ...string) ([]byte, error) {
		calls = append(calls, name+" "+strings.Join(args, " "))
		switch name {
		case "gh":
			return []byte("gho_from-cli\n"), nil
		case "glab":
			return []byte("gltest-from-cli\n"), nil
		}
		return nil, errNoCLI
	}
	env := map[string]string{}
	o := Options{GitHubTokenPath: filepath.Join(dir, "github-token"), GitLabTokenPath: glFile, BitbucketTokenPath: bbFile,
		Getenv: func(k string) string { return env[k] }, RunCLI: cli}

	// 1) 환경 변수·파일이 없으면 CLI(고정 인자, 호스트 이름).
	if v, err := o.codeToken(ctx, store.HostGitHub, "ghe.example.com"); err != nil || v != "gho_from-cli" {
		t.Errorf("gh cli: %q %v", v, err)
	}
	if v, err := o.codeToken(ctx, store.HostGitLab, ""); err != nil || v != "gltest-from-cli" {
		t.Errorf("glab cli: %q %v", v, err)
	}
	if v, err := o.codeToken(ctx, store.HostBitbucket, ""); err != nil || v != "" {
		t.Errorf("bitbucket has no cli: %q %v", v, err)
	}
	if strings.Join(calls, "|") != "gh auth token --hostname ghe.example.com|glab config get token --host gitlab.com" {
		t.Errorf("cli calls %v", calls)
	}
	// 2) 파일(0600)이 CLI 를 이긴다. 열린 파일은 거절하고, 오류에 토큰이 없다.
	if err := os.WriteFile(glFile, []byte("gltest-from-file\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	calls = nil
	if v, err := o.codeToken(ctx, store.HostGitLab, ""); err != nil || v != "gltest-from-file" || len(calls) != 0 {
		t.Errorf("file: %q %v %v", v, err, calls)
	}
	if err := os.WriteFile(bbFile, []byte(bbToken), 0o644); err != nil {
		t.Fatal(err)
	}
	if v, err := o.codeToken(ctx, store.HostBitbucket, ""); err == nil || v != "" || strings.Contains(err.Error(), "SECRET") {
		t.Errorf("open file: %q %v", v, err)
	}
	// 3) 환경 변수가 가장 먼저.
	env[GitLabTokenEnv] = "gltest-from-env"
	if v, _ := o.codeToken(ctx, store.HostGitLab, ""); v != "gltest-from-env" {
		t.Errorf("env: %q", v)
	}
	env[GitLabTokenEnv] = "two words"
	if _, err := o.codeToken(ctx, store.HostGitLab, ""); err == nil || !strings.Contains(err.Error(), "GitLab") {
		t.Errorf("bad env token: %v", err)
	}
	// CLI 출력이 한 줄 토큰이 아니면 쓰지 않는다. RunCLI 가 없으면 CLI 를 부르지 않는다.
	o.RunCLI = func(context.Context, string, ...string) ([]byte, error) { return []byte("line one\nline two\n"), nil }
	if v, _ := o.codeToken(ctx, store.HostGitHub, ""); v != "" {
		t.Errorf("multi-line cli output used: %q", v)
	}
	o.RunCLI = nil
	if v, _ := o.codeToken(ctx, store.HostGitHub, ""); v != "" {
		t.Errorf("no RunCLI: %q", v)
	}
}

// --install-agent 는 바꾼 토큰 파일 경로만 넘기고 토큰은 plist 에 쓰지 않는다.
func TestInstallAgentCodeTokenFiles(t *testing.T) {
	old := launchctl
	launchctl = func(...string) error { return nil }
	t.Cleanup(func() { launchctl = old })
	e := newEnv(t, "", "https://chiron.example.com/apps-api/chiron")
	e.o.GitLabTokenPath, e.o.BitbucketTokenPath = "/default/gitlab-token", "/default/bitbucket-token"
	e.o.Getenv = func(k string) string { return map[string]string{GitLabTokenEnv: glToken}[k] }
	gl := filepath.Join(t.TempDir(), "my-gitlab-token")
	if code, _, errOut := e.run(t, "--install-agent", "--gitlab-token-file", gl); code != 0 {
		t.Fatalf("install: %s", errOut)
	}
	raw, err := os.ReadFile(agentPath(e.o.Home))
	if err != nil {
		t.Fatal(err)
	}
	plist := string(raw)
	if !strings.Contains(plist, "<string>--gitlab-token-file</string>") || !strings.Contains(plist, gl) ||
		strings.Contains(plist, "--bitbucket-token-file") || strings.Contains(plist, glToken) {
		t.Errorf("plist:\n%s", plist)
	}
}

// 033: 한 실행에서 두 호스트가 함께 실패하면, 그렇다고 알린 서버에는 두 코드를 모두 올린다(error 는 첫 코드).
// 옛 서버(errorList 없음)에는 예전처럼 error 하나만 — 모르는 칸을 거절하기 때문이다.
func TestCodeHostsTwoFail(t *testing.T) {
	gh := &fakeHost{answer: func(string, url.Values) (int, string) { return 401, `{"message":"Bad credentials"}` }}
	gl := &fakeHost{answer: func(string, url.Values) (int, string) { return 401, `{"message":"401 Unauthorized"}` }}
	bb := &fakeHost{answer: func(path string, _ url.Values) (int, string) {
		if path == "workspaces/acme-ws/pullrequests/557058:aaa" {
			return 200, bbWorkspacePRs
		}
		return 200, `{"values":[]}`
	}}
	for _, list := range []bool{true, false} {
		tg := codeTargets(
			store.CodeHost{Kind: "github", Scope: []string{"acme-pay"}},
			store.CodeHost{Kind: "gitlab", Scope: []string{"acme/api"}},
			store.CodeHost{Kind: "bitbucket", Scope: []string{"acme-ws/web"}},
		)
		tg.Code.Members = tg.Code.Members[:1]
		tg.Code.ErrorList = list
		chiron := &fakeChiron{activity: tg}
		e := codeEnv(t, chiron, gh, gl, bb, map[string]string{GitHubTokenEnv: ghToken, GitLabTokenEnv: glToken, BitbucketTokenEnv: "bb-access-token"})
		if code, _, _ := e.run(t, "--check"); code != 1 || len(chiron.actUploads) != 1 {
			t.Fatalf("list=%v exit %d uploads %+v", list, code, chiron.actUploads)
		}
		up := chiron.actUploads[0]
		want := []string{"github_auth", "gitlab_auth"}
		if !list {
			want = nil
		}
		if up.Error != "github_auth" || strings.Join(up.Errors, ",") != strings.Join(want, ",") || len(up.Events) == 0 {
			t.Fatalf("list=%v upload error %q errors %v events %d", list, up.Error, up.Errors, len(up.Events))
		}
	}
}

func TestActivityErrorCodes(t *testing.T) {
	if got := activityErrorCodes(nil); got != nil {
		t.Fatalf("nil %v", got)
	}
	if got := activityErrorCodes(errors.New("boom")); strings.Join(got, ",") != "collector_error" {
		t.Fatalf("plain %v", got)
	}
	err := errors.Join(&GitLabError{Code: "gitlab_auth"}, &GitHubError{Code: "github_rate_limited"}, &GitLabError{Code: "gitlab_auth"}, errAccountNotFound)
	if got := activityErrorCodes(err); strings.Join(got, ",") != "gitlab_auth,github_rate_limited,account_not_found" {
		t.Fatalf("joined %v", got)
	}
}
