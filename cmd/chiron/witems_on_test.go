//go:build witems

package main

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/forgen-team/chiron/internal/config"
	httpapi "github.com/forgen-team/chiron/internal/http"
)

// Witems 모드도 슬랙 가져오기를 한다 — 맥 수집기가 읽어 올리고, 슬랙 API 는 더 이상 403 이 아니다.
func TestWitemsModeHasSlackPulls(t *testing.T) {
	dir := t.TempDir()
	st, err := openStore(t.Context(), filepath.Join(dir, "chiron.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	cfg := config.Config{DataDir: dir, Model: "sonnet", Witems: config.Witems{Enabled: true, AuthServiceURL: "http://auth.invalid",
		OwnerUserID: "o", Origin: "https://witems.test", GatewayURL: "http://gateway.invalid", InternalToken: "t"}}
	deps, _, _ := buildDeps(cfg, st)
	if deps.Slack == nil || deps.Slack.Flow == nil {
		t.Fatal("no Slack flow in the Witems mode")
	}
	// The real Witems guard: the collector token opens the collector path without a session, nothing else.
	token, _, err := st.CreateCollectorToken(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	guarded := httpapi.NewRouter(deps)
	for path, want := range map[string]int{"/v1/collect/slack/targets": http.StatusOK, "/v1/slack": http.StatusUnauthorized, "/v1/members": http.StatusUnauthorized} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		guarded.ServeHTTP(rec, req)
		if rec.Code != want {
			t.Errorf("Witems %s with the collector token: %d, want %d (%s)", path, rec.Code, want, rec.Body.String())
		}
	}
	deps.Guard = nil // the owner check is witems.Guard's own test; here only the routes (local-only check then)
	h := httpapi.NewRouter(deps)
	for _, rt := range []struct{ method, path, body string }{{http.MethodGet, "/v1/slack", ""}, {http.MethodPost, "/v1/slack/collector-token", ""}} {
		req := httptest.NewRequest(rt.method, rt.path, strings.NewReader(rt.body))
		req.Host = "127.0.0.1:4720"
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code == http.StatusForbidden || rec.Code == http.StatusNotFound || strings.Contains(rec.Body.String(), "SLACK_STANDALONE_ONLY") {
			t.Errorf("%s %s in Witems: %d %s", rt.method, rt.path, rec.Code, rec.Body.String())
		}
	}
}
