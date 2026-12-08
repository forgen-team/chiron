package collector

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/forgen-team/chiron/internal/store"
)

// 코드 호스트 목록(031): 연결 화면의 [목록 읽기]가 남긴 호스트마다, 그 호스트 토큰으로 볼 수 있는
// owner(조직·그룹·워크스페이스·Data Center 프로젝트)·저장소 경로·구성원 계정을 읽어 chiron 에 한 호스트씩 올린다.
// 받는 칸은 이름·경로·계정 ID·핸들·표시 이름뿐 — 이메일·설명·PR·이슈·본문은 디코드하지 않는다(아래 구조체에 칸이 없다).
// 허용 경로는 아래 *CatalogAllowed 뿐(GET). 토큰은 각 호스트 API 의 Authorization 머리글에만 쓴다.
// 한 호스트가 실패하면 그 호스트는 오류 코드와 빈 목록으로 올리고(서버는 이전 목록을 둔다) 다음 호스트로 넘어간다.

// UploadCatalog is POST /v1/collect/activity/catalog (one host).
func (c *Chiron) UploadCatalog(ctx context.Context, up store.CatalogUpload) (store.CatalogReceipt, error) {
	var out store.CatalogReceipt
	err := c.do(ctx, http.MethodPost, "activity/catalog", up, &out)
	return out, err
}

// [제안값] 쪽마다 100개, owner 를 주지 않은 대상은 찾은 owner 중 앞의 5곳만 구성원을 읽는다,
// GitHub 표시 이름은 200명까지만 채운다, 호스트 하나에 2분.
const (
	catalogPer          = 100
	catalogMaxPages     = store.CatalogMaxRepos/catalogPer + 1
	catalogOwnerMembers = 5
	githubCatalogNames  = 200
	catalogHostTimeout  = 2 * time.Minute
)

// The only paths the catalog requests (GET only), per host kind.
var (
	githubCatalogAllowed = []*regexp.Regexp{
		regexp.MustCompile(`^user$`),
		regexp.MustCompile(`^user/orgs$`),
		regexp.MustCompile(`^user/repos$`),
		regexp.MustCompile(`^orgs/[a-z0-9][a-z0-9-]{0,38}/members$`),
		regexp.MustCompile(`^users/[a-z0-9][a-z0-9-]{0,38}$`),
	}
	gitlabCatalogAllowed = []*regexp.Regexp{
		regexp.MustCompile(`^groups$`),
		regexp.MustCompile(`^projects$`),
		regexp.MustCompile(`^groups/[a-z0-9][a-z0-9._%A-F-]{0,400}/members/all$`),
	}
	bitbucketCloudCatalogAllowed = []*regexp.Regexp{
		regexp.MustCompile(`^user/permissions/workspaces$`),
		regexp.MustCompile(`^repositories/` + bbOwner + `$`),
		regexp.MustCompile(`^workspaces/` + bbOwner + `/members$`),
	}
	bitbucketDCCatalogAllowed = []*regexp.Regexp{
		regexp.MustCompile(`^projects$`),
		regexp.MustCompile(`^repos$`),
		regexp.MustCompile(`^users$`),
	}
)

// errCatalogNotAllowed: a catalog path outside its allowlist.
var errCatalogNotAllowed = errors.New("collector: catalog request not allowed")

func catalogAllowed(list []*regexp.Regexp, path string) error {
	if strings.Contains(path, "..") {
		return fmt.Errorf("%w: %s", errCatalogNotAllowed, path)
	}
	for _, re := range list {
		if re.MatchString(path) {
			return nil
		}
	}
	return fmt.Errorf("%w: %s", errCatalogNotAllowed, path)
}

// catalog collects one host's list within the store limits (over a limit: stop and say truncated).
type catalog struct {
	up   store.CatalogUpload
	seen map[string]bool
}

func newCatalog() *catalog {
	return &catalog{up: store.CatalogUpload{Owners: []store.CatalogOwner{}, Repos: []store.CatalogRepo{}, Accounts: []store.CatalogAccount{}},
		seen: map[string]bool{}}
}

// first: a new key (false = already there); full: the limit is reached (truncated).
func (c *catalog) first(key string, n, limit int) (isNew, full bool) {
	if c.seen[key] {
		return false, false
	}
	if n >= limit {
		c.up.Truncated = true
		return false, true
	}
	c.seen[key] = true
	return true, false
}

