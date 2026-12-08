package handlers

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/forgen-team/chiron/internal/claudecli"
	"github.com/forgen-team/chiron/internal/i18n"
)

func TestDemoBlocked(t *testing.T) {
	for _, tc := range []struct {
		method, path string
		want         bool
	}{
		{http.MethodGet, "/v1/collect/slack/targets", true},
		{http.MethodPost, "/v1/collect/cx/prs", true},
		{http.MethodPost, "/v1/slack/fetch", true},
		{http.MethodPut, "/v1/slack/settings", true},
		{http.MethodDelete, "/v1/slack/collector-token", true},
		{http.MethodPost, "/v1/cx/suggest", true},
		{http.MethodGet, "/v1/slack", false},
		{http.MethodGet, "/v1/slack/fetch", false},
		{http.MethodGet, "/v1/cx/features", false},
		{http.MethodPost, "/v1/members", false},
		{http.MethodPost, "/v1/slackish", false},
		// 캘린더·코드 호스트·Jira 설정은 막지 않는다 — 막힘 문구도 이 이름을 말하지 않는다(TestDemoMessageNamesOnlyWhatIsBlocked).
		{http.MethodPut, "/v1/calendar/settings", false},
		{http.MethodPut, "/v1/activity/settings", false},
	} {
		if got := demoBlocked(tc.method, tc.path); got != tc.want {
			t.Errorf("%s %s blocked = %v, want %v", tc.method, tc.path, got, tc.want)
		}
	}
}

type demoClaude struct{}

func (demoClaude) Status(context.Context) claudecli.Status {
	return claudecli.Status{Code: CodeDemoMode}
}

func TestStatusSaysDemo(t *testing.T) {
	h := &StatusHandler{Claude: demoClaude{}, AppVersion: "x", Demo: true}
	rec := httptest.NewRecorder()
	h.Status(rec, httptest.NewRequest(http.MethodGet, "/v1/status", nil))
	body := rec.Body.String()
	if !strings.Contains(body, `"demo":true`) || !strings.Contains(body, `"messageKey":"status.demo"`) || !strings.Contains(body, "The example team does not use AI") {
		t.Errorf("status %s", body)
	}
	rec = httptest.NewRecorder()
	(&StatusHandler{Claude: demoClaude{}}).Status(rec, httptest.NewRequest(http.MethodGet, "/v1/status", nil))
	if strings.Contains(rec.Body.String(), `"demo"`) {
		t.Errorf("a normal status carries demo: %s", rec.Body.String())
	}
}

// 막힘 문구는 실제로 막는 것(슬랙·CX 가져오기, 맥 수집기)만 말한다 — 막지 않는 캘린더·GitHub·Jira 이름이 있으면 거짓 안내다(감사 r7).
func TestDemoMessageNamesOnlyWhatIsBlocked(t *testing.T) {
	for lang, want := range map[string][]string{"en": {"Slack", "CX", "collector"}, "ko": {"슬랙", "CX", "수집기"}} {
		msg := i18n.TIn(lang, "demo.no_import")
		for _, w := range want {
			if !strings.Contains(msg, w) {
				t.Errorf("%s: %q does not name %q", lang, msg, w)
			}
		}
		for _, bad := range []string{"GitHub", "GitLab", "Bitbucket", "Jira", "calendar", "Calendar", "캘린더"} {
			if strings.Contains(msg, bad) {
				t.Errorf("%s: %q names %q, which the example team does not block", lang, msg, bad)
			}
		}
	}
}
