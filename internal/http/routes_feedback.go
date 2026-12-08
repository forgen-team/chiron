package httpapi

import (
	"github.com/forgen-team/chiron/internal/feedbackdraft"
	"github.com/forgen-team/chiron/internal/http/handlers"
	"github.com/go-chi/chi/v5"
)

// FeedbackDraftDependencies serve 피드백 초안(승인한 근거로 SBI 초안, 저장 없음).
// Flow without a Sender still answers with the rule-based draft.
type FeedbackDraftDependencies struct {
	Flow *feedbackdraft.Service
}

func mountFeedbackDrafts(r chi.Router, d *FeedbackDraftDependencies) {
	if d == nil || d.Flow == nil {
		return
	}
	h := &handlers.FeedbackDraftHandler{Flow: d.Flow}
	r.Post("/members/{id}/feedback-drafts", h.Draft)
}
