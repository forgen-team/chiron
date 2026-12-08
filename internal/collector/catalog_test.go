package collector

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/forgen-team/chiron/internal/store"
)

// 코드 호스트 목록(031): 허용 경로로만 owner·저장소·구성원 계정을 읽어 호스트마다 한 번 올린다.
// 이메일·설명 같은 칸이 응답에 섞여 와도 올리지 않고, 한 호스트의 실패는 그 호스트의 오류 코드로만 남는다.

// catalogLeaks are what the fake hosts send besides the names — none may reach chiron.
var catalogLeaks = []string{"@example.com", "@acme.test", "설명 비밀", "자기소개", "private"}

func catalogTargets(t ...store.CatalogTarget) *store.ActivityTargets {
	return &store.ActivityTargets{Catalog: t}
}

func catalogByKind(t *testing.T, ups []store.CatalogUpload) map[string]store.CatalogUpload {
	t.Helper()
	out := map[string]store.CatalogUpload{}
	for _, up := range ups {
		out[up.Kind+"@"+up.Host] = up
	}
	return out
}

func TestCodeHostCatalog(t *testing.T) {
	gh := &fakeHost{answer: func(path string, q url.Values) (int, string) {
		switch path {
		case "user":
			return 200, `{"login":"Lead-Kim","name":"김팀장","email":"lead@example.com","bio":"자기소개"}`
		case "user/orgs":
			return 200, `[{"login":"Acme-Pay","description":"조직 설명 비밀"}]`
		case "user/repos":
			if q.Get("affiliation") != "owner,collaborator,organization_member" {
				t.Errorf("github repos query %v", q)
			}
			return 200, `[{"full_name":"Acme-Pay/API","description":"저장소 설명 비밀","private":true},{"full_name":"lead-kim/dotfiles"}]`
		case "orgs/acme-pay/members":
			return 200, `[{"login":"JLee","type":"User","email":"jlee@example.com"},{"login":"deploy-bot","type":"Bot"}]`
		case "users/jlee":
			return 200, `{"login":"JLee","name":"이지은","email":"jlee@example.com","bio":"자기소개"}`
		}
		t.Errorf("github call %s", path)
		return 404, `{}`
	}}
	gl := &fakeHost{answer: func(path string, q url.Values) (int, string) {
		switch path {
		case "groups":
			if q.Get("min_access_level") != "10" {
				t.Errorf("gitlab groups query %v", q)
			}
			return 200, `[{"id":7,"full_path":"Acme","full_name":"Acme","description":"그룹 설명 비밀"},{"id":8,"full_path":"acme/platform","full_name":"Acme / Platform"}]`
		case "projects":
			if q.Get("membership") != "true" || q.Get("simple") != "true" {
				t.Errorf("gitlab projects query %v", q)
			}
			return 200, `[{"id":1,"path_with_namespace":"acme/platform/API","description":"프로젝트 설명 비밀"}]`
		case "groups/acme/members/all":
			return 200, `[{"username":"JLee","name":"이지은","state":"active","email":"jlee@example.com"},{"username":"gone","name":"퇴사자","state":"blocked"}]`
		case "groups/acme%2Fplatform/members/all":
			return 404, `{"message":"404 Group Not Found"}`
		}
		t.Errorf("gitlab call %s", path)
		return 404, `{}`
	}}
	bb := &fakeHost{answer: func(path string, q url.Values) (int, string) {
		switch path {
		case "user/permissions/workspaces":
			return 200, `{"values":[{"workspace":{"slug":"Acme-WS","name":"Acme Workspace"},"permission":"member"}]}`
		case "repositories/acme-ws":
			if q.Get("role") != "member" || q.Get("fields") != "next,values.full_name" {
				t.Errorf("bitbucket repositories query %v", q)
			}
			return 200, `{"values":[{"full_name":"Acme-WS/Web","description":"저장소 설명 비밀"}]}`
		case "workspaces/acme-ws/members":
			if strings.Contains(q.Get("fields"), "email") {
				t.Errorf("bitbucket members fields %v", q)
			}
			return 200, `{"values":[{"user":{"account_id":"557058:AbC","nickname":"jlee","display_name":"이지은","email":"jlee@example.com"}}]}`
		}
		t.Errorf("bitbucket call %s", path)
		return 404, `{}`
	}}
	chiron := &fakeChiron{activity: catalogTargets(
		store.CatalogTarget{Kind: "github", Host: "ghe.example.com", Owners: []string{}},
		store.CatalogTarget{Kind: "gitlab", Owners: []string{"acme", "acme/platform"}},
		store.CatalogTarget{Kind: "bitbucket", Owners: []string{}},
	)}
	e := codeEnv(t, chiron, gh, gl, bb, map[string]string{GitHubTokenEnv: ghToken, GitLabTokenEnv: glToken, BitbucketTokenEnv: bbToken})
	code, out, errOut := e.run(t, "--check")
	if code != 0 {
		t.Fatalf("exit %d\n%s\n%s", code, out, errOut)
	}
	if !strings.Contains(out, "코드 호스트 목록 3곳 올림, 실패 0곳") || strings.Contains(out, "코드 호스트·Jira 활동") {
		t.Errorf("log %q", out)
	}
	ups := catalogByKind(t, chiron.catalogUploads)
	if len(chiron.catalogUploads) != 3 {
		t.Fatalf("uploads %+v", chiron.catalogUploads)
	}
	wantGH := store.CatalogUpload{Kind: "github", Host: "ghe.example.com",
		Owners:   []store.CatalogOwner{{Path: "lead-kim", Name: "김팀장"}, {Path: "acme-pay"}},
		Repos:    []store.CatalogRepo{{Path: "acme-pay/api"}, {Path: "lead-kim/dotfiles"}},
		Accounts: []store.CatalogAccount{{ID: "lead-kim", Login: "Lead-Kim", Name: "김팀장"}, {ID: "jlee", Login: "JLee", Name: "이지은"}}}
	if got := ups["github@ghe.example.com"]; !reflect.DeepEqual(got, wantGH) {
		t.Errorf("github upload\n got %+v\nwant %+v", got, wantGH)
	}
	wantGL := store.CatalogUpload{Kind: "gitlab",
		Owners:   []store.CatalogOwner{{Path: "acme", Name: "Acme"}, {Path: "acme/platform", Name: "Acme / Platform"}},
		Repos:    []store.CatalogRepo{{Path: "acme/platform/api"}},
		Accounts: []store.CatalogAccount{{ID: "jlee", Login: "JLee", Name: "이지은"}}}
	if got := ups["gitlab@"]; !reflect.DeepEqual(got, wantGL) {
		t.Errorf("gitlab upload\n got %+v\nwant %+v", got, wantGL)
	}
	wantBB := store.CatalogUpload{Kind: "bitbucket",
		Owners:   []store.CatalogOwner{{Path: "acme-ws", Name: "Acme Workspace"}},
		Repos:    []store.CatalogRepo{{Path: "acme-ws/web"}},
		Accounts: []store.CatalogAccount{{ID: "557058:AbC", Login: "jlee", Name: "이지은"}}}
	if got := ups["bitbucket@"]; !reflect.DeepEqual(got, wantBB) {
		t.Errorf("bitbucket upload\n got %+v\nwant %+v", got, wantBB)
	}
	for i, a := range gh.auth {
		if a != "Bearer "+ghToken {
			t.Errorf("github auth %q (%s)", a, gh.paths[i])
		}
	}
	for _, a := range gl.auth {
		if a != "Bearer "+glToken {
			t.Errorf("gitlab auth %q", a)
		}
	}
	for _, a := range bb.auth {
		if !strings.HasPrefix(a, "Basic ") {
			t.Errorf("bitbucket cloud auth %q", a)
		}
	}
	all := strings.Join(chiron.raw, "") + out + errOut
	for _, leak := range append(catalogLeaks, ghToken, "fake-gitlab-token", "fake-bitbucket-token", "퇴사자") {
		if strings.Contains(all, leak) {
			t.Errorf("%q reached chiron or the log", leak)
		}
	}
	// 목록만 있는 대상: 활동 업로드는 없다.
	if len(chiron.actUploads) != 0 || len(chiron.activityQueries) != 1 || chiron.activityQueries[0] != "backfill=1" {
		t.Errorf("activity %v %+v", chiron.activityQueries, chiron.actUploads)
	}
}

