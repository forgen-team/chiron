package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/forgen-team/chiron/internal/llm"
)

// cxGen answers chiron.cxlink.v1: every message → the first feature as a bug, confidence 0.7.
type cxGen struct{ calls int }

func (g *cxGen) Create(_ context.Context, _ string, req llm.MessagesRequest) (llm.MessagesResult, error) {
	g.calls++
	var in struct {
		Features []struct{ Ref string } `json:"features"`
		Feedback []struct{ Ref string } `json:"feedback"`
	}
	if err := json.Unmarshal([]byte(req.User[strings.Index(req.User, "{"):]), &in); err != nil {
		return llm.MessagesResult{}, err
	}
	links := []map[string]any{}
	for _, fb := range in.Feedback {
		links = append(links, map[string]any{"feedback": fb.Ref, "feature": in.Features[0].Ref, "kind": "bug", "confidence": 0.7, "reason": "예약 저장을 말함"})
	}
	b, err := json.Marshal(map[string]any{"links": links})
	return llm.MessagesResult{Text: string(b), Model: "fake"}, err
}

func cxTS(hoursAgo int) string {
	return fmt.Sprintf("%d.000001", time.Now().Add(-time.Duration(hoursAgo)*time.Hour).Unix())
}

// CX 피드백 API: 설정(처음 켤 때 안내 확인) → 수집기(토큰·지정 채널·저장소만) → 후보 뽑기(근거 링크·확신도)
// → 승인·고쳐서 승인·버림·되돌리기 → 기능 묶기·풀기.
func TestCXFlowAPI(t *testing.T) {
	h, _ := slackRouter(t, true)
	if rec, body := call(t, h, http.MethodPut, "/v1/cx/settings", `{"enabled":true,"channels":["C0CXDESK1"],"repos":["acme/app"],"days":30}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("on without ack: %d %v", rec.Code, body)
	}
	if rec, body := call(t, h, http.MethodPut, "/v1/cx/settings", `{"enabled":true,"channels":["D0DIRECT1"],"repos":[],"days":30,"ack":true}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("DM channel: %d %v", rec.Code, body)
	}
	if rec, body := call(t, h, http.MethodPut, "/v1/cx/settings", `{"enabled":true,"channels":["C0CXDESK1"],"repos":["acme/app"],"days":30,"ack":true}`); rec.Code != http.StatusOK {
		t.Fatalf("on: %d %v", rec.Code, body)
	}
	_, made := call(t, h, http.MethodPost, "/v1/slack/collector-token", "")
	token := made["token"].(string)
	if rec, _ := collect(t, h, http.MethodGet, "/v1/collect/cx/targets", "", ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("no token: %d", rec.Code)
	}
	rec, targets := collect(t, h, http.MethodGet, "/v1/collect/cx/targets", token, "")
	if rec.Code != http.StatusOK || !strings.Contains(fmt.Sprint(targets), "C0CXDESK1") || !strings.Contains(fmt.Sprint(targets), "acme/app") {
		t.Fatalf("targets %d %v", rec.Code, targets)
	}
	merged := time.Now().Add(-72 * time.Hour).UTC().Format(time.RFC3339)
	prs := `{"repo":"acme/app","prs":[{"number":12,"title":"예약 화면","url":"https://github.com/acme/app/pull/12","mergedAt":"` + merged + `","author":"jieun-dev","coauthors":[]},
		{"number":13,"title":"예약 알림","url":"https://github.com/acme/app/pull/13","mergedAt":"` + merged + `","author":"minsu","coauthors":[]}]}`
	if rec, body := collect(t, h, http.MethodPost, "/v1/collect/cx/prs", token, prs); rec.Code != http.StatusOK || body["created"] != 2.0 {
		t.Fatalf("prs %d %v", rec.Code, body)
	}
	if rec, body := collect(t, h, http.MethodPost, "/v1/collect/cx/prs", token, `{"repo":"evil/app","prs":[]}`); rec.Code != http.StatusBadRequest || errorCode(body) != "NOT_DESIGNATED" {
		t.Fatalf("other repo %d %v", rec.Code, body)
	}
	ts := cxTS(5)
	fb := `{"channelId":"C0CXDESK1","messages":[{"ts":"` + ts + `","text":"예약 저장이 안 돼요","permalink":"https://acme.slack.com/archives/C0CXDESK1/p` + strings.ReplaceAll(ts, ".", "") + `"}]}`
	if rec, body := collect(t, h, http.MethodPost, "/v1/collect/cx/feedback", token, fb); rec.Code != http.StatusOK || body["new"] != 1.0 {
		t.Fatalf("feedback %d %v", rec.Code, body)
	}
	if rec, body := collect(t, h, http.MethodPost, "/v1/collect/cx/feedback", token, strings.Replace(fb, "C0CXDESK1", "C0OTHER01", 1)); rec.Code != http.StatusBadRequest {
		t.Fatalf("other channel %d %v", rec.Code, body)
	}
	if rec, body := collect(t, h, http.MethodPost, "/v1/collect/cx/feedback", token, `{"channelId":"C0CXDESK1","messages":[],"user":"U1"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("unknown field %d %v", rec.Code, body)
	}
	if rec, body := call(t, h, http.MethodPost, "/v1/cx/suggest", ""); rec.Code != http.StatusOK || body["linked"] != 1.0 {
		t.Fatalf("suggest %d %v", rec.Code, body)
	}
	_, list := call(t, h, http.MethodGet, "/v1/cx/feedback?state=pending", "")
	items := list["feedback"].([]any)
	item := items[0].(map[string]any)
	sg := item["suggestion"].(map[string]any)
	if len(items) != 1 || sg["confidence"] != 0.7 || sg["kind"] != "bug" || len(sg["prLinks"].([]any)) != 1 ||
		!strings.HasPrefix(item["permalink"].(string), "https://acme.slack.com/archives/C0CXDESK1/p") {
		t.Fatalf("candidate %v", item)
	}
	id := item["id"].(string)
	if rec, body := call(t, h, http.MethodPost, "/v1/cx/feedback/"+id+"/decide", `{"action":"approve"}`); rec.Code != http.StatusOK || body["state"] != "approved" {
		t.Fatalf("approve %d %v", rec.Code, body)
	}
	if rec, _ := call(t, h, http.MethodPost, "/v1/cx/feedback/"+id+"/decide", `{"action":"discard"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("second decision without undo: %d", rec.Code)
	}
	if rec, body := call(t, h, http.MethodPost, "/v1/cx/feedback/"+id+"/decide", `{"action":"undo"}`); rec.Code != http.StatusOK || body["state"] != "pending" {
		t.Fatalf("undo %d %v", rec.Code, body)
	}
	if rec, body := call(t, h, http.MethodPost, "/v1/cx/feedback/"+id+"/decide", `{"action":"edit","kind":"complaint","featureId":null}`); rec.Code != http.StatusOK || body["kind"] != "complaint" {
		t.Fatalf("edit %d %v", rec.Code, body)
	}
	if rec, _ := call(t, h, http.MethodPost, "/v1/cx/feedback/nope/decide", `{"action":"undo"}`); rec.Code != http.StatusNotFound {
		t.Fatalf("unknown %d", rec.Code)
	}
	_, feats := call(t, h, http.MethodGet, "/v1/cx/features", "")
	fl := feats["features"].([]any)
	a, b := fl[0].(map[string]any)["id"].(string), fl[1].(map[string]any)["id"].(string)
	if rec, body := call(t, h, http.MethodPost, "/v1/cx/features/"+a+"/merge", `{"into":"`+b+`"}`); rec.Code != http.StatusOK || len(body["prs"].([]any)) != 2 {
		t.Fatalf("merge %d %v", rec.Code, body)
	}
	if rec, body := call(t, h, http.MethodPost, "/v1/cx/features/"+a+"/unmerge", ""); rec.Code != http.StatusOK || len(body["prs"].([]any)) != 1 {
		t.Fatalf("unmerge %d %v", rec.Code, body)
	}
	if rec, body := call(t, h, http.MethodPatch, "/v1/cx/features/"+a, `{"title":"예약 개편"}`); rec.Code != http.StatusOK || body["title"] != "예약 개편" {
		t.Fatalf("rename %d %v", rec.Code, body)
	}
	if rec, body := call(t, h, http.MethodPut, "/v1/cx/settings", `{"enabled":false,"channels":["C0CXDESK1"],"repos":[],"days":30}`); rec.Code != http.StatusOK {
		t.Fatalf("off %d %v", rec.Code, body)
	}
	if rec, _ := collect(t, h, http.MethodGet, "/v1/collect/cx/targets", token, ""); rec.Code != http.StatusConflict {
		t.Fatalf("off targets %d", rec.Code)
	}
}

// 팀원 GitHub 로그인: 소문자로 저장, 형식 검사, 비우면 연결 해제.
func TestMemberGitHubLogin(t *testing.T) {
	h, _ := slackRouter(t, true)
	rec, m := call(t, h, http.MethodPost, "/v1/members", `{"displayName":"지은","principlesAck":true,"githubLogin":"@Jieun-Dev"}`)
	if rec.Code != http.StatusCreated || m["githubLogin"] != "jieun-dev" {
		t.Fatalf("create %d %v", rec.Code, m)
	}
	id := m["id"].(string)
	for _, bad := range []string{`"-bad"`, `"has space"`, `"a_b"`} {
		if rec, body := call(t, h, http.MethodPatch, "/v1/members/"+id, `{"githubLogin":`+bad+`}`); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: %d %v", bad, rec.Code, body)
		}
	}
	rec, _ = call(t, h, http.MethodPost, "/v1/members", `{"displayName":"민수","principlesAck":true,"githubLogin":"jieun-dev"}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("same login twice: %d", rec.Code)
	}
	if rec, body := call(t, h, http.MethodPatch, "/v1/members/"+id, `{"githubLogin":""}`); rec.Code != http.StatusOK || body["githubLogin"] != nil {
		t.Fatalf("clear %d %v", rec.Code, body)
	}
}
