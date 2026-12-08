package collector

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/forgen-team/chiron/internal/i18n"
)

// Google Calendar access of the collector (캘린더 연결, 019). Read only:
//   - the OAuth token endpoint (POST, refresh token → access token; setup: code → refresh token),
//   - one Calendar API path, GET calendar/v3/calendars/primary/events, always with a
//     `fields` mask that asks only for id·status·start·end·attendees(email·self·resource·
//     responseStatus) — the title, description, place and meeting links are not even sent to us.
// The scope is calendar.events.readonly only. The refresh token and the OAuth
// client stay in the collector's own file (0600); chiron never sees them.

// Google endpoints (tests replace them through Options).
const (
	DefaultGoogleAuthURL     = "https://accounts.google.com/o/oauth2/v2/auth"
	DefaultGoogleTokenURL    = "https://oauth2.googleapis.com/token"
	DefaultGoogleCalendarAPI = "https://www.googleapis.com/"
)

// CalendarScope is the only scope the collector asks for.
const CalendarScope = "https://www.googleapis.com/auth/calendar.events.readonly"

// calendarEventsPath is the only Calendar API path (GET).
const calendarEventsPath = "calendar/v3/calendars/primary/events"

// calendarFields is the response mask of every events.list call: no summary,
// description, location, conferenceData, organizer or attachments.
const calendarFields = "nextPageToken,items(id,status,start/dateTime,end/dateTime,attendees(email,self,resource,responseStatus))"

// Listing limits [제안값]: 250 events a page, 10 pages a run (a 3-week window).
const (
	calendarPerPage  = 250
	calendarMaxPages = 10
)

// ErrGoogleNotAllowed: a Calendar API path or method outside the allowlist.
var ErrGoogleNotAllowed = errors.New("collector: google request not allowed")

// GoogleError is a Google failure with a short code only (store.CalendarErrors).
type GoogleError struct {
	Code string // google_auth | google_rate_limited | google_error
}

func (e *GoogleError) Error() string { return "google: " + e.Code }

// GoogleToken is the collector's calendar token file (0600): the owner's own
// OAuth desktop client and the refresh token from --calendar-setup.
type GoogleToken struct {
	ClientID     string `json:"client_id"`
	ClientSecret string `json:"client_secret"`
	RefreshToken string `json:"refresh_token"`
}

// Google calls the token endpoint and the one Calendar path.
type Google struct {
	TokenURL string // DefaultGoogleTokenURL when ""
	API      string // DefaultGoogleCalendarAPI when ""
	Client   *http.Client
	token    GoogleToken
	access   string
}

// readGoogleToken reads the calendar token file. A missing file means the
// calendar is not set up (nil, nil); like an ssh key it must be 0600.
func readGoogleToken(path string) (*GoogleToken, error) {
	if path == "" {
		return nil, nil
	}
	info, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, errors.New(i18n.T("collector.calendar_token_unreadable", path))
	}
	if info.Mode().Perm()&0o077 != 0 {
		return nil, errors.New(i18n.T("collector.calendar_token_open", path))
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, errors.New(i18n.T("collector.calendar_token_unreadable", path))
	}
	var t GoogleToken
	if json.Unmarshal(raw, &t) != nil || t.ClientID == "" || t.ClientSecret == "" || t.RefreshToken == "" {
		return nil, errors.New(i18n.T("collector.calendar_token_bad", path))
	}
	return &t, nil
}

