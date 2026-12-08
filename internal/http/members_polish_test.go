package httpapi

import (
	"net/http"
	"testing"
)

// R5: 원칙 확인은 첫 실행에 한 번. 확인 전에는 등록이 400, 확인 뒤에는 다시 묻지 않는다.
func TestPrinciplesOnceAtFirstRun(t *testing.T) {
	h := teamRouter(t)
	if rec, body := call(t, h, http.MethodGet, "/v1/principles", ""); rec.Code != http.StatusOK || body["ackAt"] != nil {
		t.Fatalf("fresh %d %v", rec.Code, body)
	}
	if rec, _ := call(t, h, http.MethodPost, "/v1/members", `{"displayName":"지은"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("create before ack %d, want 400", rec.Code)
	}
	rec, body := call(t, h, http.MethodPut, "/v1/principles", "")
	first, _ := body["ackAt"].(string)
	if rec.Code != http.StatusOK || first == "" {
		t.Fatalf("ack %d %v", rec.Code, body)
	}
	if rec, m := call(t, h, http.MethodPost, "/v1/members", `{"displayName":"지은"}`); rec.Code != http.StatusCreated || m["principlesAckAt"] == nil {
		t.Fatalf("create after ack %d %v", rec.Code, m)
	}
	if _, again := call(t, h, http.MethodPut, "/v1/principles", ""); again["ackAt"] != first {
		t.Fatalf("second ack moved the time: %v vs %s", again["ackAt"], first)
	}
}

// R2: 예정일 넣기·바꾸기·지우기, 팀원 응답에 다음 면담.
func TestPrepScheduleAPI(t *testing.T) {
	h := teamRouter(t)
	_, m := call(t, h, http.MethodPost, "/v1/members", `{"displayName":"지은","principlesAck":true}`)
	id := m["id"].(string)
	base := "/v1/members/" + id
	rec, res := call(t, h, http.MethodPut, base+"/prep/schedule", `{"scheduledAt":"2026-12-01"}`)
	prep, _ := res["prep"].(map[string]any)
	if rec.Code != http.StatusOK || prep == nil || prep["scheduledAt"] != "2026-12-01T00:00:00.000Z" {
		t.Fatalf("set %d %v", rec.Code, res)
	}
	if _, got := call(t, h, http.MethodGet, base, ""); got["nextMeetingAt"] != "2026-12-01T00:00:00.000Z" {
		t.Fatalf("member next meeting %v", got["nextMeetingAt"])
	}
	if rec, _ := call(t, h, http.MethodPut, base+"/prep/schedule", `{"scheduledAt":"12월 1일"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad day %d", rec.Code)
	}
	rec, res = call(t, h, http.MethodPut, base+"/prep/schedule", `{"scheduledAt":null}`)
	if prep := res["prep"].(map[string]any); rec.Code != http.StatusOK || prep["scheduledAt"] != nil {
		t.Fatalf("clear %d %v", rec.Code, res)
	}
	if _, got := call(t, h, http.MethodGet, base, ""); got["nextMeetingAt"] != nil {
		t.Fatalf("cleared next meeting %v", got["nextMeetingAt"])
	}
}

// R4: 가설 은퇴(사유 필수) → 축 확신도가 바뀌고 은퇴 목록에 남음, 되살리기.
func TestRetireHypothesisAPI(t *testing.T) {
	h := teamRouter(t)
	_, m := call(t, h, http.MethodPost, "/v1/members", `{"displayName":"지은","principlesAck":true}`)
	base := "/v1/members/" + m["id"].(string)
	_, ev := call(t, h, http.MethodPost, base+"/evidence", `{"axisKey":"blocked","sourceKind":"manual","observedAt":"2026-11-20",
		"mode":"did","grade":"G1","quote":"막히면 반나절 혼자 붙잡았다","newHypothesis":{"statement":"막히면 반나절은 혼자 붙잡는다","stance":"support"}}`)
	hid := ev["links"].([]any)[0].(map[string]any)["hypothesisId"].(string)
	blocked := func() map[string]any {
		_, body := call(t, h, http.MethodGet, base+"/axes", "")
		for _, a := range body["axes"].([]any) {
			if ax := a.(map[string]any); ax["key"] == "blocked" {
				return ax
			}
		}
		t.Fatal("no blocked axis")
		return nil
	}
	if a := blocked(); a["confidence"] == "unknown" {
		t.Fatalf("before retire %v", a["confidence"])
	}
	if rec, _ := call(t, h, http.MethodPatch, base+"/hypotheses/"+hid, `{"retired":true,"reason":"  "}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("retire without reason %d", rec.Code)
	}
	if rec, body := call(t, h, http.MethodPatch, base+"/hypotheses/"+hid, `{"retired":true,"reason":"역할이 바뀜"}`); rec.Code != http.StatusOK || body["status"] != "retired" {
		t.Fatalf("retire %d %v", rec.Code, body)
	}
	a := blocked()
	retired := a["retired"].([]any)
	if a["confidence"] != "unknown" || len(a["hypotheses"].([]any)) != 0 || len(retired) != 1 || retired[0].(map[string]any)["retireReason"] != "역할이 바뀜" {
		t.Fatalf("after retire %v", a)
	}
	if rec, _ := call(t, h, http.MethodPatch, base+"/hypotheses/"+hid, `{"retired":false}`); rec.Code != http.StatusOK {
		t.Fatalf("revive %d", rec.Code)
	}
	if a := blocked(); a["confidence"] == "unknown" || len(a["retired"].([]any)) != 0 {
		t.Fatalf("after revive %v", a)
	}
	if rec, _ := call(t, h, http.MethodPatch, base+"/hypotheses/nope", `{"retired":false}`); rec.Code != http.StatusNotFound {
		t.Fatalf("unknown hypothesis %d", rec.Code)
	}
}

// R3: "첫마디에 이유를 말했나" 체크가 갈래에 저장되고 다시 열 때 보이며, D1 과 섞이지 않는다.
func TestReasonCheckIsStoredPerBranch(t *testing.T) {
	h, _ := rehearsalRouter(t)
	_, rid := rehearsalSetup(t, h)
	base := "/v1/rehearsals/" + rid
	call(t, h, http.MethodPut, base+"/prediction", `{"text":"이유를 물을 것 같다"}`)
	_, view := call(t, h, http.MethodPost, base+"/branches", "")
	b0 := view["branches"].([]any)[0].(map[string]any)
	if b0["gaveReasonFirst"] != nil {
		t.Fatalf("unchecked branch %v", b0["gaveReasonFirst"])
	}
	bid := b0["id"].(string)
	if rec, _ := call(t, h, http.MethodPut, base+"/branches/"+bid+"/reason-check", `{}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("missing value %d", rec.Code)
	}
	if rec, _ := call(t, h, http.MethodPut, base+"/branches/"+bid+"/reason-check", `{"gaveReason":true}`); rec.Code != http.StatusOK {
		t.Fatalf("check %d", rec.Code)
	}
	_, again := call(t, h, http.MethodGet, base, "")
	if got := again["branches"].([]any)[0].(map[string]any)["gaveReasonFirst"]; got != true {
		t.Fatalf("reopened check %v", got)
	}
	if rec, _ := call(t, h, http.MethodPut, base+"/branches/nope/reason-check", `{"gaveReason":false}`); rec.Code != http.StatusNotFound {
		t.Fatalf("unknown branch %d", rec.Code)
	}
	_, acc := call(t, h, http.MethodGet, "/v1/rehearsals/accuracy", "")
	if n := acc["overall"].(map[string]any)["n"]; n != 0.0 {
		t.Fatalf("reason check counted in D1: n=%v", n)
	}
}
