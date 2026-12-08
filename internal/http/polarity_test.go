package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/forgen-team/chiron/internal/aisend"
	"github.com/forgen-team/chiron/internal/llm"
	"github.com/forgen-team/chiron/internal/meetings"
	"github.com/forgen-team/chiron/internal/store"
	"github.com/forgen-team/chiron/migrations"
)

// "행동 근거로만": 직접 기록하는 근거에도 강점/주의할 점을 고르고,
// 새 가설은 근거의 구분을 따르며, 축 카드·요약에 그대로 나온다.
func TestEvidenceAPIPolarity(t *testing.T) {
	h := judgmentRouter(t)
	_, m := call(t, h, http.MethodPost, "/v1/members", `{"displayName":"지은","principlesAck":true}`)
	id := m["id"].(string)
	base := "/v1/members/" + id

	rec, ev := call(t, h, http.MethodPost, base+"/evidence", `{"axisKey":"blocked","grade":"G1","observedAt":"`+today()+`",
		"quote":"마감 이틀 전까지 진행 상황을 공유하지 않음 2회","polarity":"caution",
		"newHypothesis":{"statement":"마감이 가까울 때 진행 상황 공유를 미룬다","stance":"support"}}`)
	if rec.Code != http.StatusCreated || ev["polarity"] != "caution" {
		t.Fatalf("caution evidence %d %v", rec.Code, ev)
	}
	rec, plain := call(t, h, http.MethodPost, base+"/evidence", `{"axisKey":"blocked","grade":"G4","observedAt":"`+today()+`","quote":"짧게 자주 묻는 게 좋다고 함"}`)
	if rec.Code != http.StatusCreated || plain["polarity"] != "strength" {
		t.Fatalf("default polarity %d %v", rec.Code, plain)
	}
	card := axisCard(t, h, id, "blocked")
	hyps := card["hypotheses"].([]any)
	if len(hyps) != 1 || hyps[0].(map[string]any)["polarity"] != "caution" {
		t.Fatalf("new hypothesis follows the evidence: %v", hyps)
	}
	rec, j := call(t, h, http.MethodPost, base+"/judgments", `{"axisKey":"feedback","statement":"리뷰를 받으면 반영을 미룬다","polarity":"caution"}`)
	if rec.Code != http.StatusCreated || j["polarity"] != "caution" {
		t.Fatalf("caution judgment %d %v", rec.Code, j)
	}

	_, sum := call(t, h, http.MethodGet, base+"/summary", "")
	raw := mustJSON(sum)
	if !strings.Contains(raw, `"polarity":"caution"`) {
		t.Fatalf("summary lacks polarity: %s", raw)
	}

	for name, body := range map[string]string{
		"evidence":       `{"axisKey":"blocked","grade":"G4","observedAt":"` + today() + `","quote":"q","polarity":"risk"}`,
		"new hypothesis": `{"axisKey":"blocked","grade":"G4","observedAt":"` + today() + `","quote":"q","newHypothesis":{"statement":"s","stance":"support","polarity":"bad"}}`,
	} {
		if rec, out := call(t, h, http.MethodPost, base+"/evidence", body); rec.Code != http.StatusBadRequest || errorCode(out) == "" {
			t.Fatalf("%s: bad polarity %d %v", name, rec.Code, out)
		}
	}
	if rec, out := call(t, h, http.MethodPost, base+"/hypotheses", `{"axisKey":"blocked","statement":"s","polarity":"weak"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad hypothesis polarity %d %v", rec.Code, out)
	}
}

// polarityGen answers one candidate quoting the note's first sentence with the given polarity.
type polarityGen struct{ polarity string }

func (g polarityGen) Create(_ context.Context, _ string, req llm.MessagesRequest) (llm.MessagesResult, error) {
	var in struct {
		Note string `json:"note"`
	}
	if err := json.Unmarshal([]byte(req.User[strings.Index(req.User, "{"):]), &in); err != nil {
		return llm.MessagesResult{}, err
	}
	b, err := json.Marshal(map[string]any{"candidates": []any{map[string]any{
		"axis_key": "blocked", "mode": "did", "grade": "G1", "quote": in.Note[:strings.Index(in.Note, ".")], "relation": "new",
		"polarity": g.polarity, "behavior": "마감 이틀 전까지 진행 상황을 공유하지 않음",
		"proposed_statement": "마감이 가까울 때 진행 상황 공유를 미룬다", "user_interpretation": false, "sensitive": []string{},
	}}, "unanswered_axes": []string{}, "state_candidates": []any{}})
	return llm.MessagesResult{Text: string(b), Model: "fake"}, err
}

// 면담 기록 → 주의할 점 후보(행동 서술이 금지어 검사를 지남) → 승인하면 근거·가설이 주의할 점.
// 고쳐서 승인으로 강점/주의할 점을 바꿀 수 있다.
func TestMeetingCautionCandidateToEvidence(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "chiron.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Migrate(context.Background(), migrations.Files); err != nil {
		t.Fatal(err)
	}
	flow := &meetings.Service{Store: st, Sender: aisend.New(polarityGen{polarity: "caution"}, st, st)}
	h := NewRouter(RouterDependencies{Store: st, Team: st, Meetings: &MeetingDependencies{Store: st, Pseudonyms: st, Flow: flow}})
	_, member := call(t, h, http.MethodPost, "/v1/members", `{"displayName":"김지은","principlesAck":true}`)
	id := member["id"].(string)

	extractOne := func(note string) (string, map[string]any) {
		t.Helper()
		_, m := call(t, h, http.MethodPost, "/v1/members/"+id+"/meetings", `{"heldAt":"2026-11-20","rawNote":`+quoteJSON(note)+`}`)
		mid := m["id"].(string)
		rec, view := call(t, h, http.MethodPost, "/v1/meetings/"+mid+"/extract", "")
		if rec.Code != http.StatusOK || len(view["candidates"].([]any)) != 1 {
			t.Fatalf("extract %d %v", rec.Code, view)
		}
		return mid, view["candidates"].([]any)[0].(map[string]any)
	}
	mid, c := extractOne("마감 이틀 전까지 진행 상황을 공유하지 않았다. 다음엔 미리 알리기로 함.")
	p := c["payload"].(map[string]any)
	if p["polarity"] != "caution" || p["behavior"] != "마감 이틀 전까지 진행 상황을 공유하지 않음" {
		t.Fatalf("caution payload %v", p)
	}
	rec, out := call(t, h, http.MethodPost, "/v1/meetings/"+mid+"/candidates/"+c["id"].(string),
		`{"action":"approve","hypothesis":{"statement":"마감이 가까울 때 진행 상황 공유를 미룬다"}}`)
	if rec.Code != http.StatusOK || out["state"] != "approved" {
		t.Fatalf("approve %d %v", rec.Code, out)
	}
	card := axisCard(t, h, id, "blocked")
	if e := card["evidence"].([]any)[0].(map[string]any); e["polarity"] != "caution" {
		t.Fatalf("evidence %v", e)
	}
	if hy := card["hypotheses"].([]any)[0].(map[string]any); hy["polarity"] != "caution" {
		t.Fatalf("hypothesis %v", hy)
	}

	mid, c = extractOne("리뷰 요청을 받은 날 바로 답했다. 질문도 정리해 옴.")
	rec, out = call(t, h, http.MethodPost, "/v1/meetings/"+mid+"/candidates/"+c["id"].(string), `{"action":"edit","polarity":"strength"}`)
	if rec.Code != http.StatusOK || out["state"] != "edited" {
		t.Fatalf("edit %d %v", rec.Code, out)
	}
	for _, e := range axisCard(t, h, id, "blocked")["evidence"].([]any) {
		if ev := e.(map[string]any); strings.HasPrefix(ev["quote"].(string), "리뷰 요청") && ev["polarity"] != "strength" {
			t.Fatalf("edited polarity %v", ev)
		}
	}
	if rec, _ := call(t, h, http.MethodPost, "/v1/meetings/"+mid+"/candidates/"+c["id"].(string), `{"action":"edit","polarity":"risk"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad decision polarity %d", rec.Code)
	}
}
