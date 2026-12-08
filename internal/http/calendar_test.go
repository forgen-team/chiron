package httpapi

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
)

// 캘린더 연결(019) API: 기본 꺼짐, 켜면 수집기가 기간·팀원 이메일을 받고, 1:1 메타데이터만 올린다.
// 제목·설명·장소 같은 칸은 계약에 없어 400. 준비 중 면담에 날짜와 캘린더 시각이 들어간다(오늘 화면 규칙은 store 테스트).
func TestCalendarAPI(t *testing.T) {
	h, _ := slackRouter(t, true)
	_, made := call(t, h, http.MethodPost, "/v1/slack/collector-token", "")
	token := made["token"].(string)
	if rec, body := collect(t, h, http.MethodGet, "/v1/collect/calendar/targets", token, ""); rec.Code != http.StatusConflict {
		t.Fatalf("targets while off: %d %v", rec.Code, body)
	}
	if rec, body := call(t, h, http.MethodPost, "/v1/members", `{"displayName":"지은","calendarEmail":"지은@회사","principlesAck":true}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad e-mail: %d %v", rec.Code, body)
	}
	rec, m := call(t, h, http.MethodPost, "/v1/members", `{"displayName":"지은","calendarEmail":" Jieun@Acme.Example ","principlesAck":true}`)
	if rec.Code != http.StatusCreated || m["calendarEmail"] != "jieun@acme.example" {
		t.Fatalf("member %d %v", rec.Code, m)
	}
	memberID := m["id"].(string)
	if rec, body := call(t, h, http.MethodPut, "/v1/calendar/settings", `{"enabled":true}`); rec.Code != http.StatusOK || body["enabled"] != true {
		t.Fatalf("on: %d %v", rec.Code, body)
	}
	if rec, _ := collect(t, h, http.MethodGet, "/v1/collect/calendar/targets", "", ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("no token: %d", rec.Code)
	}
	rec, targets := collect(t, h, http.MethodGet, "/v1/collect/calendar/targets", token, "")
	if rec.Code != http.StatusOK || !strings.Contains(fmt.Sprint(targets["members"]), "jieun@acme.example") {
		t.Fatalf("targets %d %v", rec.Code, targets)
	}
	from, to := targets["from"].(string), targets["to"].(string)
	start := time.Now().Add(26 * time.Hour).UTC().Truncate(time.Minute)
	ev := fmt.Sprintf(`{"eventId":"abc123_20261201","memberId":%q,"start":%q,"end":%q`, memberID, start.Format(time.RFC3339), start.Add(30*time.Minute).Format(time.RFC3339))
	upload := func(events string, extra string) string {
		return fmt.Sprintf(`{"from":%q,"to":%q,"events":[%s],"unmatched":1%s}`, from, to, events, extra)
	}
	for name, body := range map[string]string{
		"summary":     upload(ev+`,"summary":"연봉 면담"}`, ""),
		"description": upload(ev+`,"description":"메모"}`, ""),
		"attendees":   upload(ev+`}`, `,"attendees":["a@b.c"]`),
		"location":    upload(ev+`,"location":"3층"}`, ""),
	} {
		if rec, resp := collect(t, h, http.MethodPost, "/v1/collect/calendar/events", token, body); rec.Code != http.StatusBadRequest {
			t.Errorf("%s accepted: %d %v", name, rec.Code, resp)
		}
	}
	other := fmt.Sprintf(`{"eventId":"x1","memberId":"nobody","start":%q,"end":%q}`, start.Format(time.RFC3339), start.Add(time.Hour).Format(time.RFC3339))
	if rec, body := collect(t, h, http.MethodPost, "/v1/collect/calendar/events", token, upload(other, "")); rec.Code != http.StatusBadRequest || errorCode(body) != "NOT_DESIGNATED" {
		t.Fatalf("other member %d %v", rec.Code, body)
	}
	if rec, body := collect(t, h, http.MethodPost, "/v1/collect/calendar/events", token, upload(ev+`}`, "")); rec.Code != http.StatusOK || body["created"] != 1.0 {
		t.Fatalf("events %d %v", rec.Code, body)
	}
	_, prep := call(t, h, http.MethodGet, "/v1/members/"+memberID+"/prep", "")
	p := prep["prep"].(map[string]any)
	if p["scheduledAt"] == nil || p["calendar"] == nil || p["calendar"].(map[string]any)["conflict"] != false {
		t.Fatalf("prep %v", p)
	}
	_, status := call(t, h, http.MethodGet, "/v1/calendar", "")
	if status["enabled"] != true || status["syncedAt"] == nil || status["unmatched"] != 1.0 || status["events"] != 1.0 {
		t.Fatalf("status %v", status)
	}
	if rec, body := collect(t, h, http.MethodPost, "/v1/collect/calendar/events", token, fmt.Sprintf(`{"from":%q,"to":%q,"events":[],"unmatched":0,"error":"google_auth"}`, from, to)); rec.Code != http.StatusOK {
		t.Fatalf("error upload %d %v", rec.Code, body)
	}
	if _, status = call(t, h, http.MethodGet, "/v1/calendar", ""); status["error"] != "google_auth" {
		t.Fatalf("status error %v", status)
	}
	if rec, body := call(t, h, http.MethodPut, "/v1/calendar/settings", `{"enabled":false}`); rec.Code != http.StatusOK || body["events"] != 0.0 {
		t.Fatalf("off: %d %v", rec.Code, body)
	}
}
