package collector

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/forgen-team/chiron/internal/i18n"
	"github.com/forgen-team/chiron/internal/store"
)

// Jira 활동(024, v5 ④): 팀원이 맡은 이슈와 상태 변화. Jira Cloud REST 의 두 GET 만 부른다 —
// 이슈 검색(search/jql, 칸은 summary·status·created·statuscategorychangedate·project 만 요청)과
// 이메일로 accountId 찾기(user/search). 설명·댓글·첨부·변경 기록은 요청하지 않는다.
// 토큰("이메일:API 토큰")은 수집기 쪽 파일(0600)이나 환경 변수에만 두고, Authorization 헤더로만 쓴다.

// JiraTokenEnv is the environment variable of the Jira token ("email:api-token").
const JiraTokenEnv = "CHIRON_JIRA_TOKEN"

// jiraAllowed are the only Jira paths the collector requests (GET only).
var jiraAllowed = map[string]bool{"rest/api/3/search/jql": true, "rest/api/3/user/search": true}

// jiraFields are the only issue fields requested.
const jiraFields = "summary,status,created,statuscategorychangedate,project"

// [제안값] 한 쪽 100개, 5쪽까지.
const (
	jiraPer   = 100
	jiraPages = 5
)

// ErrJiraNotAllowed: a path outside jiraAllowed or a site that is not *.atlassian.net.
var ErrJiraNotAllowed = errors.New("collector: jira request not allowed")

// JiraError is a Jira failure with a short code only.
type JiraError struct {
	Code string // jira_auth | jira_not_found | jira_rate_limited | jira_error
}

func (e *JiraError) Error() string { return "jira: " + e.Code }

// Jira calls one Jira Cloud site.
type Jira struct {
	Base   string // https://<site> ("" = from Site)
	Site   string
	email  string
	token  string
	Client *http.Client
}

func (j *Jira) get(ctx context.Context, path string, query url.Values, out any) error {
	if !jiraAllowed[path] || !store.ValidJiraSite(j.Site) {
		return fmt.Errorf("%w: %s", ErrJiraNotAllowed, path)
	}
	base := j.Base
	if base == "" {
		base = "https://" + j.Site
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(base, "/")+"/"+path+"?"+query.Encode(), nil)
	if err != nil {
		return &JiraError{Code: "jira_error"}
	}
	req.Header.Set("Accept", "application/json")
	req.SetBasicAuth(j.email, j.token)
	resp, err := noRedirect(j.Client, 30*time.Second).Do(req)
	if err != nil {
		return &JiraError{Code: "jira_error"}
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusTooManyRequests:
		return &JiraError{Code: "jira_rate_limited"}
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		return &JiraError{Code: "jira_auth"}
	case resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusBadRequest:
		return &JiraError{Code: "jira_not_found"}
	case resp.StatusCode != http.StatusOK:
		return &JiraError{Code: "jira_error"}
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 16<<20)).Decode(out); err != nil {
		return &JiraError{Code: "jira_error"}
	}
	return nil
}

// resolveJiraAccount finds the accountId of exactly one Atlassian user with this e-mail ("" otherwise).
func resolveJiraAccount(ctx context.Context, j *Jira, email string) (string, error) {
	if !store.ValidCalendarEmail(email) {
		return "", nil
	}
	var users []struct {
		AccountID   string `json:"accountId"`
		AccountType string `json:"accountType"`
	}
	if err := j.get(ctx, "rest/api/3/user/search", url.Values{"query": {email}, "maxResults": {"2"}}, &users); err != nil {
		return "", err
	}
	if len(users) != 1 || users[0].AccountType != "atlassian" || !store.ValidJiraAccountID(users[0].AccountID) {
		return "", nil
	}
	return users[0].AccountID, nil
}

type jiraIssue struct {
	Key    string `json:"key"`
	Fields struct {
		Summary string `json:"summary"`
		Status  struct {
			Name     string `json:"name"`
			Category struct {
				Key string `json:"key"` // new | indeterminate | done — 사이트·언어와 무관한 분류(약속은 이것을 따라간다)
			} `json:"statusCategory"`
		} `json:"status"`
		Created       string `json:"created"`
		StatusChanged string `json:"statuscategorychangedate"`
		Project       struct {
			Key string `json:"key"`
		} `json:"project"`
	} `json:"fields"`
}

