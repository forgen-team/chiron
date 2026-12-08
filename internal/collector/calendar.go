package collector

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/forgen-team/chiron/internal/i18n"
	"github.com/forgen-team/chiron/internal/store"
)

// 캘린더 연결(019): 서버가 준 기간·팀원 이메일로 1:1 로 보이는 일정만 골라 일정 id·시작·끝·상대 팀원만
// 올린다. 그 밖의 일정(여러 명·외부인·팀원 아님·종일·취소·거절)은 수집기 밖으로 나가지 않는다 —
// 1:1 모양인데 팀원과 맞지 않은 일정은 수만 센다. AI 는 쓰지 않는다.

// CalendarSummary is one run, for the log line (counts only).
type CalendarSummary struct {
	Skipped   bool // no calendar token file: the calendar is not set up
	Off       bool // switched off on the server (or an older server)
	Members   int
	Events    int
	Unmatched int
	Error     string // google_auth | google_rate_limited | google_error
}

// oneOnOne decides one event. looks: a timed, not cancelled event with exactly
// two people (resources such as rooms do not count) — me and one other, both
// not declined. member: the other person's member id, "" when not a member.
func oneOnOne(ev gEvent, byEmail map[string]string) (member string, looks bool) {
	if ev.Status == "cancelled" || ev.Start.DateTime == "" || ev.End.DateTime == "" {
		return "", false
	}
	var me, other *gAttendee
	people := 0
	for i := range ev.Attendees {
		a := &ev.Attendees[i]
		if a.Resource {
			continue
		}
		people++
		if a.Self {
			me = a
		} else {
			other = a
		}
	}
	if people != 2 || me == nil || other == nil || me.ResponseStatus == "declined" || other.ResponseStatus == "declined" {
		return "", false
	}
	return byEmail[strings.ToLower(strings.TrimSpace(other.Email))], true
}

// collectCalendar reads the 1:1s of the server's window and uploads them.
// g is nil without a calendar token file (then chiron is not asked).
func collectCalendar(ctx context.Context, chiron *Chiron, g *Google) (CalendarSummary, error) {
	if g == nil {
		return CalendarSummary{Skipped: true}, nil
	}
	t, err := chiron.CalendarTargets(ctx)
	if errors.Is(err, ErrChironOff) || errors.Is(err, ErrChironMissing) {
		return CalendarSummary{Off: true}, nil
	}
	if err != nil {
		return CalendarSummary{}, err
	}
	from, err1 := time.Parse(time.RFC3339, t.From)
	to, err2 := time.Parse(time.RFC3339, t.To)
	if err1 != nil || err2 != nil || !to.After(from) {
		return CalendarSummary{}, errors.New(i18n.T("collector.calendar_range_bad"))
	}
	byEmail := map[string]string{}
	for _, m := range t.Members {
		for _, e := range m.Emails {
			byEmail[strings.ToLower(e)] = m.MemberID
		}
	}
	sum := CalendarSummary{Members: len(t.Members)}
	events, err := googleEvents(ctx, g, from, to)
	var gerr *GoogleError
	if errors.As(err, &gerr) {
		sum.Error = gerr.Code
		_, uerr := chiron.UploadCalendar(ctx, store.CalendarUpload{From: t.From, To: t.To, Events: []store.CalendarEventIn{}, Error: gerr.Code})
		return sum, uerr
	}
	if err != nil {
		return sum, err
	}
	up := store.CalendarUpload{From: t.From, To: t.To, Events: []store.CalendarEventIn{}}
	for _, ev := range events {
		member, looks := oneOnOne(ev, byEmail)
		if !looks {
			continue
		}
		start, errS := time.Parse(time.RFC3339, ev.Start.DateTime)
		end, errE := time.Parse(time.RFC3339, ev.End.DateTime)
		if errS != nil || errE != nil || start.Before(from) || !start.Before(to) || !end.After(start) {
			continue
		}
		if member == "" {
			up.Unmatched++
			continue
		}
		if len(up.Events) < store.CalendarMaxEvents {
			up.Events = append(up.Events, store.CalendarEventIn{EventID: ev.ID, MemberID: member,
				Start: start.UTC().Format(time.RFC3339), End: end.UTC().Format(time.RFC3339)})
		}
	}
	sum.Events, sum.Unmatched = len(up.Events), up.Unmatched
	_, err = chiron.UploadCalendar(ctx, up)
	return sum, err
}

func googleEvents(ctx context.Context, g *Google, from, to time.Time) ([]gEvent, error) {
	if err := g.refresh(ctx); err != nil {
		return nil, err
	}
	return g.Events(ctx, from, to)
}

// calendarClient is the Google client of this run, nil when there is no token file.
func (o Options) calendarClient(path string) (*Google, error) {
	tok, err := readGoogleToken(path)
	if err != nil || tok == nil {
		return nil, err
	}
	return &Google{TokenURL: o.GoogleTokenURL, API: o.GoogleAPI, token: *tok}, nil
}

