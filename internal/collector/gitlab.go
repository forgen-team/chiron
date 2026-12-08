package collector

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/forgen-team/chiron/internal/store"
)

// GitLab 활동(027): 팀원 사용자 이름별 MR(연 것·머지·닫힘), 리뷰어로 지정된 MR.
// GitLab REST v4 의 GET 세 경로만 부른다 — 읽는 범위의 프로젝트·그룹 MR 목록(projects/{경로}/merge_requests,
// 프로젝트가 아니면 groups/{경로}/merge_requests)과 이메일로 사용자 찾기(users?search=, 공개 이메일만).
// 받는 칸은 iid·제목·상태·시각·링크·프로젝트 경로·작성자 이름뿐 — 설명·diff·노트(댓글)는 디코드하지 않는다.
// 토큰은 Authorization: Bearer 머리글에만.

// DefaultGitLabAPI is the gitlab.com REST base (a self-managed GitLab: https://<host>/api/v4/).
const DefaultGitLabAPI = "https://gitlab.com/api/v4/"

// gitlabAllowed are the only GitLab paths the collector requests (GET only). The id is one URL-encoded path.
var gitlabAllowed = []*regexp.Regexp{
	regexp.MustCompile(`^projects/([a-z0-9][a-z0-9._%A-F-]{0,400})/merge_requests$`),
	regexp.MustCompile(`^groups/([a-z0-9][a-z0-9._%A-F-]{0,400})/merge_requests$`),
	regexp.MustCompile(`^users$`),
}

// [제안값] 질의마다 100개씩 3쪽.
const (
	gitlabPages = 3
	gitlabPer   = 100
)

// ErrGitLabNotAllowed: a path outside gitlabAllowed or a project/group outside the reading scope.
var ErrGitLabNotAllowed = errors.New("collector: gitlab request not allowed")

// GitLabError is a GitLab failure with a short code only.
type GitLabError struct {
	Code string // gitlab_auth | gitlab_not_found | gitlab_rate_limited | gitlab_error
}

func (e *GitLabError) Error() string { return "gitlab: " + e.Code }

// GitLab calls one GitLab host for the reading scope.
type GitLab struct {
	Base   string // DefaultGitLabAPI or https://<host>/api/v4/
	token  string
	Client *http.Client
	scope  []string
}

// gitlabAPIFor is the REST base of a GitLab host (override = Options.GitLabAPI, tests).
func gitlabAPIFor(host, override string) string {
	switch {
	case override != "":
		return override
	case host == "":
		return DefaultGitLabAPI
	}
	return "https://" + host + "/api/v4/"
}

// inScope: the group or project path is a scope entry or below one.
func (g *GitLab) inScope(path string) bool {
	for _, s := range g.scope {
		if path == s || strings.HasPrefix(path, s+"/") {
			return true
		}
	}
	return false
}

// get is one allowed GET; the project/group path in it must be inside the scope.
func (g *GitLab) get(ctx context.Context, path string, query url.Values, out any) (http.Header, error) {
	allowed := false
	for _, re := range gitlabAllowed {
		m := re.FindStringSubmatch(path)
		if m == nil {
			continue
		}
		if len(m) == 2 {
			id, err := url.PathUnescape(m[1])
			if err != nil || !store.ValidGitLabScope(id) || !g.inScope(id) {
				break
			}
		}
		allowed = true
		break
	}
	if !allowed {
		return nil, fmt.Errorf("%w: %s", ErrGitLabNotAllowed, path)
	}
	return g.fetch(ctx, path, query, out)
}

