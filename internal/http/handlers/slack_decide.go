package handlers

import (
	"context"
	"errors"
	"net/http"

	"github.com/forgen-team/chiron/internal/meetings"
	"github.com/forgen-team/chiron/internal/slackpull"
	"github.com/forgen-team/chiron/internal/store"
	"github.com/go-chi/chi/v5"
)

// Extract is POST /v1/slack/pulls/{pid}/extract: 다시 뽑기 (after a hold or failure).
func (h *SlackHandler) Extract(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), aiTimeout)
	defer cancel()
	if _, err := h.Flow.Extract(ctx, chi.URLParam(r, "pid")); err != nil {
		h.writeFlowError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// ConfirmJoins is POST /v1/slack/pulls/{pid}/joins/confirm.
func (h *SlackHandler) ConfirmJoins(w http.ResponseWriter, r *http.Request) {
	if err := h.Flow.ConfirmJoins(r.Context(), chi.URLParam(r, "pid")); err != nil {
		h.writeFlowError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// Decide is POST /v1/slack/pulls/{pid}/candidates/{cid}: 승인 · 고쳐서 승인 · 버림 · 되돌리기.
func (h *SlackHandler) Decide(w http.ResponseWriter, r *http.Request) {
	var req decisionRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	pid, cid := chi.URLParam(r, "pid"), chi.URLParam(r, "cid")
	var c store.Candidate
	var err error
	switch req.Action {
	case "approve", "edit":
		a, verr := req.approval()
		if verr != nil {
			badRequest(w, r, verr)
			return
		}
		c, err = h.Flow.Approve(r.Context(), pid, cid, a)
	case "discard":
		c, err = h.Flow.Discard(r.Context(), pid, cid)
	case "undo":
		c, err = h.Flow.Undo(r.Context(), pid, cid)
	default:
		badRequest(w, r, fieldError("candidate.bad_action"))
		return
	}
	if err != nil {
		h.writeFlowError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, c)
}

func (h *SlackHandler) writeFlowError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, slackpull.ErrSaidOnly):
		writeError(w, r, http.StatusBadRequest, ErrorBadRequest, "slack.said_only")
	case errors.Is(err, slackpull.ErrNoText):
		writeError(w, r, http.StatusConflict, ErrorConflict, "slack.purged")
	case errors.Is(err, slackpull.ErrUnusableExtraction):
		writeError(w, r, http.StatusBadGateway, ErrorLLMFailed, "slack.extract_unusable")
	case errors.Is(err, slackpull.ErrNotPullCandidate):
		writeError(w, r, http.StatusNotFound, ErrorNotFound, "slack.candidate_not_found")
	case errors.Is(err, meetings.ErrJoinsUnconfirmed):
		writeError(w, r, http.StatusConflict, ErrorConflict, "candidate.pseudonym_review")
	case errors.Is(err, meetings.ErrQuoteNotInNote):
		writeError(w, r, http.StatusConflict, ErrorConflict, "slack.quote_not_in_message")
	case writeAIError(w, r, err):
	default:
		writeStoreError(w, r, err, slackPullNotFound)
	}
}
