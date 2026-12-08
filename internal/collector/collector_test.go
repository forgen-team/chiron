package collector

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/forgen-team/chiron/internal/cxfeedback"
	"github.com/forgen-team/chiron/internal/slackpull"
	"github.com/forgen-team/chiron/internal/store"
)

// 실제 슬랙·chiron 은 부르지 않는다: httptest 가짜 Slack·가짜 chiron 으로만.

const slackToken = "xox" + "p-fake-slack-user-token-SECRET-1234" // xox… so the public build's token file accepts it
const chironToken = "chc_collector-token-abc"

var now = time.Date(2026, 11, 26, 12, 0, 0, 0, time.Local)

type fakeSlack struct {
	mu      sync.Mutex
	methods []string
	forms   []url.Values
	auth    []string
	answer  func(method string, form url.Values) (int, string)
}

func (f *fakeSlack) server(t *testing.T) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		method := strings.TrimPrefix(r.URL.Path, "/")
		f.mu.Lock()
		f.methods = append(f.methods, method)
		f.forms = append(f.forms, r.PostForm)
		f.auth = append(f.auth, r.Header.Get("Authorization"))
		f.mu.Unlock()
		if r.Header.Get("Cookie") != "" {
			t.Errorf("a cookie was sent to Slack")
		}
		if r.URL.RawQuery != "" {
			t.Errorf("slack query in the URL: %s", r.URL.RawQuery)
		}
		status, body := f.answer(method, r.PostForm)
		w.WriteHeader(status)
		fmt.Fprint(w, body)
	}))
	t.Cleanup(srv.Close)
	return srv.URL + "/"
}

func match(ts, chID, chName, user, text string, extra map[string]any) map[string]any {
	m := map[string]any{"ts": ts, "text": text, "user": user, "permalink": "https://acme.slack.com/archives/" + chID + "/p" + strings.ReplaceAll(ts, ".", ""),
		"channel": map[string]any{"id": chID, "name": chName, "is_im": false, "is_mpim": false}}
	for k, v := range extra {
		m[k] = v
	}
	return m
}

func stamp(hoursAgo int, n int) string {
	return fmt.Sprintf("%d.%06d", now.Add(-time.Duration(hoursAgo)*time.Hour).Unix(), n)
}

// standardSlack: users.info for U0JIEUN01, two pages of search results with
// DMs, a group DM, a bot message and someone else's message mixed in.
func standardSlack() *fakeSlack {
	return &fakeSlack{answer: func(method string, form url.Values) (int, string) {
		switch method {
		case "users.info":
			return 200, `{"ok":true,"user":{"id":"U0JIEUN01","is_bot":false,"deleted":false}}`
		case "search.messages":
			dm := match(stamp(5, 2), "C0DMFLAG1", "x", "U0JIEUN01", "is_im 표시 DM", nil)
			dm["channel"].(map[string]any)["is_im"] = true
			mpim := match(stamp(6, 3), "G0GROUP01", "지은-민수", "U0JIEUN01", "is_mpim 그룹 DM", nil)
			mpim["channel"].(map[string]any)["is_mpim"] = true
			var matches []map[string]any
			pages := `"paging":{"pages":2,"page":1}`
			if form.Get("page") == "1" {
				matches = []map[string]any{
					match(stamp(1, 1), "C0DEV0001", "dev", "U0JIEUN01", "배포 전에 체크리스트부터 볼게요", nil),
					dm, mpim,
					match(stamp(7, 4), "D0DIRECT1", "D0DIRECT1", "U0JIEUN01", "D 채널 DM", nil),
					match(stamp(8, 5), "C0DEV0001", "dev", "", "봇 알림", map[string]any{"bot_id": "B01", "subtype": "bot_message"}),
					match(stamp(9, 6), "C0DEV0001", "dev", "U0OTHER01", "다른 사람 글", nil),
				}
			} else {
				pages = `"paging":{"pages":2,"page":2}`
				matches = []map[string]any{match(stamp(30, 7), "C0OPS0001", "ops", "U0JIEUN01", "리뷰는 오늘 안에 반영할게요", nil)}
			}
			b, _ := json.Marshal(matches)
			return 200, `{"ok":true,"messages":{"matches":` + string(b) + `,` + pages + `}}`
		}
		return 200, `{"ok":false,"error":"unknown_method"}`
	}}
}

