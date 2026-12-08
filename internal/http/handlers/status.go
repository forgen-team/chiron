package handlers

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"time"

	"github.com/forgen-team/chiron/internal/claudecli"
	"github.com/forgen-team/chiron/internal/i18n"
)

// ClaudeStatusSource reports the AI backend's state: the local claude CLI in
// the standalone app, claude-gateway in the Witems app mode.
type ClaudeStatusSource interface {
	Status(ctx context.Context) claudecli.Status
}

// StatusHandler serves GET /v1/status for the UI's AI banner and settings.
type StatusHandler struct {
	Claude     ClaudeStatusSource
	AppVersion string
	DataDir    string
	// Demo: 예시 팀(chiron --demo)으로 떠 있다 — 화면이 한 줄 배지를 보인다.
	Demo bool
}

// CodeDemoMode is the AI status code of the 예시 모드: AI 를 부르지 않는다.
const CodeDemoMode = "demo_mode"

type statusResponse struct {
	Claude claudecli.Status `json:"claude"`
	// Message and Steps are the fix-it texts when Claude is not usable, in the
	// server language; MessageKey and StepKeys are their message keys.
	Message    string   `json:"message,omitempty"`
	MessageKey string   `json:"messageKey,omitempty"`
	Steps      []string `json:"steps,omitempty"`
	StepKeys   []string `json:"stepKeys,omitempty"`
	AppVersion string   `json:"appVersion"`
	DataDir    string   `json:"dataDir"`
	// Demo is true only in the 예시 모드 (omitted otherwise).
	Demo bool `json:"demo,omitempty"`
	// Lang is the server language (i18n.Lang(): CHIRON_LANG, else the locale):
	// the web shows its screens in it, so the CLI, the API errors, the AI
	// output and the screens are one language.
	Lang string `json:"lang"`
	// LocalURL is the loopback address this server answered on
	// (http://127.0.0.1:<port>): the Slack import setup guide shows it as the
	// collector address, so a server started on another port (--port,
	// CHIRON_PORT) is not shown as 4720. Omitted off loopback (Witems app mode).
	LocalURL string `json:"localUrl,omitempty"`
}

// localURL is the http://127.0.0.1:<port> of the listener that took r, or ""
// when it is not a loopback address.
func localURL(r *http.Request) string {
	addr, ok := r.Context().Value(http.LocalAddrContextKey).(net.Addr)
	if !ok {
		return ""
	}
	tcp, ok := addr.(*net.TCPAddr)
	if !ok || !tcp.IP.IsLoopback() || tcp.Port == 0 {
		return ""
	}
	return fmt.Sprintf("http://127.0.0.1:%d", tcp.Port)
}

// Rechecker is a ClaudeStatusSource that caches its probes and can forget them (claudecli.Client).
type Rechecker interface {
	Recheck()
}

// Status is GET /v1/status. ?recheck=1 asks the source again now instead of its short cache
// (the banner's [Check connection]).
func (h *StatusHandler) Status(w http.ResponseWriter, r *http.Request) {
	if rc, ok := h.Claude.(Rechecker); ok && r.URL.Query().Get("recheck") == "1" {
		rc.Recheck()
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	resp := statusResponse{AppVersion: h.AppVersion, DataDir: h.DataDir, Demo: h.Demo, Lang: i18n.Lang(), LocalURL: localURL(r)}
	if h.Claude != nil {
		resp.Claude = h.Claude.Status(ctx)
	}
	resp.MessageKey, resp.StepKeys = fixKeys(resp.Claude.Code)
	resp.Message, resp.Steps = fixSteps(resp.Claude.Code)
	writeJSON(w, http.StatusOK, resp)
}

// fixSteps is fixKeys in the server language.
func fixSteps(code string) (string, []string) {
	key, stepKeys := fixKeys(code)
	if key == "" {
		return "", nil
	}
	var steps []string
	for _, k := range stepKeys {
		steps = append(steps, i18n.T(k))
	}
	return i18n.T(key), steps
}

// fixKeys is the message and steps keys for a claude status code. The message is
// one user-facing line (what cannot be used; no env vars or internal addresses)
// and is also the 503 text of the AI endpoints. The steps are the
// operator fix-it list: the UI shows them only in the settings detail
// (설정 › 가명 처리 › Claude 연결), never in the banner. AI is only needed for
// candidate extraction, rehearsal, judgment checks and feedback drafts.
func fixKeys(code string) (string, []string) {
	switch code {
	case claudecli.CodeCLIMissing:
		return "status.cli_missing", []string{
			"status.step_install",
			"status.step_run_login",
			"status.step_reload_no_restart",
		}
	case claudecli.CodeNotLoggedIn:
		return "status.not_logged_in", []string{
			"status.step_run",
			"status.step_login",
			"status.step_reload",
		}
	case CodeDemoMode:
		return "status.demo", nil
	case claudecli.CodeRateLimited:
		return "status.rate_limited", nil
	}
	return gatewayFixKeys(code)
}

// gatewayFixKeys covers the Witems app mode, where AI calls go through the
// host claude-gateway (codes from llm.GatewayErrorCode and the gateway's /health).
// The messages stay user-level; the gateway name, env vars and addresses live
// only in the steps (settings detail).
func gatewayFixKeys(code string) (string, []string) {
	switch code {
	case "gateway_unreachable":
		return "status.gateway_unreachable", []string{
			"status.step_gateway_running",
			"status.step_gateway_url",
			"status.step_reload",
		}
	case "gateway_not_configured":
		return "status.gateway_not_configured", []string{
			"status.step_gateway_env",
		}
	case "unauthorized", "http_401", "http_403":
		return "status.gateway_unauthorized", []string{
			"status.step_gateway_token",
		}
	case "queue_full", "daily_cap_reached":
		return "status.gateway_busy", nil
	case "claude_timeout", "client_timeout":
		return "status.timeout", nil
	}
	return "", nil
}