// tokenCall posts one form to the token endpoint (the only POST to Google).
func (g *Google) tokenCall(ctx context.Context, form url.Values, out any) error {
	endpoint := g.TokenURL
	if endpoint == "" {
		endpoint = DefaultGoogleTokenURL
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return &GoogleError{Code: "google_error"}
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := noRedirect(g.Client, 30*time.Second).Do(req)
	if err != nil {
		return &GoogleError{Code: "google_error"}
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusBadRequest || resp.StatusCode == http.StatusUnauthorized:
		return &GoogleError{Code: "google_auth"} // invalid_grant: 동의가 풀렸거나 토큰이 폐기됨
	case resp.StatusCode == http.StatusTooManyRequests:
		return &GoogleError{Code: "google_rate_limited"}
	case resp.StatusCode != http.StatusOK:
		return &GoogleError{Code: "google_error"}
	}
	if json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(out) != nil {
		return &GoogleError{Code: "google_error"}
	}
	return nil
}

// refresh trades the refresh token for an access token (kept in memory only).
func (g *Google) refresh(ctx context.Context) error {
	var out struct {
		AccessToken string `json:"access_token"`
	}
	form := url.Values{"grant_type": {"refresh_token"}, "client_id": {g.token.ClientID},
		"client_secret": {g.token.ClientSecret}, "refresh_token": {g.token.RefreshToken}}
	if err := g.tokenCall(ctx, form, &out); err != nil {
		return err
	}
	if out.AccessToken == "" {
		return &GoogleError{Code: "google_auth"}
	}
	g.access = out.AccessToken
	return nil
}

// get is the one Calendar API read: GET on an allowlisted path, with the access token.
func (g *Google) get(ctx context.Context, path string, query url.Values, out any) error {
	if path != calendarEventsPath || query.Get("fields") != calendarFields {
		return fmt.Errorf("%w: %s", ErrGoogleNotAllowed, path)
	}
	base := g.API
	if base == "" {
		base = DefaultGoogleCalendarAPI
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(base, "/")+"/"+path+"?"+query.Encode(), nil)
	if err != nil {
		return &GoogleError{Code: "google_error"}
	}
	req.Header.Set("Authorization", "Bearer "+g.access)
	resp, err := noRedirect(g.Client, 30*time.Second).Do(req)
	if err != nil {
		return &GoogleError{Code: "google_error"}
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusTooManyRequests:
		return &GoogleError{Code: "google_rate_limited"}
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		return &GoogleError{Code: "google_auth"}
	case resp.StatusCode != http.StatusOK:
		return &GoogleError{Code: "google_error"}
	}
	if json.NewDecoder(io.LimitReader(resp.Body, 16<<20)).Decode(out) != nil {
		return &GoogleError{Code: "google_error"}
	}
	return nil
}

// gAttendee is the part of an attendee the collector reads (no names, no comments).
type gAttendee struct {
	Email          string `json:"email"`
	Self           bool   `json:"self"`
	Resource       bool   `json:"resource"`
	ResponseStatus string `json:"responseStatus"`
}

// gEvent is the part of an event the collector reads: no summary, description, location or links.
type gEvent struct {
	ID     string `json:"id"`
	Status string `json:"status"`
	Start  struct {
		DateTime string `json:"dateTime"`
	} `json:"start"`
	End struct {
		DateTime string `json:"dateTime"`
	} `json:"end"`
	Attendees []gAttendee `json:"attendees"`
}

// Events lists the primary calendar's events in [from, to) (recurring ones as single instances).
func (g *Google) Events(ctx context.Context, from, to time.Time) ([]gEvent, error) {
	out := []gEvent{}
	pageToken := ""
	for page := 0; page < calendarMaxPages; page++ {
		q := url.Values{"timeMin": {from.UTC().Format(time.RFC3339)}, "timeMax": {to.UTC().Format(time.RFC3339)},
			"singleEvents": {"true"}, "orderBy": {"startTime"}, "maxResults": {strconv.Itoa(calendarPerPage)}, "fields": {calendarFields}}
		if pageToken != "" {
			q.Set("pageToken", pageToken)
		}
		var res struct {
			Items         []gEvent `json:"items"`
			NextPageToken string   `json:"nextPageToken"`
		}
		if err := g.get(ctx, calendarEventsPath, q, &res); err != nil {
			return nil, err
		}
		out = append(out, res.Items...)
		if res.NextPageToken == "" {
			break
		}
		pageToken = res.NextPageToken
	}
	return out, nil
}