type fakeChiron struct {
	mu      sync.Mutex
	targets []slackpull.Target
	status  int
	// tooLarge answers 413 to message parts with any messages (like nginx client_max_body_size).
	tooLarge bool
	uploads  []slackpull.Upload
	raw      []string
	auth     []string
	// cx: the CX targets (nil = CX switched off, 409); cxFeedback/cxPRs record the CX uploads.
	cx         *cxfeedback.Targets
	cxFeedback []cxfeedback.FeedbackUpload
	cxPRs      []cxfeedback.PRUpload
	// people is the targets response's people (due or not); peopleParts·mentions are what came.
	people      slackpull.PeopleDue
	peopleParts []slackpull.PeopleUpload
	mentions    []slackpull.MentionsUpload
	// requests are the waiting '지금 가져오기' requests, served one by one; started·finished·targetQueries record the calls.
	requests      []slackpull.FetchRequest
	started       []string
	finished      []slackpull.FetchFinish
	targetQueries []string
	// takenByOther answers 409 to start (another check took the request).
	takenByOther bool
	// calendar: the calendar targets (nil = switched off, 409); calCalls counts every calendar call, calUploads the uploads.
	calendar   *store.CalendarTargets
	calCalls   int
	calUploads []store.CalendarUpload
	// activity: the GitHub·Jira targets (nil = nothing to read); activityQueries·actUploads record the calls.
	activity        *store.ActivityTargets
	activityQueries []string
	actUploads      []store.ActivityUpload
	// catalogUploads: the code host lists (031); catalogMissing answers 404 (a server without the route).
	catalogUploads []store.CatalogUpload
	catalogMissing bool
	// daily: the 맥 알림 summary (nil = 404, a server without it); dailyCalls counts the asks.
	daily      *store.DailySummary
	dailyCalls int
	// runs: each call's X-Chiron-Collector-Run / X-Chiron-Check-Agent ("run agent").
	runs []string
}

