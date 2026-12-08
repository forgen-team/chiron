package handlers

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/forgen-team/chiron/internal/meetings"
	"github.com/forgen-team/chiron/internal/rehearse"
	"github.com/forgen-team/chiron/internal/store"
	"github.com/go-chi/chi/v5"
)

// RehearsalStore is the part of the store the practice screens read and edit.
type RehearsalStore interface {
	CreateRehearsal(ctx context.Context, memberID, situation string) (store.Rehearsal, error)
	GetRehearsal(ctx context.Context, id string) (store.Rehearsal, error)
	ListRehearsals(ctx context.Context, memberID string) ([]store.RehearsalSummary, error)
	LockPrediction(ctx context.Context, id, prediction string) (store.Rehearsal, error)
	ListBranches(ctx context.Context, id string) ([]store.RehearsalBranch, error)
	ListTurns(ctx context.Context, id string) ([]store.RehearsalTurn, error)
	SaveOutcome(ctx context.Context, id, actual string, branchID *string, hit float64) (store.Rehearsal, error)
	DeleteRehearsal(ctx context.Context, id string) error
	ListOutcomes(ctx context.Context, memberID string) ([]store.RehearsalOutcome, error)
	ListSourceCandidates(ctx context.Context, sourceKind, sourceID string) ([]store.Candidate, error)
	ListMembers(ctx context.Context) ([]store.Member, error)
	GetMember(ctx context.Context, id string) (store.Member, error)
	GetAICall(ctx context.Context, id string) (store.AICall, error)
	SetReasonCheck(ctx context.Context, id, branchID string, gave bool) error
}

// RehearsalsHandler serves the practice list, a rehearsal's steps ①~⑤ and D1 (design S4-2, S4-3).
type RehearsalsHandler struct {
	Store RehearsalStore
	Flow  *rehearse.Service
}

// Text limits [제안값]: 상황·예측은 한두 문장, 실제 반응은 면담 기록보다 짧은 메모.
const (
	maxRehearsalSituationLen = 500
	maxPredictionLen         = 300
	maxActualReactionLen     = 3000
	// aiTimeout: one model call (branches, a practice turn, feedback, extraction).
	aiTimeout = 4 * time.Minute
)

const rehearsalNotFound = "rehearsal.not_found"

// List is GET /v1/rehearsals[?member=]: waiting for a result first.
func (h *RehearsalsHandler) List(w http.ResponseWriter, r *http.Request) {
	list, err := h.Store.ListRehearsals(r.Context(), r.URL.Query().Get("member"))
	if err != nil {
		writeStoreError(w, r, err, memberNotFound)
		return
	}
	waiting := 0
	for _, x := range list {
		if x.BranchCount > 0 && x.OutcomeAt == nil {
			waiting++
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"rehearsals": list, "waiting": waiting})
}

// Create is POST /v1/rehearsals {memberId, situation} (① 상황).
func (h *RehearsalsHandler) Create(w http.ResponseWriter, r *http.Request) {
	var req struct {
		MemberID  string `json:"memberId"`
		Situation string `json:"situation"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	situation, err := text(lbl("label.rehearsal_situation"), req.Situation, 1, maxRehearsalSituationLen)
	if err != nil {
		badRequest(w, r, err)
		return
	}
	reh, err := h.Store.CreateRehearsal(r.Context(), req.MemberID, situation)
	if err != nil {
		writeStoreError(w, r, err, memberNotFound)
		return
	}
	writeJSON(w, http.StatusCreated, reh)
}

// Lock is PUT /v1/rehearsals/{rid}/prediction {text} (② 내 예측, 한 번만).
func (h *RehearsalsHandler) Lock(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Text string `json:"text"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	prediction, err := text(lbl("label.my_prediction"), req.Text, 1, maxPredictionLen)
	if err != nil {
		badRequest(w, r, err)
		return
	}
	if _, err := h.Store.LockPrediction(r.Context(), chi.URLParam(r, "rid"), prediction); err != nil {
		h.writeError(w, r, err)
		return
	}
	h.Get(w, r)
}

// Branches is POST /v1/rehearsals/{rid}/branches (③). 409 before the prediction is locked.
func (h *RehearsalsHandler) Branches(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), aiTimeout)
	defer cancel()
	if _, err := h.Flow.GenerateBranches(ctx, chi.URLParam(r, "rid")); err != nil {
		h.writeError(w, r, err)
		return
	}
	h.Get(w, r)
}

// Speak is POST /v1/rehearsals/{rid}/turns {branchId, text} (④ 말하기 연습).
func (h *RehearsalsHandler) Speak(w http.ResponseWriter, r *http.Request) {
	var req struct {
		BranchID string `json:"branchId"`
		Text     string `json:"text"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	line, err := text(lbl("label.my_line"), req.Text, 1, rehearse.MaxLineRunes)
	if err != nil {
		badRequest(w, r, err)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), aiTimeout)
	defer cancel()
	if _, err := h.Flow.Speak(ctx, chi.URLParam(r, "rid"), req.BranchID, line); err != nil {
		h.writeError(w, r, err)
		return
	}
	h.Get(w, r)
}

// Feedback is POST /v1/rehearsals/{rid}/feedback {branchId}.
func (h *RehearsalsHandler) Feedback(w http.ResponseWriter, r *http.Request) {
	var req struct {
		BranchID string `json:"branchId"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), aiTimeout)
	defer cancel()
	if _, _, err := h.Flow.Feedback(ctx, chi.URLParam(r, "rid"), req.BranchID); err != nil {
		h.writeError(w, r, err)
		return
	}
	h.Get(w, r)
}

