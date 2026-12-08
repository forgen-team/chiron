package httpapi

import (
	"net/http"
	"strings"
	"testing"

	"github.com/forgen-team/chiron/internal/i18n"
)

func prepItems(t *testing.T, body map[string]any, key string) []map[string]any {
	t.Helper()
	prep, ok := body["prep"].(map[string]any)
	if !ok {
		t.Fatalf("no prep in %v", body)
	}
	out := []map[string]any{}
	for _, it := range prep[key].([]any) {
		out = append(out, it.(map[string]any))
	}
	return out
}

func idsOf(items []map[string]any) string {
	ids := []string{}
	for _, it := range items {
		ids = append(ids, it["scenarioId"].(string))
	}
	return strings.Join(ids, ",")
}

func TestQuestionBankAPI(t *testing.T) {
	t.Setenv(i18n.EnvLang, "ko") // compares the Korean screen text (English: lang_test.go)
	h := teamRouter(t)
	rec, bank := call(t, h, http.MethodGet, "/v1/scenarios", "")
	if rec.Code != http.StatusOK || len(bank["scenarios"].([]any)) != 72 {
		t.Fatalf("bank %d %d", rec.Code, len(bank["scenarios"].([]any)))
	}
	if rec, one := call(t, h, http.MethodGet, "/v1/scenarios?axis=channel", ""); rec.Code != http.StatusOK || len(one["scenarios"].([]any)) != 12 {
		t.Fatalf("channel bank %d %v", rec.Code, one)
	}
	rec, off := call(t, h, http.MethodPatch, "/v1/scenarios/bank-intake-A1", `{"enabled":false}`)
	if rec.Code != http.StatusOK || off["enabled"] != false || off["axisLabel"] != "일 받는 방식" {
		t.Fatalf("turn off %d %v", rec.Code, off)
	}
	rec, added := call(t, h, http.MethodPost, "/v1/scenarios", `{"axisKey":"intake","kind":"A_pref","text":"  일을 받을 때 가장 먼저 묻고 싶은 건 뭐예요? "}`)
	if rec.Code != http.StatusCreated || added["source"] != "직접 추가" || added["text"] != "일을 받을 때 가장 먼저 묻고 싶은 건 뭐예요?" {
		t.Fatalf("add %d %v", rec.Code, added)
	}
	for _, bad := range []string{`{"axisKey":"st_stress","text":"요즘 어때요?"}`, `{"axisKey":"intake","kind":"E","text":"x"}`, `{"axisKey":"intake","text":" "}`} {
		if rec, body := call(t, h, http.MethodPost, "/v1/scenarios", bad); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: %d %v", bad, rec.Code, body)
		}
	}
	if rec, _ := call(t, h, http.MethodPatch, "/v1/scenarios/nope", `{"enabled":true}`); rec.Code != http.StatusNotFound {
		t.Fatalf("missing %d", rec.Code)
	}
}

// 단계 2 검증: 새 팀원 첫 준비 = A/B 위주 3개·민감 축 ≤1, 근거를 넣으면 다시 고른 준비가 바뀐다.
func TestPrepAPIFirstPrepAndEvidenceChangesIt(t *testing.T) {
	h := teamRouter(t)
	_, m := call(t, h, http.MethodPost, "/v1/members", `{"displayName":"지은","principlesAck":true}`)
	id := m["id"].(string)
	base := "/v1/members/" + id + "/prep"

	if rec, empty := call(t, h, http.MethodGet, base, ""); rec.Code != http.StatusOK || empty["prep"] != nil {
		t.Fatalf("before first selection %d %v", rec.Code, empty)
	}
	rec, first := call(t, h, http.MethodPost, base, "")
	qs := prepItems(t, first, "questions")
	if rec.Code != http.StatusOK || len(qs) != 3 || len(prepItems(t, first, "observations")) > 2 {
		t.Fatalf("first prep %d %v", rec.Code, first)
	}
	sensitive := 0
	for _, q := range qs {
		if k := q["kind"]; k != "A_pref" && k != "B_past" {
			t.Errorf("first prep kind %v", k)
		}
		if q["sensitive"] == true {
			sensitive++
		}
		if q["reason"] == "" || q["pickedBy"] != "engine" {
			t.Errorf("item %v", q)
		}
	}
	if sensitive > 1 {
		t.Fatalf("sensitive %d", sensitive)
	}
	if _, again := call(t, h, http.MethodGet, base, ""); idsOf(prepItems(t, again, "questions")) != idsOf(qs) {
		t.Fatal("GET should return the stored prep")
	}

	// intake 에 말 근거 2건(서로 다른 날) → 낮음·말만 → 다음 준비가 바뀐다(관찰 과제가 intake 로).
	for _, day := range []string{"2026-11-20", "2026-11-21"} {
		body := `{"axisKey":"intake","grade":"G4","observedAt":"` + day + `","quote":"목표만 주면 편하다고 함","newHypothesis":{"statement":"범위가 열린 일을 받으면 질문 목록을 먼저 만든다","stance":"support"}}`
		if rec, ev := call(t, h, http.MethodPost, "/v1/members/"+id+"/evidence", body); rec.Code != http.StatusCreated {
			t.Fatalf("evidence %d %v", rec.Code, ev)
		}
	}
	_, second := call(t, h, http.MethodPost, base, `{"signal":""}`)
	if idsOf(prepItems(t, second, "questions")) == idsOf(qs) && idsOf(prepItems(t, second, "observations")) == idsOf(prepItems(t, first, "observations")) {
		t.Fatalf("prep did not change after evidence: %v", second)
	}
	if obs := prepItems(t, second, "observations"); len(obs) == 0 || obs[0]["axisKey"] != "intake" {
		t.Fatalf("said-only axis should lead the observations: %v", obs)
	}
}

