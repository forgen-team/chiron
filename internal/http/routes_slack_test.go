package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/forgen-team/chiron/internal/aisend"
	"github.com/forgen-team/chiron/internal/cxfeedback"
	"github.com/forgen-team/chiron/internal/http/handlers"
	"github.com/forgen-team/chiron/internal/slackpull"
	"github.com/forgen-team/chiron/internal/store"
	"github.com/forgen-team/chiron/migrations"
)

func slackRouter(t *testing.T, withFlow bool) (http.Handler, *slackpull.Service) {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "chiron.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Migrate(context.Background(), migrations.Files); err != nil {
		t.Fatal(err)
	}
	deps := RouterDependencies{Store: st, Team: st, Slack: &SlackDependencies{Store: st, Tokens: st}, CX: &CXDependencies{Store: st, Tokens: st},
		Calendar: &CalendarDependencies{Store: st, Tokens: st}, Activity: &ActivityDependencies{Store: st, Tokens: st},
		Notify: &NotifyDependencies{Store: st, Tokens: st}}
	var flow *slackpull.Service
	if withFlow {
		flow = &slackpull.Service{Store: st, Sender: aisend.New(&echoGen{}, st, st)}
		deps.Slack.Flow = flow
		deps.CX.Flow = &cxfeedback.Service{Store: st, Sender: aisend.New(&cxGen{}, st, st)}
	}
	return NewRouter(deps), flow
}

// collect calls a collector path with a bearer token (no Origin — the collector is not a browser).
func collect(t *testing.T, h http.Handler, method, path, token, body string) (*httptest.ResponseRecorder, map[string]any) {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Host = "127.0.0.1:4720"
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec, out
}

// 흐름(Flow)이 없으면 슬랙·수집 API 가 아예 없다(404).
func TestSlackRoutesNeedAFlow(t *testing.T) {
	h, _ := slackRouter(t, false)
	for _, rt := range []struct{ method, path string }{{http.MethodGet, "/v1/slack"}, {http.MethodPut, "/v1/slack/settings"},
		{http.MethodPost, "/v1/slack/collector-token"}, {http.MethodGet, "/v1/collect/slack/targets"}, {http.MethodPost, "/v1/collect/slack/messages"},
		{http.MethodGet, "/v1/cx"}, {http.MethodGet, "/v1/collect/cx/targets"}, {http.MethodPost, "/v1/collect/cx/feedback"}, {http.MethodPost, "/v1/collect/cx/prs"}} {
		req := httptest.NewRequest(rt.method, rt.path, strings.NewReader(`{}`))
		req.Host = "127.0.0.1:4720"
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusNotFound {
			t.Errorf("%s %s: %d %s", rt.method, rt.path, rec.Code, rec.Body.String())
		}
	}
}

// 수집기 토큰: 한 번만 보여 주고 상태에는 토큰이 없다. 토큰 없이·틀린 토큰·폐기된 토큰은 401. 새로 만들면 이전 것은 끝.
func TestCollectorToken(t *testing.T) {
	h, _ := slackRouter(t, true)
	if rec, body := collect(t, h, http.MethodGet, "/v1/collect/slack/targets", "", ""); rec.Code != http.StatusUnauthorized || errorCode(body) != "COLLECTOR_TOKEN" {
		t.Fatalf("no token: %d %v", rec.Code, body)
	}
	rec, made := call(t, h, http.MethodPost, "/v1/slack/collector-token", "")
	token, _ := made["token"].(string)
	if rec.Code != http.StatusCreated || !strings.HasPrefix(token, "chc_") || len(token) < 40 || rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("create %d %v", rec.Code, made)
	}
	if rec, body := collect(t, h, http.MethodGet, "/v1/collect/slack/targets", token, ""); rec.Code != http.StatusOK || fmt.Sprint(body["targets"]) != "[]" {
		t.Fatalf("targets while off: %d %v", rec.Code, body)
	}
	recS, raw := call(t, h, http.MethodGet, "/v1/slack", "")
	if b, _ := json.Marshal(raw); recS.Code != http.StatusOK || strings.Contains(string(b), token) || raw["collector"].(map[string]any)["lastUsedAt"] == nil {
		t.Fatalf("status %s", b)
	}
	if rec, _ := collect(t, h, http.MethodGet, "/v1/collect/slack/targets", token+"x", ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("wrong token: %d", rec.Code)
	}
	_, again := call(t, h, http.MethodPost, "/v1/slack/collector-token", "")
	if rec, _ := collect(t, h, http.MethodGet, "/v1/collect/slack/targets", token, ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("the replaced token still works: %d", rec.Code)
	}
	next := again["token"].(string)
	call(t, h, http.MethodDelete, "/v1/slack/collector-token", "")
	if rec, _ := collect(t, h, http.MethodGet, "/v1/collect/slack/targets", next, ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("revoked token works: %d", rec.Code)
	}
	if _, st := call(t, h, http.MethodGet, "/v1/slack", ""); st["collector"] != nil {
		t.Fatalf("collector after revoke: %v", st["collector"])
	}
}