func (f *fakeChiron) server(t *testing.T) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.auth = append(f.auth, r.Header.Get("Authorization"))
		f.runs = append(f.runs, r.Header.Get("X-Chiron-Collector-Run")+" "+r.Header.Get("X-Chiron-Check-Agent"))
		if r.Header.Get("Cookie") != "" || len(r.Cookies()) != 0 {
			t.Errorf("the collector sent a cookie to chiron (Bearer only)")
		}
		if f.status != 0 {
			w.WriteHeader(f.status)
			return
		}
		switch r.Method + " " + r.URL.Path {
		case "GET /apps-api/chiron/v1/collect/slack/request":
			var req *slackpull.FetchRequest
			if len(f.requests) > 0 {
				req = &f.requests[0]
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"request": req})
		case "POST /apps-api/chiron/v1/collect/slack/request/start":
			var in struct{ ID string }
			_ = json.NewDecoder(r.Body).Decode(&in)
			if f.takenByOther || len(f.requests) == 0 || f.requests[0].ID != in.ID {
				w.WriteHeader(http.StatusConflict)
				return
			}
			f.started = append(f.started, in.ID)
			f.requests = f.requests[1:]
			_ = json.NewEncoder(w).Encode(map[string]any{"request": map[string]string{"id": in.ID}})
		case "POST /apps-api/chiron/v1/collect/slack/request/finish":
			var in slackpull.FetchFinish
			_ = json.NewDecoder(r.Body).Decode(&in)
			f.finished = append(f.finished, in)
			_ = json.NewEncoder(w).Encode(map[string]bool{"ok": true})
		case "GET /apps-api/chiron/v1/collect/slack/targets":
			f.targetQueries = append(f.targetQueries, r.URL.RawQuery)
			_ = json.NewEncoder(w).Encode(map[string]any{"targets": f.targets, "people": f.people})
		case "POST /apps-api/chiron/v1/collect/slack/people":
			body, _ := io.ReadAll(r.Body)
			f.raw = append(f.raw, string(body))
			var up slackpull.PeopleUpload
			_ = json.Unmarshal(body, &up)
			f.peopleParts = append(f.peopleParts, up)
			_ = json.NewEncoder(w).Encode(slackpull.PeopleReceipt{Kept: len(up.People)})
		case "POST /apps-api/chiron/v1/collect/slack/mentions":
			body, _ := io.ReadAll(r.Body)
			f.raw = append(f.raw, string(body))
			var up slackpull.MentionsUpload
			_ = json.Unmarshal(body, &up)
			f.mentions = append(f.mentions, up)
			_ = json.NewEncoder(w).Encode(slackpull.PeopleReceipt{Kept: len(up.Counts)})
		case "POST /apps-api/chiron/v1/collect/slack/messages":
			body, _ := io.ReadAll(r.Body)
			f.raw = append(f.raw, string(body))
			var up slackpull.Upload
			_ = json.Unmarshal(body, &up)
			if f.tooLarge && len(up.Messages) > 0 {
				w.WriteHeader(http.StatusRequestEntityTooLarge)
				return
			}
			if len(body) > slackpull.MaxUploadBytes {
				t.Errorf("an upload part of %d bytes", len(body))
			}
			f.uploads = append(f.uploads, up)
			_ = json.NewEncoder(w).Encode(slackpull.Receipt{PullID: "p", New: len(up.Messages)})
		case "GET /apps-api/chiron/v1/collect/calendar/targets":
			f.calCalls++
			if f.calendar == nil {
				w.WriteHeader(http.StatusConflict)
				return
			}
			_ = json.NewEncoder(w).Encode(f.calendar)
		case "POST /apps-api/chiron/v1/collect/calendar/events":
			f.calCalls++
			body, _ := io.ReadAll(r.Body)
			f.raw = append(f.raw, string(body))
			var up store.CalendarUpload
			_ = json.Unmarshal(body, &up)
			f.calUploads = append(f.calUploads, up)
			_ = json.NewEncoder(w).Encode(store.CalendarReceipt{Kept: len(up.Events)})
		case "GET /apps-api/chiron/v1/collect/cx/targets":
			if f.cx == nil {
				w.WriteHeader(http.StatusConflict)
				return
			}
			_ = json.NewEncoder(w).Encode(f.cx)
		case "POST /apps-api/chiron/v1/collect/cx/feedback":
			body, _ := io.ReadAll(r.Body)
			f.raw = append(f.raw, string(body))
			var up cxfeedback.FeedbackUpload
			_ = json.Unmarshal(body, &up)
			f.cxFeedback = append(f.cxFeedback, up)
			_ = json.NewEncoder(w).Encode(cxfeedback.Receipt{New: len(up.Messages)})
		case "POST /apps-api/chiron/v1/collect/cx/prs":
			body, _ := io.ReadAll(r.Body)
			f.raw = append(f.raw, string(body))
			var up cxfeedback.PRUpload
			_ = json.Unmarshal(body, &up)
			f.cxPRs = append(f.cxPRs, up)
			_ = json.NewEncoder(w).Encode(cxfeedback.PRReceipt{Created: len(up.PRs)})
		case "GET /apps-api/chiron/v1/collect/activity/targets":
			f.activityQueries = append(f.activityQueries, r.URL.RawQuery)
			if f.activity == nil {
				_ = json.NewEncoder(w).Encode(store.ActivityTargets{})
				return
			}
			_ = json.NewEncoder(w).Encode(f.activity)
		case "POST /apps-api/chiron/v1/collect/activity/events":
			body, _ := io.ReadAll(r.Body)
			f.raw = append(f.raw, string(body))
			var up store.ActivityUpload
			_ = json.Unmarshal(body, &up)
			f.actUploads = append(f.actUploads, up)
			_ = json.NewEncoder(w).Encode(store.ActivityReceipt{Kept: len(up.Events)})
		case "POST /apps-api/chiron/v1/collect/activity/catalog":
			if f.catalogMissing {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			body, _ := io.ReadAll(r.Body)
			f.raw = append(f.raw, string(body))
			var up store.CatalogUpload
			_ = json.Unmarshal(body, &up)
			f.catalogUploads = append(f.catalogUploads, up)
			_ = json.NewEncoder(w).Encode(store.CatalogReceipt{Owners: len(up.Owners), Repos: len(up.Repos), Accounts: len(up.Accounts)})
		case "GET /apps-api/chiron/v1/collect/daily-summary":
			f.dailyCalls++
			if f.daily == nil {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			_ = json.NewEncoder(w).Encode(f.daily)
		default:
			t.Errorf("unexpected chiron call %s %s", r.Method, r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(srv.Close)
	return srv.URL + "/apps-api/chiron"
}

type env struct {
	o       Options
	cfgPath string
	// The Slack token of the test: -tags slackmcp puts it in a Slack MCP config at slackPath
	// (slackmcp_test.go), the public build in a token file passed as slackArgs (slackmcp_off_test.go).
	slackPath      string
	slackFileBytes []byte
	slackArgs      []string
}

func newEnv(t *testing.T, slackAPI, target string) env {
	t.Helper()
	dir := t.TempDir()
	e := env{cfgPath: filepath.Join(dir, "Chiron", "collector.json")}
	if err := SaveConfig(e.cfgPath, Config{Target: target, Token: chironToken}); err != nil {
		t.Fatal(err)
	}
	e.o = Options{ConfigPath: e.cfgPath, Home: dir, Exe: "/usr/local/bin/chiron", SlackAPI: slackAPI, Now: func() time.Time { return now }}
	e.giveSlackToken(t, dir)
	return e
}

func (e env) run(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	var out, errOut bytes.Buffer
	code := run(e.o, append(append([]string{"slack"}, args...), e.slackArgs...), strings.NewReader(""), &out, &errOut)
	return code, out.String(), errOut.String()
}

// 한 번 수집: 허용 메서드만, 토큰은 슬랙 호출의 Authorization 헤더에만, DM·그룹 DM·봇·다른 사람 글은 코드로 버린다.
func TestCollectOnce(t *testing.T) {
	slack, chiron := standardSlack(), &fakeChiron{targets: []slackpull.Target{{MemberID: "m1", SlackUser: "U0JIEUN01", Since: "2026-11-19"}}}
	e := newEnv(t, slack.server(t), chiron.server(t))
	code, out, errOut := e.run(t)
	if code != 0 {
		t.Fatalf("exit %d\n%s\n%s", code, out, errOut)
	}
	for _, m := range slack.methods {
		if !allowedMethods[m] {
			t.Errorf("called slack method %s", m)
		}
	}
	if strings.Join(slack.methods, ",") != "users.info,search.messages,search.messages" {
		t.Fatalf("slack calls %v", slack.methods)
	}
	for _, a := range slack.auth {
		if a != "Bearer "+slackToken {
			t.Fatalf("slack auth header %q", a)
		}
	}
	if q := slack.forms[1].Get("query"); q != "from:<@U0JIEUN01> after:2026-11-18" || slack.forms[1].Get("sort") != "timestamp" {
		t.Fatalf("search form %v", slack.forms[1])
	}
	if len(chiron.uploads) != 1 {
		t.Fatalf("uploads %v", chiron.uploads)
	}
	up := chiron.uploads[0]
	var texts []string
	for _, m := range up.Messages {
		texts = append(texts, m.Text)
	}
	if up.MemberID != "m1" || up.Error != "" || strings.Join(texts, "|") != "배포 전에 체크리스트부터 볼게요|리뷰는 오늘 안에 반영할게요" || up.Messages[1].ChannelID != "C0OPS0001" ||
		up.Messages[1].ChannelName != "ops" || up.Messages[0].User != "U0JIEUN01" || up.Messages[0].IsIM || up.Messages[0].IsMPIM {
		t.Fatalf("upload %+v", up)
	}
	for _, a := range chiron.auth {
		if a != "Bearer "+chironToken {
			t.Fatalf("chiron auth header %q", a)
		}
	}
	for name, text := range map[string]string{"stdout": out, "stderr": errOut, "upload": strings.Join(chiron.raw, "\n"), "chiron auth": strings.Join(chiron.auth, " ")} {
		if strings.Contains(text, slackToken) {
			t.Errorf("the Slack token leaked into %s", name)
		}
	}
	if strings.Contains(out, "체크리스트") || !strings.Contains(out, "대상 1명, 올린 메시지 2건, 못 읽은 팀원 0명") {
		t.Fatalf("log line %q", out)
	}
	if e.slackPath != "" { // -tags slackmcp: the Slack MCP config is only read
		if got, _ := os.ReadFile(e.slackPath); !bytes.Equal(got, e.slackFileBytes) {
			t.Fatal("the Slack token file changed")
		}
		if entries, _ := os.ReadDir(filepath.Dir(e.slackPath)); len(entries) != 1 {
			t.Fatalf("files next to the Slack token: %v", entries)
		}
	}
	if b, _ := os.ReadFile(e.cfgPath); strings.Contains(string(b), slackToken) {
		t.Fatal("the Slack token was stored in collector.json")
	}
}

// 대상은 슬랙 사용자 ID 만(보안 검토 M1): 이름 대상은 슬랙을 부르지 않고 collector_error 로 올린다.
func TestCollectNeedsUserID(t *testing.T) {
	slack := standardSlack()
	chiron := &fakeChiron{targets: []slackpull.Target{{MemberID: "m1", SlackUser: "@jieun", Since: "2026-11-19"}, {MemberID: "m2", SlackUser: "홍 길동", Since: "2026-11-19"}}}
	e := newEnv(t, slack.server(t), chiron.server(t))
	if code, _, _ := e.run(t); code != 1 {
		t.Fatalf("exit %d, want 1 (members not read)", code)
	}
	if len(slack.methods) != 0 || len(chiron.uploads) != 2 || chiron.uploads[0].Error != "collector_error" || chiron.uploads[1].Error != "collector_error" {
		t.Fatalf("slack %v uploads %+v", slack.methods, chiron.uploads)
	}
	if keep(Match{User: "U0JIEUN01"}, "") {
		t.Fatal("keep without a user id")
	}
}

// 리다이렉트는 따라가지 않는다(보안 검토 L1): https → http 로 Bearer 가 다시 나가지 않게, 3xx 는 오류.
func TestNoRedirects(t *testing.T) {
	var hit int
	sink := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hit++ }))
	t.Cleanup(sink.Close)
	redirect := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, sink.URL+r.URL.Path, http.StatusTemporaryRedirect)
	}))
	t.Cleanup(redirect.Close)
	s := &Slack{Base: redirect.URL + "/", token: slackToken}
	if _, err := s.UserInfo(context.Background(), "U0JIEUN01"); codeOf(err) != "slack_error" {
		t.Fatalf("slack redirect: %v", err)
	}
	c := &Chiron{Target: redirect.URL, token: chironToken}
	if _, _, err := c.Targets(context.Background(), ""); err == nil || !strings.Contains(err.Error(), "리다이렉트") {
		t.Fatalf("chiron redirect: %v", err)
	}
	if hit != 0 {
		t.Fatalf("a redirect was followed %d times", hit)
	}
}