func TestPrepAPIEditing(t *testing.T) {
	t.Setenv(i18n.EnvLang, "ko") // compares the Korean screen text (English: lang_test.go)
	h := teamRouter(t)
	_, m := call(t, h, http.MethodPost, "/v1/members", `{"displayName":"민수","principlesAck":true}`)
	base := "/v1/members/" + m["id"].(string) + "/prep"
	_, first := call(t, h, http.MethodPost, base, "")
	qs := prepItems(t, first, "questions")
	firstID := qs[0]["scenarioId"].(string)

	// 바꾸기: 같은 자리에 다른 질문, 나머지는 그대로.
	rec, swapped := call(t, h, http.MethodPost, base+"/items/"+firstID+"/replace", `{"exclude":[]}`)
	sq := prepItems(t, swapped, "questions")
	if rec.Code != http.StatusOK || len(sq) != 3 || sq[0]["scenarioId"] == firstID || sq[1]["scenarioId"] != qs[1]["scenarioId"] {
		t.Fatalf("replace %d %v", rec.Code, swapped)
	}
	// 질문이 3개면 더 못 넣는다 → 빼기 → 직접 쓰기.
	if rec, body := call(t, h, http.MethodPost, base+"/items", `{"scenarioId":"bank-channel-A2"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("over the limit %d %v", rec.Code, body)
	}
	if rec, _ := call(t, h, http.MethodDelete, base+"/items/"+sq[2]["scenarioId"].(string), ""); rec.Code != http.StatusOK {
		t.Fatalf("remove %d", rec.Code)
	}
	rec, written := call(t, h, http.MethodPost, base+"/items", `{"new":{"axisKey":"feedback","kind":"B_past","text":"지난 리뷰에서 가장 도움 된 코멘트는?"}}`)
	wq := prepItems(t, written, "questions")
	if rec.Code != http.StatusCreated || len(wq) != 3 || wq[2]["pickedBy"] != "user" || wq[2]["source"] != "직접 작성" {
		t.Fatalf("write %d %v", rec.Code, written)
	}
	// 다시 고르기: 사용자 항목은 남는다.
	_, again := call(t, h, http.MethodPost, base, "")
	if got := prepItems(t, again, "questions"); len(got) != 3 || got[2]["scenarioId"] != wq[2]["scenarioId"] {
		t.Fatalf("reselect should keep user items: %v", got)
	}
	for target, body := range map[string]string{
		base:                         `{"signal":"rank"}`,
		base + "/items":              `{"scenarioId":"bank-intake-A1","new":{"axisKey":"intake","text":"x"}}`,
		base + "/items/nope/replace": ``,
	} {
		rec, _ := call(t, h, http.MethodPost, target, body)
		if rec.Code != http.StatusBadRequest && rec.Code != http.StatusNotFound {
			t.Errorf("%s %s: %d", target, body, rec.Code)
		}
	}
	if rec, _ := call(t, h, http.MethodGet, "/v1/members/nope/prep", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("unknown member %d", rec.Code)
	}
}