type outcomeRequest struct {
	ActualReaction string  `json:"actualReaction"`
	ActualBranchID *string `json:"actualBranchId"`
	MyPrediction   string  `json:"myPrediction"` // hit | partial | miss
}

var predictionHits = map[string]float64{"hit": rehearse.HitYes, "partial": rehearse.HitPartial, "miss": rehearse.HitNo}

// Outcome is PUT /v1/rehearsals/{rid}/outcome (⑤ 실제 결과). Saving again replaces it.
func (h *RehearsalsHandler) Outcome(w http.ResponseWriter, r *http.Request) {
	var req outcomeRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	actual, err := text(lbl("label.actual_reaction"), req.ActualReaction, 1, maxActualReactionLen)
	if err != nil {
		badRequest(w, r, err)
		return
	}
	hit, ok := predictionHits[req.MyPrediction]
	if !ok {
		badRequest(w, r, fieldError("rehearsal.match_required"))
		return
	}
	branch := req.ActualBranchID
	if branch != nil && *branch == "" {
		branch = nil
	}
	if _, err := h.Store.SaveOutcome(r.Context(), chi.URLParam(r, "rid"), actual, branch, hit); err != nil {
		h.writeError(w, r, err)
		return
	}
	h.Get(w, r)
}

// Extract is POST /v1/rehearsals/{rid}/extract: G1 candidates from the actual reaction.
func (h *RehearsalsHandler) Extract(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), aiTimeout)
	defer cancel()
	if _, err := h.Flow.ExtractOutcome(ctx, chi.URLParam(r, "rid")); err != nil {
		h.writeError(w, r, err)
		return
	}
	h.Get(w, r)
}

// Decide is POST /v1/rehearsals/{rid}/candidates/{cid}: 승인 · 고쳐서 승인 · 버림 · 되돌리기.
func (h *RehearsalsHandler) Decide(w http.ResponseWriter, r *http.Request) {
	var req decisionRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	rid, cid := chi.URLParam(r, "rid"), chi.URLParam(r, "cid")
	var c store.Candidate
	var err error
	switch req.Action {
	case "approve", "edit":
		a, verr := req.approval()
		if verr != nil {
			badRequest(w, r, verr)
			return
		}
		c, err = h.Flow.Approve(r.Context(), rid, cid, a)
	case "discard":
		c, err = h.Flow.Discard(r.Context(), rid, cid)
	case "undo":
		c, err = h.Flow.Undo(r.Context(), rid, cid)
	default:
		badRequest(w, r, fieldError("candidate.bad_action"))
		return
	}
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, c)
}

// ConfirmJoins is POST /v1/rehearsals/{rid}/joins/confirm.
func (h *RehearsalsHandler) ConfirmJoins(w http.ResponseWriter, r *http.Request) {
	if err := h.Flow.ConfirmJoins(r.Context(), chi.URLParam(r, "rid")); err != nil {
		h.writeError(w, r, err)
		return
	}
	h.Get(w, r)
}

// Delete is DELETE /v1/rehearsals/{rid} (연습 삭제).
func (h *RehearsalsHandler) Delete(w http.ResponseWriter, r *http.Request) {
	if err := h.Store.DeleteRehearsal(r.Context(), chi.URLParam(r, "rid")); err != nil {
		writeStoreError(w, r, err, rehearsalNotFound)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *RehearsalsHandler) writeError(w http.ResponseWriter, r *http.Request, err error) {
	var c *store.ConflictError
	switch {
	case errors.As(err, &c):
		writeErrorMsg(w, r, http.StatusConflict, ErrorConflict, c.Msg)
	case errors.Is(err, rehearse.ErrBranchNotFound), errors.Is(err, rehearse.ErrNotRehearsalCandidate):
		writeError(w, r, http.StatusNotFound, ErrorNotFound, "rehearsal.branch_mismatch")
	case errors.Is(err, rehearse.ErrTurnLimit):
		writeError(w, r, http.StatusConflict, ErrorConflict, "rehearsal.turn_limit")
	case errors.Is(err, rehearse.ErrNoPractice):
		writeError(w, r, http.StatusConflict, ErrorConflict, "rehearsal.no_turns")
	case errors.Is(err, rehearse.ErrNoOutcome):
		writeError(w, r, http.StatusConflict, ErrorConflict, "rehearsal.actual_required")
	case errors.Is(err, rehearse.ErrUnusableReply):
		writeError(w, r, http.StatusBadGateway, ErrorLLMFailed, "rehearsal.reply_unusable")
	case errors.Is(err, meetings.ErrJoinsUnconfirmed), errors.Is(err, meetings.ErrQuoteNotInNote):
		(&MeetingsHandler{}).writeFlowError(w, r, err)
	case writeAIError(w, r, err):
	default:
		writeStoreError(w, r, err, rehearsalNotFound)
	}
}
