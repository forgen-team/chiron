package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/forgen-team/chiron/internal/store"
	"github.com/forgen-team/chiron/migrations"
)

// 맥 알림: 기본 꺼짐 → 요약은 '보낼 것 없음(off)'. 켜면 챙길 사람·오늘 1:1·바뀐 약속의 수만 오고 이름은 없다.
// 수집기 토큰 없이는 401, 꺼짐 → 켬 → 끔이 연결 화면 API 로 저장된다.
func TestNotifyDailySummary(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "chiron.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Migrate(context.Background(), migrations.Files); err != nil {
		t.Fatal(err)
	}
	h := NewRouter(RouterDependencies{Store: st, Team: st, Promises: &PromiseDependencies{Store: st}, Notify: &NotifyDependencies{Store: st, Tokens: st}})
	token, _, err := st.CreateCollectorToken(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	const summary = "/v1/collect/daily-summary"

	if rec, body := collect(t, h, http.MethodGet, summary, "", ""); rec.Code != http.StatusUnauthorized || errorCode(body) != "COLLECTOR_TOKEN" {
		t.Fatalf("no token: %d %v", rec.Code, body)
	}
	if rec, body := collect(t, h, http.MethodGet, summary, token+"x", ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("wrong token: %d %v", rec.Code, body)
	}

	if rec, v := call(t, h, http.MethodGet, "/v1/notify/settings", ""); rec.Code != http.StatusOK || v["dailySummary"] != false {
		t.Fatalf("default %d %v", rec.Code, v)
	}
	_, m := call(t, h, http.MethodPost, "/v1/members", `{"displayName":"지은","principlesAck":true}`)
	if rec, _ := call(t, h, http.MethodPost, "/v1/members/"+m["id"].(string)+"/promises", `{"owner":"member","text":"리뷰 주기 공유","dueOn":"2000-01-03"}`); rec.Code != http.StatusCreated {
		t.Fatalf("promise %d", rec.Code)
	}
	rec, v := collect(t, h, http.MethodGet, summary, token, "")
	if rec.Code != http.StatusOK || v["send"] != false || v["reason"] != "off" || rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("off %d %v", rec.Code, v)
	}

	if rec, v := call(t, h, http.MethodPut, "/v1/notify/settings", `{"dailySummary":true}`); rec.Code != http.StatusOK || v["dailySummary"] != true {
		t.Fatalf("turn on %d %v", rec.Code, v)
	}
	rec, v = collect(t, h, http.MethodGet, summary, token, "")
	if rec.Code != http.StatusOK || v["send"] != true || v["care"].(float64) != 1 || v["oneOnOnes"].(float64) != 0 || v["promises"].(float64) != 0 || v["date"] == "" {
		t.Fatalf("on %d %v", rec.Code, v)
	}
	if b, _ := json.Marshal(v); strings.Contains(string(b), "지은") || strings.Contains(string(b), "리뷰") {
		t.Fatalf("the summary carries text: %s", b)
	}

	if rec, v := call(t, h, http.MethodPut, "/v1/notify/settings", `{"dailySummary":false}`); rec.Code != http.StatusOK || v["dailySummary"] != false {
		t.Fatalf("turn off %d %v", rec.Code, v)
	}
	if _, v := collect(t, h, http.MethodGet, summary, token, ""); v["send"] != false || v["reason"] != "off" {
		t.Fatalf("off again %v", v)
	}
	if rec, _ := call(t, h, http.MethodPut, "/v1/notify/settings", `{"dailySummary":true,"extra":1}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("unknown field %d", rec.Code)
	}
}

// 켜져 있어도 세 수가 모두 0 이면 보낼 것 없음(empty) — 빈 알림은 띄우지 않는다.
func TestNotifyDailySummaryEmpty(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "chiron.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Migrate(context.Background(), migrations.Files); err != nil {
		t.Fatal(err)
	}
	if _, err := st.SetNotifySettings(context.Background(), store.NotifySettings{DailySummary: true}); err != nil {
		t.Fatal(err)
	}
	d, err := st.DailySummary(context.Background())
	if err != nil || d.Send || d.Reason != store.DailySummaryEmpty || d.Date == "" {
		t.Fatalf("%+v %v", d, err)
	}
}
