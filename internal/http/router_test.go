package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/forgen-team/chiron/internal/claudecli"
	"github.com/forgen-team/chiron/internal/i18n"
)

type okStore struct{}

func (okStore) Ping(context.Context) error { return nil }

type fakeClaude struct{ st claudecli.Status }

func (f fakeClaude) Status(context.Context) claudecli.Status { return f.st }

func serve(h http.Handler, method, target string, header map[string]string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, target, nil)
	for k, v := range header {
		if k == "Host" {
			req.Host = v
			continue
		}
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestHealthNamesTheService(t *testing.T) {
	h := NewRouter(RouterDependencies{Store: okStore{}})
	rec := serve(h, http.MethodGet, "/v1/health", map[string]string{"Host": "127.0.0.1:4720"})
	var body struct{ Status, Service string }
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &body) != nil || body.Service != "chiron" {
		t.Fatalf("health %d %s", rec.Code, rec.Body.String())
	}
}

func TestLocalOnly(t *testing.T) {
	h := NewRouter(RouterDependencies{Store: okStore{}})
	cases := []struct {
		name   string
		header map[string]string
		want   int
	}{
		{"loopback", map[string]string{"Host": "127.0.0.1:4720"}, http.StatusOK},
		{"localhost with loopback origin", map[string]string{"Host": "localhost:4720", "Origin": "http://localhost:5173"}, http.StatusOK},
		{"ipv6 loopback", map[string]string{"Host": "[::1]:4720"}, http.StatusOK},
		{"dns rebinding host", map[string]string{"Host": "evil.example:4720"}, http.StatusForbidden},
		{"foreign origin", map[string]string{"Host": "127.0.0.1:4720", "Origin": "https://evil.example"}, http.StatusForbidden},
		{"proxied", map[string]string{"Host": "127.0.0.1:4720", "X-Forwarded-For": "1.2.3.4"}, http.StatusForbidden},
		{"tailscale serve", map[string]string{"Host": "127.0.0.1:4720", "Tailscale-User-Login": "x"}, http.StatusForbidden},
		{"cross-site without origin (img/iframe)", map[string]string{"Host": "127.0.0.1:4720", "Sec-Fetch-Site": "cross-site"}, http.StatusForbidden},
		{"own page", map[string]string{"Host": "127.0.0.1:4720", "Sec-Fetch-Site": "same-origin"}, http.StatusOK},
		{"typed url or bookmark", map[string]string{"Host": "127.0.0.1:4720", "Sec-Fetch-Site": "none"}, http.StatusOK},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if rec := serve(h, http.MethodGet, "/v1/health", tc.header); rec.Code != tc.want {
				t.Fatalf("got %d, want %d", rec.Code, tc.want)
			}
		})
	}
}

// A link from another site may still open the screen; only the API refuses
// cross-site requests, and no page may frame the app.
func TestUIOpensFromLinksButCannotBeFramed(t *testing.T) {
	ui := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	h := NewRouter(RouterDependencies{Store: okStore{}, UI: ui})
	rec := serve(h, http.MethodGet, "/members", map[string]string{"Host": "127.0.0.1:4720", "Sec-Fetch-Site": "cross-site"})
	if rec.Code != http.StatusOK {
		t.Fatalf("screen from a cross-site link: %d", rec.Code)
	}
	if rec.Header().Get("X-Frame-Options") != "DENY" || rec.Header().Get("Content-Security-Policy") != "frame-ancestors 'none'" {
		t.Fatalf("framing headers %v", rec.Header())
	}
}

// Test harness only (LocalFrames): pages on this machine may frame the app,
// no other site may, and every other local-only check still refuses.
func TestLocalFramesForTestHarness(t *testing.T) {
	ui := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	h := NewRouter(RouterDependencies{Store: okStore{}, UI: ui, LocalFrames: true})
	rec := serve(h, http.MethodGet, "/members", map[string]string{"Host": "127.0.0.1:4720", "Sec-Fetch-Site": "same-site"})
	if rec.Code != http.StatusOK || rec.Header().Get("X-Frame-Options") != "" ||
		rec.Header().Get("Content-Security-Policy") != "frame-ancestors 'self' http://localhost:* http://127.0.0.1:*" {
		t.Fatalf("framing headers %d %v", rec.Code, rec.Header())
	}
	for _, bad := range []map[string]string{
		{"Host": "evil.example:4720"},
		{"Host": "127.0.0.1:4720", "Origin": "https://evil.example"},
		{"Host": "127.0.0.1:4720", "X-Forwarded-For": "1.2.3.4"},
		{"Host": "127.0.0.1:4720", "Sec-Fetch-Site": "cross-site"},
	} {
		if rec := serve(h, http.MethodGet, "/v1/health", bad); rec.Code != http.StatusForbidden {
			t.Errorf("%v → %d, want 403", bad, rec.Code)
		}
	}
}

func TestStatusFixSteps(t *testing.T) {
	h := NewRouter(RouterDependencies{Store: okStore{}, Claude: fakeClaude{claudecli.Status{Code: claudecli.CodeCLIMissing}}, AppVersion: "t"})
	rec := serve(h, http.MethodGet, "/v1/status", map[string]string{"Host": "127.0.0.1"})
	var body struct {
		Message    string
		Steps      []string
		AppVersion string
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || body.Message == "" || len(body.Steps) == 0 || body.AppVersion != "t" {
		t.Fatalf("status %s (%v)", rec.Body.String(), err)
	}
}

// The web follows the server language: /v1/status carries lang (i18n.Lang()).
func TestStatusLang(t *testing.T) {
	h := NewRouter(RouterDependencies{Store: okStore{}, Claude: fakeClaude{claudecli.Status{Ready: true}}, AppVersion: "t"})
	for env, want := range map[string]string{"": "en", "en": "en", "ko": "ko", "ko_KR.UTF-8": "ko"} {
		t.Setenv(i18n.EnvLang, env)
		var body struct{ Lang string }
		rec := serve(h, http.MethodGet, "/v1/status", map[string]string{"Host": "127.0.0.1"})
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || body.Lang != want {
			t.Errorf("CHIRON_LANG=%q: lang %q, want %q (%s)", env, body.Lang, want, rec.Body.String())
		}
	}
}

func TestGuardReplacesLocalOnly(t *testing.T) {
	deny := func(http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusUnauthorized) })
	}
	app := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusTeapot) })
	h := NewRouter(RouterDependencies{Store: okStore{}, Guard: deny, App: app})
	if rec := serve(h, http.MethodGet, "/v1/health", map[string]string{"Host": "witems-app-chiron:8080"}); rec.Code != http.StatusUnauthorized {
		t.Fatalf("/v1 behind the guard: %d", rec.Code)
	}
	if rec := serve(h, http.MethodGet, "/healthz", map[string]string{"Host": "witems-app-chiron:8080"}); rec.Code != http.StatusTeapot {
		t.Fatalf("/healthz is the app handler without a login: %d", rec.Code)
	}
}
