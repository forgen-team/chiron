package httpapi

import (
	"context"
	"net/http"
	"path/filepath"
	"testing"

	"github.com/forgen-team/chiron/internal/aisend"
	"github.com/forgen-team/chiron/internal/judgecheck"
	"github.com/forgen-team/chiron/internal/store"
	"github.com/forgen-team/chiron/migrations"
)

func judgmentRouter(t *testing.T) http.Handler {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "chiron.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Migrate(context.Background(), migrations.Files); err != nil {
		t.Fatal(err)
	}
	flow := &judgecheck.Service{Store: st, Sender: aisend.New(nil, st, st)}
	return NewRouter(RouterDependencies{Store: st, Team: st, Judgment: &JudgmentDependencies{Store: st, Flow: flow}})
}

// 내 판단 적기(축은 사용자가 고름) → '모름'·출처 판단, 요약의 '확실하지 않은 것', 점검(근거 없으면 보내지 않음).
func TestJudgmentAPI(t *testing.T) {
	h := judgmentRouter(t)
	_, m := call(t, h, http.MethodPost, "/v1/members", `{"displayName":"지은","principlesAck":true}`)
	base := "/v1/members/" + m["id"].(string)
	for body, want := range map[string]int{
		`{"statement":"압박이 있으면 말이 줄어든다"}`:                               http.StatusBadRequest, // 축 없음
		`{"axisKey":"stress_signs","statement":"원래 말이 없는 사람이다"}`:        http.StatusBadRequest, // 사람 전체 단정
		`{"axisKey":"st_energy","statement":"요즘 지쳐 있다"}`:                http.StatusBadRequest, // 상태 축
		`{"axisKey":"stress_signs","statement":"압박이 있으면 말이 줄어드는 것 같다"}`: http.StatusCreated,
	} {
		if rec, _ := call(t, h, http.MethodPost, base+"/judgments", body); rec.Code != want {
			t.Errorf("%s: %d, want %d", body, rec.Code, want)
		}
	}
	_, axes := call(t, h, http.MethodGet, base+"/axes", "")
	found := false
	for _, a := range axes["axes"].([]any) {
		for _, x := range a.(map[string]any)["hypotheses"].([]any) {
			hyp := x.(map[string]any)
			if hyp["origin"] == "judgment" && hyp["confidence"] == "unknown" {
				found = true
			}
		}
	}
	if !found {
		t.Fatalf("judgment not on the axis card as '모름': %v", axes)
	}
	rec, sum := call(t, h, http.MethodGet, base+"/summary", "")
	if rec.Code != http.StatusOK || sum["axes"] == nil || sum["states"] == nil {
		t.Fatalf("summary %d %v", rec.Code, sum)
	}
	rec, check := call(t, h, http.MethodPost, base+"/judgment-checks", `{}`)
	if rec.Code != http.StatusCreated || check["notes"].(map[string]any)["noSources"] != true {
		t.Fatalf("check without sources %d %v", rec.Code, check)
	}
	rec, list := call(t, h, http.MethodGet, base+"/judgment-checks", "")
	if rec.Code != http.StatusOK || len(list["checks"].([]any)) != 1 || list["latest"] == nil {
		t.Fatalf("list %d %v", rec.Code, list)
	}
	if rec, _ := call(t, h, http.MethodGet, "/v1/members/nobody/summary", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("missing member summary %d", rec.Code)
	}
}