// owner / repo / account add one entry; false = the list is full (stop reading it).
func (c *catalog) owner(path, name string) bool {
	path = strings.ToLower(strings.TrimSpace(path))
	if path == "" {
		return true
	}
	isNew, full := c.first("o:"+path, len(c.up.Owners), store.CatalogMaxOwners)
	if isNew {
		c.up.Owners = append(c.up.Owners, store.CatalogOwner{Path: path, Name: strings.TrimSpace(name)})
	}
	return !full
}

func (c *catalog) repo(path string) bool {
	path = strings.ToLower(strings.TrimSpace(path))
	if path == "" {
		return true
	}
	isNew, full := c.first("r:"+path, len(c.up.Repos), store.CatalogMaxRepos)
	if isNew {
		c.up.Repos = append(c.up.Repos, store.CatalogRepo{Path: path})
	}
	return !full
}

func (c *catalog) account(id, login, name string) bool {
	id = strings.TrimSpace(id)
	if id == "" {
		return true
	}
	isNew, full := c.first("a:"+id, len(c.up.Accounts), store.CatalogMaxAccounts)
	if isNew {
		c.up.Accounts = append(c.up.Accounts, store.CatalogAccount{ID: id, Login: strings.TrimSpace(login), Name: strings.TrimSpace(name)})
	}
	return !full
}

// pages calls read for page 1, 2, … until it says there is no next page; past catalogMaxPages the list is truncated.
func (c *catalog) pages(read func(page int) (next bool, err error)) error {
	for page := 1; page <= catalogMaxPages; page++ {
		next, err := read(page)
		if err != nil || !next {
			return err
		}
	}
	c.up.Truncated = true
	return nil
}

// memberOwners: the target's owners, else the first few owners found.
func (c *catalog) memberOwners(t store.CatalogTarget) []string {
	if len(t.Owners) > 0 {
		return t.Owners
	}
	out := []string{}
	for _, o := range c.up.Owners {
		if len(out) == catalogOwnerMembers {
			break
		}
		out = append(out, o.Path)
	}
	return out
}

// collectCatalog reads and uploads the list of every catalog target, one host at a time.
func collectCatalog(ctx context.Context, o Options, chiron *Chiron, targets []store.CatalogTarget, ghToken func() string, sum *ActivitySummary) error {
	for _, t := range targets {
		hctx, cancel := context.WithTimeout(ctx, catalogHostTimeout)
		up, err := readCatalog(hctx, o, t, ghToken)
		cancel()
		if errors.Is(err, errCatalogKind) {
			continue
		}
		failed := err != nil
		if failed {
			up = newCatalog().up // 오류면 목록은 비워 보낸다(서버가 이전 목록을 둔다)
			up.Error = catalogErrorCode(t.Kind, err)
		}
		up.Kind, up.Host = t.Kind, t.Host
		_, uerr := chiron.UploadCatalog(ctx, up)
		switch {
		case errors.Is(uerr, ErrChironToken):
			return uerr
		case errors.Is(uerr, ErrChironOff), errors.Is(uerr, ErrChironMissing): // 꺼졌거나 이 API 가 없는 서버
			return nil
		case uerr != nil:
			failed = true
		}
		if failed {
			sum.CatalogFailures++
		} else {
			sum.CatalogHosts++
		}
	}
	return nil
}

var errCatalogKind = errors.New("collector: unknown code host kind")

// readCatalog reads one host's list with that host's token ("" = cloud).
func readCatalog(ctx context.Context, o Options, t store.CatalogTarget, ghToken func() string) (store.CatalogUpload, error) {
	switch t.Kind {
	case store.HostGitHub:
		token, err := "", error(nil)
		if t.Host == "" {
			token = ghToken()
		} else {
			token, err = o.codeToken(ctx, store.HostGitHub, t.Host)
		}
		if err != nil || token == "" {
			return store.CatalogUpload{}, &GitHubError{Code: "github_auth"}
		}
		return githubCatalog(ctx, &GitHub{Base: githubAPIFor(t.Host, o.GitHubAPI), token: token}, t)
	case store.HostGitLab:
		token, err := o.codeToken(ctx, store.HostGitLab, t.Host)
		if err != nil || token == "" {
			return store.CatalogUpload{}, &GitLabError{Code: "gitlab_auth"}
		}
		return gitlabCatalog(ctx, &GitLab{Base: gitlabAPIFor(t.Host, o.GitLabAPI), token: token}, t)
	case store.HostBitbucket:
		token, err := o.codeToken(ctx, store.HostBitbucket, t.Host)
		if err != nil || token == "" {
			return store.CatalogUpload{}, &BitbucketError{Code: "bitbucket_auth"}
		}
		b := &Bitbucket{Base: bitbucketAPIFor(t.Host, o.BitbucketAPI), DC: t.Host != "", token: token}
		if b.DC {
			return bitbucketDCCatalog(ctx, b)
		}
		return bitbucketCloudCatalog(ctx, b, t)
	}
	return store.CatalogUpload{}, errCatalogKind
}

