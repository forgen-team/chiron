package handlers

import (
	"strings"
	"testing"

	"github.com/forgen-team/chiron/internal/i18n"
)

// Witems app mode: every code llm.GatewayErrorCode can report for a gateway
// that is down or misconfigured has a fix-it text (S0-2 남은 일).
func TestGatewayCodesHaveFixSteps(t *testing.T) {
	for _, code := range []string{"gateway_unreachable", "gateway_not_configured", "unauthorized", "queue_full", "daily_cap_reached", "client_timeout"} {
		msg, _ := fixSteps(code)
		if msg == "" {
			t.Errorf("%s: no message", code)
		}
	}
	// 문구(배너·503)에는 운영 이름이 없고, 운영 조치는 steps(설정 상세)에만 있다.
	for _, code := range []string{"gateway_unreachable", "gateway_not_configured", "unauthorized", "queue_full", "daily_cap_reached", "client_timeout", "claude_unavailable", "claude_not_logged_in", "claude_rate_limited"} {
		msg, _ := fixSteps(code)
		for _, banned := range []string{"claude-gateway", "CLAUDE_GATEWAY_URL", "WITEMS_INTERNAL_TOKEN", "host.docker.internal", "게이트웨이"} {
			if strings.Contains(msg, banned) {
				t.Errorf("%s: message has %q: %s", code, banned, msg)
			}
		}
		if msg != "" && strings.Count(msg, "\n") > 0 {
			t.Errorf("%s: message is not one line", code)
		}
	}
	if msg, steps := fixSteps("gateway_unreachable"); msg == "" || len(steps) == 0 || !strings.Contains(steps[0], "claude-gateway") {
		t.Fatalf("gateway_unreachable: %q %v", msg, steps)
	}
	for _, code := range []string{"gateway_unreachable", "something_else"} {
		if key := unavailableKey(code); i18n.T(key) == key {
			t.Fatalf("%s: 503 message missing for %s", code, key)
		}
	}
}