// 설정 파일·폴더 권한(보안 검토 L4): 예전 파일이 0644, 폴더가 0755 여도 저장하면 0600·0700.
func TestSaveConfigTightensPermissions(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "Chiron")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "collector.json")
	if err := os.WriteFile(path, []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path+".tmp", []byte("stale"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := SaveConfig(path, Config{Target: "https://witems.example.com/apps-api/chiron", Token: chironToken}); err != nil {
		t.Fatal(err)
	}
	fst, _ := os.Stat(path)
	dst, _ := os.Stat(dir)
	if fst.Mode().Perm() != 0o600 || dst.Mode().Perm() != 0o700 {
		t.Fatalf("file %v dir %v", fst.Mode().Perm(), dst.Mode().Perm())
	}
	if _, err := os.Stat(path + ".tmp"); !os.IsNotExist(err) {
		t.Fatal("temp file left")
	}
}

// 허용 목록 밖 메서드는 네트워크에 닿기 전에 거부한다. conversations.history 는 서버가 지정한
// CX 채널(C…)을 붙였을 때만 — 채널 없이, 지정 밖 채널, DM(D…)·그룹(G…)은 거부(CX 피드백 016).
func TestSlackMethodAllowlist(t *testing.T) {
	slack := &fakeSlack{answer: func(string, url.Values) (int, string) { return 200, `{"ok":true}` }}
	s := &Slack{Base: slack.server(t), token: slackToken}
	s.AllowChannels([]string{"C0CXDESK1", "D0DIRECT1", "G0GROUP01"})
	for _, m := range []string{"chat.postMessage", "conversations.list", "conversations.members", "conversations.replies", "users.profile.get",
		"users.lookupByEmail", "files.upload", "reactions.add", "search.all", "search.files", ""} {
		var out map[string]any
		if err := s.call(context.Background(), m, url.Values{}, &out); !errors.Is(err, ErrMethodNotAllowed) {
			t.Errorf("%q: %v", m, err)
		}
	}
	for _, channel := range []string{"", "C0OTHER01", "D0DIRECT1", "G0GROUP01"} {
		var out map[string]any
		if err := s.call(context.Background(), "conversations.history", url.Values{"channel": {channel}}, &out); !errors.Is(err, ErrMethodNotAllowed) {
			t.Errorf("conversations.history %q: %v", channel, err)
		}
	}
	if len(slack.methods) != 0 {
		t.Fatalf("a refused method reached Slack: %v", slack.methods)
	}
	if _, _, err := s.History(context.Background(), "C0CXDESK1", "0", ""); err != nil || strings.Join(slack.methods, ",") != "conversations.history" {
		t.Fatalf("designated channel: %v %v", err, slack.methods)
	}
	want := []string{"auth.test", "conversations.history", "search.messages", "users.info", "users.list"}
	if len(allowedMethods) != len(want) || len(channelBound) != 1 || !channelBound["conversations.history"] {
		t.Fatalf("allowed methods %v bound %v", allowedMethods, channelBound)
	}
	for _, m := range want {
		if !allowedMethods[m] {
			t.Fatalf("allowed methods %v", allowedMethods)
		}
	}
}

// 슬랙 토큰이 거부되면 그 팀원은 오류 코드(slack_auth)만 올리고, 종료 코드 1, 토큰은 어디에도 안 나온다.
func TestSlackAuthError(t *testing.T) {
	slack := &fakeSlack{answer: func(string, url.Values) (int, string) { return 200, `{"ok":false,"error":"invalid_auth"}` }}
	chiron := &fakeChiron{targets: []slackpull.Target{{MemberID: "m1", SlackUser: "U0JIEUN01", Since: "2026-11-19"}}}
	e := newEnv(t, slack.server(t), chiron.server(t))
	code, out, errOut := e.run(t)
	if code != 1 || len(chiron.uploads) != 1 || chiron.uploads[0].Error != "slack_auth" || len(chiron.uploads[0].Messages) != 0 {
		t.Fatalf("exit %d uploads %+v", code, chiron.uploads)
	}
	if strings.Contains(out+errOut+strings.Join(chiron.raw, ""), slackToken) {
		t.Fatal("the Slack token leaked")
	}
	rate := &fakeSlack{answer: func(string, url.Values) (int, string) { return 429, `` }}
	waits := &sleeps{} // 기다렸다 다시 부르고(기본 30초 × maxRateRetries), 그래도 막히면 slack_rate_limited
	s := &Slack{Base: rate.server(t), token: slackToken, sleep: waits.sleep}
	if _, err := s.SearchMessages(context.Background(), "q", 1); codeOf(err) != "slack_rate_limited" || strings.Contains(err.Error(), slackToken) || len(waits.got) != maxRateRetries {
		t.Fatalf("429: %v", err)
	}
}

// chiron 이 수집기 토큰을 거부하면 슬랙을 부르지 않고 종료 코드 1, 꺼져 있으면 0.
func TestChironRefusesOrOff(t *testing.T) {
	for status, want := range map[int]int{http.StatusUnauthorized: 1, http.StatusConflict: 0} {
		slack, chiron := standardSlack(), &fakeChiron{status: status}
		e := newEnv(t, slack.server(t), chiron.server(t))
		code, out, errOut := e.run(t)
		if code != want || len(slack.methods) != 0 || strings.Contains(out+errOut, chironToken) {
			t.Fatalf("%d: exit %d slack %v\n%s%s", status, code, slack.methods, out, errOut)
		}
	}
}

func TestValidTarget(t *testing.T) {
	for _, ok := range []string{"https://witems.example.com/apps-api/chiron", "http://127.0.0.1:4720", "http://localhost:4720/"} {
		if _, err := ValidTarget(ok); err != nil {
			t.Errorf("%s: %v", ok, err)
		}
	}
	for _, bad := range []string{"http://witems.example.com/apps-api/chiron", "ftp://x", "https://u:p@witems.example.com", "witems.example.com", "https://witems.example.com/?a=1"} {
		if _, err := ValidTarget(bad); err == nil {
			t.Errorf("%s accepted", bad)
		}
	}
}

// --setup: 사람이 붙여 넣은 주소·토큰을 0600 파일로 저장한다(토큰을 화면에 다시 찍지 않음).
func TestSetup(t *testing.T) {
	dir := t.TempDir()
	o := Options{ConfigPath: filepath.Join(dir, "Chiron", "collector.json"), Now: time.Now}
	var out, errOut bytes.Buffer
	code := run(o, []string{"slack", "--setup"}, strings.NewReader("https://witems.example.com/apps-api/chiron/\n"+chironToken+"\n"), &out, &errOut)
	if code != 0 {
		t.Fatalf("exit %d %s", code, errOut.String())
	}
	st, err := os.Stat(o.ConfigPath)
	if err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("config %v %v", st, err)
	}
	c, err := LoadConfig(o.ConfigPath)
	if err != nil || c.Target != "https://witems.example.com/apps-api/chiron" || c.Token != chironToken {
		t.Fatalf("config %+v %v", c, err)
	}
	if strings.Contains(out.String(), chironToken) {
		t.Fatal("setup printed the token")
	}
	code = run(o, []string{"slack", "--setup"}, strings.NewReader("https://witems.example.com\nnot-a-token\n"), &out, &errOut)
	if code != 1 {
		t.Fatal("a bad token was accepted")
	}
}

