//go:build witems

package witems

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sync"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"

	"github.com/forgen-team/chiron/internal/http/handlers"
	"github.com/forgen-team/chiron/internal/i18n"
	"github.com/forgen-team/chiron/internal/llm"
	"github.com/forgen-team/chiron/internal/store"
)

// fakeAuth answers /v1/auth/me: token "owner" → owner-id, "other" → other-id, "down" → 500, else 401.
func fakeAuth(t *testing.T, calls *atomic.Int32) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		c, _ := r.Cookie(sessionCookie)
		switch {
		case c == nil:
			w.WriteHeader(http.StatusUnauthorized)
		case c.Value == "owner":
			_, _ = w.Write([]byte(`{"user":{"id":"owner-id"}}`))
		case c.Value == "other":
			_, _ = w.Write([]byte(`{"user":{"id":"other-id"}}`))
		case c.Value == "down":
			w.WriteHeader(http.StatusInternalServerError)
		default:
			w.WriteHeader(http.StatusUnauthorized)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func guarded(g *Guard) http.Handler {
	return g.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) }))
}

func call(h http.Handler, token, origin string) (int, string) {
	req := httptest.NewRequest(http.MethodPost, "/v1/members", nil)
	if token != "" {
		req.AddCookie(&http.Cookie{Name: sessionCookie, Value: token})
	}
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	var body struct {
		Error struct{ Code string } `json:"error"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &body)
	return rec.Code, body.Error.Code
}

func TestGuard(t *testing.T) {
	var calls atomic.Int32
	auth := fakeAuth(t, &calls)
	g := &Guard{AuthServiceURL: auth.URL, OwnerUserID: "owner-id", Origin: "https://witems.example.com"}
	h := guarded(g)
	cases := []struct {
		name, token, origin, code string
		status                    int
	}{
		{"owner", "owner", "https://witems.example.com", "", http.StatusNoContent},
		{"owner without Origin (same-origin GET-like)", "owner", "", "", http.StatusNoContent},
		{"no cookie", "", "", "UNAUTHORIZED", http.StatusUnauthorized},
		{"rejected session", "expired", "", "UNAUTHORIZED", http.StatusUnauthorized},
		{"another account", "other", "", "OWNER_ONLY", http.StatusForbidden},
		{"foreign origin", "owner", "https://evil.example", "FORBIDDEN_ORIGIN", http.StatusForbidden},
		{"auth service failing is not allowed", "down", "", "AUTH_UNAVAILABLE", http.StatusServiceUnavailable},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			status, code := call(h, tc.token, tc.origin)
			if status != tc.status || code != tc.code {
				t.Fatalf("got %d %q, want %d %q", status, code, tc.status, tc.code)
			}
		})
	}
}

func TestGuardServiceCalls(t *testing.T) {
	var calls atomic.Int32
	auth := fakeAuth(t, &calls)
	g := &Guard{AuthServiceURL: auth.URL, OwnerUserID: "owner-id", Origin: "https://witems.example.com", InternalToken: "secret"}
	h := guarded(g)
	serve := func(token, user string) int {
		req := httptest.NewRequest(http.MethodPost, "/v1/members", nil)
		req.Header.Set("X-Internal-Token", token)
		req.Header.Set("X-Internal-User-Id", user)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Code
	}
	if got := serve("secret", "owner-id"); got != http.StatusNoContent {
		t.Fatalf("owner service call: %d", got)
	}
	if got := serve("wrong", "owner-id"); got != http.StatusUnauthorized {
		t.Fatalf("wrong token: %d", got)
	}
	if got := serve("secret", "other-id"); got != http.StatusForbidden {
		t.Fatalf("another user via service call: %d", got)
	}
	if calls.Load() != 0 {
		t.Fatal("service calls must not consult the session service")
	}
	// no token configured: service calls are off even with an empty header match
	off := guarded(&Guard{AuthServiceURL: auth.URL, OwnerUserID: "owner-id", Origin: "https://witems.example.com"})
	req := httptest.NewRequest(http.MethodGet, "/v1/today", nil)
	req.Header.Set("X-Internal-User-Id", "owner-id")
	rec := httptest.NewRecorder()
	off.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("service call without a configured token: %d", rec.Code)
	}
}

func TestGuardCachesOnlySuccess(t *testing.T) {
	var calls atomic.Int32
	auth := fakeAuth(t, &calls)
	now := time.Unix(0, 0)
	g := &Guard{AuthServiceURL: auth.URL, OwnerUserID: "owner-id", Origin: "https://witems.example.com", Now: func() time.Time { return now }}
	h := guarded(g)
	call(h, "owner", "")
	call(h, "owner", "")
	if calls.Load() != 1 {
		t.Fatalf("owner session checked %d times, want 1 (cached)", calls.Load())
	}
	now = now.Add(sessionTTL + time.Second)
	call(h, "owner", "")
	if calls.Load() != 2 {
		t.Fatalf("expired cache entry not rechecked")
	}
	call(h, "expired", "")
	call(h, "expired", "")
	if calls.Load() != 3 {
		t.Fatalf("a rejected session is remembered for a moment, calls=%d", calls.Load())
	}
	now = now.Add(rejectedTTL + time.Second)
	call(h, "expired", "")
	if calls.Load() != 4 {
		t.Fatalf("a rejected session is checked again after rejectedTTL, calls=%d", calls.Load())
	}
	call(h, "down", "")
	call(h, "down", "")
	if calls.Load() != 6 {
		t.Fatalf("auth service failures must not be cached, calls=%d", calls.Load())
	}
}

func TestGuardSharesConcurrentChecks(t *testing.T) {
	var calls atomic.Int32
	release := make(chan struct{})
	auth := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		<-release
		_, _ = w.Write([]byte(`{"user":{"id":"owner-id"}}`))
	}))
	t.Cleanup(auth.Close)
	h := guarded(&Guard{AuthServiceURL: auth.URL, OwnerUserID: "owner-id", Origin: "https://witems.example.com"})
	var wg sync.WaitGroup
	for range 5 {
		wg.Add(1)
		go func() { defer wg.Done(); call(h, "owner", "") }()
	}
	time.Sleep(100 * time.Millisecond)
	close(release)
	wg.Wait()
	if calls.Load() != 1 {
		t.Fatalf("5 concurrent requests made %d auth calls, want 1", calls.Load())
	}
}

func TestGuardRedirectIsNotSignedIn(t *testing.T) {
	auth := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/login", http.StatusFound)
	}))
	t.Cleanup(auth.Close)
	h := guarded(&Guard{AuthServiceURL: auth.URL, OwnerUserID: "owner-id", Origin: "https://witems.example.com"})
	if status, code := call(h, "owner", ""); status != http.StatusUnauthorized || code != "UNAUTHORIZED" {
		t.Fatalf("got %d %q", status, code)
	}
}

func TestGuardOrigins(t *testing.T) {
	var calls atomic.Int32
	auth := fakeAuth(t, &calls)
	h := guarded(&Guard{AuthServiceURL: auth.URL, OwnerUserID: "owner-id", Origin: "https://witems.example.com, https://www.witems.example.com"})
	for origin, want := range map[string]int{
		"https://witems.example.com":      http.StatusNoContent,
		"https://WWW.witems.example.com":  http.StatusNoContent,
		"null":                   http.StatusForbidden,
		"https://witems.example.com.evil": http.StatusForbidden,
	} {
		if status, _ := call(h, "owner", origin); status != want {
			t.Errorf("Origin %q: %d, want %d", origin, status, want)
		}
	}
}

func TestAppHandler(t *testing.T) {
	files := fstest.MapFS{
		"remoteEntry.js":           {Data: []byte("export const x = 1")},
		"assets/mount-D4OSuUjC.js": {Data: []byte("m")},
		"assets/notes.txt":         {Data: []byte("t")},
		"assets/mf-manifest.json":  {Data: []byte("{}")},
		"index.html":               {Data: []byte("<html>")},
	}
	h := appHandler(files, "1.2.3")
	get := func(path string, header ...string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		for i := 0; i+1 < len(header); i += 2 {
			req.Header.Set(header[i], header[i+1])
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}

	if rec := get("/healthz"); rec.Code != http.StatusOK {
		t.Fatalf("healthz %d", rec.Code)
	}
	rec := get("/manifest.json")
	var m map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &m); err != nil || m["name"] != "chiron" || m["version"] != "1.2.3" || m["api"] != "/apps-api/chiron/" {
		t.Fatalf("manifest %v %v", m, err)
	}

	entry := get("/static/remoteEntry.js")
	if entry.Code != http.StatusOK || entry.Header().Get("Cache-Control") != Revalidate || entry.Header().Get("Content-Type") != "text/javascript; charset=utf-8" {
		t.Fatalf("remoteEntry %d %v", entry.Code, entry.Header())
	}
	if again := get("/static/remoteEntry.js", "If-None-Match", entry.Header().Get("ETag")); again.Code != http.StatusNotModified {
		t.Fatalf("conditional request got %d, want 304", again.Code)
	}
	if hashed := get("/static/assets/mount-D4OSuUjC.js"); hashed.Header().Get("Cache-Control") != "public, max-age=31536000, immutable" {
		t.Fatalf("hashed asset cache %q", hashed.Header().Get("Cache-Control"))
	}
	if named := get("/static/assets/mf-manifest.json"); named.Header().Get("Cache-Control") != Revalidate {
		t.Fatalf("a hyphenated name is not a hash: %q", named.Header().Get("Cache-Control"))
	}
	for _, p := range []string{"/static/index.html", "/static/assets/notes.txt", "/static/missing.js"} {
		if rec := get(p); rec.Code != http.StatusNotFound {
			t.Fatalf("%s: %d, want 404", p, rec.Code)
		}
	}
	// A path climbing out of /static is never served (the mux redirects to the cleaned path).
	if rec := get("/static/../app.go"); rec.Code == http.StatusOK {
		t.Fatalf("/static/../app.go served: %q", rec.Body.String())
	}
}

// The shell menu follows: four sections under "chiron", as
// basePath-relative paths (contract — no hash, query, ".." or trailing "/").
func TestManifestNav(t *testing.T) {
	manifest := Manifest()
	nav, _ := manifest["nav"].(map[string]any)
	items, _ := nav["items"].([]map[string]any)
	if nav["label"] != "chiron" || manifest["title"] != "chiron" || len(items) != 4 {
		t.Fatalf("nav %v", nav)
	}
	want := []string{"/", "/oos", "/promises", "/settings"}
	for i, item := range items {
		if href, _ := item["href"].(string); href != want[i] {
			t.Fatalf("nav.items[%d].href = %q, want %q", i, href, want[i])
		}
	}
}

// The menu words follow the server language: 이번 주·1:1·약속·연결 in a Korean
// host-mode image (CHIRON_LANG=ko), This week·1:1·Promises·Connections in English.
func TestManifestNavLang(t *testing.T) {
	for lang, want := range map[string][]string{"ko": {"이번 주", "1:1", "약속", "연결"}, "en": {"This week", "1:1", "Promises", "Connections"}} {
		t.Setenv(i18n.EnvLang, lang)
		nav, _ := Manifest()["nav"].(map[string]any)
		items, _ := nav["items"].([]map[string]any)
		for i, item := range items {
			if item["label"] != want[i] {
				t.Errorf("CHIRON_LANG=%s: nav.items[%d].label = %v, want %s", lang, i, item["label"], want[i])
			}
		}
	}
}

// The home summary card contract: the shell reads cards from
// the app API at today.endpoint, at most maxCards of them.
func TestManifestToday(t *testing.T) {
	today, _ := Manifest()["today"].(map[string]any)
	if today["endpoint"] != "/v1/today-cards" || today["maxCards"] != 2 {
		t.Fatalf("today %v", today)
	}
	// kinds 는 store.TodayCards 가 실제로 내는 종류와 같아야 한다(처리할 것 todo · 다가오는 면담 read).
	if kinds, _ := today["kinds"].([]string); !reflect.DeepEqual(kinds, []string{string(store.CardKindTodo), string(store.CardKindRead)}) {
		t.Fatalf("today.kinds %v", today["kinds"])
	}
}

// 계약 6·8절: manifest 가 Claude 사용 목적만 선언하고(도구 묶음 없음 — 슬랙은 AI 가 아니라 맥 수집기가 읽음),
// gateway 에 붙는 앱 이름(X-Witems-App 기본값)은 manifest 의 앱 id 와 같다.
func TestManifestDeclaresClaude(t *testing.T) {
	t.Setenv(i18n.EnvLang, "ko") // a Korean host-mode image
	raw, err := json.Marshal(Manifest())
	if err != nil {
		t.Fatal(err)
	}
	var m struct {
		Name string `json:"name"`
		AI   struct {
			Claude map[string]any `json:"claude"`
		} `json:"ai"`
	}
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	if len(m.AI.Claude) != 1 || m.AI.Claude["purpose"] != "근거 후보 추출·리허설" {
		t.Fatalf("ai.claude %v", m.AI.Claude)
	}
	if m.Name != llm.DefaultWitemsApp {
		t.Fatalf("manifest name %q, X-Witems-App default %q", m.Name, llm.DefaultWitemsApp)
	}
}

// 수집기 토큰은 /v1/collect/slack/targets(GET)·/messages·/people·/mentions(POST) 에서만 통한다. 다른 경로·다른 메서드는
// 토큰이 맞아도 사용자 세션이 필요하고, 수집 경로에 브라우저 Origin 이 붙으면 거부한다.
func TestGuardCollectorToken(t *testing.T) {
	var calls atomic.Int32
	auth := fakeAuth(t, &calls)
	checked := 0
	g := &Guard{AuthServiceURL: auth.URL, OwnerUserID: "owner-id", Origin: "https://witems.example.com", CollectorPaths: handlers.CollectorPaths,
		CheckCollector: func(_ context.Context, token string) (bool, error) { checked++; return token == "chc_good", nil }}
	h := guarded(g)
	serve := func(method, path, auth, origin, cookie string) int {
		req := httptest.NewRequest(method, path, nil)
		if auth != "" {
			req.Header.Set("Authorization", auth)
		}
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		if cookie != "" {
			req.AddCookie(&http.Cookie{Name: sessionCookie, Value: cookie})
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Code
	}
	if len(handlers.CollectorPaths) != 16 || handlers.CollectorPaths["/v1/collect/activity/catalog"] != http.MethodPost || handlers.CollectorPaths["/v1/collect/daily-summary"] != http.MethodGet || handlers.CollectorPaths["/v1/collect/activity/targets"] != http.MethodGet ||
		handlers.CollectorPaths["/v1/collect/activity/events"] != http.MethodPost || handlers.CollectorPaths["/v1/collect/calendar/targets"] != http.MethodGet ||
		handlers.CollectorPaths["/v1/collect/calendar/events"] != http.MethodPost || handlers.CollectorPaths["/v1/collect/slack/request"] != http.MethodGet ||
		handlers.CollectorPaths["/v1/collect/slack/request/start"] != http.MethodPost || handlers.CollectorPaths["/v1/collect/slack/request/finish"] != http.MethodPost || handlers.CollectorPaths["/v1/collect/slack/targets"] != http.MethodGet ||
		handlers.CollectorPaths["/v1/collect/slack/messages"] != http.MethodPost || handlers.CollectorPaths["/v1/collect/slack/people"] != http.MethodPost ||
		handlers.CollectorPaths["/v1/collect/slack/mentions"] != http.MethodPost || handlers.CollectorPaths["/v1/collect/cx/targets"] != http.MethodGet ||
		handlers.CollectorPaths["/v1/collect/cx/feedback"] != http.MethodPost || handlers.CollectorPaths["/v1/collect/cx/prs"] != http.MethodPost {
		t.Fatalf("collector paths %v", handlers.CollectorPaths)
	}
	cases := []struct {
		method, path, auth, origin, cookie string
		want                               int
	}{
		{http.MethodGet, "/v1/collect/slack/targets", "Bearer chc_good", "", "", http.StatusNoContent},
		{http.MethodPost, "/v1/collect/slack/messages", "Bearer chc_good", "", "", http.StatusNoContent},
		{http.MethodPost, "/v1/collect/slack/people", "Bearer chc_good", "", "", http.StatusNoContent},
		{http.MethodPost, "/v1/collect/slack/mentions", "Bearer chc_good", "", "", http.StatusNoContent},
		{http.MethodGet, "/v1/collect/slack/people", "Bearer chc_good", "", "", http.StatusUnauthorized},
		// '지금 가져오기': 수집기는 요청을 묻고·맡고·끝을 알릴 수만 있고, 요청을 만드는 것은 사용자 세션만
		{http.MethodGet, "/v1/collect/slack/request", "Bearer chc_good", "", "", http.StatusNoContent},
		{http.MethodPost, "/v1/collect/slack/request/start", "Bearer chc_good", "", "", http.StatusNoContent},
		{http.MethodPost, "/v1/collect/slack/request/finish", "Bearer chc_good", "", "", http.StatusNoContent},
		{http.MethodPost, "/v1/slack/fetch", "Bearer chc_good", "", "", http.StatusUnauthorized},
		// 사용자 화면의 슬랙 사용자 검색·추천은 수집기 토큰으로 못 읽는다
		{http.MethodGet, "/v1/slack/people", "Bearer chc_good", "", "", http.StatusUnauthorized},
		{http.MethodGet, "/v1/slack/people/suggested", "Bearer chc_good", "", "", http.StatusUnauthorized},
		{http.MethodGet, "/v1/collect/cx/targets", "Bearer chc_good", "", "", http.StatusNoContent},
		{http.MethodPost, "/v1/collect/cx/prs", "Bearer chc_good", "", "", http.StatusNoContent},
		{http.MethodGet, "/v1/collect/cx/prs", "Bearer chc_good", "", "", http.StatusUnauthorized},
		{http.MethodGet, "/v1/collect/slack/targets", "Bearer chc_bad", "", "", http.StatusUnauthorized},
		{http.MethodGet, "/v1/collect/slack/targets", "", "", "", http.StatusUnauthorized},
		{http.MethodGet, "/v1/collect/slack/targets", "Bearer chc_good", "https://witems.example.com", "", http.StatusForbidden},
		// 다른 경로·메서드: 토큰이 맞아도 세션 없으면 401, 사용자 세션이면 통과(토큰과 무관)
		{http.MethodPost, "/v1/collect/slack/targets", "Bearer chc_good", "", "", http.StatusUnauthorized},
		{http.MethodGet, "/v1/members", "Bearer chc_good", "", "", http.StatusUnauthorized},
		{http.MethodPost, "/v1/slack/collector-token", "Bearer chc_good", "", "", http.StatusUnauthorized},
		{http.MethodGet, "/v1/collect/slack/targets/", "Bearer chc_good", "", "", http.StatusUnauthorized},
		{http.MethodGet, "/v1/members", "", "", "owner", http.StatusNoContent},
	}
	for _, c := range cases {
		if got := serve(c.method, c.path, c.auth, c.origin, c.cookie); got != c.want {
			t.Errorf("%s %s auth=%q origin=%q cookie=%q: %d, want %d", c.method, c.path, c.auth, c.origin, c.cookie, got, c.want)
		}
	}
	if checked != 11 {
		t.Fatalf("collector token checked %d times, want only on the collector paths without Origin (11)", checked)
	}
}