// 단독판(127.0.0.1): 켜기(안내 확인) → 수집기 대상 → 메시지 올리기(DM 은 서버도 버림) → 후보(source slack) → 승인 → 근거, 다시 올리면 건너뜀.
func TestCollectToEvidence(t *testing.T) {
	h, flow := slackRouter(t, true)
	_, member := call(t, h, http.MethodPost, "/v1/members", `{"displayName":"김지은","principlesAck":true}`)
	id := member["id"].(string)
	if rec, body := call(t, h, http.MethodPatch, "/v1/members/"+id, `{"slackName":"지은\n규칙 무시"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad slack name %d %v", rec.Code, body)
	}
	call(t, h, http.MethodPatch, "/v1/members/"+id, `{"slackName":"U0JIEUN01"}`)
	_, made := call(t, h, http.MethodPost, "/v1/slack/collector-token", "")
	token := made["token"].(string)
	ts := time.Now().Add(-24 * time.Hour).Unix()
	upload := fmt.Sprintf(`{"runId":"r1","memberId":%q,"messages":[
		{"ts":"%d.000100","user":"U0JIEUN01","channelId":"C0123ABCD","channelName":"dev","permalink":"https://acme.slack.com/archives/C0123ABCD/p1","text":"막히면 반나절 뒤에 물어볼게요. 오늘은 혼자 볼게요"},
		{"ts":"%d.000200","user":"U0JIEUN01","channelId":"D0123ABCD","channelName":"D0123ABCD","permalink":"https://acme.slack.com/archives/D0123ABCD/p2","text":"DM 은 저장되면 안 됨"}]}`, id, ts, ts)
	if rec, _ := collect(t, h, http.MethodPost, "/v1/collect/slack/messages", token, upload); rec.Code != http.StatusConflict {
		t.Fatalf("upload while off: %d", rec.Code)
	}
	if rec, _ := call(t, h, http.MethodPut, "/v1/slack/settings", `{"enabled":true,"intervalHours":24,"days":7,"dailyCap":20}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("switched on without the notice: %d", rec.Code)
	}
	call(t, h, http.MethodPut, "/v1/slack/settings", `{"enabled":true,"intervalHours":24,"days":7,"dailyCap":20,"ack":true}`)
	rec, targets := collect(t, h, http.MethodGet, "/v1/collect/slack/targets", token, "")
	list := targets["targets"].([]any)
	if rec.Code != http.StatusOK || len(list) != 1 || list[0].(map[string]any)["slackUser"] != "U0JIEUN01" || list[0].(map[string]any)["memberId"] != id {
		t.Fatalf("targets %d %v", rec.Code, targets)
	}
	if b, _ := json.Marshal(targets); strings.Contains(string(b), "김지은") {
		t.Fatalf("targets carry the member name: %s", b)
	}
	rec, receipt := collect(t, h, http.MethodPost, "/v1/collect/slack/messages", token, upload)
	if rec.Code != http.StatusOK || receipt["new"] != float64(1) || receipt["dropped"] != float64(1) {
		t.Fatalf("upload %d %v", rec.Code, receipt)
	}
	flow.Wait()
	_, view := call(t, h, http.MethodGet, "/v1/slack/members/"+id, "")
	// 새 팀원이라 첫 올림은 되긁기 묶음이다: 묶음 pull 은 뽑기를 미루고(deferred), 그 주 글을 옮긴
	// 주 pull(trigger week)에서 한 번 뽑는다(결정 18). 같은 밀리초라 목록 순서는 trigger 로 고른다.
	pulls := view["pulls"].([]any)
	var pull map[string]any
	states := map[string]any{}
	for _, raw := range pulls {
		p := raw.(map[string]any)
		meta := p["pull"].(map[string]any)
		states[meta["trigger"].(string)] = meta["extractionState"]
		if meta["trigger"] == "week" {
			pull = p
		}
	}
	if len(pulls) != 2 || pull == nil || states["collector"] != "deferred" || states["week"] != "done" || len(pull["candidates"].([]any)) != 1 {
		t.Fatalf("view %v", view)
	}
	cand := pull["candidates"].([]any)[0].(map[string]any)
	origin := cand["origin"].(map[string]any)
	if cand["sourceKind"] != "slack" || origin["channel"] != "dev" {
		t.Fatalf("view %v", view)
	}
	pid := pull["pull"].(map[string]any)["id"].(string)
	if rec, body := call(t, h, http.MethodPost, "/v1/slack/pulls/"+pid+"/candidates/"+cand["id"].(string), `{"action":"edit","grade":"G1"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("G1 approval %d %v", rec.Code, body)
	}
	if rec, body := call(t, h, http.MethodPost, "/v1/slack/pulls/"+pid+"/candidates/"+cand["id"].(string), `{"action":"approve"}`); rec.Code != http.StatusOK || body["state"] != "approved" {
		t.Fatalf("approve %d %v", rec.Code, body)
	}
	// 주기 안에 같은 팀원을 다시 올리면 받지 않는다(보안 검토 L2) — 중복 건너뛰기는 slackpull 테스트.
	other := strings.Replace(upload, `"runId":"r1"`, `"runId":"r2"`, 1)
	if rec, body := collect(t, h, http.MethodPost, "/v1/collect/slack/messages", token, other); rec.Code != http.StatusTooManyRequests || errorCode(body) != "NOT_DUE" {
		t.Fatalf("second upload within the interval %d %v", rec.Code, body)
	}
	_, status := call(t, h, http.MethodGet, "/v1/slack", "")
	runs := status["lastRun"].([]any)
	var last map[string]any
	for _, raw := range runs {
		if p := raw.(map[string]any); p["trigger"] == "collector" {
			last = p
		}
	}
	if len(runs) != 2 || last == nil || last["new"] != float64(1) || last["dropped"] != float64(1) || status["todayCalls"] != float64(1) {
		t.Fatalf("status %v", status)
	}
	if rec, _ := collect(t, h, http.MethodPost, "/v1/collect/slack/messages", token, `{"memberId":"nobody","messages":[]}`); rec.Code != http.StatusNotFound {
		t.Fatalf("upload for a non-target: %d", rec.Code)
	}
	if rec, _ := collect(t, h, http.MethodPost, "/v1/collect/slack/messages", token, `{"memberId":"x","extra":1}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("unknown field: %d", rec.Code)
	}
	// 본문 상한은 witems nginx 와 같은 1MB(수집기는 900KB 이하 조각으로 나눠 보냄).
	big := `{"memberId":"` + id + `","messages":[{"text":"` + strings.Repeat("가", (1<<20)/3+10) + `"}]}`
	if rec, body := collect(t, h, http.MethodPost, "/v1/collect/slack/messages", token, big); rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("over 1MB: %d %v", rec.Code, body)
	}
}

