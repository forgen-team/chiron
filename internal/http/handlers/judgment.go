package handlers

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/forgen-team/chiron/internal/judgecheck"
	"github.com/forgen-team/chiron/internal/store"
	"github.com/go-chi/chi/v5"
)

// JudgmentStore is what 내 판단 and the member summary read and write (010).
type JudgmentStore interface {
	AddJudgment(ctx context.Context, memberID, axisKey string, in store.NewHypothesis) (store.Hypothesis, error)
	MemberSummary(ctx context.Context, memberID string) (store.MemberSummary, error)
	ListJudgeChecks(ctx context.Context, memberID string) ([]store.JudgeCheck, error)
}

// JudgmentHandler serves 내 판단, 판단 점검 and 팀원 요약.
// Flow is nil when no check can run (tests without AI): the check routes are not mounted.
type JudgmentHandler struct {
	Store JudgmentStore
	Flow  *judgecheck.Service
}

// AddJudgment is POST /v1/members/{id}/judgments {axisKey, statement, situation}:
// the owner picks the axis (no AI suggestion); the judgment starts at '모름'.
func (h *JudgmentHandler) AddJudgment(w http.ResponseWriter, r *http.Request) {
	var req addHypothesisRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	if strings.TrimSpace(req.AxisKey) == "" {
		badRequest(w, r, fieldError("judgment.axis_required"))
		return
	}
	in, err := hypothesisInput(req.Statement, req.Situation, req.Polarity)
	if err != nil {
		badRequest(w, r, err)
		return
	}
	hyp, err := h.Store.AddJudgment(r.Context(), chi.URLParam(r, "id"), strings.TrimSpace(req.AxisKey), in)
	if err != nil {
		writeStoreError(w, r, err, memberNotFound)
		return
	}
	writeJSON(w, http.StatusCreated, hyp)
}

// Summary is GET /v1/members/{id}/summary: the one-screen member summary.
func (h *JudgmentHandler) Summary(w http.ResponseWriter, r *http.Request) {
	sum, err := h.Store.MemberSummary(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		writeStoreError(w, r, err, memberNotFound)
		return
	}
	writeJSON(w, http.StatusOK, sum)
}

// checkListItem is one past check in the list (no findings).
type checkListItem struct {
	ID            string `json:"id"`
	CreatedAt     string `json:"createdAt"`
	State         string `json:"state"`
	JudgmentCount int    `json:"judgmentCount"`
	EvidenceCount int    `json:"evidenceCount"`
	MessageCount  int    `json:"messageCount"`
}

// Checks is GET /v1/members/{id}/judgment-checks: the newest check in full and the list.
func (h *JudgmentHandler) Checks(w http.ResponseWriter, r *http.Request) {
	latest, list, err := h.Flow.Latest(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		writeStoreError(w, r, err, memberNotFound)
		return
	}
	items := []checkListItem{}
	for _, c := range list {
		items = append(items, checkListItem{ID: c.ID, CreatedAt: c.CreatedAt, State: c.State, JudgmentCount: len(c.HypothesisIDs),
			EvidenceCount: len(c.Scope.EvidenceIDs), MessageCount: len(c.Scope.SlackMessageIDs)})
	}
	writeJSON(w, http.StatusOK, map[string]any{"latest": latest, "checks": items})
}

// maxCheckJudgments bounds the ids a request may name (store caps the run too).
const maxCheckJudgments = store.JudgeMaxJudgments

// RunCheck is POST /v1/members/{id}/judgment-checks {hypothesisIds?}: check the
// judgments (all active ones when none are named) and store the result.
func (h *JudgmentHandler) RunCheck(w http.ResponseWriter, r *http.Request) {
	var req struct {
		HypothesisIDs []string `json:"hypothesisIds"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	if len(req.HypothesisIDs) > maxCheckJudgments {
		badRequest(w, r, fieldError("judgment.too_many"))
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), aiTimeout)
	defer cancel()
	v, err := h.Flow.Run(ctx, chi.URLParam(r, "id"), req.HypothesisIDs)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, v)
}

// Check is GET /v1/members/{id}/judgment-checks/{cid}.
func (h *JudgmentHandler) Check(w http.ResponseWriter, r *http.Request) {
	v, err := h.Flow.Get(r.Context(), chi.URLParam(r, "id"), chi.URLParam(r, "cid"))
	if err != nil {
		writeStoreError(w, r, err, "judgment.check_not_found")
		return
	}
	writeJSON(w, http.StatusOK, v)
}

// AddCandidate is POST /v1/members/{id}/judgment-checks/{cid}/findings/{fid}/candidate:
// a Slack quote becomes an evidence candidate (approved on the Slack candidates screen).
func (h *JudgmentHandler) AddCandidate(w http.ResponseWriter, r *http.Request) {
	c, err := h.Flow.AddCandidate(r.Context(), chi.URLParam(r, "id"), chi.URLParam(r, "cid"), chi.URLParam(r, "fid"))
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, c)
}

func (h *JudgmentHandler) writeError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, judgecheck.ErrNoJudgments):
		writeError(w, r, http.StatusConflict, ErrorConflict, "judgment.nothing_to_check")
	case errors.Is(err, judgecheck.ErrNotSlackFinding):
		writeError(w, r, http.StatusBadRequest, ErrorBadRequest, "judgment.slack_only")
	case errors.Is(err, judgecheck.ErrQuoteGone):
		writeError(w, r, http.StatusConflict, ErrorConflict, "judgment.slack_purged")
	case errors.Is(err, judgecheck.ErrJudgmentRetired):
		writeError(w, r, http.StatusConflict, ErrorConflict, "judgment.retired")
	case errors.Is(err, store.ErrFindingTaken):
		writeError(w, r, http.StatusConflict, ErrorConflict, "judgment.already_added")
	case errors.Is(err, judgecheck.ErrUnusableReply):
		writeError(w, r, http.StatusBadGateway, ErrorLLMFailed, "judgment.reply_unusable")
	case writeAIError(w, r, err):
	default:
		writeStoreError(w, r, err, "judgment.check_not_found")
	}
}