// fetch is one GET of a path the caller checked (get: gitlabAllowed, the catalog: gitlabCatalogAllowed).
func (g *GitLab) fetch(ctx context.Context, path string, query url.Values, out any) (http.Header, error) {
	base := g.Base
	if base == "" {
		base = DefaultGitLabAPI
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(base, "/")+"/"+path+"?"+query.Encode(), nil)
	if err != nil {
		return nil, &GitLabError{Code: "gitlab_error"}
	}
	req.Header.Set("Accept", "application/json")
	if g.token != "" {
		req.Header.Set("Authorization", "Bearer "+g.token)
	}
	resp, err := noRedirect(g.Client, 30*time.Second).Do(req)
	if err != nil {
		return nil, &GitLabError{Code: "gitlab_error"}
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusTooManyRequests:
		return nil, &GitLabError{Code: "gitlab_rate_limited"}
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		return nil, &GitLabError{Code: "gitlab_auth"}
	case resp.StatusCode == http.StatusNotFound:
		return nil, &GitLabError{Code: "gitlab_not_found"}
	case resp.StatusCode != http.StatusOK:
		return nil, &GitLabError{Code: "gitlab_error"}
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 16<<20)).Decode(out); err != nil {
		return nil, &GitLabError{Code: "gitlab_error"}
	}
	return resp.Header, nil
}

// glMR: only these fields are decoded (no description, diff or notes).
type glMR struct {
	IID        int     `json:"iid"`
	Title      string  `json:"title"`
	State      string  `json:"state"` // opened | closed | merged | locked
	CreatedAt  string  `json:"created_at"`
	UpdatedAt  string  `json:"updated_at"`
	MergedAt   *string `json:"merged_at"`
	ClosedAt   *string `json:"closed_at"`
	WebURL     string  `json:"web_url"`
	References struct {
		Full string `json:"full"` // group/sub/project!12
	} `json:"references"`
	Author *struct {
		Username string `json:"username"`
	} `json:"author"`
}

// project is the MR's project path (lower case) from references.full, else from web_url ("" if neither fits).
func (m glMR) project() string {
	if p, _, ok := strings.Cut(m.References.Full, "!"); ok && store.ValidGitLabProject(strings.ToLower(p)) {
		return strings.ToLower(p)
	}
	if u, err := url.Parse(m.WebURL); err == nil {
		if p, _, ok := strings.Cut(strings.TrimPrefix(u.Path, "/"), "/-/merge_requests/"); ok && store.ValidGitLabProject(strings.ToLower(p)) {
			return strings.ToLower(p)
		}
	}
	return ""
}

func (m glMR) state() string {
	switch m.State {
	case "opened":
		return "open"
	case "merged":
		return "merged"
	}
	return "closed"
}

func (m glMR) event(place, kind, at string) store.ActivityIncoming {
	n := strconv.Itoa(m.IID)
	return store.ActivityIncoming{ExtID: store.HostKeyPrefix(store.HostGitLab) + place + "#" + n + ":" + kind, Kind: kind, Key: "#" + n,
		Title: m.Title, State: m.state(), Place: place, At: utcTime(at), URL: m.WebURL, Host: store.HostGitLab}
}

// resolveGitLabUser finds the username of exactly one user with this e-mail ("" otherwise).
// GitLab matches only public e-mails for non-admins.
func resolveGitLabUser(ctx context.Context, g *GitLab, email string) (string, error) {
	if !store.ValidCalendarEmail(email) {
		return "", nil
	}
	var users []struct {
		Username string `json:"username"`
		Bot      bool   `json:"bot"`
	}
	if _, err := g.get(ctx, "users", url.Values{"search": {email}}, &users); err != nil {
		return "", err
	}
	if len(users) != 1 || users[0].Bot {
		return "", nil
	}
	name := strings.ToLower(users[0].Username)
	if !store.ValidGitLabAccount(name) {
		return "", nil
	}
	return name, nil
}