// --install-agent / --uninstall-agent: 1시간마다 `chiron collect slack` 을 부르는 launchd 작업.
func TestAgent(t *testing.T) {
	var calls []string
	old := launchctl
	launchctl = func(args ...string) error { calls = append(calls, strings.Join(args, " ")); return nil }
	t.Cleanup(func() { launchctl = old })
	e := newEnv(t, "", "https://witems.example.com/apps-api/chiron")
	if code, _, errOut := e.run(t, "--install-agent"); code != 0 {
		t.Fatalf("install: %s", errOut)
	}
	plist, err := os.ReadFile(agentPath(e.o.Home))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"<string>io.github.forgen-team.chiron.collect</string>", "<string>/usr/local/bin/chiron</string>", "<string>collect</string>",
		"<string>slack</string>", "<integer>3600</integer>", "collector.log"} {
		if !strings.Contains(string(plist), want) {
			t.Errorf("plist lacks %s:\n%s", want, plist)
		}
	}
	if strings.Contains(string(plist), chironToken) || strings.Contains(string(plist), slackToken) {
		t.Fatal("a token in the plist")
	}
	check, err := os.ReadFile(checkAgentPath(e.o.Home))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"<string>io.github.forgen-team.chiron.collect.check</string>", "<string>--check</string>", "<integer>300</integer>", "collector.log"} {
		if !strings.Contains(string(check), want) {
			t.Errorf("check plist lacks %s:\n%s", want, check)
		}
	}
	if strings.Contains(string(check), chironToken) || strings.Contains(string(check), slackToken) {
		t.Fatal("a token in the check plist")
	}
	if len(calls) != 4 || !strings.HasPrefix(calls[1], "bootstrap gui/") || !strings.HasPrefix(calls[3], "bootstrap gui/") {
		t.Fatalf("launchctl %v", calls)
	}
	if code, _, _ := e.run(t, "--uninstall-agent"); code != 0 {
		t.Fatal("uninstall failed")
	}
	for _, p := range []string{agentPath(e.o.Home), checkAgentPath(e.o.Home)} {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Fatalf("plist left after uninstall: %s", p)
		}
	}
}

