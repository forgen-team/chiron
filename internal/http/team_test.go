package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/forgen-team/chiron/internal/store"
	"github.com/forgen-team/chiron/migrations"
)

func teamRouter(t *testing.T) http.Handler {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "chiron.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Migrate(context.Background(), migrations.Files); err != nil {
		t.Fatal(err)
	}
	return NewRouter(RouterDependencies{Store: st, Team: st})
}

func call(t *testing.T, h http.Handler, method, target, body string) (*httptest.ResponseRecorder, map[string]any) {
	t.Helper()
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	req.Host = "127.0.0.1:4720"
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	var out map[string]any
	if rec.Body.Len() > 0 {
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("%s %s: non-JSON body %q", method, target, rec.Body.String())
		}
	}
	return rec, out
}

func errorCode(body map[string]any) string {
	e, _ := body["error"].(map[string]any)
	code, _ := e["code"].(string)
	return code
}

func TestMemberAPI(t *testing.T) {
	h := teamRouter(t)
	rec, created := call(t, h, http.MethodPost, "/v1/members", `{"displayName":" 지은 ","role":"백엔드","startedWithAt":"2025-03-02","principlesAck":true}`)
	if rec.Code != http.StatusCreated || created["displayName"] != "지은" || created["meetingCadenceDays"] != 14.0 ||
		created["startedWithAt"] != "2025-03-02T00:00:00.000Z" || created["principlesAckAt"] == nil {
		t.Fatalf("create %d %v", rec.Code, created)
	}
	id := created["id"].(string)

	if rec, list := call(t, h, http.MethodGet, "/v1/members", ""); rec.Code != http.StatusOK || len(list["members"].([]any)) != 1 {
		t.Fatalf("list %d %v", rec.Code, list)
	}
	if rec, got := call(t, h, http.MethodGet, "/v1/members/"+id, ""); rec.Code != http.StatusOK || got["role"] != "백엔드" {
		t.Fatalf("get %d %v", rec.Code, got)
	}
	rec, updated := call(t, h, http.MethodPatch, "/v1/members/"+id, `{"role":"","meetingCadenceDays":7,"archived":true}`)
	if rec.Code != http.StatusOK || updated["role"] != nil || updated["meetingCadenceDays"] != 7.0 || updated["archivedAt"] == nil {
		t.Fatalf("update %d %v", rec.Code, updated)
	}
	if rec, _ := call(t, h, http.MethodDelete, "/v1/members/"+id, ""); rec.Code != http.StatusNoContent {
		t.Fatalf("delete %d", rec.Code)
	}
	rec, missing := call(t, h, http.MethodGet, "/v1/members/"+id, "")
	if e := missing["error"].(map[string]any); rec.Code != http.StatusNotFound || e["code"] != "NOT_FOUND" || e["requestId"] == "" {
		t.Fatalf("after delete %d %v", rec.Code, missing)
	}
}

func TestMemberAPIRejectsBadInput(t *testing.T) {
	h := teamRouter(t)
	cases := []struct {
		name, method, target, body string
		status                     int
		code                       string
	}{
		{"principles not acknowledged", "POST", "/v1/members", `{"displayName":"지은"}`, 400, "BAD_REQUEST"},
		{"blank name", "POST", "/v1/members", `{"displayName":"  ","principlesAck":true}`, 400, "BAD_REQUEST"},
		{"unknown field", "POST", "/v1/members", `{"displayName":"지은","principlesAck":true,"score":5}`, 400, "BAD_REQUEST"},
		{"two JSON values", "POST", "/v1/members", `{"displayName":"a","principlesAck":true}{}`, 400, "BAD_REQUEST"},
		{"empty body", "POST", "/v1/members", ``, 400, "BAD_REQUEST"},
		{"bad date", "POST", "/v1/members", `{"displayName":"a","principlesAck":true,"startedWithAt":"어제"}`, 400, "BAD_REQUEST"},
		{"cadence out of range", "POST", "/v1/members", `{"displayName":"a","principlesAck":true,"meetingCadenceDays":0}`, 400, "BAD_REQUEST"},
		{"too large", "POST", "/v1/members", `{"displayName":"` + strings.Repeat("가", 30000) + `","principlesAck":true}`, 413, "PAYLOAD_TOO_LARGE"},
		{"patch missing member", "PATCH", "/v1/members/nope", `{"role":"x"}`, 404, "NOT_FOUND"},
		{"delete missing member", "DELETE", "/v1/members/nope", ``, 404, "NOT_FOUND"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec, body := call(t, h, tc.method, tc.target, tc.body)
			if rec.Code != tc.status || errorCode(body) != tc.code {
				t.Fatalf("%d %v, want %d %s", rec.Code, body, tc.status, tc.code)
			}
		})
	}
}