// catalogErrorCode: "<kind>_auth", "<kind>_rate_limited", else "<kind>_error".
func catalogErrorCode(kind string, err error) string {
	code := activityErrorCode(err)
	for _, suffix := range []string{"_auth", "_rate_limited"} {
		if strings.HasSuffix(code, suffix) {
			return kind + suffix
		}
	}
	return kind + "_error"
}

// catalogSkip: an owner whose members cannot be listed (not found, not an organization) is left out, not a failure.
func catalogSkip(err error) bool {
	return strings.HasSuffix(activityErrorCode(err), "_not_found") || errors.Is(err, errCatalogNotAllowed)
}

// ---- GitHub (cloud and Enterprise Server) ----

func githubCatalogGet(ctx context.Context, g *GitHub, path string, q url.Values, out any) error {
	if err := catalogAllowed(githubCatalogAllowed, path); err != nil {
		return err
	}
	return g.fetch(ctx, path, q, out)
}

func githubCatalogPage(page int, extra url.Values) url.Values {
	q := url.Values{"per_page": {strconv.Itoa(catalogPer)}, "page": {strconv.Itoa(page)}}
	for k, v := range extra {
		q[k] = v
	}
	return q
}

// githubCatalog: owners = the token's own login and its organizations, repositories it owns, collaborates on or
// sees through an organization, accounts = the members of the member owners (a personal owner: only the login itself).
func githubCatalog(ctx context.Context, g *GitHub, t store.CatalogTarget) (store.CatalogUpload, error) {
	c := newCatalog()
	var me struct {
		Login string `json:"login"`
		Name  string `json:"name"`
	}
	if err := githubCatalogGet(ctx, g, "user", nil, &me); err != nil {
		return c.up, err
	}
	self := strings.ToLower(me.Login)
	c.owner(self, me.Name)
	err := c.pages(func(page int) (bool, error) {
		var orgs []struct {
			Login string `json:"login"`
		}
		if err := githubCatalogGet(ctx, g, "user/orgs", githubCatalogPage(page, nil), &orgs); err != nil {
			return false, err
		}
		for _, o := range orgs {
			if !c.owner(o.Login, "") {
				return false, nil
			}
		}
		return len(orgs) == catalogPer, nil
	})
	if err != nil {
		return c.up, err
	}
	err = c.pages(func(page int) (bool, error) {
		var repos []struct {
			FullName string `json:"full_name"`
		}
		q := githubCatalogPage(page, url.Values{"affiliation": {"owner,collaborator,organization_member"}})
		if err := githubCatalogGet(ctx, g, "user/repos", q, &repos); err != nil {
			return false, err
		}
		for _, r := range repos {
			if !c.repo(r.FullName) {
				return false, nil
			}
		}
		return len(repos) == catalogPer, nil
	})
	if err != nil {
		return c.up, err
	}
	for _, owner := range c.memberOwners(t) {
		owner = strings.ToLower(owner)
		if owner == self {
			if !c.account(self, me.Login, me.Name) {
				break
			}
			continue
		}
		err := c.pages(func(page int) (bool, error) {
			var members []ghUser
			if err := githubCatalogGet(ctx, g, "orgs/"+owner+"/members", githubCatalogPage(page, nil), &members); err != nil {
				return false, err
			}
			for _, m := range members {
				if m.Type == "Bot" {
					continue
				}
				if !c.account(strings.ToLower(m.Login), m.Login, "") {
					return false, nil
				}
			}
			return len(members) == catalogPer, nil
		})
		if err != nil && !catalogSkip(err) {
			return c.up, err
		}
	}
	githubCatalogNamesFill(ctx, g, c.up.Accounts)
	return c.up, nil
}

// githubCatalogNamesFill fills the display names of the first githubCatalogNames accounts (the rest stay empty).
// A failed lookup stops the filling but not the list.
func githubCatalogNamesFill(ctx context.Context, g *GitHub, accounts []store.CatalogAccount) {
	asked := 0
	for i := range accounts {
		if accounts[i].Name != "" {
			continue
		}
		if asked == githubCatalogNames {
			return
		}
		asked++
		var u struct {
			Name string `json:"name"`
		}
		if err := githubCatalogGet(ctx, g, "users/"+accounts[i].ID, nil, &u); err != nil {
			return
		}
		accounts[i].Name = u.Name
	}
}

