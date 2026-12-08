package httpapi

import (
	"fmt"
	"net/http"
	"testing"
	"time"
)

// '지금 가져오기': 요청 기록 → 합치기 → 수집기가 한 번만 맡음 → 그 실행은 주기를
// 기다리지 않음 → 끝 알림 → 상태. 실행 중 요청은 다음 요청으로 합쳐지고, 끝을 못 알린 실행은 시간 초과로 닫힌다.
func TestSlackFetchNow(t *testing.T) {
	h, flow := slackRouter(t, true)
	clock := time.Now()
	flow.Now = func() time.Time { return clock }
	kicks := 0
	flow.Kick = func() { kicks++ }
	_, made := call(t, h, http.MethodPost, "/v1/slack/collector-token", "")
	token := made["token"].(string)

	// 둘 다 꺼져 있으면 가져올 것이 없다(409), 상태는 idle.
	if rec, body := call(t, h, http.MethodPost, "/v1/slack/fetch", "{}"); rec.Code != http.StatusConflict {
		t.Fatalf("fetch while everything is off: %d %v", rec.Code, body)
	}
	if _, st := call(t, h, http.MethodGet, "/v1/slack/fetch", ""); st["state"] != "idle" || st["collector"] != true {
		t.Fatalf("idle state %v", st)
	}
	call(t, h, http.MethodPut, "/v1/slack/settings", `{"enabled":true,"intervalHours":24,"days":7,"dailyCap":20,"ack":true}`)
	_, member := call(t, h, http.MethodPost, "/v1/members", `{"displayName":"김지은","principlesAck":true}`)
	id := member["id"].(string)

	// 켜졌지만 슬랙 사용자 ID 가 있는 팀원이 0명(사람 목록도 꺼짐)이면 요청을 남기지 않고 그 사실을 알린다(409).
	if rec, body := call(t, h, http.MethodPost, "/v1/slack/fetch", "{}"); rec.Code != http.StatusConflict || fmt.Sprint(body["error"].(map[string]any)["key"]) != "slack.no_targets" {
		t.Fatalf("fetch with no member to import from: %d %v", rec.Code, body)
	}
	if _, st := call(t, h, http.MethodGet, "/v1/slack/fetch", ""); st["state"] != "idle" {
		t.Fatalf("a request was left %v", st)
	}

	// 팀원을 슬랙 사용자로 고르면(슬랙 ID 붙임) 그 팀원만 요청된다.
	call(t, h, http.MethodPatch, "/v1/members/"+id, `{"slackName":"U0JIEUN01"}`)
	_, waiting := collect(t, h, http.MethodGet, "/v1/collect/slack/request", token, "")
	req := waiting["request"].(map[string]any)
	if fmt.Sprint(req["members"]) != fmt.Sprintf("[%s]", id) || req["all"] != nil || kicks != 1 {
		t.Fatalf("member pick request %v kicks %d", req, kicks)
	}
	// 같은 ID 로 다시 저장하면 새 요청이 아니다. 지금 가져오기는 같은 기다리는 요청에 합쳐진다(id 그대로, all).
	call(t, h, http.MethodPatch, "/v1/members/"+id, `{"slackName":"U0JIEUN01"}`)
	rec, st := call(t, h, http.MethodPost, "/v1/slack/fetch", "{}")
	if rec.Code != http.StatusAccepted || st["state"] != "requested" || kicks != 2 {
		t.Fatalf("fetch %d %v kicks %d", rec.Code, st, kicks)
	}
	_, waiting = collect(t, h, http.MethodGet, "/v1/collect/slack/request", token, "")
	merged := waiting["request"].(map[string]any)
	if merged["id"] != req["id"] || merged["all"] != true || merged["members"] != nil {
		t.Fatalf("merged %v (was %v)", merged, req)
	}
	rid := merged["id"].(string)

	// 수집기가 맡는다 — 한 번만.
	if rec, _ := collect(t, h, http.MethodPost, "/v1/collect/slack/request/start", token, `{"id":"`+rid+`"}`); rec.Code != http.StatusOK {
		t.Fatalf("start %d", rec.Code)
	}
	if rec, _ := collect(t, h, http.MethodPost, "/v1/collect/slack/request/start", token, `{"id":"`+rid+`"}`); rec.Code != http.StatusConflict {
		t.Fatalf("second start %d", rec.Code)
	}
	if _, w := collect(t, h, http.MethodGet, "/v1/collect/slack/request", token, ""); w["request"] != nil {
		t.Fatalf("waiting while running: %v", w)
	}
	if _, st = call(t, h, http.MethodGet, "/v1/slack", ""); st["fetch"].(map[string]any)["state"] != "running" {
		t.Fatalf("status while running %v", st["fetch"])
	}

	// 그 실행은 주기 안이어도 그 팀원을 대상으로 받고, 같은 주기에 두 번째 업로드도 받는다.
	// 빈 업로드도 한 번의 가져오기(주기 검사 대상)다 — 후보 뽑기(모델)는 돌지 않는다.
	upload := func(run string) int {
		body := fmt.Sprintf(`{"runId":%q,"memberId":%q,"messages":[]}`, run, id)
		rec, _ := collect(t, h, http.MethodPost, "/v1/collect/slack/messages", token, body)
		return rec.Code
	}
	if code := upload("hourly1"); code != http.StatusOK {
		t.Fatalf("first upload %d", code)
	}
	if code := upload("hourly2"); code != http.StatusTooManyRequests {
		t.Fatalf("a regular run within the interval: %d", code)
	}
	if _, tg := collect(t, h, http.MethodGet, "/v1/collect/slack/targets", token, ""); fmt.Sprint(tg["targets"]) != "[]" {
		t.Fatalf("regular targets within the interval %v", tg["targets"])
	}
	if _, tg := collect(t, h, http.MethodGet, "/v1/collect/slack/targets?request="+rid, token, ""); len(tg["targets"].([]any)) != 1 {
		t.Fatalf("request targets %v", tg["targets"])
	}
	if code := upload(rid); code != http.StatusOK {
		t.Fatalf("the request run within the interval: %d", code)
	}

	// 실행 중에 들어온 요청은 다음 요청으로 기다린다.
	call(t, h, http.MethodPost, "/v1/slack/fetch", "{}")
	if rec, _ := collect(t, h, http.MethodPost, "/v1/collect/slack/request/finish", token, `{"id":"other","messages":1,"people":0,"error":""}`); rec.Code != http.StatusConflict {
		t.Fatalf("finish of another request %d", rec.Code)
	}
	collect(t, h, http.MethodPost, "/v1/collect/slack/request/finish", token, `{"id":"`+rid+`","messages":1,"people":0,"error":""}`)
	_, w := collect(t, h, http.MethodGet, "/v1/collect/slack/request", token, "")
	next, _ := w["request"].(map[string]any)
	if next == nil || next["id"] == rid {
		t.Fatalf("the merged next request %v", w)
	}
	// 상태: 기다리는 요청이 있으면 requested. 15분이 지나면 수집기가 응답하지 않는다고 알린다.
	if _, st := call(t, h, http.MethodGet, "/v1/slack/fetch", ""); st["state"] != "requested" || st["collectorSilent"] != false {
		t.Fatalf("requested %v", st)
	}
	clock = clock.Add(16 * time.Minute)
	if _, st := call(t, h, http.MethodGet, "/v1/slack/fetch", ""); st["collectorSilent"] != true {
		t.Fatalf("silent collector %v", st)
	}
	// 맡고 끝을 못 알리면 30분 뒤 실패(collector_timeout)로 닫힌다.
	collect(t, h, http.MethodPost, "/v1/collect/slack/request/start", token, `{"id":"`+next["id"].(string)+`"}`)
	clock = clock.Add(31 * time.Minute)
	if _, st := call(t, h, http.MethodGet, "/v1/slack/fetch", ""); st["state"] != "failed" || st["error"] != "collector_timeout" {
		t.Fatalf("timed out run %v", st)
	}
	// 실패를 알리면 그 이유가 남는다(모르는 코드는 collector_error).
	call(t, h, http.MethodPost, "/v1/slack/fetch", "{}")
	_, w = collect(t, h, http.MethodGet, "/v1/collect/slack/request", token, "")
	last := w["request"].(map[string]any)["id"].(string)
	collect(t, h, http.MethodPost, "/v1/collect/slack/request/start", token, `{"id":"`+last+`"}`)
	collect(t, h, http.MethodPost, "/v1/collect/slack/request/finish", token, `{"id":"`+last+`","messages":0,"people":0,"error":"rm -rf"}`)
	if _, st := call(t, h, http.MethodGet, "/v1/slack/fetch", ""); st["state"] != "failed" || st["error"] != "collector_error" || st["finishedAt"] == nil {
		t.Fatalf("failed %v", st)
	}
}

