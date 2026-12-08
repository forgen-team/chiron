package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
)

// 슬랙 사용자 목록·서로 부른 횟수(014): 수집기가 올리고(꺼져 있으면 409, 본문 칸은 거절) →
// 사용자 화면에서 검색(이름·표시명·이메일, 이름순, 이미 팀원 표시) · 추천(횟수 많은 순, 이미 팀원 제외).
func TestSlackPeopleUploadSearchSuggest(t *testing.T) {
	h, _ := slackRouter(t, true)
	_, made := call(t, h, http.MethodPost, "/v1/slack/collector-token", "")
	token := made["token"].(string)
	people := `{"runId":"r1","people":[
		{"id":"U0JIEUN01","name":"이지은","displayName":"지은","title":"백엔드","email":"jieun@acme.test","imageUrl":"https://avatars.slack-edge.com/j.png"},
		{"id":"U0MINSU01","name":"김민수","email":"not-an-email","imageUrl":"http://insecure.example/m.png"},
		{"id":"U0HANA001","name":"박하나","displayName":"hana_100%"},
		{"id":"USLACKBOT","name":"Slackbot"},
		{"id":"bad id","name":"x"}]}`
	mentions := `{"runId":"r1","since":"2026-08-28","until":"2026-11-26","counts":[
		{"user":"U0JIEUN01","direction":"out","times":3},{"user":"U0JIEUN01","direction":"in","times":4},
		{"user":"U0MINSU01","direction":"out","times":9},
		{"user":"U0HANA001","direction":"sideways","times":5},{"user":"U0HANA001","direction":"in","times":0}]}`
	if rec, _ := collect(t, h, http.MethodPost, "/v1/collect/slack/people", token, people); rec.Code != http.StatusConflict {
		t.Fatalf("people while off: %d", rec.Code)
	}
	if rec, body := collect(t, h, http.MethodGet, "/v1/collect/slack/targets", token, ""); body["people"].(map[string]any)["due"] != false {
		t.Fatalf("due while off: %d %v", rec.Code, body)
	}
	// 팀원 글 가져오기를 켜도 사람 목록 스위치는 따로 — 꺼진 채로 시작하고 수집도 거절한다.
	call(t, h, http.MethodPut, "/v1/slack/settings", `{"enabled":true,"intervalHours":24,"days":7,"dailyCap":20,"ack":true}`)
	if _, body := collect(t, h, http.MethodGet, "/v1/collect/slack/targets", token, ""); body["people"].(map[string]any)["due"] != false {
		t.Fatalf("due with only 팀원 글 가져오기 on: %v", body)
	}
	if _, st := call(t, h, http.MethodGet, "/v1/slack", ""); st["people"].(map[string]any)["enabled"] != false {
		t.Fatalf("people switch on by default: %v", st["people"])
	}
	if _, sug := call(t, h, http.MethodGet, "/v1/slack/people/suggested", ""); sug["enabled"] != false {
		t.Fatalf("suggested while off: %v", sug)
	}
	for path, body := range map[string]string{"/v1/collect/slack/people": people, "/v1/collect/slack/mentions": mentions} {
		if rec, _ := collect(t, h, http.MethodPost, path, token, body); rec.Code != http.StatusConflict {
			t.Fatalf("%s while the switch is off: %d", path, rec.Code)
		}
	}
	if rec, body := call(t, h, http.MethodPut, "/v1/slack/people/settings", `{"enabled":true}`); rec.Code != http.StatusOK || body["enabled"] != true {
		t.Fatalf("switch on: %d %v", rec.Code, body)
	}
	if _, body := collect(t, h, http.MethodGet, "/v1/collect/slack/targets", token, ""); fmt.Sprint(body["people"]) != "map[days:90 due:true]" {
		t.Fatalf("due after switching on: %v", body)
	}
	rec, receipt := collect(t, h, http.MethodPost, "/v1/collect/slack/people", token, people)
	if rec.Code != http.StatusOK || receipt["kept"] != float64(3) || receipt["dropped"] != float64(2) {
		t.Fatalf("people %d %v", rec.Code, receipt)
	}
	if _, body := collect(t, h, http.MethodGet, "/v1/collect/slack/targets", token, ""); body["people"].(map[string]any)["due"] != false {
		t.Fatalf("still due after a full upload: %v", body)
	}
	// 본문 칸(text)은 계약에 없어 통째로 거절된다.
	withText := `{"runId":"r1","since":"2026-08-28","until":"2026-11-26","counts":[{"user":"U0JIEUN01","direction":"out","times":1,"text":"본문"}]}`
	if rec, _ := collect(t, h, http.MethodPost, "/v1/collect/slack/mentions", token, withText); rec.Code != http.StatusBadRequest {
		t.Fatalf("mentions with text: %d", rec.Code)
	}
	if rec, _ := collect(t, h, http.MethodPost, "/v1/collect/slack/mentions", token, `{"runId":"r1","since":"2025-01-01","until":"2026-11-26","counts":[]}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("a period longer than 90 days: %d", rec.Code)
	}
	if rec, body := collect(t, h, http.MethodPost, "/v1/collect/slack/mentions", token, mentions); rec.Code != http.StatusOK || body["kept"] != float64(3) {
		t.Fatalf("mentions %d %v", rec.Code, body)
	}

	// 검색: 이름·표시명·이메일, 이름순, 횟수 없음. 잘못된 이메일·http 사진은 칸만 버린다. % 는 글자 그대로.
	_, found := call(t, h, http.MethodGet, "/v1/slack/people?q=acme", "")
	if names := personNames(found); names != "이지은" {
		t.Fatalf("by e-mail: %s", names)
	}
	_, found = call(t, h, http.MethodGet, "/v1/slack/people?q="+urlq("민"), "")
	if names := personNames(found); names != "김민수" {
		t.Fatalf("by name: %s", names)
	}
	minsu := found["people"].([]any)[0].(map[string]any)
	if minsu["email"] != nil || minsu["imageUrl"] != nil || minsu["memberId"] != nil {
		t.Fatalf("dropped fields kept: %v", minsu)
	}
	_, found = call(t, h, http.MethodGet, "/v1/slack/people?q="+urlq("100%"), "")
	if names := personNames(found); names != "박하나" {
		t.Fatalf("by display name with %%: %s", names)
	}
	if _, found = call(t, h, http.MethodGet, "/v1/slack/people?q=%25", ""); personNames(found) != "박하나" {
		t.Fatalf("%% matched everyone: %s", personNames(found))
	}
	if _, found = call(t, h, http.MethodGet, "/v1/slack/people", ""); personNames(found) != "" || found["syncedAt"] == nil {
		t.Fatalf("empty query: %v", found)
	}
	if b, _ := json.Marshal(found); strings.Contains(string(b), "mentioned") {
		t.Fatalf("search carries counts: %s", b)
	}

	// 추천: 횟수(두 방향 합) 많은 순 — 민수 9, 지은 7. 하나는 횟수 없음.
	_, sug := call(t, h, http.MethodGet, "/v1/slack/people/suggested", "")
	if names := personNames(sug); names != "김민수,이지은" {
		t.Fatalf("suggested %s", names)
	}
	jieun := sug["people"].([]any)[1].(map[string]any)
	if jieun["mentionedByMe"] != float64(3) || jieun["mentionedMe"] != float64(4) || jieun["title"] != "백엔드" {
		t.Fatalf("suggestion %v", jieun)
	}

	// 지은이 팀원이 되면 추천에서 빠지고, 검색에는 이미 팀원으로 나온다(함께 일하지 않게 돼도 추천에 다시 안 나옴).
	_, member := call(t, h, http.MethodPost, "/v1/members", `{"displayName":"이지은","principlesAck":true}`)
	id := member["id"].(string)
	call(t, h, http.MethodPatch, "/v1/members/"+id, `{"slackName":"U0JIEUN01"}`)
	call(t, h, http.MethodPatch, "/v1/members/"+id, `{"archived":true}`)
	if _, sug = call(t, h, http.MethodGet, "/v1/slack/people/suggested", ""); personNames(sug) != "김민수" {
		t.Fatalf("suggested with a member: %s", personNames(sug))
	}
	_, found = call(t, h, http.MethodGet, "/v1/slack/people?q="+urlq("지은"), "")
	if got := found["people"].([]any)[0].(map[string]any)["memberId"]; got != id {
		t.Fatalf("member of the found person: %v", got)
	}
	_, status := call(t, h, http.MethodGet, "/v1/slack", "")
	if p := status["people"].(map[string]any); p["count"] != float64(3) || p["syncedAt"] == nil {
		t.Fatalf("status people %v", p)
	}

	// 다음 회차가 끝까지 올라오면 그 회차에 없던 사람은 지워진다(조각 중간에는 그대로).
	collect(t, h, http.MethodPost, "/v1/collect/slack/people", token, `{"runId":"r2","people":[{"id":"U0MINSU01","name":"김민수"}],"more":true}`)
	if _, status = call(t, h, http.MethodGet, "/v1/slack", ""); status["people"].(map[string]any)["count"] != float64(3) {
		t.Fatalf("a middle part removed people: %v", status["people"])
	}
	collect(t, h, http.MethodPost, "/v1/collect/slack/people", token, `{"runId":"r2","people":[{"id":"U0HANA001","name":"박하나"}]}`)
	if _, status = call(t, h, http.MethodGet, "/v1/slack", ""); status["people"].(map[string]any)["count"] != float64(2) {
		t.Fatalf("after the last part: %v", status["people"])
	}

	// 끄면 받은 목록·횟수·받은 시각을 지우고, 수집 경로는 거절한다.
	call(t, h, http.MethodPut, "/v1/slack/people/settings", `{"enabled":false}`)
	_, status = call(t, h, http.MethodGet, "/v1/slack", "")
	if p := status["people"].(map[string]any); p["enabled"] != false || p["count"] != float64(0) || p["syncedAt"] != nil {
		t.Fatalf("after switching off: %v", p)
	}
	if _, sug = call(t, h, http.MethodGet, "/v1/slack/people/suggested", ""); personNames(sug) != "" {
		t.Fatalf("suggestions after switching off: %v", sug)
	}
	if rec, _ := collect(t, h, http.MethodPost, "/v1/collect/slack/people", token, people); rec.Code != http.StatusConflict {
		t.Fatalf("people upload after switching off: %d", rec.Code)
	}
	if rec, _ := collect(t, h, http.MethodPost, "/v1/collect/slack/mentions", token, mentions); rec.Code != http.StatusConflict {
		t.Fatalf("mentions upload after switching off: %d", rec.Code)
	}
}

func personNames(body map[string]any) string {
	names := []string{}
	list, _ := body["people"].([]any)
	for _, p := range list {
		names = append(names, p.(map[string]any)["name"].(string))
	}
	return strings.Join(names, ",")
}

func urlq(s string) string {
	return strings.NewReplacer("%", "%25", " ", "%20").Replace(s)
}