func TestUsage(t *testing.T) {
	var out, errOut bytes.Buffer
	if code := run(Options{}, []string{"jira"}, nil, &out, &errOut); code != 2 || !strings.Contains(errOut.String(), "chiron collect slack") {
		t.Fatalf("exit %d %s", code, errOut.String())
	}
}

// --help is a request, not a mistake: the usage and exit code 0 (a wrong subcommand stays 2).
func TestHelpExitsZero(t *testing.T) {
	var out, errOut bytes.Buffer
	if code := run(Options{}, []string{"slack", "--help"}, nil, &out, &errOut); code != 0 || !strings.Contains(errOut.String(), "chiron collect slack") {
		t.Fatalf("exit %d %s", code, errOut.String())
	}
}

// --help 가 슬랙 사용자 토큰 만드는 법(앱 만들기 → User Token Scopes → 설치 → 복사)을 말한다 — oss-r6 X1.
func TestHelpExplainsMakingTheSlackToken(t *testing.T) {
	var out, errOut bytes.Buffer
	if code := run(Options{}, []string{"slack", "--help"}, nil, &out, &errOut); code != 0 {
		t.Fatalf("exit %d", code)
	}
	for _, want := range []string{"api.slack.com/apps", "User Token Scopes", "search:read", "users:read", "User OAuth Token", "xoxp-"} {
		if !strings.Contains(errOut.String(), want) {
			t.Errorf("--help is missing %q:\n%s", want, errOut.String())
		}
	}
}

