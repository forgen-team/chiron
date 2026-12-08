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

// echoGen quotes the first sentence of the note it was sent and invents one more quote.
type echoGen struct{ calls int }

func (g *echoGen) Create(_ context.Context, _ string, req llm.MessagesRequest) (llm.MessagesResult, error) {
	g.calls++
	var in struct {
		Note string `json:"note"`
	}
	if err := json.Unmarshal([]byte(req.User[strings.Index(req.User, "{"):]), &in); err != nil {
		return llm.MessagesResult{}, err
	}
	cand := func(axis, quote string) map[string]any {
		return map[string]any{"axis_key": axis, "mode": "said", "grade": "G2", "quote": quote, "relation": "new",
			"proposed_statement": "막힌 일이 반나절을 넘을 때 묻기로 정해 둔다", "user_interpretation": false, "sensitive": []string{}}
	}
	b, err := json.Marshal(map[string]any{"candidates": []any{
		cand("blocked", in.Note[:strings.Index(in.Note, ".")]),
		cand("feedback", "기록에 없는 지어낸 인용"),
	}, "unanswered_axes": []string{}, "state_candidates": []any{}})
	return llm.MessagesResult{Text: string(b), Model: "fake"}, err
}

func meetingRouter(t *testing.T) (http.Handler, *echoGen) {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "chiron.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Migrate(context.Background(), migrations.Files); err != nil {
		t.Fatal(err)
	}
	gen := &echoGen{}
	flow := &meetings.Service{Store: st, Sender: aisend.New(gen, st, st)}
	return NewRouter(RouterDependencies{Store: st, Team: st, Meetings: &MeetingDependencies{Store: st, Pseudonyms: st, Flow: flow}}), gen
}

