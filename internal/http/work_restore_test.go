package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
)

// 일 기록 삭제 → 되돌리기: DELETE 가 돌려준 묶음을 그대로 POST /work/items/restore 에 보내면 일·고정한 예측이 돌아온다.
func TestWorkAPIDeleteThenRestore(t *testing.T) {
	h := workRouter(t)
	a := mustCreate(t, h, "/v1/members", `{"displayName":"민수","principlesAck":true,"jobFamily":"dev"}`)["id"].(string)
	typ := mustCreate(t, h, "/v1/work/types", `{"label":"백엔드 기능"}`)["key"].(string)
	body := fmt.Sprintf(`{"title":"결제 웹훅 재시도","typeKey":%q,"estimateHours":12,"start":"2026-12-01","candidates":[%q],"seed":42,"assigneeId":%q}`, typ, a, a)
	rec, fixed := call(t, h, http.MethodPost, "/v1/work/fix", body)
	if rec.Code != http.StatusCreated {
		t.Fatalf("fix %d %v", rec.Code, fixed)
	}
	id := fixed["workItem"].(map[string]any)["id"].(string)

	rec, del := call(t, h, http.MethodDelete, "/v1/work/items/"+id, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("delete %d %v", rec.Code, del)
	}
	if _, list := call(t, h, http.MethodGet, "/v1/work/forecasts?item="+id, ""); len(list["forecasts"].([]any)) != 0 {
		t.Fatalf("forecasts must be gone: %v", list)
	}
	if rec, _ := call(t, h, http.MethodDelete, "/v1/work/items/"+id, ""); rec.Code != http.StatusNotFound {
		t.Fatalf("second delete %d", rec.Code)
	}

	raw, _ := json.Marshal(del["restore"])
	rec, back := call(t, h, http.MethodPost, "/v1/work/items/restore", string(raw))
	if rec.Code != http.StatusCreated || back["id"] != id || back["title"] != "결제 웹훅 재시도" {
		t.Fatalf("restore %d %v", rec.Code, back)
	}
	if _, list := call(t, h, http.MethodGet, "/v1/work/forecasts?item="+id, ""); len(list["forecasts"].([]any)) != 1 {
		t.Fatalf("forecast must be back: %v", list)
	}
	if rec, _ := call(t, h, http.MethodPost, "/v1/work/items/restore", string(raw)); rec.Code != http.StatusBadRequest {
		t.Fatalf("restoring twice %d", rec.Code)
	}
}

func TestWorkAPIRestoreRejectsBadInput(t *testing.T) {
	h := workRouter(t)
	tests := []struct{ name, body string }{
		{"empty", `{}`},
		{"no title", `{"item":{"id":"W","memberId":"M","typeKey":"t","title":" ","estimateHours":3,"estimateBy":"me","status":"planned"}}`},
		{"bad status", `{"item":{"id":"W","memberId":"M","typeKey":"t","title":"x","estimateHours":3,"estimateBy":"me","status":"zzz"}}`},
		{"bad estimator", `{"item":{"id":"W","memberId":"M","typeKey":"t","title":"x","estimateHours":3,"estimateBy":"you","status":"planned"}}`},
		{"non-https link", `{"item":{"id":"W","memberId":"M","typeKey":"t","title":"x","estimateHours":3,"estimateBy":"me","status":"planned","externalRef":"javascript:alert(1)"}}`},
		{"unknown member", `{"item":{"id":"W","memberId":"M","typeKey":"t","title":"x","estimateHours":3,"estimateBy":"me","status":"planned"}}`},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if rec, out := call(t, h, http.MethodPost, "/v1/work/items/restore", tc.body); rec.Code != http.StatusBadRequest {
				t.Fatalf("%d %v", rec.Code, out)
			}
		})
	}
}
