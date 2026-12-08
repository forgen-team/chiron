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

	"github.com/forgen-team/chiron/internal/cxfeedback"
	"github.com/forgen-team/chiron/internal/i18n"
	"github.com/forgen-team/chiron/internal/store"
)

// GitHub REST access of the collector (CX 피드백, 016): read-only GETs of
// exactly two endpoints of the designated repositories — the merged PR list
// and a PR's commit list (for the commit authors' logins only). No code, diff,
// review or PR body is read or sent. The token (read-only, the collector's
// own file or env) goes only into the Authorization header of these calls.

// DefaultGitHubAPI is the GitHub REST base.
const DefaultGitHubAPI = "https://api.github.com/"

// githubAllowed are the only GitHub paths the collector requests (GET only).
var githubAllowed = []*regexp.Regexp{
	regexp.MustCompile(`^repos/([a-z0-9][a-z0-9-]{0,38}/[a-z0-9._-]{1,100})/pulls$`),
	regexp.MustCompile(`^repos/([a-z0-9][a-z0-9-]{0,38}/[a-z0-9._-]{1,100})/pulls/[0-9]{1,9}/commits$`),
}

// ErrGitHubNotAllowed: a path outside githubAllowed or a repository that was not designated.
var ErrGitHubNotAllowed = errors.New("collector: github request not allowed")

// GitHubError is a GitHub failure with a short code only.
type GitHubError struct {
	Code string // github_auth | github_not_found | github_rate_limited | github_error
}

func (e *GitHubError) Error() string { return "github: " + e.Code }

// GitHub calls the GitHub REST API for the designated repositories.
type GitHub struct {
	Base   string // DefaultGitHubAPI when ""
	token  string // "" = no Authorization (public repositories only)
	Client *http.Client
	repos  map[string]bool
}

// NewGitHub makes a client for the designated repositories.
func NewGitHub(token string, repos []string) *GitHub {
	g := &GitHub{token: token, repos: map[string]bool{}}
	for _, r := range repos {
		if store.ValidCXRepo(r) {
			g.repos[r] = true
		}
	}
	return g
}

func (g *GitHub) get(ctx context.Context, path string, query url.Values, out any) error {
	repo := ""
	for _, re := range githubAllowed {
		if m := re.FindStringSubmatch(path); m != nil {
			repo = m[1]
			break
		}
	}
	if repo == "" || !g.repos[repo] || strings.Contains(repo, "..") {
		return fmt.Errorf("%w: %s", ErrGitHubNotAllowed, path)
	}
	return g.fetch(ctx, path, query, out)
}

// fetch is one allowed GET (the caller checked the path): token only in the header, no redirects.
func (g *GitHub) fetch(ctx context.Context, path string, query url.Values, out any) error {
	base := g.Base
	if base == "" {
		base = DefaultGitHubAPI
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(base, "/")+"/"+path+"?"+query.Encode(), nil)
	if err != nil {
		return &GitHubError{Code: "github_error"}
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	if g.token != "" {
		req.Header.Set("Authorization", "Bearer "+g.token)
	}
	resp, err := noRedirect(g.Client, 30*time.Second).Do(req)
	if err != nil {
		return &GitHubError{Code: "github_error"}
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode == http.StatusForbidden && resp.Header.Get("X-RateLimit-Remaining") == "0":
		return &GitHubError{Code: "github_rate_limited"}
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		return &GitHubError{Code: "github_auth"}
	case resp.StatusCode == http.StatusNotFound:
		return &GitHubError{Code: "github_not_found"}
	case resp.StatusCode != http.StatusOK:
		return &GitHubError{Code: "github_error"}
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 16<<20)).Decode(out); err != nil {
		return &GitHubError{Code: "github_error"}
	}
	return nil
}

type ghUser struct {
	Login string `json:"login"`
	Type  string `json:"type"`
}

// human is the login when the account can count as a maker (not a bot, not an AI tool), else "".
func (u *ghUser) human() string {
	if u == nil {
		return ""
	}
	return cxfeedback.HumanLogin(u.Login, u.Type, "")
}

// isBot: a bot account (dependency bumps and the like — not a feature).
func (u *ghUser) isBot() bool { return u == nil || cxfeedback.IsBotLogin(u.Login, u.Type) }

type ghPull struct {
	Number    int     `json:"number"`
	Title     string  `json:"title"`
	HTMLURL   string  `json:"html_url"`
	MergedAt  *string `json:"merged_at"`
	UpdatedAt string  `json:"updated_at"`
	User      *ghUser `json:"user"`
}

