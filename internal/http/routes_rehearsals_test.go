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
	"github.com/forgen-team/chiron/internal/rehearse"
	"github.com/forgen-team/chiron/internal/store"
	"github.com/forgen-team/chiron/migrations"
)

// rehearsalGen answers each rehearsal contract; extraction quotes the note's first sentence.
type rehearsalGen struct{ calls int }

func (g *rehearsalGen) Create(_ context.Context, _ string, req llm.MessagesRequest) (llm.MessagesResult, error) {
	g.calls++
	var v any
	switch {
	case strings.Contains(req.System, rehearse.ContractBranches):
		var in struct {
			Known []struct {
				Hypotheses []struct {
					ID string `json:"id"`
				} `json:"hypotheses"`
			} `json:"known"`
		}
		if err := json.Unmarshal([]byte(req.User[strings.Index(req.User, "{"):]), &in); err != nil {
			return llm.MessagesResult{}, err
		}
		basis := []map[string]string{{"hypothesis_id": in.Known[0].Hypotheses[0].ID}}
		b := func(rank int, s string, basis []map[string]string) map[string]any {
			return map[string]any{"rank": rank, "summary": s, "sample_reply": s + "요", "basis": basis}
		}
		v = map[string]any{"branches": []any{b(1, "이유를 묻는다", basis), b(2, "미루자고 한다", nil), b(3, "혼자 고민한다", nil), b(4, "반대한다", nil)}}
	case strings.Contains(req.System, rehearse.ContractPractice):
		v = map[string]any{"reply": "어떤 부분이 걸리셨어요?"}
	case strings.Contains(req.System, rehearse.ContractCoach):
		v = map[string]any{"comments": []string{"첫마디에 이유를 먼저 말해 보세요."}}
	default:
		var in struct {
			Note string `json:"note"`
		}
		if err := json.Unmarshal([]byte(req.User[strings.Index(req.User, "{"):]), &in); err != nil {
			return llm.MessagesResult{}, err
		}
		v = map[string]any{"candidates": []any{map[string]any{"axis_key": "feedback", "mode": "said", "grade": "G2",
			"quote": strings.SplitN(in.Note, ".", 2)[0], "relation": "new", "user_interpretation": false, "sensitive": []string{}}},
			"unanswered_axes": []string{}, "state_candidates": []any{}}
	}
	b, err := json.Marshal(v)
	return llm.MessagesResult{Text: string(b), Model: "fake"}, err
}

func rehearsalRouter(t *testing.T) (http.Handler, *rehearsalGen) {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "chiron.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Migrate(context.Background(), migrations.Files); err != nil {
		t.Fatal(err)
	}
	gen := &rehearsalGen{}
	sender := aisend.New(gen, st, st)
	return NewRouter(RouterDependencies{Store: st, Team: st,
		Meetings:   &MeetingDependencies{Store: st, Pseudonyms: st, Flow: &meetings.Service{Store: st, Sender: sender}},
		Rehearsals: &RehearsalDependencies{Store: st, Flow: &rehearse.Service{Store: st, Sender: sender}}}), gen
}

