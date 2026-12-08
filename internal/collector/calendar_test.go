package collector

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/forgen-team/chiron/internal/slackpull"
	"github.com/forgen-team/chiron/internal/store"
)

// 실제 구글은 부르지 않는다: httptest 가짜 OAuth 토큰·Calendar API 로만.

const (
	googleRefresh = "1//fake-refresh-SECRET-5555"
	googleAccess  = "ya29.fake-access-SECRET-6666"
	googleSecret  = "GOCSPX-fake-client-SECRET-7777"
)

type fakeGoogle struct {
	mu       sync.Mutex
	calls    []string // "METHOD /path"
	fields   []string
	auth     []string
	forms    []url.Values
	tokenErr int // status of the token endpoint (0 = 200)
	// events answers the Calendar API by page token.
	events map[string]string
}

func (f *fakeGoogle) server(t *testing.T) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		f.mu.Lock()
		defer f.mu.Unlock()
		f.calls = append(f.calls, r.Method+" "+r.URL.Path)
		switch r.Method + " " + r.URL.Path {
		case "POST /token":
			f.forms = append(f.forms, r.PostForm)
			if f.tokenErr != 0 {
				w.WriteHeader(f.tokenErr)
				fmt.Fprint(w, `{"error":"invalid_grant"}`)
				return
			}
			if r.PostForm.Get("grant_type") == "authorization_code" {
				fmt.Fprint(w, `{"access_token":"`+googleAccess+`","refresh_token":"`+googleRefresh+`","scope":"`+CalendarScope+`"}`)
				return
			}
			fmt.Fprint(w, `{"access_token":"`+googleAccess+`","expires_in":3599}`)
		case "GET /calendar/v3/calendars/primary/events":
			f.fields = append(f.fields, r.URL.Query().Get("fields"))
			f.auth = append(f.auth, r.Header.Get("Authorization"))
			fmt.Fprint(w, f.events[r.URL.Query().Get("pageToken")])
		default:
			t.Errorf("unexpected google call %s %s", r.Method, r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

func att(email string, self bool, extra ...string) map[string]any {
	a := map[string]any{"email": email, "self": self, "responseStatus": "accepted", "displayName": "이름은 쓰지 않는다"}
	for _, e := range extra {
		switch e {
		case "resource":
			a["resource"] = true
		case "declined":
			a["responseStatus"] = "declined"
		}
	}
	return a
}

func gev(id string, start time.Time, attendees ...map[string]any) map[string]any {
	return map[string]any{"id": id, "status": "confirmed", "summary": "연봉 이야기 " + id, "description": "비밀 메모 " + id, "location": "3층 회의실",
		"hangoutLink": "https://meet.example/abc", "start": map[string]any{"dateTime": start.Format(time.RFC3339)},
		"end": map[string]any{"dateTime": start.Add(30 * time.Minute).Format(time.RFC3339)}, "attendees": attendees}
}

func calendarEnv(t *testing.T, g *fakeGoogle, chiron *fakeChiron) env {
	t.Helper()
	e := newEnv(t, standardSlack().server(t), chiron.server(t))
	base := g.server(t)
	e.o.GoogleTokenURL, e.o.GoogleAPI, e.o.GoogleAuthURL = base+"/token", base+"/", base+"/auth"
	e.o.CalendarTokenPath = filepath.Join(t.TempDir(), "google-calendar.json")
	if err := savePrivateJSON(e.o.CalendarTokenPath, GoogleToken{ClientID: "cid.apps.googleusercontent.com", ClientSecret: googleSecret, RefreshToken: googleRefresh}); err != nil {
		t.Fatal(err)
	}
	return e
}

func calendarTargets() *store.CalendarTargets {
	return &store.CalendarTargets{From: now.Add(-7 * 24 * time.Hour).UTC().Format(time.RFC3339), To: now.Add(14 * 24 * time.Hour).UTC().Format(time.RFC3339),
		Members: []store.CalendarMember{{MemberID: "m1", Emails: []string{"jieun@acme.example"}}, {MemberID: "m2", Emails: []string{"minsu@acme.example"}}}}
}

// 1:1 판정: 사람 2명(나 + 팀원)만 올린다. 3명 이상·외부인·팀원 아님·취소·종일·거절·나 혼자는 버리고,
// 1:1 모양인데 팀원과 맞지 않은 것은 수만. 제목·설명·장소·참석자 이메일·구글 토큰은 chiron 에 가지 않는다.
func TestCollectCalendar(t *testing.T) {
	me := att("owner@acme.example", true)
	at := func(d, h int) time.Time { return now.Add(time.Duration(d)*24*time.Hour + time.Duration(h)*time.Hour) }
	cancelled := gev("ev6", at(2, 0), me, att("jieun@acme.example", false))
	cancelled["status"] = "cancelled"
	allDay := gev("ev7", at(3, 0), me, att("jieun@acme.example", false))
	allDay["start"], allDay["end"] = map[string]any{"date": "2026-11-29"}, map[string]any{"date": "2026-11-30"}
	page1, _ := json.Marshal(map[string]any{"nextPageToken": "p2", "items": []map[string]any{
		gev("ev1", at(1, 0), me, att("Jieun@Acme.Example", false)),
		gev("ev2", at(1, 2), me, att("jieun@acme.example", false), att("minsu@acme.example", false)),
		gev("ev3", at(1, 4), me, att("outsider@other.example", false)),
		gev("ev4", at(-2, 0), me, att("pm@acme.example", false)),
		gev("ev5", at(4, 0), me, att("minsu@acme.example", false), att("room-3f@resource.calendar.google.com", false, "resource")),
	}})
	page2, _ := json.Marshal(map[string]any{"items": []map[string]any{
		cancelled, allDay,
		gev("ev8", at(5, 0), att("owner@acme.example", true, "declined"), att("jieun@acme.example", false)),
		gev("ev9", at(6, 0)),
		gev("ev10", at(-30, 0), me, att("jieun@acme.example", false)), // 기간 밖
	}})
	g := &fakeGoogle{events: map[string]string{"": string(page1), "p2": string(page2)}}
	chiron := &fakeChiron{calendar: calendarTargets()}
	e := calendarEnv(t, g, chiron)
	code, out, errOut := e.run(t)
	if code != 0 {
		t.Fatalf("exit %d\n%s\n%s", code, out, errOut)
	}
	if strings.Join(g.calls, ",") != "POST /token,GET /calendar/v3/calendars/primary/events,GET /calendar/v3/calendars/primary/events" {
		t.Fatalf("google calls %v", g.calls)
	}
	if g.forms[0].Get("grant_type") != "refresh_token" || g.forms[0].Get("refresh_token") != googleRefresh {
		t.Fatalf("refresh form %v", g.forms[0])
	}
	for i := range g.fields {
		if g.fields[i] != calendarFields || g.auth[i] != "Bearer "+googleAccess {
			t.Fatalf("calendar call %d: fields %q auth %q", i, g.fields[i], g.auth[i])
		}
	}
	if len(chiron.calUploads) != 1 {
		t.Fatalf("uploads %+v", chiron.calUploads)
	}
	up := chiron.calUploads[0]
	ids := []string{}
	for _, ev := range up.Events {
		ids = append(ids, ev.EventID+":"+ev.MemberID)
	}
	if strings.Join(ids, ",") != "ev1:m1,ev5:m2" || up.Unmatched != 2 || up.From != chiron.calendar.From || up.To != chiron.calendar.To || up.Error != "" {
		t.Fatalf("upload %+v", up)
	}
	if up.Events[0].Start != at(1, 0).UTC().Format(time.RFC3339) || up.Events[0].End != at(1, 0).Add(30*time.Minute).UTC().Format(time.RFC3339) {
		t.Fatalf("times %+v", up.Events[0])
	}
	raw := strings.Join(chiron.raw, "\n")
	for _, leak := range []string{"연봉", "비밀 메모", "3층", "meet.example", "@acme.example", "outsider", "이름은", googleRefresh, googleAccess, googleSecret, "ev2", "ev3", "ev4"} {
		if strings.Contains(raw+out+errOut, leak) {
			t.Errorf("%q reached chiron or the log", leak)
		}
	}
	if !strings.Contains(out, "캘린더 팀원 2명, 1:1 일정 2건, 팀원과 맞지 않은 1:1 2건") {
		t.Fatalf("log %q", out)
	}
}

// 캘린더 토큰 파일이 없으면 캘린더는 건너뛴다(chiron 에도 묻지 않는다). 꺼져 있으면(409) 구글을 부르지 않는다.
func TestCollectCalendarSkippedOrOff(t *testing.T) {
	g := &fakeGoogle{}
	chiron := &fakeChiron{calendar: calendarTargets()}
	e := calendarEnv(t, g, chiron)
	e.o.CalendarTokenPath = filepath.Join(t.TempDir(), "none.json")
	if code, out, errOut := e.run(t); code != 0 || chiron.calCalls != 0 || len(g.calls) != 0 {
		t.Fatalf("without a token file: exit %d chiron %d google %v\n%s%s", code, chiron.calCalls, g.calls, out, errOut)
	}
	off := &fakeChiron{}
	e = calendarEnv(t, g, off)
	if code, out, errOut := e.run(t); code != 0 || off.calCalls != 1 || len(g.calls) != 0 {
		t.Fatalf("off: exit %d chiron %d google %v\n%s%s", code, off.calCalls, g.calls, out, errOut)
	}
}

// 동의가 풀리면(토큰 갱신 400) 오류 코드만 올리고 실패로 끝낸다. 토큰 파일은 나만 읽을 수 있어야 한다.
func TestCollectCalendarAuthError(t *testing.T) {
	g := &fakeGoogle{tokenErr: http.StatusBadRequest}
	chiron := &fakeChiron{calendar: calendarTargets()}
	e := calendarEnv(t, g, chiron)
	code, out, errOut := e.run(t)
	if code != 1 || len(chiron.calUploads) != 1 || chiron.calUploads[0].Error != "google_auth" || len(chiron.calUploads[0].Events) != 0 {
		t.Fatalf("exit %d uploads %+v\n%s%s", code, chiron.calUploads, out, errOut)
	}
	if !strings.Contains(errOut, "google_auth") || strings.Contains(errOut+out, googleRefresh) {
		t.Fatalf("log %q", errOut)
	}
	if err := os.Chmod(e.o.CalendarTokenPath, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := readGoogleToken(e.o.CalendarTokenPath); err == nil || !strings.Contains(err.Error(), "chmod 600") {
		t.Fatalf("loose token file: %v", err)
	}
}

// 구글은 events.list 한 경로(GET, fields 마스크 필수)와 토큰 엔드포인트만 — 그 밖은 네트워크 전에 거부.
func TestGooglePathAllowlist(t *testing.T) {
	g := &fakeGoogle{}
	base := g.server(t)
	client := &Google{API: base + "/", access: googleAccess}
	for _, c := range []struct{ path, fields string }{
		{"calendar/v3/calendars/primary/events", ""},
		{"calendar/v3/calendars/primary/events", "items(summary,description)"},
		{"calendar/v3/calendars/other@acme.example/events", calendarFields},
		{"calendar/v3/users/me/calendarList", calendarFields},
		{"calendar/v3/calendars/primary/events/ev1", calendarFields},
		{"calendar/v3/calendars/primary/acl", calendarFields},
		{"gmail/v1/users/me/messages", calendarFields},
		{"drive/v3/files", calendarFields},
	} {
		var out any
		if err := client.get(context.Background(), c.path, url.Values{"fields": {c.fields}}, &out); !errors.Is(err, ErrGoogleNotAllowed) {
			t.Errorf("%s (%s): %v", c.path, c.fields, err)
		}
	}
	if len(g.calls) != 0 {
		t.Fatalf("a refused path reached Google: %v", g.calls)
	}
	for _, f := range []string{"summary", "description", "location", "hangoutLink", "conferenceData", "displayName", "organizer"} {
		if strings.Contains(calendarFields, f) {
			t.Errorf("the fields mask asks for %s", f)
		}
	}
	if CalendarScope != "https://www.googleapis.com/auth/calendar.events.readonly" {
		t.Fatalf("scope %s", CalendarScope)
	}
}

// --calendar-setup: 데스크톱 OAuth 클라이언트로 동의(PKCE·state·읽기 전용 범위·127.0.0.1 로 돌아옴) → 갱신 토큰을 0600 파일에만.
func TestCalendarSetup(t *testing.T) {
	g := &fakeGoogle{}
	chiron := &fakeChiron{}
	e := calendarEnv(t, g, chiron)
	if err := os.Remove(e.o.CalendarTokenPath); err != nil {
		t.Fatal(err)
	}
	clientFile := filepath.Join(t.TempDir(), "client_secret.json")
	if err := os.WriteFile(clientFile, []byte(`{"installed":{"client_id":"cid.apps.googleusercontent.com","client_secret":"`+googleSecret+`"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	var consent url.Values
	e.o.OpenURL = func(u string) error {
		parsed, err := url.Parse(u)
		if err != nil {
			return err
		}
		consent = parsed.Query()
		redirect := consent.Get("redirect_uri")
		go func() {
			if resp, err := http.Get(redirect + "?state=wrong&code=evil"); err == nil {
				if resp.StatusCode != http.StatusBadRequest {
					t.Errorf("wrong state answered %d", resp.StatusCode)
				}
				resp.Body.Close()
			}
			if resp, err := http.Get(redirect + "?state=" + url.QueryEscape(consent.Get("state")) + "&code=good-code"); err == nil {
				resp.Body.Close()
			}
		}()
		return nil
	}
	e.o.SetupTimeout = 10 * time.Second
	code, out, errOut := e.run(t, "--calendar-setup", "--google-client-file", clientFile)
	if code != 0 {
		t.Fatalf("exit %d\n%s\n%s", code, out, errOut)
	}
	if consent.Get("scope") != CalendarScope || consent.Get("code_challenge_method") != "S256" || consent.Get("access_type") != "offline" ||
		!strings.HasPrefix(consent.Get("redirect_uri"), "http://127.0.0.1:") || consent.Get("code_challenge") == "" {
		t.Fatalf("consent %v", consent)
	}
	if len(g.forms) != 1 || g.forms[0].Get("code") != "good-code" || g.forms[0].Get("code_verifier") == "" || g.forms[0].Get("grant_type") != "authorization_code" {
		t.Fatalf("token exchange %v", g.forms)
	}
	info, err := os.Stat(e.o.CalendarTokenPath)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("token file %v %v", info, err)
	}
	tok, err := readGoogleToken(e.o.CalendarTokenPath)
	if err != nil || tok.RefreshToken != googleRefresh || tok.ClientSecret != googleSecret {
		t.Fatalf("saved token %+v %v", tok, err)
	}
	if chiron.calCalls != 0 || len(chiron.raw) != 0 || strings.Contains(out, googleRefresh) {
		t.Fatalf("setup talked to chiron or printed the token: %d %q", chiron.calCalls, out)
	}
	// 웹 애플리케이션 유형 등 다른 클라이언트 파일은 받지 않는다.
	if err := os.WriteFile(clientFile, []byte(`{"web":{"client_id":"x","client_secret":"y"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if code, _, errOut := e.run(t, "--calendar-setup", "--google-client-file", clientFile); code != 1 || !strings.Contains(errOut, "데스크톱 앱") {
		t.Fatalf("web client: %d %q", code, errOut)
	}
}

// 슬랙 토큰 없이 캘린더만: 슬랙은 건너뛰고(슬랙·슬랙 수집 경로를 부르지 않음) 캘린더만 수집한다.
func TestCalendarOnlyWithoutSlackToken(t *testing.T) {
	page, _ := json.Marshal(map[string]any{"items": []map[string]any{gev("ev1", now.Add(24*time.Hour), att("owner@acme.example", true), att("jieun@acme.example", false))}})
	g := &fakeGoogle{events: map[string]string{"": string(page)}}
	chiron := &fakeChiron{calendar: calendarTargets(), requests: []slackpull.FetchRequest{{ID: "fA"}}}
	slack := standardSlack()
	e := calendarEnv(t, g, chiron)
	e.o.SlackAPI = slack.server(t)
	e.takeSlackToken(t)
	e.o.Getenv = func(string) string { return "" }
	code, out, errOut := e.run(t)
	if code != 0 || errOut != "" {
		t.Fatalf("exit %d\n%s\n%s", code, out, errOut)
	}
	if len(slack.methods) != 0 || len(chiron.uploads) != 0 || len(chiron.started) != 0 || len(chiron.targetQueries) != 0 {
		t.Fatalf("slack part ran: slack %v uploads %d started %v targets %v", slack.methods, len(chiron.uploads), chiron.started, chiron.targetQueries)
	}
	if len(chiron.calUploads) != 1 || len(chiron.calUploads[0].Events) != 1 || chiron.calUploads[0].Events[0].MemberID != "m1" {
		t.Fatalf("calendar uploads %+v", chiron.calUploads)
	}
	if !strings.Contains(out, "슬랙 토큰이 없어 슬랙은 건너뛰어요") || !strings.Contains(out, "1:1 일정 1건") {
		t.Fatalf("log %q", out)
	}
}

// 슬랙·캘린더·GitHub 토큰이 모두 없으면 아무것도 부르지 않고 알린다.
func TestNoTokenCallsNothing(t *testing.T) {
	g := &fakeGoogle{}
	chiron := &fakeChiron{calendar: calendarTargets(), cx: nil}
	slack := standardSlack()
	e := calendarEnv(t, g, chiron)
	e.o.SlackAPI = slack.server(t)
	e.takeSlackToken(t)
	e.o.CalendarTokenPath = filepath.Join(t.TempDir(), "none.json")
	e.o.GitHubTokenPath = filepath.Join(t.TempDir(), "none-github")
	e.o.Getenv = func(string) string { return "" }
	code, out, errOut := e.run(t)
	if code != 1 || len(chiron.auth) != 0 || len(slack.methods) != 0 || len(g.calls) != 0 || !strings.Contains(errOut, "읽을 토큰이 없어요") {
		t.Fatalf("exit %d chiron %d slack %v google %v\n%s%s", code, len(chiron.auth), slack.methods, g.calls, out, errOut)
	}
}

// 5분 확인(--check)은 슬랙 토큰이 없어도 안전하다: 요청이 있으면 슬랙을 부르지 않고 slack_auth 로 끝을 알린다.
func TestCheckWithoutSlackToken(t *testing.T) {
	slack := standardSlack()
	chiron := &fakeChiron{requests: []slackpull.FetchRequest{{ID: "fA", FetchScope: slackpull.FetchScope{All: true}}}}
	e := newEnv(t, slack.server(t), chiron.server(t))
	e.takeSlackToken(t)
	code, out, _ := e.run(t, "--check")
	if code != 1 || len(slack.methods) != 0 || len(chiron.finished) != 1 || chiron.finished[0].Error != "slack_auth" {
		t.Fatalf("exit %d slack %v finished %+v\n%s", code, slack.methods, chiron.finished, out)
	}
	e.o.Getenv = func(string) string { return "" }
	empty := &fakeChiron{}
	e2 := newEnv(t, slack.server(t), empty.server(t))
	e2.takeSlackToken(t)
	if code, _, _ := e2.run(t, "--check"); code != 0 || len(slack.methods) != 0 {
		t.Fatalf("no request: exit %d slack %v", code, slack.methods)
	}
}
