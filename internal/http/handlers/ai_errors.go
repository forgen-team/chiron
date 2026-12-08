package handlers

import (
	"errors"
	"log"
	"net/http"

	"github.com/forgen-team/chiron/internal/aisend"
	"github.com/forgen-team/chiron/internal/claudecli"
	"github.com/forgen-team/chiron/internal/i18n"
	"github.com/forgen-team/chiron/internal/meetings"
	"github.com/forgen-team/chiron/internal/pseudo"
	"github.com/go-chi/chi/v5/middleware"
)

// AI failure codes (status rule: unusable AI 503, every other model failure 502).
const (
	ErrorGenUnavailable ErrorCode = "GENERATION_UNAVAILABLE"
	ErrorLLMFailed      ErrorCode = "LLM_FAILED"
	// ErrorPseudonymHold: unregistered name candidates — nothing was sent.
	ErrorPseudonymHold ErrorCode = "PSEUDONYM_HOLD"
	// ErrorPseudonymBlocked: an identifier was left — nothing was sent.
	ErrorPseudonymBlocked ErrorCode = "PSEUDONYM_BLOCKED"
)

type findingView struct {
	Kind  pseudo.FindingKind `json:"kind"`
	Text  string             `json:"text"`
	Token string             `json:"token,omitempty"`
}

type sendRefusal struct {
	Error    errorPayload  `json:"error"`
	Findings []findingView `json:"findings"`
}

func findingViews(fs []pseudo.Finding) []findingView {
	out := []findingView{}
	for _, f := range fs {
		out = append(out, findingView{Kind: f.Kind, Text: f.Text, Token: f.Token})
	}
	return out
}

// writeAIError maps a send/extraction failure. Hold and block carry the
// findings (real text, shown only on this local screen) so the owner can
// register the names or mark them as not names, then retry.
func writeAIError(w http.ResponseWriter, r *http.Request, err error) bool {
	var hold *aisend.HoldError
	var blocked *aisend.BlockedError
	switch {
	case errors.As(err, &hold):
		writeRefusal(w, r, http.StatusConflict, ErrorPseudonymHold, "ai.pseudonym_hold", hold.Candidates)
	case errors.As(err, &blocked):
		writeRefusal(w, r, http.StatusUnprocessableEntity, ErrorPseudonymBlocked, "ai.pseudonym_blocked", blocked.Findings)
	case errors.Is(err, meetings.ErrUnusableReply):
		log.Printf("%s %s: %v", r.Method, r.URL.Path, err)
		writeError(w, r, http.StatusBadGateway, ErrorLLMFailed, "ai.extract_unusable")
	case aisend.IsUnavailable(err):
		log.Printf("%s %s: %v", r.Method, r.URL.Path, err)
		writeError(w, r, http.StatusServiceUnavailable, ErrorGenUnavailable, unavailableKey(aisend.ErrorCode(err)))
	case errors.Is(err, aisend.ErrInvalidRequest):
		log.Printf("%s %s: %v", r.Method, r.URL.Path, err)
		writeError(w, r, http.StatusInternalServerError, ErrorInternal, "ai.request_build_failed")
	default:
		if !aisend.IsModelError(err) {
			return false
		}
		// 내부 코드(claude_error 등)는 로그에만 — 사용자 문구에는 넣지 않는다(r4 B3-9).
		log.Printf("%s %s: %v (%s)", r.Method, r.URL.Path, err, aisend.ErrorCode(err))
		writeError(w, r, http.StatusBadGateway, ErrorLLMFailed, "ai.call_failed")
	}
	return true
}

func writeRefusal(w http.ResponseWriter, r *http.Request, status int, code ErrorCode, key string, fs []pseudo.Finding) {
	writeJSON(w, status, sendRefusal{Error: newErrorPayload(r, code, i18n.M(key)), Findings: findingViews(fs)})
}

func requestIDOf(r *http.Request) string {
	id, _ := r.Context().Value(middleware.RequestIDKey).(string)
	return id
}

// unavailableKey is the 503 message key of the AI endpoints for a status code.
func unavailableKey(code string) string {
	if key, _ := fixKeys(code); key != "" {
		return key
	}
	if code == claudecli.CodeCLIMissing || code == "ai_unavailable" {
		return "ai.unavailable_setup"
	}
	return "ai.unavailable"
}
