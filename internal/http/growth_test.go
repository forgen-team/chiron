package httpapi

import (
	"context"
	"net/http"
	"path/filepath"
	"testing"

	"github.com/forgen-team/chiron/internal/store"
	"github.com/forgen-team/chiron/migrations"
)

// 성장 기록 API: 빈 탭 → 목표 저장 → 기록 더하기 → 지우기, 잘못된 값 400, 없는 것 404.
func TestGrowthAPI(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "chiron.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Migrate(context.Background(), migrations.Files); err != nil {
		t.Fatal(err)
	}
	h := NewRouter(RouterDependencies{Store: st, Team: st, Growth: &GrowthDependencies{Store: st}})
	_, m := call(t, h, http.MethodPost, "/v1/members", `{"displayName":"지은","principlesAck":true}`)
	base := "/v1/members/" + m["id"].(string) + "/growth"

	rec, g := call(t, h, http.MethodGet, base, "")
	if rec.Code != http.StatusOK || g["goal"] != nil || g["push"] != nil || len(g["items"].([]any)) != 0 || g["quarter"] == "" {
		t.Fatalf("empty %d %v", rec.Code, g)
	}
	if rec, g = call(t, h, http.MethodPut, base, `{"title":"  결제 설계 리뷰 주도 ","body":"분기 안에 두 번"}`); rec.Code != http.StatusOK || g["goal"].(map[string]any)["title"] != "결제 설계 리뷰 주도" {
		t.Fatalf("set goal %d %v", rec.Code, g)
	}
	if rec, g = call(t, h, http.MethodPost, base+"/notes", `{"kind":"thx","text":"온콜 도와줘서 고맙다는 말"}`); rec.Code != http.StatusCreated || len(g["items"].([]any)) != 1 {
		t.Fatalf("add note %d %v", rec.Code, g)
	}
	note := g["items"].([]any)[0].(map[string]any)
	if note["kind"] != "thx" || note["origin"] != "note" {
		t.Fatalf("note %v", note)
	}
	for _, c := range []struct{ method, path, body, key string }{
		{http.MethodPut, base, `{"title":"  "}`, "field.required"},
		{http.MethodPost, base + "/notes", `{"kind":"thx","text":""}`, "field.required"},
		{http.MethodPost, base + "/notes", `{"kind":"score","text":"x"}`, "growth.bad_kind"},
	} {
		if rec, e := call(t, h, c.method, c.path, c.body); rec.Code != http.StatusBadRequest || first(errKey(e)) != c.key {
			t.Errorf("%s %s → %d %v, want %s", c.method, c.body, rec.Code, e, c.key)
		}
	}
	if rec, _ := call(t, h, http.MethodGet, "/v1/members/nope/growth", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("unknown member %d", rec.Code)
	}
	if rec, _ := call(t, h, http.MethodDelete, base+"/notes/"+note["id"].(string), ""); rec.Code != http.StatusNoContent {
		t.Fatalf("delete %d", rec.Code)
	}
	if rec, e := call(t, h, http.MethodDelete, base+"/notes/"+note["id"].(string), ""); rec.Code != http.StatusNotFound || first(errKey(e)) != "growth.note_not_found" {
		t.Fatalf("gone %d %v", rec.Code, e)
	}
}
