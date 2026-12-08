package collector

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/forgen-team/chiron/internal/store"
)

// Slack Web API access of the collector. Only the methods in allowedMethods
// can be called — the check is before any network use, so the collector
// cannot post, react, read DMs by history or call anything else even by
// mistake. The Slack token goes only into the Authorization header of these
// calls; it is never logged, put in an error, stored or sent elsewhere.

// DefaultSlackAPI is the Slack Web API base.
const DefaultSlackAPI = "https://slack.com/api/"

// allowedMethods are the only Slack methods the collector calls (계약 8절;
// users.list·auth.test 는 — 팀원 추가의 슬랙 사용자 검색과
// 기본 추천: users.list 는 워크스페이스 사람 목록, auth.test 는 '나'의 사용자 ID 만).
var allowedMethods = map[string]bool{
	"search.messages": true,
	"users.info":      true,
	"users.list":      true,
	// auth.test: '나'의 사용자 ID(사람 목록·추천)와, CX 피드백(016)의 원문 링크를 만들 워크스페이스 주소만 쓴다.
	"auth.test": true,
	// CX 피드백(016): 지정한 CX 채널의 글만 읽는다 — channelBound 라 채널 없이는 부를 수 없다.
	"conversations.history": true,
}

// channelBound methods must name one channel the server designated (Slack.AllowChannels).
var channelBound = map[string]bool{"conversations.history": true}

// ErrMethodNotAllowed: a Slack method outside allowedMethods, or a
// channel-bound method without a designated channel.
var ErrMethodNotAllowed = errors.New("collector: slack method not allowed")

// SlackError is a Slack API failure with the collector's error code for the
// server (slackpull.CollectorErrors). It carries the Slack error name only.
type SlackError struct {
	Code  string // slack_auth | slack_rate_limited | slack_user_not_found | slack_error
	Slack string // Slack's error name (e.g. invalid_auth) or http_<status>
}

func (e *SlackError) Error() string { return "slack: " + e.Slack }

// Slack calls the Slack Web API with the owner's user token.
type Slack struct {
	Base   string // DefaultSlackAPI when ""
	token  string
	Client *http.Client
	// channels are the designated CX channels (from the server's targets);
	// conversations.history refuses any other channel.
	channels map[string]bool
	// waited is the rate-limit waiting so far (rateWaitBudget); sleep replaces the real wait in tests.
	waited time.Duration
	sleep  func(ctx context.Context, d time.Duration) error
}

// AllowChannels sets the channels conversations.history may read (C… only).
func (s *Slack) AllowChannels(ids []string) {
	s.channels = map[string]bool{}
	for _, id := range ids {
		if store.ValidCXChannel(id) {
			s.channels[id] = true
		}
	}
}

// NewSlack makes a client; the token stays inside it.
func NewSlack(token string) *Slack { return &Slack{token: token} }

// Rate limits [제안값]: a 429 (or ok:false ratelimited) waits Retry-After
// (defaultRetryWait when Slack gives none) and calls again — at most
// maxRateRetries times per call and rateWaitBudget of waiting per client (one
// collector run), so the run still ends well inside the check's 20 minutes.
// A wait that would pass the budget is not started: the call fails with
// slack_rate_limited and the server keeps the member for the next run.
const (
	maxRateRetries   = 5
	defaultRetryWait = 30 * time.Second
	rateWaitBudget   = 10 * time.Minute
)

func (s *Slack) call(ctx context.Context, method string, params url.Values, out any) error {
	if !allowedMethods[method] {
		return fmt.Errorf("%w: %s", ErrMethodNotAllowed, method)
	}
	if channelBound[method] && !s.channels[params.Get("channel")] {
		return fmt.Errorf("%w: %s without a designated channel", ErrMethodNotAllowed, method)
	}
	for try := 0; ; try++ {
		wait, err := s.once(ctx, method, params, out)
		if wait == 0 || try >= maxRateRetries || s.waited+wait > rateWaitBudget {
			return err
		}
		if serr := s.pause(ctx, wait); serr != nil {
			return err
		}
		s.waited += wait
	}
}