// 사람 목록 스위치를 처음(꺼짐→켜짐) 켜면 바로 한 번 사람 목록을 요청한다. 팀원 글 가져오기가 꺼져 있으면
// 팀원을 골라도 요청하지 않는다. 요청 실행에서는 사람 목록이 due 다.
func TestSlackFetchTriggers(t *testing.T) {
	h, flow := slackRouter(t, true)
	_, made := call(t, h, http.MethodPost, "/v1/slack/collector-token", "")
	token := made["token"].(string)
	_, member := call(t, h, http.MethodPost, "/v1/members", `{"displayName":"김지은","principlesAck":true}`)
	call(t, h, http.MethodPatch, "/v1/members/"+member["id"].(string), `{"slackName":"U0JIEUN01"}`)
	if req, _ := flow.Waiting(t.Context()); req != nil {
		t.Fatalf("a member pick with 팀원 글 가져오기 off made a request: %+v", req)
	}
	call(t, h, http.MethodPut, "/v1/slack/people/settings", `{"enabled":true}`)
	req, _ := flow.Waiting(t.Context())
	if req == nil || !req.People || req.All || len(req.Members) != 0 {
		t.Fatalf("first switch-on request %+v", req)
	}
	collect(t, h, http.MethodPost, "/v1/collect/slack/request/start", token, `{"id":"`+req.ID+`"}`)
	collect(t, h, http.MethodPost, "/v1/collect/slack/request/finish", token, `{"id":"`+req.ID+`","messages":0,"people":3,"error":""}`)
	// 이미 켜진 스위치를 다시 켜도 새 요청이 아니다.
	call(t, h, http.MethodPut, "/v1/slack/people/settings", `{"enabled":true}`)
	if again, _ := flow.Waiting(t.Context()); again != nil {
		t.Fatalf("a second switch-on made a request: %+v", again)
	}
	if _, st := call(t, h, http.MethodGet, "/v1/slack/fetch", ""); st["state"] != "done" || st["people"] != float64(3) {
		t.Fatalf("done %v", st)
	}
	// 요청 실행에서만 사람 목록이 바로 due(받은 지 24시간 안이어도).
	call(t, h, http.MethodPost, "/v1/slack/fetch", "{}")
	req, _ = flow.Waiting(t.Context())
	collect(t, h, http.MethodPost, "/v1/collect/slack/request/start", token, `{"id":"`+req.ID+`"}`)
	collect(t, h, http.MethodPost, "/v1/collect/slack/people", token, `{"runId":"r1","people":[{"id":"U0MINSU01","name":"김민수"}]}`)
	if _, tg := collect(t, h, http.MethodGet, "/v1/collect/slack/targets", token, ""); tg["people"].(map[string]any)["due"] != false {
		t.Fatalf("regular run due after a sync %v", tg["people"])
	}
	if _, tg := collect(t, h, http.MethodGet, "/v1/collect/slack/targets?request="+req.ID, token, ""); tg["people"].(map[string]any)["due"] != true {
		t.Fatalf("request run not due %v", tg["people"])
	}
}