// ---- --calendar-setup: OAuth for a desktop app (loopback redirect + PKCE) ----

// readGoogleClient reads the OAuth client JSON downloaded from Google Cloud
// (type "데스크톱 앱": {"installed": {client_id, client_secret}}).
func readGoogleClient(path string) (GoogleToken, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return GoogleToken{}, errors.New(i18n.T("collector.client_file_unreadable", path))
	}
	var f struct {
		Installed *struct {
			ClientID     string `json:"client_id"`
			ClientSecret string `json:"client_secret"`
		} `json:"installed"`
	}
	if json.Unmarshal(raw, &f) != nil || f.Installed == nil || f.Installed.ClientID == "" || f.Installed.ClientSecret == "" {
		return GoogleToken{}, errors.New(i18n.T("collector.client_file_bad"))
	}
	return GoogleToken{ClientID: f.Installed.ClientID, ClientSecret: f.Installed.ClientSecret}, nil
}

func randomText(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

// openBrowser opens the consent page in the default browser (macOS `open`).
func openBrowser(u string) error { return exec.Command("open", u).Start() }

// calendarSetup runs the consent once: a one-shot server on 127.0.0.1
// receives the code, which is traded (with the PKCE verifier) for a refresh
// token, saved 0600 at tokenPath. Nothing goes to chiron.
func calendarSetup(ctx context.Context, o Options, clientPath, tokenPath string, out io.Writer) error {
	client, err := readGoogleClient(clientPath)
	if err != nil {
		return err
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return errors.New(i18n.T("collector.port_failed"))
	}
	defer ln.Close()
	redirect := "http://" + ln.Addr().String() + "/"
	state, verifier := randomText(24), randomText(48)
	sum := sha256.Sum256([]byte(verifier))
	authURL := o.GoogleAuthURL
	if authURL == "" {
		authURL = DefaultGoogleAuthURL
	}
	consent := authURL + "?" + url.Values{"client_id": {client.ClientID}, "redirect_uri": {redirect}, "response_type": {"code"},
		"scope": {CalendarScope}, "access_type": {"offline"}, "prompt": {"consent"}, "state": {state},
		"code_challenge": {base64.RawURLEncoding.EncodeToString(sum[:])}, "code_challenge_method": {"S256"}}.Encode()

	type result struct{ code, err string }
	done := make(chan result, 1)
	srv := &http.Server{ReadHeaderTimeout: 10 * time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.URL.Path != "/" || q.Get("state") != state {
			http.Error(w, "chiron: "+i18n.T("collector.oauth_bad_request"), http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		if e := q.Get("error"); e != "" || q.Get("code") == "" {
			fmt.Fprintln(w, "chiron: "+i18n.T("collector.oauth_failed_page"))
			select {
			case done <- result{err: i18n.T("collector.oauth_denied")}:
			default:
			}
			return
		}
		fmt.Fprintln(w, "chiron: "+i18n.T("collector.oauth_done_page"))
		select {
		case done <- result{code: q.Get("code")}:
		default:
		}
	})}
	go func() { _ = srv.Serve(ln) }()
	defer srv.Close()

	fmt.Fprintln(out, i18n.T("collector.oauth_consent", CalendarScope, consent))
	open := o.OpenURL
	if open == nil {
		open = openBrowser
	}
	_ = open(consent)
	timeout := o.SetupTimeout
	if timeout == 0 {
		timeout = 5 * time.Minute
	}
	var res result
	select {
	case res = <-done:
	case <-time.After(timeout):
		return errors.New(i18n.T("collector.oauth_timeout"))
	case <-ctx.Done():
		return ctx.Err()
	}
	if res.err != "" {
		return errors.New(res.err)
	}
	g := &Google{TokenURL: o.GoogleTokenURL}
	var tok struct {
		RefreshToken string `json:"refresh_token"`
		Scope        string `json:"scope"`
	}
	if err := g.tokenCall(ctx, url.Values{"grant_type": {"authorization_code"}, "code": {res.code}, "client_id": {client.ClientID},
		"client_secret": {client.ClientSecret}, "redirect_uri": {redirect}, "code_verifier": {verifier}}, &tok); err != nil {
		return errors.New(i18n.T("collector.oauth_token_failed", err))
	}
	if tok.RefreshToken == "" {
		return errors.New(i18n.T("collector.oauth_no_refresh"))
	}
	client.RefreshToken = tok.RefreshToken
	if err := savePrivateJSON(tokenPath, client); err != nil {
		return errors.New(i18n.T("collector.calendar_token_save_failed", tokenPath))
	}
	fmt.Fprintln(out, i18n.T("collector.calendar_token_saved", tokenPath))
	return nil
}
