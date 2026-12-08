package httpapi

import (
	"context"
	"net/http"
	"path/filepath"
	"testing"
	"time"

	"github.com/forgen-team/chiron/internal/aisend"
	"github.com/forgen-team/chiron/internal/feedbackdraft"
	"github.com/forgen-team/chiron/internal/store"
	"github.com/forgen-team/chiron/migrations"
)

// 피드백 초안 API: AI 가 없으면 규칙 기반(이유 ai_unavailable), 문장마다 근거 인용, 잘못된 요청은 400·없는 팀원은 404.
func TestFeedbackDraftAPI(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "chiron.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ctx := context.Background()
	if err := st.Migrate(ctx, migrations.Files); err != nil {
		t.Fatal(err)
	}
	flow := &feedbackdraft.Service{Store: st, Sender: aisend.New(nil, st, st)}
	h := NewRouter(RouterDependencies{Store: st, Team: st, FeedbackDrafts: &FeedbackDraftDependencies{Flow: flow}})
	_, m := call(t, h, http.MethodPost, "/v1/members", `{"displayName":"지은","principlesAck":true}`)
	id := m["id"].(string)
	situation, behavior := "범위가 열린 일을 받았을 때", "질문 목록을 먼저 만들어 옴"
	if _, err := st.AddEvidence(ctx, store.NewEvidence{MemberID: id, AxisKey: "intake", SourceKind: "manual",
		ObservedAt: time.Now().UTC().AddDate(0, 0, -2).Format(store.TimeLayout), Mode: "did", Grade: "G1",
		Quote: "질문 7개를 정리해 왔다", Situation: &situation, Behavior: &behavior}); err != nil {
		t.Fatal(err)
	}
	base := "/v1/members/" + id + "/feedback-drafts"
	rec, d := call(t, h, http.MethodPost, base, `{"kind":"strength","days":30,"ai":true}`)
	if rec.Code != http.StatusOK || d["source"] != "rules" || d["fallback"] != "ai_unavailable" {
		t.Fatalf("%d %v", rec.Code, d)
	}
	items := d["items"].([]any)
	if len(items) != 1 {
		t.Fatalf("items %v", items)
	}
	it := items[0].(map[string]any)
	cites := it["evidence"].([]any)
	if it["situation"] != situation || it["behavior"] != behavior || it["impact"] != "" || len(cites) != 1 ||
		cites[0].(map[string]any)["quote"] != "질문 7개를 정리해 왔다" || cites[0].(map[string]any)["axisLabel"] == "" {
		t.Fatalf("item %v", it)
	}
	rec, d = call(t, h, http.MethodPost, base, `{"kind":"improve"}`)
	if rec.Code != http.StatusOK || len(d["items"].([]any)) != 0 || d["evidenceCount"] != float64(0) {
		t.Fatalf("improve without caution evidence %d %v", rec.Code, d)
	}
	for body, want := range map[string]int{
		`{"kind":"praise"}`:                         http.StatusBadRequest,
		`{"kind":"strength","axisKey":"st_energy"}`: http.StatusBadRequest,
		`{"kind":"strength","days":-3}`:             http.StatusBadRequest,
		`{"kind":"strength","score":1}`:             http.StatusBadRequest,
	} {
		if rec, _ := call(t, h, http.MethodPost, base, body); rec.Code != want {
			t.Errorf("%s: %d, want %d", body, rec.Code, want)
		}
	}
	if rec, _ := call(t, h, http.MethodPost, "/v1/members/nobody/feedback-drafts", `{"kind":"strength"}`); rec.Code != http.StatusNotFound {
		t.Errorf("missing member %d", rec.Code)
	}
}