func bigText(n int) string { return strings.Repeat("가", n) } // 3 bytes per rune in JSON

// 본문 조각(witems nginx 1m): 직렬화 900KB 이하로 나누고 순서·내용을 그대로 둔다.
func TestSplitParts(t *testing.T) {
	var msgs []slackpull.Incoming
	for i := range 200 {
		msgs = append(msgs, slackpull.Incoming{TS: fmt.Sprintf("1764000000.%06d", i), User: "U0JIEUN01", ChannelID: "C0DEV0001", ChannelName: "dev",
			Text: bigText(3900), Permalink: "https://acme.slack.com/archives/C0DEV0001/p1"})
	}
	base := slackpull.Upload{RunID: "c1", MemberID: "m1"}
	parts, err := splitParts(base, msgs, slackpull.CollectorPartBytes)
	if err != nil || len(parts) < 3 {
		t.Fatalf("parts %d %v", len(parts), err)
	}
	var all []slackpull.Incoming
	for _, p := range parts {
		p.More, p.PullID = true, strings.Repeat("0", 26)
		b, _ := json.Marshal(p)
		if len(b) > slackpull.CollectorPartBytes {
			t.Fatalf("a part of %d bytes", len(b))
		}
		all = append(all, p.Messages...)
	}
	if len(all) != 200 || all[0].TS != msgs[0].TS || all[199].TS != msgs[199].TS {
		t.Fatalf("messages lost or reordered: %d", len(all))
	}
	if one, _ := splitParts(base, msgs[:1], slackpull.CollectorPartBytes); len(one) != 1 {
		t.Fatal("a small upload was split")
	}
	if _, err := splitParts(base, msgs[:1], 1000); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("a message larger than a part: %v", err)
	}
}