// gitlabActivity reads one member's MR activity since the target's day, entry by entry of the scope.
func gitlabActivity(ctx context.Context, g *GitLab, user, since string) ([]store.ActivityIncoming, error) {
	if user == "" {
		return nil, nil
	}
	from, err := time.ParseInLocation("2006-01-02", since, seoul)
	if err != nil {
		return nil, err
	}
	out := []store.ActivityIncoming{}
	seen := map[string]bool{}
	add := func(evs ...store.ActivityIncoming) {
		for _, e := range evs {
			if !seen[e.ExtID] {
				seen[e.ExtID] = true
				out = append(out, e)
			}
		}
	}
	for _, entry := range g.scope {
		if !store.ValidGitLabScope(entry) {
			continue
		}
		for _, role := range []string{"author_username", "reviewer_username"} {
			mrs, err := gitlabMRs(ctx, g, entry, role, user, from)
			if err != nil {
				return nil, err
			}
			for _, m := range mrs {
				place := m.project()
				if place == "" || !g.inScope(place) {
					continue
				}
				if role == "author_username" {
					add(gitlabAuthored(m, place, from)...)
					continue
				}
				if m.Author != nil && strings.EqualFold(m.Author.Username, user) {
					continue // 자기 MR 의 리뷰어는 세지 않는다(GitHub 의 -author: 와 같음)
				}
				// [가설] GitLab 은 '리뷰를 남겼다'를 목록 칸으로 주지 않는다. 리뷰어로 지정됐고 열린 MR = 리뷰 요청,
				// 리뷰어였고 머지·닫힌 MR = 리뷰로 본다(승인·노트는 읽지 않는다).
				if m.State == "opened" {
					add(m.event(place, "review_requested", m.UpdatedAt))
				} else {
					add(m.event(place, "review", m.UpdatedAt))
				}
			}
		}
	}
	return out, nil
}

// gitlabMRs lists the MRs of one scope entry for one role: the project's, or the group's when it is not a project.
func gitlabMRs(ctx context.Context, g *GitLab, entry, role, user string, from time.Time) ([]glMR, error) {
	all := []glMR{}
	kind := "projects/"
	for page := 1; page <= gitlabPages; page++ {
		q := url.Values{role: {user}, "updated_after": {from.UTC().Format(time.RFC3339)}, "scope": {"all"}, "state": {"all"},
			"order_by": {"updated_at"}, "sort": {"desc"}, "per_page": {strconv.Itoa(gitlabPer)}, "page": {strconv.Itoa(page)}}
		var mrs []glMR
		hdr, err := g.get(ctx, kind+url.PathEscape(entry)+"/merge_requests", q, &mrs)
		var ge *GitLabError
		if page == 1 && kind == "projects/" && errors.As(err, &ge) && ge.Code == "gitlab_not_found" {
			kind = "groups/" // 프로젝트가 아니면 그룹(하위 그룹 포함)으로 한 번 더
			page = 0
			continue
		}
		if err != nil {
			return nil, err
		}
		all = append(all, mrs...)
		if len(mrs) < gitlabPer || hdr.Get("X-Next-Page") == "" && hdr.Get("X-Page") != "" {
			break
		}
	}
	return all, nil
}

// gitlabAuthored: opened, merged or closed on or after from (each its own line).
func gitlabAuthored(m glMR, place string, from time.Time) []store.ActivityIncoming {
	out := []store.ActivityIncoming{}
	if onOrAfter(m.CreatedAt, from) {
		out = append(out, m.event(place, "pr_opened", m.CreatedAt))
	}
	switch {
	case m.State == "merged" && m.MergedAt != nil && onOrAfter(*m.MergedAt, from):
		out = append(out, m.event(place, "pr_merged", *m.MergedAt))
	case m.State == "closed" && m.ClosedAt != nil && onOrAfter(*m.ClosedAt, from):
		out = append(out, m.event(place, "pr_closed", *m.ClosedAt))
	}
	return out
}

// onOrAfter: ts (RFC 3339, fractions allowed) is not before from.
func onOrAfter(ts string, from time.Time) bool {
	t, err := time.Parse(time.RFC3339Nano, ts)
	return err == nil && !t.Before(from)
}

// utcTime writes ts as RFC 3339 in UTC without fractions (the server's format); unparsable stays as is.
func utcTime(ts string) string {
	t, err := time.Parse(time.RFC3339Nano, ts)
	if err != nil {
		return ts
	}
	return t.UTC().Format(time.RFC3339)
}
