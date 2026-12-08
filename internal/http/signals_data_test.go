package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/forgen-team/chiron/internal/http/handlers"
	"github.com/forgen-team/chiron/internal/i18n"
	"github.com/forgen-team/chiron/internal/store"
	"github.com/forgen-team/chiron/migrations"
)

func dataRouter(t *testing.T) http.Handler {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "chiron.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Migrate(context.Background(), migrations.Files); err != nil {
		t.Fatal(err)
	}
	return NewRouter(RouterDependencies{Store: st, Team: st,
		Data: &DataDependencies{Signals: st, Data: st, Migrations: migrations.Files}})
}

func rawCall(t *testing.T, h http.Handler, target string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, target, nil)
	req.Host = "127.0.0.1:4720"
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestTodayAndSignalActions(t *testing.T) {
	h := dataRouter(t)
	_, m := call(t, h, http.MethodPost, "/v1/members", `{"displayName":"민수","startedWithAt":"2020-01-01","principlesAck":true}`)
	id := m["id"].(string)
	rec, today := call(t, h, http.MethodGet, "/v1/today", "")
	sigs, _ := today["signals"].([]any)
	if rec.Code != http.StatusOK || len(sigs) != 1 {
		t.Fatalf("today %d %v", rec.Code, today)
	}
	sig := sigs[0].(map[string]any)
	if sig["rule"] != "no_meeting" || sig["memberName"] != "민수" || sig["memberId"] != id {
		t.Fatalf("signal %v", sig)
	}
	sid := sig["id"].(string)
	// 이번엔 넘기기는 이유 없이 바로 된다(되돌리기 토스트로 reopen).
	if rec, body := call(t, h, http.MethodPost, "/v1/signals/"+sid+"/dismiss", `{}`); rec.Code != http.StatusOK || body["state"] != "dismissed" {
		t.Fatalf("dismiss without reason %d %v", rec.Code, body)
	}
	if rec, body := call(t, h, http.MethodPost, "/v1/signals/"+sid+"/reopen", `{}`); rec.Code != http.StatusOK || body["state"] != "open" {
		t.Fatalf("reopen %d %v", rec.Code, body)
	}
	if rec, _ := call(t, h, http.MethodPost, "/v1/signals/"+sid+"/explode", `{}`); rec.Code != http.StatusNotFound {
		t.Fatalf("unknown action %d", rec.Code)
	}
	if rec, body := call(t, h, http.MethodPost, "/v1/signals/"+sid+"/dismiss", `{"reason":"이번 주 면담 잡음"}`); rec.Code != http.StatusOK || body["state"] != "dismissed" {
		t.Fatalf("dismiss %d %v", rec.Code, body)
	}
	if _, today := call(t, h, http.MethodGet, "/v1/today", ""); len(today["signals"].([]any)) != 0 {
		t.Fatalf("dismissed still on home: %v", today)
	}
	if rec, _ := call(t, h, http.MethodPost, "/v1/signals/missing/snooze", `{}`); rec.Code != http.StatusNotFound {
		t.Fatalf("missing signal %d", rec.Code)
	}
}

func TestExportDownloads(t *testing.T) {
	t.Setenv(i18n.EnvLang, "ko") // compares the Korean screen text (English: lang_test.go)
	h := dataRouter(t)
	_, m := call(t, h, http.MethodPost, "/v1/members", `{"displayName":"지은","principlesAck":true}`)
	id := m["id"].(string)
	for _, tc := range []struct{ target, ctype, ext string }{
		{"/v1/export?format=json", "application/json", ".json"},
		{"/v1/export?format=md&member=" + id, "text/markdown", ".md"},
		{"/v1/export?format=json&member=" + id, "application/json", ".json"},
	} {
		rec := rawCall(t, h, tc.target)
		disp := rec.Header().Get("Content-Disposition")
		if rec.Code != http.StatusOK || !strings.HasPrefix(rec.Header().Get("Content-Type"), tc.ctype) ||
			!strings.HasPrefix(disp, "attachment;") || !strings.Contains(disp, tc.ext) {
			t.Fatalf("%s: %d %v", tc.target, rec.Code, rec.Header())
		}
		if !strings.Contains(rec.Body.String(), "평문") {
			t.Fatalf("%s: no O3 warning", tc.target)
		}
	}
	var ex map[string]any
	if err := json.Unmarshal(rawCall(t, h, "/v1/export").Body.Bytes(), &ex); err != nil || ex["warning"] != store.ExportWarning() {
		t.Fatalf("default export %v", err)
	}
	if rec := rawCall(t, h, "/v1/export?format=csv"); rec.Code != http.StatusBadRequest {
		t.Fatalf("csv %d", rec.Code)
	}
	if rec := rawCall(t, h, "/v1/export?format=md&member=missing"); rec.Code != http.StatusNotFound {
		t.Fatalf("missing member %d", rec.Code)
	}
}

