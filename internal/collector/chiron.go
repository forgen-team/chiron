package collector

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/forgen-team/chiron/internal/cxfeedback"
	"github.com/forgen-team/chiron/internal/i18n"
	"github.com/forgen-team/chiron/internal/slackpull"
	"github.com/forgen-team/chiron/internal/store"
)

// Chiron is the collector's client of one chiron server (Witems
// https://…/apps-api/chiron or the standalone http://127.0.0.1:4720).
type Chiron struct {
	Target string // base URL without /v1
	token  string // collector token (Authorization: Bearer)
	Client *http.Client
	// Run: which job is calling — store.CollectorRunHourly | store.CollectorRunCheck ("" = say nothing).
	Run string
	// CheckAgent: from an hourly run, whether the 5-minute check job is installed and loaded (ok | missing | "").
	CheckAgent string
}

var (
	// ErrChironToken: the server refused the collector token.
	ErrChironToken = errors.New("collector: chiron refused the collector token")
	// ErrChironOff: Slack collection is switched off on the server.
	ErrChironOff = errors.New("collector: slack collection is switched off")
	// ErrTooLarge: the server (or Witems nginx) refused an upload part as too large (413).
	ErrTooLarge = errors.New("collector: upload part too large")
	// ErrChironMissing: the server has no such collector path or target (404) — e.g. an older server without CX.
	ErrChironMissing = errors.New("collector: not on the server")
)

// ValidTarget accepts https, or http only to this machine (the standalone app).
func ValidTarget(raw string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return "", errors.New(i18n.T("collector.target_bad"))
	}
	host := u.Hostname()
	loopback := strings.EqualFold(host, "localhost")
	if ip := net.ParseIP(host); ip != nil && ip.IsLoopback() {
		loopback = true
	}
	if u.Scheme != "https" && !(u.Scheme == "http" && loopback) {
		return "", errors.New(i18n.T("collector.target_https"))
	}
	return strings.TrimRight(u.String(), "/"), nil
}

func (c *Chiron) do(ctx context.Context, method, path string, body any, out any) error {
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.Target+"/v1/collect/"+path, rd)
	if err != nil {
		return err
	}
	// Bearer only, no cookies (the client has no cookie jar): Witems nginx
	// forwards Authorization on /v1/collect/ only and no cookies there.
	req.Header.Set("Authorization", "Bearer "+c.token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.Run != "" {
		req.Header.Set("X-Chiron-Collector-Run", c.Run)
	}
	if c.CheckAgent != "" {
		req.Header.Set("X-Chiron-Check-Agent", c.CheckAgent)
	}
	resp, err := noRedirect(c.Client, 60*time.Second).Do(req)
	if err != nil {
		return errors.New(i18n.T("collector.unreachable", c.Target))
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK:
		return json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(out)
	case http.StatusUnauthorized, http.StatusForbidden:
		return ErrChironToken
	case http.StatusConflict:
		return ErrChironOff
	case http.StatusRequestEntityTooLarge:
		return ErrTooLarge
	case http.StatusNotFound:
		return ErrChironMissing
	}
	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		return errors.New(i18n.T("collector.redirect", path, resp.StatusCode))
	}
	return fmt.Errorf("chiron %s: HTTP %d", path, resp.StatusCode)
}

// Targets is GET /v1/collect/slack/targets: the members to read and whether
// the Slack directory and mention counts are due (an older server sends no
// people: never due).
//
// requestID is the '지금 가져오기' request this run carries out ("" = the
// regular run): its members come even within the interval.
func (c *Chiron) Targets(ctx context.Context, requestID string) ([]slackpull.Target, slackpull.PeopleDue, error) {
	var out struct {
		Targets []slackpull.Target  `json:"targets"`
		People  slackpull.PeopleDue `json:"people"`
	}
	path := "slack/targets"
	if requestID != "" {
		path += "?request=" + url.QueryEscape(requestID)
	}
	err := c.do(ctx, http.MethodGet, path, nil, &out)
	return out.Targets, out.People, err
}