// ghCommit: only who wrote it and how many parents it has (the message is not read).
type ghCommit struct {
	Author  *ghUser `json:"author"`
	Parents []struct {
		SHA string `json:"sha"`
	} `json:"parents"`
	Commit struct {
		Author struct {
			Name string `json:"name"`
		} `json:"author"`
	} `json:"commit"`
}

// coauthor is the commit's maker login, "" for a merge commit, a bot or an AI tool (by login or author name).
func (c ghCommit) coauthor() string {
	if len(c.Parents) >= 2 || c.Author == nil {
		return ""
	}
	return cxfeedback.HumanLogin(c.Author.Login, c.Author.Type, c.Commit.Author.Name)
}

// GitHub listing limits [제안값]: 5 pages × 100 closed PRs per repository per run, 100 commits per PR.
const (
	githubMaxPages = 5
	githubPerPage  = 100
)

// MergedPRs lists the repository's PRs merged on or after since (bot PRs
// skipped; an AI-tool PR author is left empty), with the other commit authors
// as co-authors (no bots, merge commits or AI tools).
func (g *GitHub) MergedPRs(ctx context.Context, repo string, since time.Time) ([]cxfeedback.IncomingPR, error) {
	out := []cxfeedback.IncomingPR{}
	for page := 1; page <= githubMaxPages; page++ {
		var pulls []ghPull
		q := url.Values{"state": {"closed"}, "sort": {"updated"}, "direction": {"desc"},
			"per_page": {strconv.Itoa(githubPerPage)}, "page": {strconv.Itoa(page)}}
		if err := g.get(ctx, "repos/"+repo+"/pulls", q, &pulls); err != nil {
			return nil, err
		}
		older := false
		for _, p := range pulls {
			if up, err := time.Parse(time.RFC3339, p.UpdatedAt); err == nil && up.Before(since) {
				older = true
				break
			}
			if p.MergedAt == nil || p.User.isBot() {
				continue
			}
			merged, err := time.Parse(time.RFC3339, *p.MergedAt)
			if err != nil || merged.Before(since) {
				continue
			}
			pr := cxfeedback.IncomingPR{Number: p.Number, Title: p.Title, URL: p.HTMLURL, MergedAt: *p.MergedAt,
				Author: p.User.human(), Coauthors: []string{}}
			if pr.Coauthors, err = g.coauthors(ctx, repo, p.Number, pr.Author); err != nil {
				return nil, err
			}
			out = append(out, pr)
		}
		if older || len(pulls) < githubPerPage {
			break
		}
	}
	return out, nil
}

// coauthors are the PR's commit authors (GitHub accounts, not bots) other than the PR author.
func (g *GitHub) coauthors(ctx context.Context, repo string, number int, author string) ([]string, error) {
	var commits []ghCommit
	if err := g.get(ctx, "repos/"+repo+"/pulls/"+strconv.Itoa(number)+"/commits", url.Values{"per_page": {strconv.Itoa(githubPerPage)}}, &commits); err != nil {
		return nil, err
	}
	out := []string{}
	seen := map[string]bool{author: true}
	for _, c := range commits {
		if login := c.coauthor(); login != "" && !seen[login] {
			seen[login] = true
			out = append(out, login)
		}
	}
	return out, nil
}

// GitHubTokenEnv is the environment variable of the read-only GitHub token.
const GitHubTokenEnv = "CHIRON_GITHUB_TOKEN"

// readGitHubToken reads the token from the environment, else from path (a
// missing file = no token, for public repositories). The file must not be
// readable by others (0600) — the token is never stored on the server.
// The collector itself uses Options.codeToken, which also reuses a `gh` login (code_tokens.go).
func readGitHubToken(path string, getenv func(string) string) (string, error) {
	return Options{GitHubTokenPath: path, Getenv: getenv}.codeToken(context.Background(), store.HostGitHub, "")
}

// githubAPIFor is the REST base of a GitHub host: api.github.com, or https://<host>/api/v3/ for GitHub Enterprise Server.
// override (Options.GitHubAPI, tests) wins.
func githubAPIFor(host, override string) string {
	switch {
	case override != "":
		return override
	case host == "":
		return DefaultGitHubAPI
	}
	return "https://" + host + "/api/v3/"
}

func validToken(v string) error {
	if v == "" || len(v) > 300 || strings.ContainsAny(v, " \t\r\n") {
		return errors.New(i18n.T("collector.github_token_bad"))
	}
	return nil
}