// Data Center: projects·repos·users 를 start/nextPageStart 로 넘기며 읽고, 매시간 실행(backfill 아님)도 목록을 맡는다.
func TestCodeHostCatalogDataCenter(t *testing.T) {
	bb := &fakeHost{answer: func(path string, q url.Values) (int, string) {
		switch path {
		case "projects":
			if q.Get("start") == "0" {
				return 200, `{"values":[{"key":"PLAT","name":"Platform","description":"프로젝트 설명 비밀"}],"isLastPage":false,"nextPageStart":1}`
			}
			return 200, `{"values":[{"key":"WEB","name":"Web"}],"isLastPage":true}`
		case "repos":
			return 200, `{"values":[{"slug":"API","name":"api","project":{"key":"PLAT"},"description":"저장소 설명 비밀"}],"isLastPage":true}`
		case "users":
			return 200, `{"values":[{"slug":"jlee","name":"JLee","displayName":"이지은","emailAddress":"jlee@acme.test"}],"isLastPage":true}`
		}
		t.Errorf("data center call %s", path)
		return 404, `{}`
	}}
	chiron := &fakeChiron{activity: catalogTargets(store.CatalogTarget{Kind: "bitbucket", Host: "bb.acme.test", Owners: []string{"plat"}})}
	e := codeEnv(t, chiron, nil, nil, bb, map[string]string{BitbucketTokenEnv: "dc-http-token"})
	c := &Chiron{Target: chiron.server(t), token: chironToken}
	sum, err := collectActivity(context.Background(), e.o, c, func() string { return "" }, false)
	if err != nil || sum.CatalogHosts != 1 || sum.CatalogFailures != 0 {
		t.Fatalf("sum %+v err %v", sum, err)
	}
	if len(chiron.activityQueries) != 1 || chiron.activityQueries[0] != "" {
		t.Errorf("hourly run asked %v", chiron.activityQueries)
	}
	want := store.CatalogUpload{Kind: "bitbucket", Host: "bb.acme.test",
		Owners:   []store.CatalogOwner{{Path: "plat", Name: "Platform"}, {Path: "web", Name: "Web"}},
		Repos:    []store.CatalogRepo{{Path: "plat/api"}},
		Accounts: []store.CatalogAccount{{ID: "jlee", Login: "JLee", Name: "이지은"}}}
	if len(chiron.catalogUploads) != 1 || !reflect.DeepEqual(chiron.catalogUploads[0], want) {
		t.Fatalf("upload %+v", chiron.catalogUploads)
	}
	for _, a := range bb.auth {
		if a != "Bearer dc-http-token" {
			t.Errorf("data center auth %q", a)
		}
	}
	for _, leak := range catalogLeaks {
		if strings.Contains(strings.Join(chiron.raw, ""), leak) {
			t.Errorf("%q reached chiron", leak)
		}
	}
}

