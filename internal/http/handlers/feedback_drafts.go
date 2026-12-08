package handlers

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/forgen-team/chiron/internal/feedbackdraft"
	"github.com/go-chi/chi/v5"
)

// FeedbackDraftHandler serves 피드백 초안(SBI, 승인한 근거로만 — 저장 없음).
type FeedbackDraftHandler struct {
	Flow *feedbackdraft.Service
}

// Draft is POST /v1/members/{id}/feedback-drafts {kind, axisKey?, days?, ai?}:
// a strength (강점 근거) or improvement (주의할 점 근거) draft. Every item names
// the approved evidence it came from. AI off or failing → the rule-based draft
// (fallback says why); nothing is stored.
func (h *FeedbackDraftHandler) Draft(w http.ResponseWriter, r *http.Request) {
	var req feedbackdraft.Request
	if !decodeJSON(w, r, &req) {
		return
	}
	req.AxisKey = strings.TrimSpace(req.AxisKey)
	ctx, cancel := context.WithTimeout(r.Context(), aiTimeout)
	defer cancel()
	d, err := h.Flow.Make(ctx, chi.URLParam(r, "id"), req)
	switch {
	case err == nil:
		writeJSON(w, http.StatusOK, d)
	case errors.Is(err, feedbackdraft.ErrBadKind):
		badRequest(w, r, fieldError("feedback.kind_required"))
	case errors.Is(err, feedbackdraft.ErrUnknownAxis):
		badRequest(w, r, fieldError("feedback.axis_required"))
	case errors.Is(err, feedbackdraft.ErrBadPeriod):
		badRequest(w, r, fieldError("feedback.period_required"))
	default:
		writeStoreError(w, r, err, memberNotFound)
	}
}
