package collector

import (
	"context"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/forgen-team/chiron/internal/store"
)

// GitHub 활동(024, v5 ④): 팀원 login 별 PR(연 것·머지·닫힘), 리뷰한 PR, 리뷰 요청 받은 PR.
// 검색 API(search/issues)만 부르고, 질의는 늘 연결 화면의 읽는 범위(org:·repo:)로 묶는다.
// 받는 칸은 번호·제목·상태·시각·링크·저장소뿐이다 — 본문·코드·diff·댓글은 디코드하지 않고 올리지도 않는다.
// login 이 없으면 이메일로 사용자 검색(search/users, 공개 이메일만)을 한 번 해 본다.

// [제안값] 질의마다 100개씩 3쪽.
const (
	githubSearchPages = 3
	githubSearchPer   = 100
)

type ghSearchItem struct {
	Number        int     `json:"number"`
	Title         string  `json:"title"`
	HTMLURL       string  `json:"html_url"`
	State         string  `json:"state"`
	CreatedAt     string  `json:"created_at"`
	UpdatedAt     string  `json:"updated_at"`
	ClosedAt      *string `json:"closed_at"`
	RepositoryURL string  `json:"repository_url"`
	PullRequest   *struct {
		MergedAt *string `json:"merged_at"`
	} `json:"pull_request"`
}

type ghSearchResult struct {
	Total int            `json:"total_count"`
	Items []ghSearchItem `json:"items"`
}

// search is GET search/issues or search/users (the only search paths the collector calls).
func (g *GitHub) search(ctx context.Context, kind, q string, page int, out any) error {
	if kind != "issues" && kind != "users" {
		return fmt.Errorf("%w: search/%s", ErrGitHubNotAllowed, kind)
	}
	query := url.Values{"q": {q}, "per_page": {strconv.Itoa(githubSearchPer)}, "page": {strconv.Itoa(page)}}
	if kind == "issues" {
		query.Set("sort", "updated")
		query.Set("order", "desc")
	}
	return g.fetch(ctx, "search/"+kind, query, out)
}

// scopeQualifiers: org:owner or repo:owner/name for each entry (search ORs them).
func scopeQualifiers(scope []string) string {
	parts := []string{}
	for _, s := range scope {
		if !store.ValidGitHubScope(s) {
			continue
		}
		if strings.Contains(s, "/") {
			parts = append(parts, "repo:"+s)
		} else {
			parts = append(parts, "org:"+s)
		}
	}
	return strings.Join(parts, " ")
}

// resolveGitHubLogin finds the login of exactly one account with this public e-mail ("" otherwise).
func resolveGitHubLogin(ctx context.Context, g *GitHub, email string) (string, error) {
	if !store.ValidCalendarEmail(email) {
		return "", nil
	}
	var out struct {
		Total int `json:"total_count"`
		Items []struct {
			Login string `json:"login"`
			Type  string `json:"type"`
		} `json:"items"`
	}
	if err := g.search(ctx, "users", email+" in:email type:user", 1, &out); err != nil {
		return "", err
	}
	if out.Total != 1 || len(out.Items) != 1 {
		return "", nil
	}
	return strings.ToLower(out.Items[0].Login), nil
}

// githubActivity reads one member's PR activity since the target's day.
func githubActivity(ctx context.Context, g *GitHub, scope []string, login, since string) ([]store.ActivityIncoming, error) {
	quals := scopeQualifiers(scope)
	if quals == "" || login == "" {
		return nil, nil
	}
	from, err := time.ParseInLocation("2006-01-02", since, seoul)
	if err != nil {
		return nil, err
	}
	out := []store.ActivityIncoming{}
	queries := []struct {
		q    string
		read func(ghSearchItem, string) []store.ActivityIncoming
	}{
		{"is:pr author:" + login + " updated:>=" + since, func(it ghSearchItem, repo string) []store.ActivityIncoming { return authored(it, repo, from) }},
		{"is:pr reviewed-by:" + login + " -author:" + login + " updated:>=" + since, func(it ghSearchItem, repo string) []store.ActivityIncoming {
			return []store.ActivityIncoming{prEvent(it, repo, "review", it.UpdatedAt)}
		}},
		{"is:pr is:open review-requested:" + login, func(it ghSearchItem, repo string) []store.ActivityIncoming {
			return []store.ActivityIncoming{prEvent(it, repo, "review_requested", it.UpdatedAt)}
		}},
	}
	for _, q := range queries {
		items, err := searchAll(ctx, g, q.q+" "+quals)
		if err != nil {
			return nil, err
		}
		for _, it := range items {
			if repo := repoOf(it.RepositoryURL); repo != "" {
				out = append(out, q.read(it, repo)...)
			}
		}
	}
	return out, nil
}

func searchAll(ctx context.Context, g *GitHub, q string) ([]ghSearchItem, error) {
	all := []ghSearchItem{}
	for page := 1; page <= githubSearchPages; page++ {
		var res ghSearchResult
		if err := g.search(ctx, "issues", q, page, &res); err != nil {
			return nil, err
		}
		all = append(all, res.Items...)
		if len(res.Items) < githubSearchPer || len(all) >= res.Total {
			break
		}
	}
	return all, nil
}

// authored: opened, merged or closed on or after from (each its own line).
func authored(it ghSearchItem, repo string, from time.Time) []store.ActivityIncoming {
	out := []store.ActivityIncoming{}
	after := func(ts string) bool {
		t, err := time.Parse(time.RFC3339, ts)
		return err == nil && !t.Before(from)
	}
	if after(it.CreatedAt) {
		out = append(out, prEvent(it, repo, "pr_opened", it.CreatedAt))
	}
	switch {
	case it.PullRequest != nil && it.PullRequest.MergedAt != nil && after(*it.PullRequest.MergedAt):
		out = append(out, prEvent(it, repo, "pr_merged", *it.PullRequest.MergedAt))
	case it.State == "closed" && (it.PullRequest == nil || it.PullRequest.MergedAt == nil) && it.ClosedAt != nil && after(*it.ClosedAt):
		out = append(out, prEvent(it, repo, "pr_closed", *it.ClosedAt))
	}
	return out
}

func prEvent(it ghSearchItem, repo, kind, at string) store.ActivityIncoming {
	state := it.State
	if it.PullRequest != nil && it.PullRequest.MergedAt != nil {
		state = "merged"
	}
	return store.ActivityIncoming{ExtID: repo + "#" + strconv.Itoa(it.Number) + ":" + kind, Kind: kind, Key: "#" + strconv.Itoa(it.Number),
		Title: it.Title, State: state, Place: repo, At: at, URL: it.HTMLURL}
}

// repoOf turns https://api.github.com/repos/owner/name into owner/name ("" if it is not that shape).
func repoOf(apiURL string) string {
	_, rest, ok := strings.Cut(apiURL, "/repos/")
	repo := strings.ToLower(rest)
	if !ok || !store.ValidCXRepo(repo) {
		return ""
	}
	return repo
}
