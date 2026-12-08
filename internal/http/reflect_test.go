package httpapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/forgen-team/chiron/internal/store"
	"github.com/forgen-team/chiron/migrations"
)

func reflectRouter(t *testing.T) http.Handler {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "chiron.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Migrate(context.Background(), migrations.Files); err != nil {
		t.Fatal(err)
	}
	return NewRouter(RouterDependencies{Store: st, Team: st, State: st,
		Data: &DataDependencies{Signals: st, Data: st, Migrations: migrations.Files}})
}

// GET /v1/reflect: 네 목록과 기준값. 판단 기준 › 가설 다시 보기는 사유와 함께 바꾼다.
func TestReflectAPI(t *testing.T) {
	h := reflectRouter(t)
	_, m := call(t, h, http.MethodPost, "/v1/members", `{"displayName":"지은","principlesAck":true,"startedWithAt":"`+daysAgo(60)+`"}`)
	id := m["id"].(string)
	call(t, h, http.MethodPost, "/v1/members", `{"displayName":"가람","principlesAck":true,"startedWithAt":"`+daysAgo(3)+`"}`)

	rec, v := call(t, h, http.MethodGet, "/v1/reflect", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("reflect %d %v", rec.Code, v)
	}
	meetings := v["meetings"].([]any)
	if len(meetings) != 1 || meetings[0].(map[string]any)["memberId"] != id || meetings[0].(map[string]any)["days"] != 60.0 {
		t.Fatalf("meetings %v", meetings)
	}
	for _, k := range []string{"polarity", "polarityHeld", "hypotheses", "unrecorded"} {
		if _, ok := v[k].([]any); !ok {
			t.Errorf("%s is not a list: %v", k, v[k])
		}
	}
	if c := v["criteria"].(map[string]any); c["polarityMinEvidence"] != 4.0 || c["hypothesisDays"] != 90.0 {
		t.Fatalf("criteria %v", c)
	}

	if rec, _ := call(t, h, http.MethodPut, "/v1/settings/reflect", `{"hypothesisDays":60}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("no reason %d, want 400", rec.Code)
	}
	if rec, _ := call(t, h, http.MethodPut, "/v1/settings/reflect", `{"hypothesisDays":5,"reason":"짧게"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("out of range %d, want 400", rec.Code)
	}
	rec, out := call(t, h, http.MethodPut, "/v1/settings/reflect", `{"hypothesisDays":60,"reason":"두 달마다 보기"}`)
	if rec.Code != http.StatusOK || out["hypothesisDays"] != 60.0 {
		t.Fatalf("set %d %v", rec.Code, out)
	}
	if _, got := call(t, h, http.MethodGet, "/v1/settings/reflect", ""); got["hypothesisDays"] != 60.0 {
		t.Fatalf("get settings %v", got)
	}
	if _, v := call(t, h, http.MethodGet, "/v1/reflect", ""); v["criteria"].(map[string]any)["hypothesisDays"] != 60.0 {
		t.Fatalf("criteria after set %v", v["criteria"])
	}
}

// 돌아보기는 셸 홈(오늘 카드)에 나가지 않는다 — 팀장 자기 돌아보기라 없이 노출하지 않음.
func TestReflectNotInTodayCards(t *testing.T) {
	h := reflectRouter(t)
	call(t, h, http.MethodPost, "/v1/members", `{"displayName":"지은","principlesAck":true,"startedWithAt":"`+daysAgo(60)+`"}`)
	req := httptest.NewRequest(http.MethodGet, "/v1/today-cards", nil)
	req.Host = "127.0.0.1:4720"
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("today-cards %d", rec.Code)
	}
	if body := rec.Body.String(); strings.Contains(body, "reflect") || strings.Contains(body, "돌아보기") {
		t.Fatalf("today-cards carries the reflection: %s", body)
	}
}