// once is one call. wait > 0: Slack refused it for the rate limit and asked
// to wait that long (err is then the slack_rate_limited error).
func (s *Slack) once(ctx context.Context, method string, params url.Values, out any) (time.Duration, error) {
	base := s.Base
	if base == "" {
		base = DefaultSlackAPI
	}
	// POST form: the query (which names a person) stays out of the URL.
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(base, "/")+"/"+method, strings.NewReader(params.Encode()))
	if err != nil {
		return 0, &SlackError{Code: "slack_error", Slack: "request"}
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Authorization", "Bearer "+s.token)
	resp, err := noRedirect(s.Client, 30*time.Second).Do(req)
	if err != nil {
		// the transport error names the URL only (no token); keep just the method
		return 0, &SlackError{Code: "slack_error", Slack: "unreachable"}
	}
	defer resp.Body.Close()
	limited := &SlackError{Code: "slack_rate_limited", Slack: "ratelimited"}
	if resp.StatusCode == http.StatusTooManyRequests {
		return retryAfter(resp.Header.Get("Retry-After")), limited
	}
	if resp.StatusCode != http.StatusOK {
		return 0, &SlackError{Code: "slack_error", Slack: "http_" + strconv.Itoa(resp.StatusCode)}
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return 0, &SlackError{Code: "slack_error", Slack: "read"}
	}
	var head struct {
		OK    bool   `json:"ok"`
		Error string `json:"error"`
	}
	if json.Unmarshal(raw, &head) != nil {
		return 0, &SlackError{Code: "slack_error", Slack: "bad_json"}
	}
	if !head.OK && head.Error == "ratelimited" {
		return retryAfter(resp.Header.Get("Retry-After")), limited
	}
	if !head.OK {
		return 0, &SlackError{Code: slackCode(head.Error), Slack: safeName(head.Error)}
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return 0, &SlackError{Code: "slack_error", Slack: "bad_json"}
	}
	return 0, nil
}

// retryAfter reads Slack's Retry-After (whole seconds); missing or unreadable
// is defaultRetryWait, and at least one second.
func retryAfter(v string) time.Duration {
	n, err := strconv.Atoi(strings.TrimSpace(v))
	if err != nil || n < 0 {
		return defaultRetryWait
	}
	return max(time.Duration(n)*time.Second, time.Second)
}