func TestMeetingRecordToApprovalWithoutRealNamesSent(t *testing.T) {
	h, gen := meetingRouter(t)
	_, member := call(t, h, http.MethodPost, "/v1/members", `{"displayName":"김지은","principlesAck":true}`)
	id := member["id"].(string)
	note := `지은이가 반나절 넘으면 묻기로 정했는데 지난번엔 못 물었다고 함. 최민수님 이야기도 함.`
	rec, m := call(t, h, http.MethodPost, "/v1/members/"+id+"/meetings", `{"heldAt":"2026-11-20","rawNote":`+quoteJSON(note)+`}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create %d %v", rec.Code, m)
	}
	mid := m["id"].(string)

	rec, body := call(t, h, http.MethodPost, "/v1/meetings/"+mid+"/extract", "")
	if rec.Code != http.StatusConflict || errorCode(body) != "PSEUDONYM_HOLD" || gen.calls != 0 {
		t.Fatalf("hold %d %v calls %d", rec.Code, body, gen.calls)
	}
	if f := body["findings"].([]any); len(f) != 1 || f[0].(map[string]any)["text"] != "최민수" {
		t.Fatalf("findings %v", body["findings"])
	}
	// 보류는 면담 보기에 남는다(새로 고침 뒤에도 후보 확인 단계가 이유를 보인다).
	_, held := call(t, h, http.MethodGet, "/v1/meetings/"+mid, "")
	hold, _ := held["notes"].(map[string]any)["hold"].(map[string]any)
	if hold == nil || hold["code"] != "pseudonym_hold" || mustJSON(hold["findings"]) != `[{"kind":"name_candidate","text":"최민수"}]` {
		t.Fatalf("stored hold %v", held["notes"])
	}
	if rec, _ := call(t, h, http.MethodPost, "/v1/pseudonyms", `{"kind":"person","surface":"최민수"}`); rec.Code != http.StatusCreated {
		t.Fatalf("register %d", rec.Code)
	}

	rec, view := call(t, h, http.MethodPost, "/v1/meetings/"+mid+"/extract", "")
	if rec.Code != http.StatusOK || gen.calls != 1 {
		t.Fatalf("extract %d %v", rec.Code, view)
	}
	if _, ok := view["notes"].(map[string]any)["hold"]; ok {
		t.Fatalf("hold kept after a successful retry: %v", view["notes"])
	}
	cands := view["candidates"].([]any)
	if len(cands) != 1 {
		t.Fatalf("invented quote kept: %v", cands)
	}
	payload := cands[0].(map[string]any)["payload"].(map[string]any)
	if payload["quote"] != "지은이가 반나절 넘으면 묻기로 정했는데 지난번엔 못 물었다고 함" || payload["quoteVerified"] != true {
		t.Fatalf("payload %v", payload)
	}

	_, log := call(t, h, http.MethodGet, "/v1/ai-calls", "")
	raw, _ := json.Marshal(log)
	if strings.Contains(string(raw), "지은") || strings.Contains(string(raw), "최민수") {
		t.Fatalf("real name in the send log: %s", raw)
	}
	calls := log["calls"].([]any)
	if len(calls) != 2 || calls[0].(map[string]any)["status"] != "ok" || calls[1].(map[string]any)["status"] != "held" || calls[1].(map[string]any)["sentText"] != "" {
		t.Fatalf("calls %v", calls)
	}

	cid := cands[0].(map[string]any)["id"].(string)
	rec, c := call(t, h, http.MethodPost, "/v1/meetings/"+mid+"/candidates/"+cid, `{"action":"approve","hypothesis":{"statement":"막힌 일이 반나절을 넘을 때 묻기로 정해 둔다"}}`)
	if rec.Code != http.StatusOK || c["state"] != "approved" {
		t.Fatalf("approve %d %v", rec.Code, c)
	}
	_, axes := call(t, h, http.MethodGet, "/v1/members/"+id+"/axes", "")
	if !strings.Contains(mustJSON(axes), `"evidenceCount":1`) {
		t.Fatalf("axes %v", axes)
	}
	rec, c = call(t, h, http.MethodPost, "/v1/meetings/"+mid+"/candidates/"+cid, `{"action":"undo"}`)
	if rec.Code != http.StatusOK || c["state"] != "pending" {
		t.Fatalf("undo %d %v", rec.Code, c)
	}

	// AI 가 가장 가까운 축에 붙인 후보는 고쳐서 승인에서 성향을 바꿀 수 있다(성향 축만).
	if rec, body := call(t, h, http.MethodPost, "/v1/meetings/"+mid+"/candidates/"+cid, `{"action":"edit","axisKey":"st_energy"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("state axis accepted %d %v", rec.Code, body)
	}
	rec, c = call(t, h, http.MethodPost, "/v1/meetings/"+mid+"/candidates/"+cid, `{"action":"edit","axisKey":"channel"}`)
	if rec.Code != http.StatusOK || c["state"] != "edited" {
		t.Fatalf("edit axis %d %v", rec.Code, c)
	}
	_, axes = call(t, h, http.MethodGet, "/v1/members/"+id+"/axes", "")
	for _, a := range axes["axes"].([]any) {
		ax := a.(map[string]any)
		want := 0.0
		if ax["key"] == "channel" {
			want = 1
		}
		if ax["evidenceCount"] != want {
			t.Fatalf("axis %v evidenceCount %v, want %v", ax["key"], ax["evidenceCount"], want)
		}
	}
}

func TestMeetingAPIValidation(t *testing.T) {
	h, _ := meetingRouter(t)
	_, member := call(t, h, http.MethodPost, "/v1/members", `{"displayName":"하늘","principlesAck":true}`)
	id := member["id"].(string)
	tests := []struct {
		method, path, body string
		status             int
	}{
		{http.MethodPost, "/v1/members/" + id + "/meetings", `{"heldAt":"2999-01-01","rawNote":"x"}`, http.StatusBadRequest},
		{http.MethodPost, "/v1/members/nope/meetings", `{"rawNote":"x"}`, http.StatusNotFound},
		{http.MethodGet, "/v1/meetings/nope", "", http.StatusNotFound},
		{http.MethodPost, "/v1/pseudonyms", `{"kind":"person","surface":"훈"}`, http.StatusBadRequest},
		{http.MethodPost, "/v1/pseudonyms", `{"kind":"alien","surface":"우주"}`, http.StatusBadRequest},
		{http.MethodPost, "/v1/pseudonyms", `{"kind":"org","surface":"하늘"}`, http.StatusBadRequest},
		{http.MethodGet, "/v1/ai-calls?limit=0", "", http.StatusBadRequest},
	}
	for _, tc := range tests {
		if rec, body := call(t, h, tc.method, tc.path, tc.body); rec.Code != tc.status {
			t.Errorf("%s %s → %d %v, want %d", tc.method, tc.path, rec.Code, body, tc.status)
		}
	}
	rec, m := call(t, h, http.MethodPost, "/v1/members/"+id+"/meetings", `{"rawNote":"  "}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create %d", rec.Code)
	}
	if rec, body := call(t, h, http.MethodPost, "/v1/meetings/"+m["id"].(string)+"/extract", ""); rec.Code != http.StatusBadRequest {
		t.Fatalf("empty note extract %d %v", rec.Code, body)
	}
}

func quoteJSON(s string) string { b, _ := json.Marshal(s); return string(b) }

func mustJSON(v any) string { b, _ := json.Marshal(v); return string(b) }

// 추출 전 기록도 notes 의 목록은 null 이 아니라 []·{} 로 나간다(화면이 .length 를 읽는다, PR #43).
func TestMeetingViewNotesBeforeExtraction(t *testing.T) {
	h, _ := meetingRouter(t)
	_, member := call(t, h, http.MethodPost, "/v1/members", `{"displayName":"지은","principlesAck":true}`)
	_, m := call(t, h, http.MethodPost, "/v1/members/"+member["id"].(string)+"/meetings", `{"heldAt":"2026-11-20","rawNote":"막히면 반나절 뒤에 묻겠다고 했다."}`)
	rec, view := call(t, h, http.MethodGet, "/v1/meetings/"+m["id"].(string), "")
	if rec.Code != http.StatusOK {
		t.Fatalf("get %d %v", rec.Code, view)
	}
	notes := view["notes"].(map[string]any)
	if _, ok := notes["joined"].([]any); !ok {
		t.Errorf("joined = %#v, want []", notes["joined"])
	}
	if _, ok := notes["unansweredAxes"].([]any); !ok {
		t.Errorf("unansweredAxes = %#v, want []", notes["unansweredAxes"])
	}
	if _, ok := notes["rejected"].(map[string]any); !ok {
		t.Errorf("rejected = %#v, want {}", notes["rejected"])
	}
}