// ---- GitLab ----

func gitlabCatalogGet(ctx context.Context, g *GitLab, path string, q url.Values, out any) (http.Header, error) {
	if err := catalogAllowed(gitlabCatalogAllowed, path); err != nil {
		return nil, err
	}
	return g.fetch(ctx, path, q, out)
}

// gitlabNext: GitLab says there is a next page (X-Next-Page), or — without page headers — the page was full.
func gitlabNext(hdr http.Header, n int) bool {
	if hdr.Get("X-Page") != "" {
		return hdr.Get("X-Next-Page") != ""
	}
	return n == catalogPer
}

// gitlabCatalog: owners = groups the token is a member of (full path), repositories = member projects,
// accounts = the members (inherited included) of the member owners.
func gitlabCatalog(ctx context.Context, g *GitLab, t store.CatalogTarget) (store.CatalogUpload, error) {
	c := newCatalog()
	page := func(n int, extra url.Values) url.Values {
		q := url.Values{"per_page": {strconv.Itoa(catalogPer)}, "page": {strconv.Itoa(n)}}
		for k, v := range extra {
			q[k] = v
		}
		return q
	}
	err := c.pages(func(n int) (bool, error) {
		var groups []struct {
			FullPath string `json:"full_path"`
			FullName string `json:"full_name"`
		}
		hdr, err := gitlabCatalogGet(ctx, g, "groups", page(n, url.Values{"min_access_level": {"10"}}), &groups)
		if err != nil {
			return false, err
		}
		for _, gr := range groups {
			if !c.owner(gr.FullPath, gr.FullName) {
				return false, nil
			}
		}
		return gitlabNext(hdr, len(groups)), nil
	})
	if err != nil {
		return c.up, err
	}
	err = c.pages(func(n int) (bool, error) {
		var projects []struct {
			Path string `json:"path_with_namespace"`
		}
		hdr, err := gitlabCatalogGet(ctx, g, "projects", page(n, url.Values{"membership": {"true"}, "simple": {"true"}}), &projects)
		if err != nil {
			return false, err
		}
		for _, p := range projects {
			if !c.repo(p.Path) {
				return false, nil
			}
		}
		return gitlabNext(hdr, len(projects)), nil
	})
	if err != nil {
		return c.up, err
	}
	for _, owner := range c.memberOwners(t) {
		id := url.PathEscape(strings.ToLower(owner))
		err := c.pages(func(n int) (bool, error) {
			var members []struct {
				Username string `json:"username"`
				Name     string `json:"name"`
				State    string `json:"state"`
			}
			hdr, err := gitlabCatalogGet(ctx, g, "groups/"+id+"/members/all", page(n, nil), &members)
			if err != nil {
				return false, err
			}
			for _, m := range members {
				if m.State != "" && m.State != "active" {
					continue
				}
				if !c.account(strings.ToLower(m.Username), m.Username, m.Name) {
					return false, nil
				}
			}
			return gitlabNext(hdr, len(members)), nil
		})
		if err != nil && !catalogSkip(err) {
			return c.up, err
		}
	}
	return c.up, nil
}

// ---- Bitbucket Cloud ----

func bitbucketCatalogGet(ctx context.Context, b *Bitbucket, path string, q url.Values, out any) error {
	list := bitbucketCloudCatalogAllowed
	if b.DC {
		list = bitbucketDCCatalogAllowed
	}
	if err := catalogAllowed(list, path); err != nil {
		return err
	}
	return b.fetch(ctx, path, q, out)
}

func bbCloudCatalogQuery(page int, fields string, extra url.Values) url.Values {
	q := url.Values{"pagelen": {strconv.Itoa(catalogPer)}, "page": {strconv.Itoa(page)}, "fields": {fields}}
	for k, v := range extra {
		q[k] = v
	}
	return q
}