func axisCard(t *testing.T, h http.Handler, memberID, key string) map[string]any {
	t.Helper()
	rec, body := call(t, h, http.MethodGet, "/v1/members/"+memberID+"/axes", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("axes %d %v", rec.Code, body)
	}
	for _, a := range body["axes"].([]any) {
		if card := a.(map[string]any); card["key"] == key {
			return card
		}
	}
	t.Fatalf("axis %s missing", key)
	return nil
}

// Stage-1 check over HTTP: manual evidence moves the card unknown → low →
// medium → high → conflict, and no score leaves the server.
func TestEvidenceAPIMovesTheAxisCard(t *testing.T) {
	h := teamRouter(t)
	_, m := call(t, h, http.MethodPost, "/v1/members", `{"displayName":"지은","principlesAck":true}`)
	id := m["id"].(string)
	base := "/v1/members/" + id

	_, axes := call(t, h, http.MethodGet, base+"/axes", "")
	if n := len(axes["axes"].([]any)); n != 6 {
		t.Fatalf("trait axis cards %d, want 6", n)
	}
	if c := axisCard(t, h, id, "intake"); c["confidence"] != "unknown" {
		t.Fatalf("empty card %v", c)
	}

	rec, first := call(t, h, http.MethodPost, base+"/evidence", `{"axisKey":"intake","grade":"G2","observedAt":"`+today()+`","quote":"지난번엔 맥락부터 물었어요",
		"newHypothesis":{"statement":"범위가 열린 일을 받으면 질문 목록을 먼저 만든다","stance":"support"}}`)
	if rec.Code != http.StatusCreated || first["mode"] != "said" || len(first["links"].([]any)) != 1 {
		t.Fatalf("first evidence %d %v", rec.Code, first)
	}
	hypID := first["links"].([]any)[0].(map[string]any)["hypothesisId"].(string)
	if c := axisCard(t, h, id, "intake"); c["confidence"] != "low" {
		t.Fatalf("after one past example %v", c["confidence"])
	}

	add := func(grade, stance, daysAgo string) {
		t.Helper()
		body := `{"axisKey":"intake","grade":"` + grade + `","sourceKind":"observation","observedAt":"` + daysAgoDate(daysAgo) +
			`","quote":"질문 7개를 정리해 왔다","links":[{"hypothesisId":"` + hypID + `","stance":"` + stance + `"}]}`
		if rec, out := call(t, h, http.MethodPost, base+"/evidence", body); rec.Code != http.StatusCreated {
			t.Fatalf("add %s %d %v", grade, rec.Code, out)
		}
	}
	add("G1", "support", "-48h")
	if c := axisCard(t, h, id, "intake"); c["confidence"] != "medium" {
		t.Fatalf("after one observation on another day %v", c["confidence"])
	}
	add("G1", "support", "-72h")
	add("G1", "support", "-96h")
	card := axisCard(t, h, id, "intake")
	if card["confidence"] != "high" || card["didCount"] != 3.0 || card["saidCount"] != 1.0 {
		t.Fatalf("after three observations %v", card)
	}
	add("G1", "contradict", "-24h")
	add("G1", "contradict", "-24h")
	card = axisCard(t, h, id, "intake")
	if card["confidence"] != "conflict" || card["saidDidConflict"] != true {
		t.Fatalf("after contradictions %v", card)
	}
	raw, _ := json.Marshal(card)
	for _, leaked := range []string{"score", "support\":", "contra\":"} {
		if strings.Contains(string(raw), leaked) {
			t.Fatalf("card exposes %q: %s", leaked, raw)
		}
	}

	evidenceID := card["evidence"].([]any)[0].(map[string]any)["id"].(string)
	if rec, out := call(t, h, http.MethodPatch, base+"/evidence/"+evidenceID, `{"excluded":true,"reason":"잘못 적음"}`); rec.Code != http.StatusOK || out["excludedAt"] == nil {
		t.Fatalf("exclude %d %v", rec.Code, out)
	}
}

