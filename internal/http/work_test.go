package httpapi

import (
	"context"
	"fmt"
	"net/http"
	"path/filepath"
	"testing"

	"github.com/forgen-team/chiron/internal/i18n"
	"github.com/forgen-team/chiron/internal/store"
	"github.com/forgen-team/chiron/migrations"
)

func workRouter(t *testing.T) http.Handler {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "chiron.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Migrate(context.Background(), migrations.Files); err != nil {
		t.Fatal(err)
	}
	return NewRouter(RouterDependencies{Store: st, Team: st, Work: st})
}

func mustCreate(t *testing.T, h http.Handler, target, body string) map[string]any {
	t.Helper()
	rec, out := call(t, h, http.MethodPost, target, body)
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST %s: %d %v", target, rec.Code, out)
	}
	return out
}

func TestWorkAPISimulateAndFix(t *testing.T) {
	t.Setenv(i18n.EnvLang, "ko") // compares the Korean screen text (English: lang_test.go)
	h := workRouter(t)
	a := mustCreate(t, h, "/v1/members", `{"displayName":"민수","principlesAck":true,"jobFamily":"dev"}`)["id"].(string)
	b := mustCreate(t, h, "/v1/members", `{"displayName":"하늘","principlesAck":true,"jobFamily":"dev"}`)["id"].(string)
	typ := mustCreate(t, h, "/v1/work/types", `{"label":"백엔드 기능"}`)["key"].(string)
	mustCreate(t, h, "/v1/work/items", fmt.Sprintf(`{"memberId":%q,"typeKey":%q,"title":"끝난 일","estimateHours":8,"status":"done","actualHours":10}`, a, typ))

	if rec, out := call(t, h, http.MethodPost, "/v1/work/items", fmt.Sprintf(`{"memberId":%q,"typeKey":%q,"title":"x","estimateHours":8,"status":"done"}`, a, typ)); rec.Code != http.StatusBadRequest || errorCode(out) != "BAD_REQUEST" {
		t.Fatalf("done without actual hours: %d %v", rec.Code, out)
	}

	body := fmt.Sprintf(`{"title":"결제 웹훅 재시도","typeKey":%q,"estimateHours":12,"start":"2026-12-01","candidates":[%q,%q],"seed":42}`, typ, b, a)
	rec, plan := call(t, h, http.MethodPost, "/v1/work/simulate", body)
	if rec.Code != http.StatusOK {
		t.Fatalf("simulate %d %v", rec.Code, plan)
	}
	rows := plan["rows"].([]any)
	first, second := rows[0].(map[string]any), rows[1].(map[string]any)
	if first["name"] != "민수" || second["history"].(map[string]any)["text"] != "이력 0건(팀 평균으로 시작)" {
		t.Fatalf("rows %v", rows)
	}

	fix := body[:len(body)-1] + fmt.Sprintf(`,"assigneeId":%q}`, b)
	rec, fixed := call(t, h, http.MethodPost, "/v1/work/fix", fix)
	if rec.Code != http.StatusCreated {
		t.Fatalf("fix %d %v", rec.Code, fixed)
	}
	item := fixed["workItem"].(map[string]any)["id"].(string)
	rec, list := call(t, h, http.MethodGet, "/v1/work/forecasts?item="+item, "")
	fcs := list["forecasts"].([]any)
	if rec.Code != http.StatusOK || len(fcs) != 1 || fcs[0].(map[string]any)["p90Date"] != second["p90Date"].(string)+"T00:00:00.000Z" {
		t.Fatalf("forecasts %d %v (row %v)", rec.Code, list, second)
	}
}

func TestWorkAPIRejectsBadInput(t *testing.T) {
	h := workRouter(t)
	a := mustCreate(t, h, "/v1/members", `{"displayName":"민수","principlesAck":true,"jobFamily":"dev"}`)["id"].(string)
	tests := []struct{ name, method, target, body string }{
		{"empty type label", http.MethodPost, "/v1/work/types", `{"label":"  "}`},
		{"simulate without candidates", http.MethodPost, "/v1/work/simulate", `{"title":"x","typeKey":"none","estimateHours":3,"candidates":[]}`},
		{"unknown type", http.MethodPost, "/v1/work/simulate", fmt.Sprintf(`{"title":"x","typeKey":"none","estimateHours":3,"candidates":[%q]}`, a)},
		{"leave ends before it starts", http.MethodPost, "/v1/work/interruptions", fmt.Sprintf(`{"memberId":%q,"kind":"leave","startsOn":"2026-12-02","endsOn":"2026-12-01"}`, a)},
		{"review wait needs hours", http.MethodPost, "/v1/work/interruptions", fmt.Sprintf(`{"memberId":%q,"kind":"review_wait","startsOn":"2026-12-02"}`, a)},
		{"availability too long", http.MethodGet, "/v1/work/availability?days=90", ""},
		{"review ratio out of range", http.MethodPost, "/v1/work/members/" + a + "/reviews", `{"typeKey":"x","shownRatio":0,"memberView":"음"}`},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if rec, out := call(t, h, tc.method, tc.target, tc.body); rec.Code != http.StatusBadRequest {
				t.Fatalf("%d %v", rec.Code, out)
			}
		})
	}
}