// 큰 수집은 같은 runId 로 여러 조각: 첫 조각은 pullId 없이, 다음 조각은 받은 pullId 로, 마지막만 more=false.
func TestCollectUploadsInParts(t *testing.T) {
	slack := &fakeSlack{answer: func(method string, form url.Values) (int, string) {
		if method == "users.info" {
			return 200, `{"ok":true,"user":{"id":"U0JIEUN01"}}`
		}
		var matches []map[string]any
		for i := range 100 {
			matches = append(matches, match(stamp(1, i+100*map[string]int{"1": 0, "2": 1}[form.Get("page")]), "C0DEV0001", "dev", "U0JIEUN01", bigText(3900), nil))
		}
		b, _ := json.Marshal(matches)
		return 200, `{"ok":true,"messages":{"matches":` + string(b) + `,"paging":{"pages":2}}}`
	}}
	chiron := &fakeChiron{targets: []slackpull.Target{{MemberID: "m1", SlackUser: "U0JIEUN01", Since: "2026-11-19"}}}
	e := newEnv(t, slack.server(t), chiron.server(t))
	if code, out, errOut := e.run(t); code != 0 {
		t.Fatalf("exit %d %s %s", code, out, errOut)
	}
	n := len(chiron.uploads)
	if n < 3 {
		t.Fatalf("%d parts", n)
	}
	total := 0
	for i, up := range chiron.uploads {
		total += len(up.Messages)
		wantPull := map[bool]string{true: "", false: "p"}[i == 0]
		if up.RunID != chiron.uploads[0].RunID || up.PullID != wantPull || up.More != (i < n-1) {
			t.Fatalf("part %d: run %q pull %q more %v", i, up.RunID, up.PullID, up.More)
		}
	}
	if total != slackpull.MaxMessages {
		t.Fatalf("uploaded %d messages", total)
	}
}

// 413(nginx·서버 본문 상한)을 받으면 그 팀원은 payload_too_large 로 기록하고 종료 코드 1.
func TestUploadTooLargeRecorded(t *testing.T) {
	slack, chiron := standardSlack(), &fakeChiron{tooLarge: true, targets: []slackpull.Target{{MemberID: "m1", SlackUser: "U0JIEUN01", Since: "2026-11-19"}}}
	e := newEnv(t, slack.server(t), chiron.server(t))
	if code, _, _ := e.run(t); code != 1 {
		t.Fatalf("exit %d", code)
	}
	if len(chiron.uploads) != 1 || chiron.uploads[0].Error != "payload_too_large" || chiron.uploads[0].PullID != "" {
		t.Fatalf("uploads %+v", chiron.uploads)
	}
}