// 한도를 넘으면 자르고 truncated, GitHub 표시 이름은 200명까지만 묻는다.
func TestCodeHostCatalogLimits(t *testing.T) {
	members := func(page int) string {
		if page > 3 {
			return `[]`
		}
		out := []map[string]string{}
		for i := 0; i < catalogPer; i++ {
			out = append(out, map[string]string{"login": fmt.Sprintf("m%d-%d", page, i), "type": "User"})
		}
		b, _ := json.Marshal(out)
		return string(b)
	}
	gh := &fakeHost{answer: func(path string, q url.Values) (int, string) {
		page, _ := strconv.Atoi(q.Get("page"))
		switch {
		case path == "user":
			return 200, `{"login":"lead"}`
		case path == "user/orgs":
			return 200, `[{"login":"acme"}]`
		case path == "user/repos":
			return 200, `[]`
		case path == "orgs/acme/members":
			return 200, members(page)
		case strings.HasPrefix(path, "users/"):
			return 200, `{"name":"이름"}`
		}
		return 404, `{}`
	}}
	gl := &fakeHost{answer: func(path string, q url.Values) (int, string) {
		page, _ := strconv.Atoi(q.Get("page"))
		if path != "projects" {
			return 200, `[]`
		}
		out := []map[string]string{}
		for i := 0; i < catalogPer; i++ {
			out = append(out, map[string]string{"path_with_namespace": fmt.Sprintf("acme/p%d-%d", page, i)})
		}
		b, _ := json.Marshal(out)
		return 200, string(b)
	}}
	chiron := &fakeChiron{activity: catalogTargets(
		store.CatalogTarget{Kind: "github", Owners: []string{"acme"}},
		store.CatalogTarget{Kind: "gitlab", Owners: []string{}},
	)}
	e := codeEnv(t, chiron, gh, gl, nil, map[string]string{GitHubTokenEnv: ghToken, GitLabTokenEnv: glToken})
	if code, out, errOut := e.run(t, "--check"); code != 0 {
		t.Fatalf("exit %d\n%s\n%s", code, out, errOut)
	}
	ups := catalogByKind(t, chiron.catalogUploads)
	g := ups["gitlab@"]
	if len(g.Repos) != store.CatalogMaxRepos || !g.Truncated || g.Error != "" {
		t.Errorf("gitlab repos %d truncated %v error %q", len(g.Repos), g.Truncated, g.Error)
	}
	pages := 0
	for _, p := range gl.paths {
		if p == "projects" {
			pages++
		}
	}
	if pages != store.CatalogMaxRepos/catalogPer+1 {
		t.Errorf("gitlab project pages %d", pages)
	}
	h := ups["github@"]
	named, asked := 0, 0
	for _, a := range h.Accounts {
		if a.Name != "" {
			named++
		}
	}
	for _, p := range gh.paths {
		if strings.HasPrefix(p, "users/") {
			asked++
		}
	}
	if len(h.Accounts) != 3*catalogPer || h.Truncated || named != githubCatalogNames || asked != githubCatalogNames {
		t.Errorf("github accounts %d truncated %v named %d asked %d", len(h.Accounts), h.Truncated, named, asked)
	}
}

