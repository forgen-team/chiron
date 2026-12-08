package httpapi

import (
	"context"
	"net/http"
	"path/filepath"
	"testing"

	"github.com/forgen-team/chiron/internal/store"
	"github.com/forgen-team/chiron/migrations"
)

// 이번 주 API: 기한 지난 팀원 약속 → 챙길 사람 · 내가 할 것 · 기한 지난 수, 나중에 → 빠짐 → 되돌리기 → 다시, 없는 팀원 404.
func TestWeekAPI(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "chiron.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Migrate(context.Background(), migrations.Files); err != nil {
		t.Fatal(err)
	}
	h := NewRouter(RouterDependencies{Store: st, Team: st, Promises: &PromiseDependencies{Store: st}, Week: &WeekDependencies{Store: st}})
	_, m := call(t, h, http.MethodPost, "/v1/members", `{"displayName":"지은","principlesAck":true}`)
	id := m["id"].(string)
	base := "/v1/members/" + id + "/promises"
	if rec, _ := call(t, h, http.MethodPost, base, `{"owner":"member","text":"리뷰 주기 공유","dueOn":"2000-01-03"}`); rec.Code != http.StatusCreated {
		t.Fatalf("add %d", rec.Code)
	}
	if rec, _ := call(t, h, http.MethodPost, base, `{"owner":"lead","text":"예산 묻기"}`); rec.Code != http.StatusCreated {
		t.Fatalf("add lead %d", rec.Code)
	}

	rec, v := call(t, h, http.MethodGet, "/v1/week", "")
	if rec.Code != http.StatusOK || v["overdue"].(float64) != 1 || len(v["mine"].([]any)) != 1 {
		t.Fatalf("week %d %v", rec.Code, v)
	}
	care := v["care"].([]any)
	if len(care) != 1 || care[0].(map[string]any)["kind"] != "promise" || care[0].(map[string]any)["memberName"] != "지은" {
		t.Fatalf("care %v", care)
	}
	for _, k := range []string{"oneOnOnes", "tracked", "confirm", "team"} {
		if _, ok := v[k].([]any); !ok {
			t.Errorf("%s must be a list: %v", k, v[k])
		}
	}
	if heat := v["heat"].(map[string]any); len(heat["days"].([]any)) != 20 || len(heat["rows"].([]any)) != 1 {
		t.Errorf("heat %v", heat)
	}

	later := "/v1/week/care/" + id + "/later"
	if rec, _ := call(t, h, http.MethodPost, later, ""); rec.Code != http.StatusNoContent {
		t.Fatalf("later %d", rec.Code)
	}
	if _, v = call(t, h, http.MethodGet, "/v1/week", ""); len(v["care"].([]any)) != 0 {
		t.Fatalf("after later %v", v["care"])
	}
	if rec, _ := call(t, h, http.MethodDelete, later, ""); rec.Code != http.StatusNoContent {
		t.Fatalf("undo %d", rec.Code)
	}
	if _, v = call(t, h, http.MethodGet, "/v1/week", ""); len(v["care"].([]any)) != 1 {
		t.Fatalf("after undo %v", v["care"])
	}
	if rec, e := call(t, h, http.MethodPost, "/v1/week/care/nope/later", ""); rec.Code != http.StatusNotFound || first(errKey(e)) != "member.not_found" {
		t.Fatalf("unknown member %d %v", rec.Code, e)
	}
}