func TestEvidenceAPIRejectsBadInput(t *testing.T) {
	h := teamRouter(t)
	_, m := call(t, h, http.MethodPost, "/v1/members", `{"displayName":"지은","principlesAck":true}`)
	base := "/v1/members/" + m["id"].(string)
	day := today()
	cases := []struct {
		name, target, body string
		status             int
	}{
		{"state axis", base + "/evidence", `{"axisKey":"st_energy","grade":"G1","observedAt":"` + day + `","quote":"q"}`, 400},
		{"G1 said", base + "/evidence", `{"axisKey":"intake","grade":"G1","mode":"said","observedAt":"` + day + `","quote":"q"}`, 400},
		{"G5 without mode", base + "/evidence", `{"axisKey":"intake","grade":"G5","observedAt":"` + day + `","quote":"q"}`, 400},
		{"unknown grade", base + "/evidence", `{"axisKey":"intake","grade":"G9","observedAt":"` + day + `","quote":"q"}`, 400},
		{"future date", base + "/evidence", `{"axisKey":"intake","grade":"G4","observedAt":"2999-01-01","quote":"q"}`, 400},
		{"empty quote", base + "/evidence", `{"axisKey":"intake","grade":"G4","observedAt":"` + day + `","quote":" "}`, 400},
		{"rehearsal source by hand", base + "/evidence", `{"axisKey":"intake","grade":"G4","sourceKind":"rehearsal_outcome","observedAt":"` + day + `","quote":"q"}`, 400},
		{"bad stance", base + "/evidence", `{"axisKey":"intake","grade":"G4","observedAt":"` + day + `","quote":"q","newHypothesis":{"statement":"s","stance":"maybe"}}`, 400},
		{"unknown hypothesis", base + "/evidence", `{"axisKey":"intake","grade":"G4","observedAt":"` + day + `","quote":"q","links":[{"hypothesisId":"x","stance":"support"}]}`, 400},
		{"judging the whole person", base + "/hypotheses", `{"axisKey":"intake","statement":"꼼꼼한 사람이다"}`, 400},
		{"hypothesis on a state axis", base + "/hypotheses", `{"axisKey":"st_stress","statement":"마감 주에 말수가 준다"}`, 400},
		{"missing member", "/v1/members/nope/evidence", `{"axisKey":"intake","grade":"G4","observedAt":"` + day + `","quote":"q"}`, 404},
		{"missing evidence", base + "/evidence/nope", `{"excluded":true}`, 404},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			method := http.MethodPost
			if strings.Contains(tc.target, "/evidence/") {
				method = http.MethodPatch
			}
			if rec, body := call(t, h, method, tc.target, tc.body); rec.Code != tc.status || errorCode(body) == "" {
				t.Fatalf("%d %v, want %d", rec.Code, body, tc.status)
			}
		})
	}
	if rec, body := call(t, h, http.MethodPost, base+"/hypotheses", `{"axisKey":"blocked","statement":"리뷰어가 선배일 때 묻기를 미룬다","situation":"리뷰어가 선배일 때"}`); rec.Code != http.StatusCreated || body["situation"] != "리뷰어가 선배일 때" {
		t.Fatalf("conditional hypothesis %d %v", rec.Code, body)
	}

	// 근거는 있으나 가설 없는 축에서 가설 세우기 — 고른 근거가 지지로 이어진다.
	_, ev := call(t, h, http.MethodPost, base+"/evidence", `{"axisKey":"channel","grade":"G1","observedAt":"`+day+`","quote":"대안을 문서로 보냈다"}`)
	_, axes := call(t, h, http.MethodGet, base+"/axes", "")
	if !strings.Contains(mustJSON(axes), `"coverage":"evidence_only"`) || !strings.Contains(mustJSON(axes), `"strengthCount":1`) {
		t.Fatalf("axes %v", axes)
	}
	if rec, body := call(t, h, http.MethodPost, base+"/hypotheses", `{"axisKey":"intake","statement":"반대할 때 문서로 대안을 보낸다","evidenceIds":["`+ev["id"].(string)+`"]}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("evidence of another axis %d %v", rec.Code, body)
	}
	if rec, body := call(t, h, http.MethodPost, base+"/hypotheses", `{"axisKey":"channel","statement":"반대할 때 문서로 대안을 보낸다","evidenceIds":["`+ev["id"].(string)+`"]}`); rec.Code != http.StatusCreated {
		t.Fatalf("hypothesis from evidence %d %v", rec.Code, body)
	}
	_, axes = call(t, h, http.MethodGet, base+"/axes", "")
	for _, a := range axes["axes"].([]any) {
		if ax := a.(map[string]any); ax["key"] == "channel" && (ax["coverage"] != "hypothesis" || ax["confidence"] == "unknown") {
			t.Fatalf("channel %v", ax)
		}
	}
}

func today() string { return daysAgoDate("0h") }

// daysAgoDate is the UTC date of now+offset ("-48h" is two days ago).
func daysAgoDate(offset string) string {
	d, err := time.ParseDuration(offset)
	if err != nil {
		panic(err)
	}
	return time.Now().UTC().Add(d).Format("2006-01-02")
}

// X1: 팀원 생성과 별칭 등록은 한 요청·한 트랜잭션 — 성 뗀 이름 별칭은 통과하고, 충돌하면 팀원도 남지 않는다.
func TestCreateMemberWithAliasesIsOneTransaction(t *testing.T) {
	h, _ := meetingRouter(t)
	rec, m := call(t, h, http.MethodPost, "/v1/members",
		`{"displayName":"한도윤","aliases":["도윤","윤이"],"slackName":"U01ABCDEF","principlesAck":true}`)
	if rec.Code != http.StatusCreated || m["slackName"] != "U01ABCDEF" {
		t.Fatalf("create %d %v", rec.Code, m)
	}
	if _, d := call(t, h, http.MethodGet, "/v1/pseudonyms", ""); len(d["entries"].([]any)) != 3 {
		t.Fatalf("entries %v", d["entries"])
	}

	rec, body := call(t, h, http.MethodPost, "/v1/members", `{"displayName":"오세훈","aliases":["도윤"],"principlesAck":true}`)
	e, _ := body["error"].(map[string]any)
	if p, _ := e["params"].(map[string]any); rec.Code != http.StatusBadRequest || e["key"] != "pseudonym.used_by_member" || p["member"] != "한도윤" {
		t.Fatalf("conflict %d %v", rec.Code, body)
	}
	if _, list := call(t, h, http.MethodGet, "/v1/members", ""); len(list["members"].([]any)) != 1 {
		t.Fatalf("members after failed create %v", list["members"])
	}
	// 같은 요청을 다시 보내도 팀원이 늘지 않는다.
	call(t, h, http.MethodPost, "/v1/members", `{"displayName":"오세훈","aliases":["도윤"],"principlesAck":true}`)
	if _, list := call(t, h, http.MethodGet, "/v1/members", ""); len(list["members"].([]any)) != 1 {
		t.Fatalf("members after retry %v", list["members"])
	}

	for _, bad := range []string{
		`{"displayName":"가나다","aliases":["연"],"principlesAck":true}`,
		`{"displayName":"가나다","slackName":"@kim","principlesAck":true}`,
	} {
		if rec, _ := call(t, h, http.MethodPost, "/v1/members", bad); rec.Code != http.StatusBadRequest {
			t.Fatalf("%s → %d", bad, rec.Code)
		}
	}
}

// 해명이 없는 근거는 주의할 점으로 올리거나 되돌릴 것이 없다(400), 없는 근거는 404. 올리기·되돌리기 성공은 store 테스트가 지킨다.
func TestConfirmCautionAPI(t *testing.T) {
	h := teamRouter(t)
	_, m := call(t, h, http.MethodPost, "/v1/members", `{"displayName":"지은","principlesAck":true}`)
	base := "/v1/members/" + m["id"].(string)
	rec, ev := call(t, h, http.MethodPost, base+"/evidence", `{"axisKey":"intake","grade":"G1","observedAt":"`+today()+`","quote":"티켓 3개 중 1개를 끝냈다","polarity":"caution"}`)
	if rec.Code != http.StatusCreated || ev["explanationCheck"] != nil {
		t.Fatalf("add %d %v", rec.Code, ev)
	}
	if rec, out := call(t, h, http.MethodPost, base+"/evidence/"+ev["id"].(string)+"/confirm-caution", ""); rec.Code != http.StatusBadRequest || out["error"].(map[string]any)["key"] != "evidence.no_explanation" {
		t.Fatalf("no explanation %d %v", rec.Code, out)
	}
	if rec, _ := call(t, h, http.MethodPost, base+"/evidence/nope/confirm-caution", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("missing evidence %d", rec.Code)
	}
	if rec, out := call(t, h, http.MethodDelete, base+"/evidence/"+ev["id"].(string)+"/confirm-caution", ""); rec.Code != http.StatusBadRequest || out["error"].(map[string]any)["key"] != "evidence.no_explanation" {
		t.Fatalf("undo, no explanation %d %v", rec.Code, out)
	}
	if rec, _ := call(t, h, http.MethodDelete, base+"/evidence/nope/confirm-caution", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("undo, missing evidence %d", rec.Code)
	}
	if c := axisCard(t, h, m["id"].(string), "intake"); c["cautionCount"] != 1.0 || c["explainedCount"] != 0.0 {
		t.Fatalf("card %v", c)
	}
}

// 근거를 더하거나 빼거나 되살리면 그 팀원의 성향을 다시 계산하라고 알린다(자동 반영, 설계 결정 2026-12-03).
func TestEvidenceChangeAsksForRedraft(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "chiron.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Migrate(context.Background(), migrations.Files); err != nil {
		t.Fatal(err)
	}
	var heard []string
	h := NewRouter(RouterDependencies{Store: st, Team: st, OnEvidence: func(id string) { heard = append(heard, id) }})
	_, m := call(t, h, http.MethodPost, "/v1/members", `{"displayName":"지은","principlesAck":true}`)
	id := m["id"].(string)
	base := "/v1/members/" + id
	rec, ev := call(t, h, http.MethodPost, base+"/evidence", `{"axisKey":"intake","grade":"G2","observedAt":"`+today()+`","quote":"맥락부터 물었어요"}`)
	if rec.Code != http.StatusCreated || ev["autoAt"] != nil {
		t.Fatalf("add %d %v", rec.Code, ev)
	}
	evID := ev["id"].(string)
	call(t, h, http.MethodPatch, base+"/evidence/"+evID, `{"excluded":true}`)
	call(t, h, http.MethodPatch, base+"/evidence/"+evID, `{"excluded":false}`)
	if len(heard) != 3 || heard[0] != id || heard[2] != id {
		t.Fatalf("heard %v", heard)
	}
	call(t, h, http.MethodPatch, base+"/evidence/nope", `{"excluded":true}`)
	if len(heard) != 3 {
		t.Fatalf("a failed change asked for a redraft: %v", heard)
	}
}
