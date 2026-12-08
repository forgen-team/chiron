package httpapi

import (
	"context"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/forgen-team/chiron/internal/statetrack"
	"github.com/forgen-team/chiron/internal/store"
	"github.com/forgen-team/chiron/migrations"
)

func stateRouter(t *testing.T) http.Handler {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "chiron.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Migrate(context.Background(), migrations.Files); err != nil {
		t.Fatal(err)
	}
	return NewRouter(RouterDependencies{Store: st, Team: st, State: st})
}

func daysAgo(n int) string { return time.Now().UTC().AddDate(0, 0, -n).Format("2006-01-02") }

func TestStateCheckAPI(t *testing.T) {
	h := stateRouter(t)
	_, m := call(t, h, http.MethodPost, "/v1/members", `{"displayName":"지은","principlesAck":true}`)
	id := m["id"].(string)
	body := `{"observedAt":"` + daysAgo(2) + `","sourceKind":"observation","checks":[
		{"axisKey":"st_stress","level":4,"basisNote":"장애 당번 겹침","basisMode":"said"},
		{"axisKey":"st_energy","level":null,"basisNote":"잘 모르겠다고 함","basisMode":"said"}]}`
	rec, out := call(t, h, http.MethodPost, "/v1/members/"+id+"/state/checks", body)
	if rec.Code != http.StatusCreated || len(out["checks"].([]any)) != 2 {
		t.Fatalf("create %d %v", rec.Code, out)
	}
	first := out["checks"].([]any)[0].(map[string]any)["id"].(string)
	noNote := `{"observedAt":"` + daysAgo(0) + `","sourceKind":"manual","checks":[{"axisKey":"st_stress","level":3,"basisNote":"","basisMode":"did"}]}`
	if rec, _ := call(t, h, http.MethodPost, "/v1/members/"+id+"/state/checks", noNote); rec.Code != http.StatusBadRequest {
		t.Fatalf("missing note %d, want 400", rec.Code)
	}
	future := `{"observedAt":"` + time.Now().UTC().AddDate(0, 0, 5).Format("2006-01-02") + `","sourceKind":"manual","checks":[{"axisKey":"st_stress","level":3,"basisNote":"x","basisMode":"did"}]}`
	if rec, _ := call(t, h, http.MethodPost, "/v1/members/"+id+"/state/checks", future); rec.Code != http.StatusBadRequest {
		t.Fatalf("future day %d, want 400", rec.Code)
	}
	rec, fixed := call(t, h, http.MethodPost, "/v1/state-checks/"+first+"/override", `{"level":3,"basisNote":"과장했다고 함","basisMode":"said","reason":"본인이 정정"}`)
	if rec.Code != http.StatusCreated || fixed["supersedesId"] != first {
		t.Fatalf("override %d %v", rec.Code, fixed)
	}
	_, state := call(t, h, http.MethodGet, "/v1/members/"+id+"/state", "")
	stress := state["axes"].([]any)[0].(map[string]any)
	if cur := stress["current"].(map[string]any); cur["level"] != 3.0 || cur["checkId"] != fixed["id"] {
		t.Fatalf("current stress %v", cur)
	}
	if len(state["checks"].([]any)) != 3 || state["recencyDays"] != 21.0 {
		t.Fatalf("state %v", state)
	}
	if rec, _ := call(t, h, http.MethodPatch, "/v1/state-checks/"+fixed["id"].(string), `{"excluded":true}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("exclude without reason %d, want 400", rec.Code)
	}
	if rec, _ := call(t, h, http.MethodGet, "/v1/members/"+id+"/state/timeline?weeks=5", ""); rec.Code != http.StatusBadRequest {
		t.Fatalf("weeks 5 %d, want 400", rec.Code)
	}
	if rec, tl := call(t, h, http.MethodGet, "/v1/members/"+id+"/state/timeline?weeks=4", ""); rec.Code != http.StatusOK || len(tl["series"].([]any)) != 4 {
		t.Fatalf("timeline %d %v", rec.Code, tl)
	}
}

func TestStateCandidateUnknownAndUndoAPI(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "chiron.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Migrate(context.Background(), migrations.Files); err != nil {
		t.Fatal(err)
	}
	h := NewRouter(RouterDependencies{Store: st, Team: st, State: st})
	_, m := call(t, h, http.MethodPost, "/v1/members", `{"displayName":"지은","principlesAck":true}`)
	id := m["id"].(string)
	now := time.Now().UTC().Format("2006-01-02T15:04:05.000Z")
	if _, err := st.DB().Exec(`INSERT INTO meetings (id, member_id, held_at, status, created_at, updated_at) VALUES ('m1', ?, ?, 'recorded', ?, ?)`, id, daysAgo(1), now, now); err != nil {
		t.Fatal(err)
	}
	for _, sid := range []string{"s1", "s2"} {
		if _, err := st.DB().Exec(`INSERT INTO state_candidates (id, member_id, axis_key, source_kind, source_id, quote, quote_kind, state, created_at)
			VALUES (?, ?, 'st_energy', 'meeting', 'm1', '잠을 못 잤다고 함', 'self_report', 'pending', ?)`, sid, id, now); err != nil {
			t.Fatal(err)
		}
	}
	state := func() map[string]any { _, s := call(t, h, http.MethodGet, "/v1/members/"+id+"/state", ""); return s }

	// 모름 승인: level null → 201, 체크의 level 은 null.
	rec, check := call(t, h, http.MethodPost, "/v1/state-candidates/s1/confirm", `{"level":null,"basisNote":"잘 모르겠다고 함","basisMode":"said"}`)
	if rec.Code != http.StatusCreated || check["level"] != nil || check["candidateId"] != "s1" {
		t.Fatalf("confirm unknown %d %v", rec.Code, check)
	}
	if n := len(state()["checks"].([]any)); n != 1 {
		t.Fatalf("checks after confirm %d", n)
	}
	// 범위 밖 단계는 400.
	if rec, _ := call(t, h, http.MethodPost, "/v1/state-candidates/s2/confirm", `{"level":6,"basisNote":"x","basisMode":"said"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("level 6 %d, want 400", rec.Code)
	}

	// 확정 되돌리기: 200 + 대기, 체크가 사라진다. 두 번째도 200(그대로).
	rec, cand := call(t, h, http.MethodPost, "/v1/state-candidates/s1/undo", `{}`)
	if rec.Code != http.StatusOK || cand["state"] != "pending" || cand["decidedAt"] != nil {
		t.Fatalf("undo confirmed %d %v", rec.Code, cand)
	}
	if n := len(state()["checks"].([]any)); n != 0 {
		t.Fatalf("checks after undo %d", n)
	}
	if rec, cand := call(t, h, http.MethodPost, "/v1/state-candidates/s1/undo", `{}`); rec.Code != http.StatusOK || cand["state"] != "pending" {
		t.Fatalf("undo twice %d %v", rec.Code, cand)
	}

	// 버림 되돌리기.
	if rec, _ := call(t, h, http.MethodPost, "/v1/state-candidates/s2/discard", `{}`); rec.Code != http.StatusOK {
		t.Fatalf("discard %d", rec.Code)
	}
	if rec, cand := call(t, h, http.MethodPost, "/v1/state-candidates/s2/undo", `{}`); rec.Code != http.StatusOK || cand["state"] != "pending" {
		t.Fatalf("undo discarded %d %v", rec.Code, cand)
	}
	if n := len(state()["candidates"].([]any)); n != 2 {
		t.Fatalf("pending candidates %d, want 2", n)
	}

	// 없는 id.
	if rec, _ := call(t, h, http.MethodPost, "/v1/state-candidates/nope/undo", `{}`); rec.Code != http.StatusNotFound {
		t.Fatalf("missing %d, want 404", rec.Code)
	}

	// 고친 체크는 되돌릴 수 없다(400, 체크 유지).
	_, c2 := call(t, h, http.MethodPost, "/v1/state-candidates/s2/confirm", `{"level":2,"basisNote":"잠을 못 잤다고 함","basisMode":"said"}`)
	call(t, h, http.MethodPost, "/v1/state-checks/"+c2["id"].(string)+"/override", `{"level":3,"basisNote":"정정","basisMode":"said","reason":"본인이 정정"}`)
	if rec, _ := call(t, h, http.MethodPost, "/v1/state-candidates/s2/undo", `{}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("undo fixed %d, want 400", rec.Code)
	}
	if n := len(state()["checks"].([]any)); n != 2 {
		t.Fatalf("checks after refused undo %d, want 2", n)
	}
}

func TestInterventionAPIHasNoCausalWords(t *testing.T) {
	h := stateRouter(t)
	_, m := call(t, h, http.MethodPost, "/v1/members", `{"displayName":"지은","principlesAck":true}`)
	id := m["id"].(string)
	for _, d := range []int{20, 16, 12, 8} {
		b := `{"observedAt":"` + daysAgo(d) + `","sourceKind":"observation","checks":[{"axisKey":"st_energy","level":` + map[bool]string{true: "2", false: "4"}[d > 14] + `,"basisNote":"데일리에서 봄","basisMode":"did"}]}`
		if rec, out := call(t, h, http.MethodPost, "/v1/members/"+id+"/state/checks", b); rec.Code != http.StatusCreated {
			t.Fatalf("check %d %v", rec.Code, out)
		}
	}
	rec, iv := call(t, h, http.MethodPost, "/v1/members/"+id+"/interventions", `{"kind":"reduce_load","summary":"리뷰 당번 빼기","startedOn":"`+daysAgo(14)+`"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create %d %v", rec.Code, iv)
	}
	aid := iv["id"].(string)
	rec, got := call(t, h, http.MethodGet, "/v1/interventions/"+aid, "")
	cmp := got["comparison"].(map[string]any)
	if rec.Code != http.StatusOK || len(cmp["rows"].([]any)) != 1 || cmp["notice"] != statetrack.CompareNotice() {
		t.Fatalf("detail %d %v", rec.Code, got)
	}
	rec2 := stateRawCall(t, h, "/v1/interventions/"+aid)
	if hits := statetrack.FindForbidden(rec2); len(hits) > 0 {
		t.Fatalf("intervention detail has %v", hits)
	}
	if rec, _ := call(t, h, http.MethodGet, "/v1/interventions/"+aid+"?later=10", ""); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad windows %d, want 400", rec.Code)
	}
	if rec, out := call(t, h, http.MethodPatch, "/v1/interventions/"+aid, `{"endedOn":"`+daysAgo(1)+`","reflection":"본인은 숨 돌렸다고 함"}`); rec.Code != http.StatusOK || out["endedOn"] == nil {
		t.Fatalf("end %d %v", rec.Code, out)
	}
}

func stateRawCall(t *testing.T, h http.Handler, target string) string {
	t.Helper()
	rec, _ := call(t, h, http.MethodGet, target, "")
	return rec.Body.String()
}

func TestTuningAPI(t *testing.T) {
	h := stateRouter(t)
	_, m := call(t, h, http.MethodPost, "/v1/members", `{"displayName":"지은","principlesAck":true}`)
	id := m["id"].(string)
	b := `{"observedAt":"%s","sourceKind":"observation","checks":[{"axisKey":"st_stress","level":%s,"basisNote":"리뷰 세 건 밀림","basisMode":"did"}]}`
	for _, c := range [][2]string{{daysAgo(9), "2"}, {daysAgo(2), "4"}} {
		call(t, h, http.MethodPost, "/v1/members/"+id+"/state/checks", strings.Replace(strings.Replace(b, "%s", c[0], 1), "%s", c[1], 1))
	}
	preview := func() int {
		_, out := call(t, h, http.MethodGet, "/v1/settings/signals/preview?member="+id, "")
		return len(out["signals"].([]any))
	}
	if n := preview(); n != 1 {
		t.Fatalf("보통 preview %d, want 1 (state_drop)", n)
	}
	if rec, out := call(t, h, http.MethodPost, "/v1/settings/signals/preset", `{"preset":"insensitive","reason":"알림이 잦음"}`); rec.Code != http.StatusOK || out["preset"] != "insensitive" {
		t.Fatalf("preset %d %v", rec.Code, out)
	}
	if n := preview(); n != 0 {
		t.Fatalf("둔감 preview %d, want 0", n)
	}
	if rec, _ := call(t, h, http.MethodPut, "/v1/settings/signals/rules/state_drop", `{"memberId":"`+id+`","enabled":true,"params":{"step":1,"max_gap_days":21}}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("override without reason %d, want 400", rec.Code)
	}
	if rec, _ := call(t, h, http.MethodPut, "/v1/settings/weights/feedback", `{"importance":2,"reason":"이번 분기"}`); rec.Code != http.StatusOK {
		t.Fatalf("weight %d", rec.Code)
	}
	if _, log := call(t, h, http.MethodGet, "/v1/settings/tuning-log", ""); len(log["entries"].([]any)) != 2 {
		t.Fatalf("tuning log %v", log)
	}
}
