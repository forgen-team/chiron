package httpapi

import (
	"context"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/forgen-team/chiron/internal/aisend"
	"github.com/forgen-team/chiron/internal/portrait"
	"github.com/forgen-team/chiron/internal/store"
	"github.com/forgen-team/chiron/migrations"
)

// 성향 표현 API: 비어 있는 팀원도 200(빈 모양), 고친 것은 lead, 잘못된 값은 400, 없는 팀원은 404, 목록은 /v1/portraits.
func TestPortraitAPI(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "chiron.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ctx := context.Background()
	if err := st.Migrate(ctx, migrations.Files); err != nil {
		t.Fatal(err)
	}
	flow := &portrait.Service{Store: st, Sender: aisend.New(nil, st, st)}
	h := NewRouter(RouterDependencies{Store: st, Team: st, Portraits: &PortraitDependencies{Flow: flow}})
	_, m := call(t, h, http.MethodPost, "/v1/members", `{"displayName":"지은","principlesAck":true}`)
	id := m["id"].(string)
	base := "/v1/members/" + id + "/portrait"
	rec, p := call(t, h, http.MethodGet, base, "")
	if rec.Code != http.StatusOK || len(p["labels"].([]any)) != 0 || p["usableEvidence"] != float64(0) || p["draftedAt"] != nil {
		t.Fatalf("empty %d %v", rec.Code, p)
	}
	e, err := st.AddEvidence(ctx, store.NewEvidence{MemberID: id, AxisKey: "blocked", SourceKind: "manual",
		ObservedAt: time.Now().UTC().AddDate(0, 0, -2).Format(store.TimeLayout), Mode: "did", Grade: "G1", Quote: "막히자 바로 물었다"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.AddHypothesisWithEvidence(ctx, id, "blocked", store.NewHypothesis{Statement: "막히면 반나절 안에 묻는다"}, []string{e.ID}); err != nil {
		t.Fatal(err)
	}
	rec, d := call(t, h, http.MethodPost, base+"/draft", `{"ai":true}`)
	if rec.Code != http.StatusOK || d["source"] != "rules" || d["fallback"] != "ai_unavailable" {
		t.Fatalf("draft %d %v", rec.Code, d)
	}
	works := d["portrait"].(map[string]any)["works"].([]any)
	if len(works) != 1 || works[0].(map[string]any)["confidence"] == "" {
		t.Fatalf("works %v", works)
	}
	wid := works[0].(map[string]any)["id"].(string)
	body := `{"line":"막히면 바로 묻는 편","labels":[{"axisKey":"blocked","text":"막히면 바로 물음"}],"works":[{"id":"` + wid + `","axisKey":"blocked","text":"진행을 같이 짚는 질문"}],
		"avoid":[],"feedback":{"where":"private","how":"question","medium":"written","note":"글로 먼저"},"push":{"title":"설계 검토 맡기기","body":""}}`
	rec, p = call(t, h, http.MethodPut, base, body)
	if rec.Code != http.StatusOK || p["line"].(map[string]any)["origin"] != "lead" || p["feedback"].(map[string]any)["where"] != "private" {
		t.Fatalf("put %d %v", rec.Code, p)
	}
	if w := p["works"].([]any)[0].(map[string]any); w["origin"] != "lead" || len(w["evidence"].([]any)) != 1 {
		t.Fatalf("edited works keeps its evidence: %v", w)
	}
	for bad, want := range map[string]int{
		`{"feedback":{"where":"everyone"}}`:                                           http.StatusBadRequest,
		`{"works":[{"axisKey":"st_energy","text":"상태 축"}]}`:                           http.StatusBadRequest,
		`{"labels":[{"axisKey":"blocked","text":"` + strings.Repeat("가", 31) + `"}]}`: http.StatusBadRequest,
		`{"labels":[{"axisKey":"blocked","text":"a"},{"axisKey":"intake","text":"b"},{"axisKey":"channel","text":"c"},{"axisKey":"feedback","text":"d"}]}`: http.StatusBadRequest,
		`{"score":3}`: http.StatusBadRequest,
	} {
		if rec, _ := call(t, h, http.MethodPut, base, bad); rec.Code != want {
			t.Errorf("%s: %d, want %d", bad, rec.Code, want)
		}
	}
	if rec, _ := call(t, h, http.MethodGet, "/v1/members/nobody/portrait", ""); rec.Code != http.StatusNotFound {
		t.Errorf("missing member %d", rec.Code)
	}
	rec, l := call(t, h, http.MethodGet, "/v1/portraits", "")
	list := l["portraits"].([]any)
	if rec.Code != http.StatusOK || len(list) != 1 || list[0].(map[string]any)["line"] != "막히면 바로 묻는 편" {
		t.Fatalf("list %d %v", rec.Code, l)
	}
}