// bitbucketCloudCatalog: owners = workspaces the token can see (a token that cannot list them — a workspace
// access token — uses the target's owners), repositories = each workspace's repositories with a member role,
// accounts = the members of the member owners.
func bitbucketCloudCatalog(ctx context.Context, b *Bitbucket, t store.CatalogTarget) (store.CatalogUpload, error) {
	c := newCatalog()
	err := c.pages(func(page int) (bool, error) {
		var res struct {
			Next   string `json:"next"`
			Values []struct {
				Workspace struct {
					Slug string `json:"slug"`
					Name string `json:"name"`
				} `json:"workspace"`
			} `json:"values"`
		}
		q := bbCloudCatalogQuery(page, "next,values.workspace.slug,values.workspace.name", nil)
		if err := bitbucketCatalogGet(ctx, b, "user/permissions/workspaces", q, &res); err != nil {
			return false, err
		}
		for _, v := range res.Values {
			if !c.owner(v.Workspace.Slug, v.Workspace.Name) {
				return false, nil
			}
		}
		return res.Next != "", nil
	})
	if err != nil {
		if len(t.Owners) == 0 || activityErrorCode(err) != "bitbucket_auth" {
			return c.up, err
		}
		for _, o := range t.Owners {
			c.owner(o, "")
		}
	}
	for _, o := range c.up.Owners {
		ws := o.Path
		err := c.pages(func(page int) (bool, error) {
			var res struct {
				Next   string `json:"next"`
				Values []struct {
					FullName string `json:"full_name"`
				} `json:"values"`
			}
			q := bbCloudCatalogQuery(page, "next,values.full_name", url.Values{"role": {"member"}})
			if err := bitbucketCatalogGet(ctx, b, "repositories/"+ws, q, &res); err != nil {
				return false, err
			}
			for _, r := range res.Values {
				if !c.repo(r.FullName) {
					return false, nil
				}
			}
			return res.Next != "", nil
		})
		if err != nil && !catalogSkip(err) {
			return c.up, err
		}
		if c.up.Truncated && len(c.up.Repos) >= store.CatalogMaxRepos {
			break
		}
	}
	for _, owner := range c.memberOwners(t) {
		ws := strings.ToLower(owner)
		err := c.pages(func(page int) (bool, error) {
			var res struct {
				Next   string `json:"next"`
				Values []struct {
					User *struct {
						AccountID   string `json:"account_id"`
						Nickname    string `json:"nickname"`
						DisplayName string `json:"display_name"`
					} `json:"user"`
				} `json:"values"`
			}
			q := bbCloudCatalogQuery(page, "next,values.user.account_id,values.user.nickname,values.user.display_name", nil)
			if err := bitbucketCatalogGet(ctx, b, "workspaces/"+ws+"/members", q, &res); err != nil {
				return false, err
			}
			for _, v := range res.Values {
				if v.User == nil {
					continue
				}
				if !c.account(v.User.AccountID, v.User.Nickname, v.User.DisplayName) {
					return false, nil
				}
			}
			return res.Next != "", nil
		})
		if err != nil && !catalogSkip(err) {
			return c.up, err
		}
	}
	return c.up, nil
}

// ---- Bitbucket Data Center ----

// bbDCCatalogPages pages a Data Center list (start / nextPageStart) until its last page.
func bbDCCatalogPages(ctx context.Context, c *catalog, b *Bitbucket, path string) error {
	start := 0
	return c.pages(func(int) (bool, error) {
		var res struct {
			Values        []dcCatalogItem `json:"values"`
			IsLastPage    bool            `json:"isLastPage"`
			NextPageStart int             `json:"nextPageStart"`
		}
		q := url.Values{"limit": {strconv.Itoa(catalogPer)}, "start": {strconv.Itoa(start)}}
		if err := bitbucketCatalogGet(ctx, b, path, q, &res); err != nil {
			return false, err
		}
		for _, v := range res.Values {
			if !v.add(c, path) {
				return false, nil
			}
		}
		if res.IsLastPage || res.NextPageStart <= start {
			return false, nil
		}
		start = res.NextPageStart
		return true, nil
	})
}

// dcCatalogItem holds the only fields read from a Data Center project, repository or user.
type dcCatalogItem struct {
	Key         string `json:"key"`         // project
	Name        string `json:"name"`        // project name; user name (the handle)
	Slug        string `json:"slug"`        // repository; user
	DisplayName string `json:"displayName"` // user
	Project     *struct {
		Key string `json:"key"`
	} `json:"project"` // repository
}

func (v dcCatalogItem) add(c *catalog, path string) bool {
	switch path {
	case "projects":
		return c.owner(v.Key, v.Name)
	case "repos":
		if v.Project == nil || v.Project.Key == "" || v.Slug == "" {
			return true
		}
		return c.repo(v.Project.Key + "/" + v.Slug)
	}
	return c.account(strings.ToLower(v.Slug), v.Name, v.DisplayName)
}

// bitbucketDCCatalog: owners = projects (key, lower case), repositories = project/slug, accounts = the users.
func bitbucketDCCatalog(ctx context.Context, b *Bitbucket) (store.CatalogUpload, error) {
	c := newCatalog()
	for _, path := range []string{"projects", "repos", "users"} {
		if err := bbDCCatalogPages(ctx, c, b, path); err != nil {
			return c.up, err
		}
	}
	return c.up, nil
}
