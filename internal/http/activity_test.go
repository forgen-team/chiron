package httpapi

import (
	"fmt"
	"net/http"
	"testing"
	"time"
)

// 팀원 추가(024): 추가하면 56일(8주) 되긁기가 시작되고, 읽는 범위가 없으면 그 출처는 꺼짐으로 닫힌다.
// 수집기 토큰으로 GitHub 활동을 올리면 활동 탭에 나오고, 범위 밖 저장소는 버려진다.
func TestAddMemberBackfillAndActivity(t *testing.T) {
	h, _ := slackRouter(t, true)
	rec, member := call(t, h, http.MethodPost, "/v1/members", `{"displayName":"윤도윤","githubLogin":"dyoon","principlesAck":true}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create %d %v", rec.Code, member)
	}
	id := member["id"].(string)
	rec, bf := call(t, h, http.MethodGet, "/v1/members/"+id+"/backfill", "")
	if rec.Code != http.StatusOK || bf["days"] != float64(56) || bf["requestedAt"] == nil {
		t.Fatalf("backfill %d %v", rec.Code, bf)
	}
	steps := map[string]string{}
	for _, s := range bf["steps"].([]any) {
		step := s.(map[string]any)
		steps[step["key"].(string)] = step["state"].(string)
	}
	if steps["github"] != "off" || steps["jira"] != "off" {
		t.Fatalf("steps without a scope %v", steps)
	}

	if rec, body := call(t, h, http.MethodPut, "/v1/activity/settings", `{"githubScope":["acme-pay"],"jiraSite":"","jiraProjects":[]}`); rec.Code != http.StatusOK {
		t.Fatalf("settings %d %v", rec.Code, body)
	}
	if rec, body := call(t, h, http.MethodPut, "/v1/activity/settings", `{"githubScope":["bad scope"],"jiraSite":"evil.example.com","jiraProjects":[]}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad settings %d %v", rec.Code, body)
	}
	// 범위를 정한 뒤 추가한 팀원은 GitHub 되긁기를 기다린다(앞의 팀원은 꺼짐 그대로).
	rec, member = call(t, h, http.MethodPost, "/v1/members", `{"displayName":"한서준","githubLogin":"sjhan","principlesAck":true}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create %d %v", rec.Code, member)
	}
	first := id
	id = member["id"].(string)
	// 앞의 팀원은 요청 때 범위가 없어 꺼짐 그대로('연결 안 됨'), 계정 없는 새 팀원은 '계정 없음'.
	_, bf = call(t, h, http.MethodGet, "/v1/members/"+first+"/backfill", "")
	if step := bf["steps"].([]any)[1].(map[string]any); step["state"] != "off" || step["error"] != nil {
		t.Fatalf("github step of the first member %v", step)
	}
	_, bare := call(t, h, http.MethodPost, "/v1/members", `{"displayName":"오하린","principlesAck":true}`)
	_, bf = call(t, h, http.MethodGet, "/v1/members/"+bare["id"].(string)+"/backfill", "")
	if step := bf["steps"].([]any)[1].(map[string]any); step["state"] != "off" || step["error"] != "no_account" {
		t.Fatalf("github step without an account %v", step)
	}
	_, made := call(t, h, http.MethodPost, "/v1/slack/collector-token", "")
	token := made["token"].(string)
	rec, targets := collect(t, h, http.MethodGet, "/v1/collect/activity/targets", token, "")
	gh, _ := targets["github"].(map[string]any)
	if rec.Code != http.StatusOK || gh == nil || len(gh["members"].([]any)) != 2 || gh["members"].([]any)[1].(map[string]any)["backfill"] != true || targets["jira"] != nil {
		t.Fatalf("targets %d %v", rec.Code, targets)
	}
	at := time.Now().Add(-48 * time.Hour).UTC().Format(time.RFC3339)
	upload := fmt.Sprintf(`{"memberId":%q,"source":"g","events":[
		{"extId":"acme-pay/api#7:pr_opened","kind":"pr_opened","key":"#7","title":"재시도 추가","state":"open","place":"acme-pay/api","at":%q,"url":"https://github.com/acme-pay/api/pull/7"},
		{"extId":"other/x#1:pr_opened","kind":"pr_opened","key":"#1","title":"범위 밖","state":"open","place":"other/x","at":%q,"url":"https://github.com/other/x/pull/1"}]}`, id, at, at)
	rec, got := collect(t, h, http.MethodPost, "/v1/collect/activity/events", token, upload)
	if rec.Code != http.StatusOK || got["kept"] != float64(1) || got["dropped"] != float64(1) {
		t.Fatalf("upload %d %v", rec.Code, got)
	}
	if rec, body := collect(t, h, http.MethodPost, "/v1/collect/activity/events", token, `{"memberId":"nobody","source":"g","events":[]}`); rec.Code != http.StatusBadRequest || errorCode(body) == "" {
		t.Fatalf("not a target %d %v", rec.Code, body)
	}
	rec, view := call(t, h, http.MethodGet, "/v1/members/"+id+"/activity", "")
	items := view["items"].([]any)
	if rec.Code != http.StatusOK || len(items) != 1 || items[0].(map[string]any)["title"] != "재시도 추가" || view["sources"].(map[string]any)["github"] != true {
		t.Fatalf("activity %d %v", rec.Code, view)
	}
	_, bf = call(t, h, http.MethodGet, "/v1/members/"+id+"/backfill", "")
	for _, s := range bf["steps"].([]any) {
		if step := s.(map[string]any); step["key"] == "github" && (step["state"] != "done" || step["count"] != float64(1)) {
			t.Fatalf("github step after the upload %v", step)
		}
	}

	if rec, _ := call(t, h, http.MethodPut, "/v1/activity/settings", `{"githubScope":[],"jiraSite":"","jiraProjects":[]}`); rec.Code != http.StatusOK {
		t.Fatalf("off %d", rec.Code)
	}
	if rec, body := collect(t, h, http.MethodPost, "/v1/collect/activity/events", token, upload); rec.Code != http.StatusConflict {
		t.Fatalf("upload while off %d %v", rec.Code, body)
	}
	if _, view := call(t, h, http.MethodGet, "/v1/members/"+id+"/activity", ""); len(view["items"].([]any)) != 0 {
		t.Fatalf("switching GitHub off keeps its events %v", view["items"])
	}
}

// 코드 호스트 목록(031): 화면이 [목록 읽기]를 누르면 수집기 대상에 오르고, 수집기 토큰으로 올린 목록이 화면에 나온다.
func TestCodeHostCatalogRoutes(t *testing.T) {
	h, _ := slackRouter(t, true)
	if rec, body := call(t, h, http.MethodPost, "/v1/activity/code-hosts/catalog/refresh", `{"kind":"gitlab","host":"git lab"}`); rec.Code != http.StatusBadRequest || errorCode(body) == "" {
		t.Fatalf("bad host %d %v", rec.Code, body)
	}
	rec, asked := call(t, h, http.MethodPost, "/v1/activity/code-hosts/catalog/refresh", `{"kind":"gitlab","host":""}`)
	if rec.Code != http.StatusOK || asked["kind"] != "gitlab" || asked["syncedAt"] != nil {
		t.Fatalf("refresh %d %v", rec.Code, asked)
	}
	_, made := call(t, h, http.MethodPost, "/v1/slack/collector-token", "")
	token := made["token"].(string)
	if rec, _ := collect(t, h, http.MethodPost, "/v1/collect/activity/catalog", "", `{"kind":"gitlab","host":""}`); rec.Code != http.StatusUnauthorized {
		t.Fatalf("no token %d", rec.Code)
	}
	_, targets := collect(t, h, http.MethodGet, "/v1/collect/activity/targets?backfill=1", token, "")
	if cat, _ := targets["catalog"].([]any); len(cat) != 1 {
		t.Fatalf("targets %v", targets)
	}
	up := `{"kind":"gitlab","host":"","owners":[{"path":"grp","name":"Group"}],"repos":[{"path":"grp/api"}],"accounts":[{"id":"jieun","name":"지은"}],"truncated":false}`
	if rec, body := collect(t, h, http.MethodPost, "/v1/collect/activity/catalog", token, up); rec.Code != http.StatusOK || body["repos"] != 1.0 {
		t.Fatalf("upload %d %v", rec.Code, body)
	}
	if rec, body := collect(t, h, http.MethodPost, "/v1/collect/activity/catalog", token, `{"kind":"gitlab","host":"","body":"x"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("unknown field %d %v", rec.Code, body)
	}
	rec, view := call(t, h, http.MethodGet, "/v1/activity/code-hosts/catalog", "")
	hosts, _ := view["hosts"].([]any)
	if rec.Code != http.StatusOK || len(hosts) != 1 {
		t.Fatalf("catalog %d %v", rec.Code, view)
	}
	if got := hosts[0].(map[string]any); got["syncedAt"] == nil || len(got["repos"].([]any)) != 1 || got["accounts"].([]any)[0].(map[string]any)["name"] != "지은" {
		t.Fatalf("host %v", got)
	}
}

// r7 N2: 범위만 저장하면 GET /v1/activity/reads 는 "waiting"(연결됨 아님).
func TestActivityReadsRoute(t *testing.T) {
	h, _ := slackRouter(t, true)
	if rec, _ := call(t, h, http.MethodPut, "/v1/activity/settings", `{"githubScope":["example-team"]}`); rec.Code != http.StatusOK {
		t.Fatalf("put %d", rec.Code)
	}
	rec, body := call(t, h, http.MethodGet, "/v1/activity/reads", "")
	gh, _ := body["github"].(map[string]any)
	jira, _ := body["jira"].(map[string]any)
	if rec.Code != http.StatusOK || gh["state"] != "waiting" || gh["readAt"] != nil || jira["state"] != "off" {
		t.Fatalf("reads %d %v", rec.Code, body)
	}
}
