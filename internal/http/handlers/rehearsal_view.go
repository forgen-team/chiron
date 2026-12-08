package handlers

import (
	"context"
	"errors"
	"net/http"

	"github.com/forgen-team/chiron/internal/meetings"
	"github.com/forgen-team/chiron/internal/rehearse"
	"github.com/forgen-team/chiron/internal/store"
	"github.com/go-chi/chi/v5"
)

type rehearsalView struct {
	Rehearsal  store.Rehearsal           `json:"rehearsal"`
	MemberName string                    `json:"memberName"`
	Branches   []store.RehearsalBranch   `json:"branches"`
	Turns      []store.RehearsalTurn     `json:"turns"`
	Rules      map[string]rehearse.Rules `json:"rules"`
	Candidates []store.Candidate         `json:"candidates"`
	Notes      meetings.Notes            `json:"notes"`
	LastCall   *sentView                 `json:"lastCall"`
	// TopMissStreak: the agent's rank 1 missed the last 3 results of this member (보정 행동 2).
	TopMissStreak bool `json:"topMissStreak"`
}

// Get is GET /v1/rehearsals/{rid}. Branches stay hidden until the prediction is locked.
func (h *RehearsalsHandler) Get(w http.ResponseWriter, r *http.Request) {
	v, err := h.view(r.Context(), chi.URLParam(r, "rid"))
	if err != nil {
		writeStoreError(w, r, err, rehearsalNotFound)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

func (h *RehearsalsHandler) view(ctx context.Context, id string) (rehearsalView, error) {
	v := rehearsalView{Branches: []store.RehearsalBranch{}, Turns: []store.RehearsalTurn{}, Rules: map[string]rehearse.Rules{}}
	var err error
	if v.Rehearsal, err = h.Store.GetRehearsal(ctx, id); err != nil {
		return v, err
	}
	m, err := h.Store.GetMember(ctx, v.Rehearsal.MemberID)
	if err != nil {
		return v, err
	}
	v.MemberName = m.DisplayName
	if v.Rehearsal.MyPredictionAt != nil {
		if err := h.practice(ctx, &v); err != nil {
			return v, err
		}
	}
	if err := h.outcome(ctx, &v); err != nil {
		return v, err
	}
	outs, err := h.Store.ListOutcomes(ctx, v.Rehearsal.MemberID)
	v.TopMissStreak = err == nil && rehearse.TopMissStreak(outs)
	return v, err
}

func (h *RehearsalsHandler) practice(ctx context.Context, v *rehearsalView) error {
	var err error
	if v.Branches, err = h.Store.ListBranches(ctx, v.Rehearsal.ID); err != nil {
		return err
	}
	if v.Turns, err = h.Store.ListTurns(ctx, v.Rehearsal.ID); err != nil {
		return err
	}
	if len(v.Branches) == 0 {
		return nil
	}
	v.Rules, err = h.Flow.RulesFor(ctx, v.Rehearsal.MemberID, v.Branches, v.Turns)
	return err
}

func (h *RehearsalsHandler) outcome(ctx context.Context, v *rehearsalView) error {
	var err error
	if v.Candidates, err = h.Store.ListSourceCandidates(ctx, store.SourceRehearsalOutcome, v.Rehearsal.ID); err != nil {
		return err
	}
	if v.Notes, err = meetings.DecodeNotes(v.Rehearsal.ExtractionNotes); err != nil {
		return err
	}
	if v.Notes.CallID == "" {
		return nil
	}
	c, err := h.Store.GetAICall(ctx, v.Notes.CallID)
	if errors.Is(err, store.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	v.LastCall = &sentView{ID: c.ID, Status: c.Status, SentText: c.SentText, ErrorCode: c.ErrorCode, CreatedAt: c.CreatedAt}
	return nil
}

type memberRates struct {
	MemberID      string         `json:"memberId"`
	MemberName    string         `json:"memberName"`
	Rates         rehearse.Rates `json:"rates"`
	TopMissStreak bool           `json:"topMissStreak"`
}

// Accuracy is GET /v1/rehearsals/accuracy: D1 overall and per member (이름순, 비교 정렬 없음).
func (h *RehearsalsHandler) Accuracy(w http.ResponseWriter, r *http.Request) {
	outs, err := h.Store.ListOutcomes(r.Context(), "")
	if err != nil {
		writeStoreError(w, r, err, rehearsalNotFound)
		return
	}
	members, err := h.Store.ListMembers(r.Context())
	if err != nil {
		writeStoreError(w, r, err, memberNotFound)
		return
	}
	by := rehearse.ByMember(outs)
	list := []memberRates{}
	for _, m := range members {
		if mo := by[m.ID]; len(mo) > 0 {
			list = append(list, memberRates{MemberID: m.ID, MemberName: m.DisplayName, Rates: rehearse.Accuracy(mo), TopMissStreak: rehearse.TopMissStreak(mo)})
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"overall": rehearse.Accuracy(outs), "members": list, "minSample": rehearse.MinSample})
}

// ReasonCheck is PUT /v1/rehearsals/{rid}/branches/{bid}/reason-check
// {"gaveReason": bool}: the owner's "첫마디에 이유·맥락을 말했나" check (R3),
// stored on the practiced branch and shown again on reopen. D1 never reads it.
func (h *RehearsalsHandler) ReasonCheck(w http.ResponseWriter, r *http.Request) {
	var req struct {
		GaveReason *bool `json:"gaveReason"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.GaveReason == nil {
		badRequest(w, r, fieldError("rehearsal.gave_reason_required"))
		return
	}
	if err := h.Store.SetReasonCheck(r.Context(), chi.URLParam(r, "rid"), chi.URLParam(r, "bid"), *req.GaveReason); err != nil {
		writeStoreError(w, r, err, "rehearsal.branch_not_found")
		return
	}
	h.Get(w, r)
}