// 호스트마다 오류 코드: 429 = rate_limited, 403 = auth, 토큰 없음 = auth(부르지 않음). 목록은 비워 올린다.
func TestCodeHostCatalogErrors(t *testing.T) {
	gh := &fakeHost{answer: func(string, url.Values) (int, string) { return 429, `{}` }}
	gl := &fakeHost{answer: func(string, url.Values) (int, string) { return 200, `[]` }}
	bb := &fakeHost{answer: func(string, url.Values) (int, string) { return 403, `{}` }}
	chiron := &fakeChiron{activity: catalogTargets(
		store.CatalogTarget{Kind: "github", Owners: []string{}},
		store.CatalogTarget{Kind: "gitlab", Owners: []string{}},
		store.CatalogTarget{Kind: "bitbucket", Owners: []string{}},
	)}
	e := codeEnv(t, chiron, gh, gl, bb, map[string]string{GitHubTokenEnv: ghToken, BitbucketTokenEnv: bbToken})
	code, out, _ := e.run(t, "--check")
	if code != 1 || !strings.Contains(out, "코드 호스트 목록 0곳 올림, 실패 3곳") {
		t.Fatalf("exit %d log %q", code, out)
	}
	if len(gl.paths) != 0 {
		t.Errorf("gitlab called without a token: %v", gl.paths)
	}
	ups := catalogByKind(t, chiron.catalogUploads)
	for key, want := range map[string]string{"github@": "github_rate_limited", "gitlab@": "gitlab_auth", "bitbucket@": "bitbucket_auth"} {
		up := ups[key]
		if up.Error != want || len(up.Owners)+len(up.Repos)+len(up.Accounts) != 0 || up.Truncated {
			t.Errorf("%s upload %+v", key, up)
		}
	}
	for _, raw := range chiron.raw {
		if !strings.Contains(raw, `"owners":[]`) || !strings.Contains(raw, `"accounts":[]`) {
			t.Errorf("an error upload without empty lists: %s", raw)
		}
	}

	// Bitbucket 워크스페이스 목록을 못 읽는 토큰(워크스페이스 액세스 토큰)은 대상의 owner 로 읽는다.
	bb2 := &fakeHost{answer: func(path string, _ url.Values) (int, string) {
		switch path {
		case "user/permissions/workspaces":
			return 403, `{}`
		case "repositories/acme-ws":
			return 200, `{"values":[{"full_name":"acme-ws/web"}]}`
		}
		return 200, `{"values":[]}`
	}}
	chiron2 := &fakeChiron{activity: catalogTargets(store.CatalogTarget{Kind: "bitbucket", Owners: []string{"acme-ws"}})}
	e = codeEnv(t, chiron2, nil, nil, bb2, map[string]string{BitbucketTokenEnv: "ws-access-token"})
	if code, out, errOut := e.run(t, "--check"); code != 0 || len(chiron2.catalogUploads) != 1 {
		t.Fatalf("exit %d\n%s\n%s", code, out, errOut)
	}
	if up := chiron2.catalogUploads[0]; up.Error != "" || len(up.Owners) != 1 || len(up.Repos) != 1 {
		t.Errorf("workspace token upload %+v", up)
	}

	// 목록 API 가 없는 서버(404): 실패로 치지 않고 멈춘다.
	chiron3 := &fakeChiron{activity: catalogTargets(store.CatalogTarget{Kind: "gitlab"}), catalogMissing: true}
	e = codeEnv(t, chiron3, nil, nil, nil, nil)
	if code, out, errOut := e.run(t, "--check"); code != 0 {
		t.Fatalf("old server: exit %d\n%s\n%s", code, out, errOut)
	}

	if got := catalogErrorCode("gitlab", &GitLabError{Code: "gitlab_not_found"}); got != "gitlab_error" {
		t.Errorf("not found → %s", got)
	}
	if got := catalogErrorCode("github", context.DeadlineExceeded); got != "github_error" {
		t.Errorf("timeout → %s", got)
	}
}