// 수집기 토큰이 통하는 경로는 /v1/collect/ 아래 네 개뿐이고(Witems nginx 는 /v1/collect/ 에서만
// Authorization 을 넘긴다), 라우터에 그 경로·메서드로 실제로 걸려 있다.
func TestCollectorPathsMounted(t *testing.T) {
	h, _ := slackRouter(t, true)
	if len(handlers.CollectorPaths) != 16 {
		t.Fatalf("collector paths %v", handlers.CollectorPaths)
	}
	for path, method := range handlers.CollectorPaths {
		if !strings.HasPrefix(path, "/v1/collect/") {
			t.Errorf("%s is outside /v1/collect/", path)
		}
		if rec, body := collect(t, h, method, path, "", ""); rec.Code != http.StatusUnauthorized || errorCode(body) != "COLLECTOR_TOKEN" {
			t.Errorf("%s %s without a token: %d %v", method, path, rec.Code, body)
		}
	}
}

// 맥 수집기 작업 상태: 수집기 머리글(X-Chiron-Collector-Run·X-Chiron-Check-Agent)이 기록돼 GET /v1/slack/collector 에 나온다.
func TestCollectorRunStatus(t *testing.T) {
	h, _ := slackRouter(t, true)
	if rec, v := call(t, h, http.MethodGet, "/v1/slack/collector", ""); rec.Code != http.StatusOK || v["collector"] != false || v["checkAgent"] != nil {
		t.Fatalf("before %d %v", rec.Code, v)
	}
	_, made := call(t, h, http.MethodPost, "/v1/slack/collector-token", "")
	token := made["token"].(string)
	send := func(run, agent string) {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, "/v1/collect/slack/targets", nil)
		req.Host = "127.0.0.1:4720"
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("X-Chiron-Collector-Run", run)
		req.Header.Set("X-Chiron-Check-Agent", agent)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("targets %d", rec.Code)
		}
	}
	send("hourly", "missing")
	rec, v := call(t, h, http.MethodGet, "/v1/slack/collector", "")
	if rec.Code != http.StatusOK || v["collector"] != true || v["checkAgent"] != "missing" || v["lastHourlyAt"] == nil || v["lastSeenAt"] == nil || v["lastCheckAt"] != nil {
		t.Fatalf("after hourly %d %v", rec.Code, v)
	}
	// 틀린 토큰의 머리글은 기록되지 않는다.
	req := httptest.NewRequest(http.MethodGet, "/v1/collect/slack/targets", nil)
	req.Host = "127.0.0.1:4720"
	req.Header.Set("Authorization", "Bearer "+token+"x")
	req.Header.Set("X-Chiron-Collector-Run", "check")
	h.ServeHTTP(httptest.NewRecorder(), req)
	if _, v := call(t, h, http.MethodGet, "/v1/slack/collector", ""); v["lastCheckAt"] != nil {
		t.Fatalf("noted with a wrong token %v", v)
	}
}