// jiraJQL: the member's assigned issues updated since the day, in the projects (none = all).
func jiraJQL(account, since string, projects []string) (string, error) {
	if !store.ValidJiraAccountID(account) {
		return "", ErrJiraNotAllowed
	}
	jql := `assignee = "` + account + `" AND updated >= "` + since + `"`
	keys := []string{}
	for _, p := range projects {
		if store.ValidJiraProject(p) {
			keys = append(keys, p)
		}
	}
	if len(keys) > 0 {
		jql += " AND project in (" + strings.Join(keys, ", ") + ")"
	}
	return jql + " ORDER BY updated DESC", nil
}

// jiraActivity reads one member's assigned issues since the target's day:
// 'assigned' when the issue was created in the window, 'status' when its
// status category last changed in the window (with the status then).
func jiraActivity(ctx context.Context, j *Jira, projects []string, account, since string) ([]store.ActivityIncoming, error) {
	jql, err := jiraJQL(account, since, projects)
	if err != nil {
		return nil, err
	}
	from, err := time.ParseInLocation("2006-01-02", since, seoul)
	if err != nil {
		return nil, err
	}
	out := []store.ActivityIncoming{}
	next := ""
	for range jiraPages {
		q := url.Values{"jql": {jql}, "fields": {jiraFields}, "maxResults": {strconv.Itoa(jiraPer)}}
		if next != "" {
			q.Set("nextPageToken", next)
		}
		var res struct {
			Issues        []jiraIssue `json:"issues"`
			NextPageToken string      `json:"nextPageToken"`
			IsLast        bool        `json:"isLast"`
		}
		if err := j.get(ctx, "rest/api/3/search/jql", q, &res); err != nil {
			return nil, err
		}
		for _, is := range res.Issues {
			out = append(out, issueEvents(j.Site, is, from)...)
		}
		if res.IsLast || res.NextPageToken == "" {
			break
		}
		next = res.NextPageToken
	}
	return out, nil
}

func issueEvents(site string, is jiraIssue, from time.Time) []store.ActivityIncoming {
	out := []store.ActivityIncoming{}
	ev := func(kind, ext string, at time.Time) store.ActivityIncoming {
		return store.ActivityIncoming{ExtID: ext, Kind: kind, Key: is.Key, Title: is.Fields.Summary, State: is.Fields.Status.Name,
			Category: store.JiraCategories[is.Fields.Status.Category.Key], Place: is.Fields.Project.Key, At: at.UTC().Format(time.RFC3339), URL: "https://" + site + "/browse/" + is.Key}
	}
	if t, ok := jiraTime(is.Fields.Created); ok && !t.Before(from) {
		out = append(out, ev("assigned", is.Key+":assigned", t))
	}
	if t, ok := jiraTime(is.Fields.StatusChanged); ok && !t.Before(from) {
		out = append(out, ev("status", is.Key+":status:"+t.UTC().Format(time.RFC3339), t))
	}
	return out
}

// jiraTime parses Jira's 2026-11-20T10:00:00.000+0900 (RFC 3339 too).
func jiraTime(s string) (time.Time, bool) {
	for _, layout := range []string{"2006-01-02T15:04:05.000-0700", time.RFC3339} {
		if t, err := time.Parse(layout, s); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

// readJiraToken reads "email:api-token" from the environment, else from path
// (missing file = no Jira). The file must not be readable by others (0600).
func readJiraToken(path string, getenv func(string) string) (email, token string, err error) {
	raw := strings.TrimSpace(getenv(JiraTokenEnv))
	if raw == "" {
		info, serr := os.Stat(path)
		if errors.Is(serr, fs.ErrNotExist) {
			return "", "", nil
		}
		if serr != nil {
			return "", "", errors.New(i18n.T("collector.jira_token_unreadable", path))
		}
		if info.Mode().Perm()&0o077 != 0 {
			return "", "", errors.New(i18n.T("collector.jira_token_open", path))
		}
		b, rerr := os.ReadFile(path)
		if rerr != nil {
			return "", "", errors.New(i18n.T("collector.jira_token_unreadable", path))
		}
		raw = strings.TrimSpace(string(b))
	}
	email, token, ok := strings.Cut(raw, ":")
	if !ok || !store.ValidCalendarEmail(strings.ToLower(email)) || validToken(token) != nil {
		return "", "", errors.New(i18n.T("collector.jira_token_bad"))
	}
	return email, token, nil
}