func TestCodeHostCatalogAllowlists(t *testing.T) {
	for _, c := range []struct {
		list []*regexp.Regexp
		path string
		ok   bool
	}{
		{githubCatalogAllowed, "user/repos", true},
		{githubCatalogAllowed, "orgs/acme/members", true},
		{githubCatalogAllowed, "users/jlee", true},
		{githubCatalogAllowed, "repos/acme/api/issues", false},
		{githubCatalogAllowed, "user/emails", false},
		{githubCatalogAllowed, "orgs/acme/members/../../user/emails", false},
		{gitlabCatalogAllowed, "groups/acme%2Fplatform/members/all", true},
		{gitlabCatalogAllowed, "groups/7/members/all", true},
		{gitlabCatalogAllowed, "projects/1/repository/files", false},
		{gitlabCatalogAllowed, "users", false},
		{bitbucketCloudCatalogAllowed, "workspaces/acme-ws/members", true},
		{bitbucketCloudCatalogAllowed, "repositories/acme-ws/web/src", false},
		{bitbucketDCCatalogAllowed, "users", true},
		{bitbucketDCCatalogAllowed, "admin/users", false},
	} {
		if err := catalogAllowed(c.list, c.path); (err == nil) != c.ok {
			t.Errorf("%s: %v", c.path, err)
		}
	}
}