func TestRetentionAndReset(t *testing.T) {
	h := dataRouter(t)
	if rec, ret := call(t, h, http.MethodGet, "/v1/data/retention", ""); rec.Code != http.StatusOK || ret["rawNote"] != "keep" {
		t.Fatalf("retention %d %v", rec.Code, ret)
	}
	if rec, ret := call(t, h, http.MethodPatch, "/v1/data/retention", `{"rawNote":"purge_90d"}`); rec.Code != http.StatusOK || ret["rawNote"] != "purge_90d" {
		t.Fatalf("set retention %d %v", rec.Code, ret)
	}
	if rec, _ := call(t, h, http.MethodPatch, "/v1/data/retention", `{"rawNote":"forever"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad policy %d", rec.Code)
	}
	// The typed word is the screen's business; the server takes only the fixed token.
	for _, wrong := range []string{"yes", "delete everything", "reset_all", ""} {
		call(t, h, http.MethodPost, "/v1/members", `{"displayName":"지은","principlesAck":true}`)
		if rec, _ := call(t, h, http.MethodPost, "/v1/data/reset", `{"confirm":"`+wrong+`"}`); rec.Code != http.StatusBadRequest {
			t.Fatalf("reset with %q: %d", wrong, rec.Code)
		}
	}
	for _, confirm := range []string{handlers.ResetConfirm, handlers.ResetConfirmLegacy} {
		call(t, h, http.MethodPost, "/v1/members", `{"displayName":"지은","principlesAck":true}`)
		if rec, _ := call(t, h, http.MethodPost, "/v1/data/reset", `{"confirm":"`+confirm+`"}`); rec.Code != http.StatusNoContent {
			t.Fatalf("reset with %q: %d", confirm, rec.Code)
		}
		if _, list := call(t, h, http.MethodGet, "/v1/members", ""); len(list["members"].([]any)) != 0 {
			t.Fatalf("members after reset with %q: %v", confirm, list)
		}
	}
	// The old screens' word (한 판 호환) is still the Korean phrase, whatever the server language.
	if handlers.ResetConfirm != "RESET_ALL" || handlers.ResetConfirmLegacy != "전체 삭제" {
		t.Fatalf("confirm tokens %q %q", handlers.ResetConfirm, handlers.ResetConfirmLegacy)
	}
}

// 요즘 변화: 슬랙 글이 없으면 none·빈 목록(200), 없는 팀원은 404.
func TestMemberDrift(t *testing.T) {
	h := dataRouter(t)
	_, m := call(t, h, http.MethodPost, "/v1/members", `{"displayName":"민수","startedWithAt":"2020-01-01","principlesAck":true}`)
	id := m["id"].(string)
	rec, d := call(t, h, http.MethodGet, "/v1/members/"+id+"/drift", "")
	if rec.Code != http.StatusOK || d["state"] != "none" {
		t.Fatalf("drift %d %v", rec.Code, d)
	}
	if changes, ok := d["changes"].([]any); !ok || len(changes) != 0 {
		t.Fatalf("changes %v", d["changes"])
	}
	if rec, _ := call(t, h, http.MethodGet, "/v1/members/nobody/drift", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("unknown member %d", rec.Code)
	}
}