// rehearsalSetup: a member with one approved hypothesis and a new rehearsal.
func rehearsalSetup(t *testing.T, h http.Handler) (memberID, rid string) {
	t.Helper()
	_, member := call(t, h, http.MethodPost, "/v1/members", `{"displayName":"김지은","principlesAck":true}`)
	memberID = member["id"].(string)
	rec, body := call(t, h, http.MethodPost, "/v1/members/"+memberID+"/evidence", `{"axisKey":"blocked","sourceKind":"manual","observedAt":"2026-11-20",
		"mode":"did","grade":"G1","quote":"지은이가 막히면 반나절 혼자 붙잡았다","newHypothesis":{"statement":"막히면 반나절은 혼자 붙잡는다","stance":"support"}}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("evidence %d %v", rec.Code, body)
	}
	rec, reh := call(t, h, http.MethodPost, "/v1/rehearsals", `{"memberId":"`+memberID+`","situation":"리뷰에서 지은 님 설계를 크게 바꾸자고 말해야 함"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create %d %v", rec.Code, reh)
	}
	return memberID, reh["id"].(string)
}

func TestRehearsalOrderIsEnforcedByTheServer(t *testing.T) {
	h, gen := rehearsalRouter(t)
	_, rid := rehearsalSetup(t, h)
	base := "/v1/rehearsals/" + rid

	rec, body := call(t, h, http.MethodPost, base+"/branches", "")
	if rec.Code != http.StatusConflict || errorCode(body) != "CONFLICT" || gen.calls != 0 {
		t.Fatalf("branches before prediction: %d %v, calls %d", rec.Code, body, gen.calls)
	}
	if rec, body := call(t, h, http.MethodPut, base+"/outcome", `{"actualReaction":"x","myPrediction":"hit"}`); rec.Code != http.StatusConflict {
		t.Fatalf("outcome before branches: %d %v", rec.Code, body)
	}
	if rec, _ := call(t, h, http.MethodPut, base+"/prediction", `{"text":"이유를 묻고 일부만 바꾸자고 할 것 같다"}`); rec.Code != http.StatusOK {
		t.Fatalf("lock %d", rec.Code)
	}
	if rec, _ := call(t, h, http.MethodPut, base+"/prediction", `{"text":"고친 예측"}`); rec.Code != http.StatusConflict {
		t.Fatalf("second lock %d, want 409 (locked)", rec.Code)
	}
	rec, view := call(t, h, http.MethodPost, base+"/branches", "")
	if rec.Code != http.StatusOK || len(view["branches"].([]any)) != 4 || gen.calls != 1 {
		t.Fatalf("branches %d %v", rec.Code, view)
	}
	if rec, _ := call(t, h, http.MethodPost, base+"/branches", ""); rec.Code != http.StatusConflict || gen.calls != 1 {
		t.Fatalf("second generation %d calls %d, want 409 without a call", rec.Code, gen.calls)
	}
	if r := view["rehearsal"].(map[string]any); r["myPrediction"] != "이유를 묻고 일부만 바꾸자고 할 것 같다" {
		t.Fatalf("prediction %v", r)
	}
}

func TestRehearsalPracticeOutcomeAndAccuracy(t *testing.T) {
	h, _ := rehearsalRouter(t)
	memberID, rid := rehearsalSetup(t, h)
	base := "/v1/rehearsals/" + rid
	call(t, h, http.MethodPut, base+"/prediction", `{"text":"이유를 물을 것 같다"}`)
	_, view := call(t, h, http.MethodPost, base+"/branches", "")
	first := view["branches"].([]any)[0].(map[string]any)
	branchID := first["id"].(string)
	if first["rank"] != 1.0 || !strings.Contains(mustJSON(first["basis"]), "hypothesisId") {
		t.Fatalf("rank 1 basis %v", first)
	}

	if rec, v := call(t, h, http.MethodPost, base+"/turns", `{"branchId":"`+branchID+`","text":"지은 님, 설계를 바꿔야 할 것 같아요. 어떻게 생각해요?"}`); rec.Code != http.StatusOK || len(v["turns"].([]any)) != 2 {
		t.Fatalf("turn %d %v", rec.Code, v)
	}
	rec, v := call(t, h, http.MethodPost, base+"/feedback", `{"branchId":"`+branchID+`"}`)
	rules := v["rules"].(map[string]any)[branchID].(map[string]any)
	if rec.Code != http.StatusOK || rules["myLines"] != 1.0 || rules["endedWithQuestion"] != 1.0 || len(v["turns"].([]any)) != 3 {
		t.Fatalf("feedback %d %v", rec.Code, v)
	}

	_, acc := call(t, h, http.MethodGet, "/v1/rehearsals/accuracy", "")
	if acc["overall"].(map[string]any)["n"] != 0.0 {
		t.Fatalf("accuracy before %v", acc)
	}
	rec, v = call(t, h, http.MethodPut, base+"/outcome", `{"actualReaction":"지은 님이 이유를 먼저 물었다. 그 뒤 일부만 바꾸자고 했다.","actualBranchId":"`+branchID+`","myPrediction":"partial"}`)
	if rec.Code != http.StatusOK || v["rehearsal"].(map[string]any)["myPredictionHit"] != 0.5 {
		t.Fatalf("outcome %d %v", rec.Code, v)
	}
	_, acc = call(t, h, http.MethodGet, "/v1/rehearsals/accuracy", "")
	overall := acc["overall"].(map[string]any)
	if overall["n"] != 1.0 || overall["myHit"] != 0.5 || overall["agentTop"] != 1.0 || overall["coverage"] != 1.0 || overall["chance"] != 0.25 || overall["early"] != true {
		t.Fatalf("accuracy after %v", acc)
	}
	if m := acc["members"].([]any); len(m) != 1 || m[0].(map[string]any)["memberId"] != memberID {
		t.Fatalf("members %v", m)
	}
	checkOutcomeCandidate(t, h, base, memberID)
}

// checkOutcomeCandidate: the actual reaction becomes a G1 candidate, approval
// makes rehearsal_outcome evidence, and no real name was sent.
func checkOutcomeCandidate(t *testing.T, h http.Handler, base, memberID string) {
	t.Helper()
	rec, v := call(t, h, http.MethodPost, base+"/extract", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("extract %d %v", rec.Code, v)
	}
	cands := v["candidates"].([]any)
	payload := cands[0].(map[string]any)["payload"].(map[string]any)
	if len(cands) != 1 || payload["grade"] != "G1" || payload["mode"] != "did" || payload["quote"] != "지은 님이 이유를 먼저 물었다" {
		t.Fatalf("candidates %v", cands)
	}
	cid := cands[0].(map[string]any)["id"].(string)
	if rec, c := call(t, h, http.MethodPost, base+"/candidates/"+cid, `{"action":"approve"}`); rec.Code != http.StatusOK || c["state"] != "approved" {
		t.Fatalf("approve %d %v", rec.Code, c)
	}
	_, axes := call(t, h, http.MethodGet, "/v1/members/"+memberID+"/axes", "")
	if !strings.Contains(mustJSON(axes), `"sourceKind":"rehearsal_outcome"`) {
		t.Fatalf("no rehearsal_outcome evidence: %v", axes)
	}
	_, log := call(t, h, http.MethodGet, "/v1/ai-calls", "")
	if raw := mustJSON(log); strings.Contains(raw, "지은") || len(log["calls"].([]any)) != 4 {
		t.Fatalf("send log %s", raw)
	}
}

// A held outcome extraction is kept on the rehearsal (shown after a reload)
// and dropped by the next successful extraction.
func TestRehearsalOutcomeHoldIsStored(t *testing.T) {
	h, gen := rehearsalRouter(t)
	_, rid := rehearsalSetup(t, h)
	base := "/v1/rehearsals/" + rid
	call(t, h, http.MethodPut, base+"/prediction", `{"text":"이유를 물을 것 같다"}`)
	_, view := call(t, h, http.MethodPost, base+"/branches", "")
	branchID := view["branches"].([]any)[0].(map[string]any)["id"].(string)
	call(t, h, http.MethodPut, base+"/outcome", `{"actualReaction":"지은 님이 이유를 먼저 물었다. 최민수님 이야기도 했다.","actualBranchId":"`+branchID+`","myPrediction":"hit"}`)
	calls := gen.calls
	if rec, body := call(t, h, http.MethodPost, base+"/extract", ""); rec.Code != http.StatusConflict || gen.calls != calls {
		t.Fatalf("extract %d %v", rec.Code, body)
	}
	_, v := call(t, h, http.MethodGet, base, "")
	hold, _ := v["notes"].(map[string]any)["hold"].(map[string]any)
	if hold == nil || hold["code"] != "pseudonym_hold" || !strings.Contains(mustJSON(hold["findings"]), "최민수") {
		t.Fatalf("stored hold %v", v["notes"])
	}
	if rec, _ := call(t, h, http.MethodPost, "/v1/pseudonym-exceptions", `{"word":"최민수"}`); rec.Code != http.StatusCreated {
		t.Fatalf("exception %d", rec.Code)
	}
	rec, v := call(t, h, http.MethodPost, base+"/extract", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("retry %d %v", rec.Code, v)
	}
	if _, ok := v["notes"].(map[string]any)["hold"]; ok {
		t.Fatalf("hold kept after a successful retry: %v", v["notes"])
	}
}