// pause waits d (or until ctx ends). Tests replace it with sleep.
func (s *Slack) pause(ctx context.Context, d time.Duration) error {
	if s.sleep != nil {
		return s.sleep(ctx, d)
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

func slackCode(name string) string {
	switch name {
	case "not_authed", "invalid_auth", "token_revoked", "token_expired", "account_inactive", "missing_scope", "no_permission", "not_allowed_token_type":
		return "slack_auth"
	case "ratelimited":
		return "slack_rate_limited"
	case "user_not_found", "users_not_found":
		return "slack_user_not_found"
	}
	return "slack_error"
}

// safeName keeps a Slack error name printable and short.
func safeName(s string) string {
	out := strings.Map(func(r rune) rune {
		if r == '_' || r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, s)
	if len(out) > 40 {
		out = out[:40]
	}
	if out == "" {
		return "unknown"
	}
	return out
}

// noRedirect copies client (or makes one) so it never follows a redirect: a
// redirect (e.g. https → http) would resend the Bearer token. The 3xx
// response itself comes back and is treated as an error (보안 검토 L1).
func noRedirect(client *http.Client, timeout time.Duration) *http.Client {
	c := http.Client{Timeout: timeout}
	if client != nil {
		c = *client
	}
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &c
}

// SlackUser is the part of users.info the collector uses.
type SlackUser struct {
	ID      string `json:"id"`
	IsBot   bool   `json:"is_bot"`
	Deleted bool   `json:"deleted"`
}

// UserInfo is users.info.
func (s *Slack) UserInfo(ctx context.Context, id string) (SlackUser, error) {
	var out struct {
		User SlackUser `json:"user"`
	}
	err := s.call(ctx, "users.info", url.Values{"user": {id}}, &out)
	return out.User, err
}

// Match is one search.messages result.
type Match struct {
	TS        string `json:"ts"`
	Text      string `json:"text"`
	Permalink string `json:"permalink"`
	User      string `json:"user"`
	BotID     string `json:"bot_id"`
	Subtype   string `json:"subtype"`
	Channel   struct {
		ID     string `json:"id"`
		Name   string `json:"name"`
		IsIM   bool   `json:"is_im"`
		IsMPIM bool   `json:"is_mpim"`
	} `json:"channel"`
}

// SearchPage is one page of search.messages.
type SearchPage struct {
	Matches []Match
	Pages   int
}

// SearchMessages is search.messages (newest first, 100 per page).
func (s *Slack) SearchMessages(ctx context.Context, query string, page int) (SearchPage, error) {
	var out struct {
		Messages struct {
			Matches []Match `json:"matches"`
			Paging  struct {
				Pages int `json:"pages"`
			} `json:"paging"`
		} `json:"messages"`
	}
	params := url.Values{"query": {query}, "count": {"100"}, "page": {strconv.Itoa(page)}, "sort": {"timestamp"}, "sort_dir": {"desc"}}
	err := s.call(ctx, "search.messages", params, &out)
	return SearchPage{Matches: out.Messages.Matches, Pages: out.Messages.Paging.Pages}, err
}

// DirectoryUser is the part of a users.list member the collector reads.
type DirectoryUser struct {
	ID                string `json:"id"`
	Name              string `json:"name"` // @handle
	RealName          string `json:"real_name"`
	Deleted           bool   `json:"deleted"`
	IsBot             bool   `json:"is_bot"`
	IsAppUser         bool   `json:"is_app_user"`
	IsRestricted      bool   `json:"is_restricted"`       // 여러 채널 게스트
	IsUltraRestricted bool   `json:"is_ultra_restricted"` // 한 채널 게스트
	IsInvitedUser     bool   `json:"is_invited_user"`     // 초대만 받고 아직 안 들어옴
	Profile           struct {
		RealName    string `json:"real_name"`
		DisplayName string `json:"display_name"`
		Title       string `json:"title"`
		Email       string `json:"email"`
		Image72     string `json:"image_72"`
	} `json:"profile"`
}

// UsersPage is one page of users.list.
type UsersPage struct {
	Members    []DirectoryUser
	NextCursor string
}

// UsersList is users.list (200 per page, cursor paging).
func (s *Slack) UsersList(ctx context.Context, cursor string) (UsersPage, error) {
	var out struct {
		Members []DirectoryUser `json:"members"`
		Meta    struct {
			NextCursor string `json:"next_cursor"`
		} `json:"response_metadata"`
	}
	params := url.Values{"limit": {"200"}}
	if cursor != "" {
		params.Set("cursor", cursor)
	}
	err := s.call(ctx, "users.list", params, &out)
	return UsersPage{Members: out.Members, NextCursor: out.Meta.NextCursor}, err
}

// AuthTest is auth.test: the token owner's own Slack user id (nothing else is kept).
func (s *Slack) AuthTest(ctx context.Context) (string, error) {
	var out struct {
		UserID string `json:"user_id"`
	}
	err := s.call(ctx, "auth.test", url.Values{}, &out)
	return out.UserID, err
}

// WorkspaceURL is auth.test's workspace address (https://<name>.slack.com/),
// used only to build message links.
func (s *Slack) WorkspaceURL(ctx context.Context) (string, error) {
	var out struct {
		URL string `json:"url"`
	}
	if err := s.call(ctx, "auth.test", url.Values{}, &out); err != nil {
		return "", err
	}
	u, err := url.Parse(out.URL)
	if err != nil || u.Scheme != "https" || !strings.HasSuffix(u.Hostname(), ".slack.com") {
		return "", &SlackError{Code: "slack_error", Slack: "bad_workspace_url"}
	}
	return "https://" + u.Hostname() + "/", nil
}

// HistoryMessage is the part of a conversations.history message the collector uses.
type HistoryMessage struct {
	TS      string `json:"ts"`
	Text    string `json:"text"`
	Subtype string `json:"subtype"`
}

// History is one page of conversations.history of a designated channel,
// newer than oldest (exclusive); next is the cursor of the next page ("" = last).
func (s *Slack) History(ctx context.Context, channel, oldest, cursor string) ([]HistoryMessage, string, error) {
	var out struct {
		Messages []HistoryMessage `json:"messages"`
		Meta     struct {
			NextCursor string `json:"next_cursor"`
		} `json:"response_metadata"`
	}
	params := url.Values{"channel": {channel}, "oldest": {oldest}, "limit": {"200"}}
	if cursor != "" {
		params.Set("cursor", cursor)
	}
	err := s.call(ctx, "conversations.history", params, &out)
	return out.Messages, out.Meta.NextCursor, err
}