// People is POST /v1/collect/slack/people (one directory part).
func (c *Chiron) People(ctx context.Context, up slackpull.PeopleUpload) error {
	var out slackpull.PeopleReceipt
	return c.do(ctx, http.MethodPost, "slack/people", up, &out)
}

// Mentions is POST /v1/collect/slack/mentions (counts only).
func (c *Chiron) Mentions(ctx context.Context, up slackpull.MentionsUpload) error {
	var out slackpull.PeopleReceipt
	return c.do(ctx, http.MethodPost, "slack/mentions", up, &out)
}

// Upload is POST /v1/collect/slack/messages.
func (c *Chiron) Upload(ctx context.Context, up slackpull.Upload) (slackpull.Receipt, error) {
	var out slackpull.Receipt
	err := c.do(ctx, http.MethodPost, "slack/messages", up, &out)
	return out, err
}

// CXTargets is GET /v1/collect/cx/targets.
func (c *Chiron) CXTargets(ctx context.Context) (cxfeedback.Targets, error) {
	var out cxfeedback.Targets
	err := c.do(ctx, http.MethodGet, "cx/targets", nil, &out)
	return out, err
}

// UploadFeedback is POST /v1/collect/cx/feedback.
func (c *Chiron) UploadFeedback(ctx context.Context, up cxfeedback.FeedbackUpload) (cxfeedback.Receipt, error) {
	var out cxfeedback.Receipt
	err := c.do(ctx, http.MethodPost, "cx/feedback", up, &out)
	return out, err
}

// UploadPRs is POST /v1/collect/cx/prs.
func (c *Chiron) UploadPRs(ctx context.Context, up cxfeedback.PRUpload) (cxfeedback.PRReceipt, error) {
	var out cxfeedback.PRReceipt
	err := c.do(ctx, http.MethodPost, "cx/prs", up, &out)
	return out, err
}

// CalendarTargets is GET /v1/collect/calendar/targets (409 = off).
func (c *Chiron) CalendarTargets(ctx context.Context) (store.CalendarTargets, error) {
	var out store.CalendarTargets
	err := c.do(ctx, http.MethodGet, "calendar/targets", nil, &out)
	return out, err
}

// UploadCalendar is POST /v1/collect/calendar/events.
func (c *Chiron) UploadCalendar(ctx context.Context, up store.CalendarUpload) (store.CalendarReceipt, error) {
	var out store.CalendarReceipt
	err := c.do(ctx, http.MethodPost, "calendar/events", up, &out)
	return out, err
}

// WaitingRequest is GET /v1/collect/slack/request: the waiting '지금 가져오기'
// request, nil when none. It asks chiron only — no Slack call.
func (c *Chiron) WaitingRequest(ctx context.Context) (*slackpull.FetchRequest, error) {
	var out struct {
		Request *slackpull.FetchRequest `json:"request"`
	}
	err := c.do(ctx, http.MethodGet, "slack/request", nil, &out)
	return out.Request, err
}

// StartRequest is POST /v1/collect/slack/request/start: take the request.
// false = someone else took it or it is gone (409) — then do not run it.
func (c *Chiron) StartRequest(ctx context.Context, id string) (bool, error) {
	var out struct {
		Request *slackpull.FetchRequest `json:"request"`
	}
	err := c.do(ctx, http.MethodPost, "slack/request/start", map[string]string{"id": id}, &out)
	if errors.Is(err, ErrChironOff) { // 409: not the waiting request any more
		return false, nil
	}
	return err == nil, err
}

// FinishRequest is POST /v1/collect/slack/request/finish (counts or an error code).
func (c *Chiron) FinishRequest(ctx context.Context, f slackpull.FetchFinish) error {
	var out struct {
		OK bool `json:"ok"`
	}
	err := c.do(ctx, http.MethodPost, "slack/request/finish", f, &out)
	if errors.Is(err, ErrChironOff) { // 409: the server already closed it (timeout)
		return nil
	}
	return err
}
