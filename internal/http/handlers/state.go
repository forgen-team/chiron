package handlers

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/forgen-team/chiron/internal/i18n"
	"github.com/forgen-team/chiron/internal/signals"
	"github.com/forgen-team/chiron/internal/statetrack"
	"github.com/forgen-team/chiron/internal/store"
	"github.com/go-chi/chi/v5"
)

// StateStore is the part of the store the state check screens need (S6.5-1, S6.5-2).
type StateStore interface {
	ListAxes(ctx context.Context) ([]store.Axis, error)
	ListStateChecks(ctx context.Context, memberID string) ([]store.StateCheck, error)
	CreateStateChecks(ctx context.Context, memberID string, in []store.NewStateCheck) ([]store.StateCheck, error)
	OverrideStateCheck(ctx context.Context, id string, e store.StateCheckEdit) (store.StateCheck, error)
	SetStateCheckExcluded(ctx context.Context, id string, excluded bool, reason string) (store.StateCheck, error)
	ListPendingStateCandidates(ctx context.Context, memberID string) ([]store.StateCandidate, error)
	ConfirmStateCandidate(ctx context.Context, id string, in store.StateCandidateConfirm) (store.StateCheck, error)
	DiscardStateCandidate(ctx context.Context, id string) (store.StateCandidate, error)
	UndoStateCandidate(ctx context.Context, id string) (store.StateCandidate, error)
	StateTimeline(ctx context.Context, memberID string, days int) (statetrack.Timeline, error)
	StateRecencyDays(ctx context.Context) (int, error)
}

// StateHandler serves state checks, candidate confirmation and the timeline.
type StateHandler struct {
	Store StateStore
	Now   func() time.Time
}

// Limits [제안값].
const (
	maxBasisNoteLen = 200 // 근거 한 줄
	maxStateBatch   = 4   // 상태 축 4개
)

// timelineWeeks are the period buttons.
var timelineWeeks = map[int]bool{4: true, 8: true, 12: true}

const stateCheckNotFound = "state.check_not_found"

func (h *StateHandler) now() time.Time {
	if h.Now != nil {
		return h.Now()
	}
	return time.Now()
}

// AxisState is one state axis with its current value.
type AxisState struct {
	store.Axis
	Current *CurrentState `json:"current"`
}

// CurrentState is signals.Current as the screen sees it.
type CurrentState struct {
	CheckID    string `json:"checkId"`
	Level      *int   `json:"level"`
	ObservedAt string `json:"observedAt"`
	BasisNote  string `json:"basisNote"`
	BasisMode  string `json:"basisMode"`
	AgeDays    int    `json:"ageDays"`
	Stale      bool   `json:"stale"`
}

// Get is GET /v1/members/{id}/state: current values, every check (history
// included) and the pending AI candidates.
func (h *StateHandler) Get(w http.ResponseWriter, r *http.Request) {
	ctx, id := r.Context(), chi.URLParam(r, "id")
	rows, err := h.Store.ListStateChecks(ctx, id)
	if err != nil {
		writeStoreError(w, r, err, memberNotFound)
		return
	}
	axes, err := h.stateAxes(ctx, rows)
	if err != nil {
		writeStoreError(w, r, err, memberNotFound)
		return
	}
	cands, err := h.Store.ListPendingStateCandidates(ctx, id)
	if err != nil {
		writeStoreError(w, r, err, memberNotFound)
		return
	}
	days, err := h.Store.StateRecencyDays(ctx)
	if err != nil {
		writeStoreError(w, r, err, memberNotFound)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"axes": axes, "checks": rows, "candidates": cands, "recencyDays": days})
}

func (h *StateHandler) stateAxes(ctx context.Context, rows []store.StateCheck) ([]AxisState, error) {
	all, err := h.Store.ListAxes(ctx)
	if err != nil {
		return nil, err
	}
	checks, err := store.SignalChecks(rows)
	if err != nil {
		return nil, err
	}
	days, err := h.Store.StateRecencyDays(ctx)
	if err != nil {
		return nil, err
	}
	out := []AxisState{}
	for _, a := range all {
		if a.Kind != store.AxisState {
			continue
		}
		cv := signals.Current(checks, signals.StateAxis(a.Key), h.now(), days)
		out = append(out, AxisState{Axis: a, Current: currentState(cv)})
	}
	return out, nil
}

func currentState(cv signals.CurrentValue) *CurrentState {
	if !cv.Found {
		return nil
	}
	c := cv.Check
	out := &CurrentState{CheckID: c.ID, ObservedAt: c.ObservedAt.UTC().Format(store.TimeLayout), BasisNote: c.BasisNote,
		BasisMode: string(c.BasisMode), AgeDays: cv.AgeDays, Stale: cv.Stale}
	if c.Known() {
		v := int(c.Level)
		out.Level = &v
	}
	return out
}

type stateValueRequest struct {
	AxisKey   string `json:"axisKey"`
	Level     *int   `json:"level"`
	BasisNote string `json:"basisNote"`
	BasisMode string `json:"basisMode"`
}

type createChecksRequest struct {
	ObservedAt string              `json:"observedAt"`
	SourceKind string              `json:"sourceKind"`
	SourceID   *string             `json:"sourceId"`
	Checks     []stateValueRequest `json:"checks"`
}

// Create is POST /v1/members/{id}/state/checks: one to four axes at once.
func (h *StateHandler) Create(w http.ResponseWriter, r *http.Request) {
	var req createChecksRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	in, err := req.validate(h.now())
	if err != nil {
		badRequest(w, r, err)
		return
	}
	out, err := h.Store.CreateStateChecks(r.Context(), chi.URLParam(r, "id"), in)
	if err != nil {
		writeStoreError(w, r, err, memberNotFound)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"checks": out})
}

func (req createChecksRequest) validate(now time.Time) ([]store.NewStateCheck, error) {
	if len(req.Checks) == 0 || len(req.Checks) > maxStateBatch {
		return nil, fieldError("state.axes_count")
	}
	day, err := pastDay(lbl("label.seen_on"), req.ObservedAt, now)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	out := make([]store.NewStateCheck, 0, len(req.Checks))
	for _, c := range req.Checks {
		if seen[c.AxisKey] {
			return nil, fieldError("state.axis_twice")
		}
		seen[c.AxisKey] = true
		note, err := text(lbl("label.basis_note"), c.BasisNote, 1, maxBasisNoteLen)
		if err != nil {
			return nil, err
		}
		out = append(out, store.NewStateCheck{AxisKey: strings.TrimSpace(c.AxisKey), ObservedAt: day, Level: c.Level, BasisNote: note,
			BasisMode: c.BasisMode, SourceKind: req.SourceKind, SourceID: trimmed(req.SourceID)})
	}
	return out, nil
}

// pastDay parses a day and refuses future dates (with a timezone slack).
func pastDay(field i18n.Msg, s string, now time.Time) (string, error) {
	stored, t, err := parseDay(field, s)
	if err != nil {
		return "", err
	}
	if t.After(now.Add(futureSlack)) {
		return "", fieldError("field.future_date", i18n.L("field", field))
	}
	return stored, nil
}

type overrideRequest struct {
	ObservedAt *string `json:"observedAt"`
	Level      *int    `json:"level"`
	BasisNote  string  `json:"basisNote"`
	BasisMode  string  `json:"basisMode"`
	Reason     string  `json:"reason"`
}

// Override is POST /v1/state-checks/{cid}/override: a new row with a reason.
func (h *StateHandler) Override(w http.ResponseWriter, r *http.Request) {
	var req overrideRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	e, err := req.validate(h.now())
	if err != nil {
		badRequest(w, r, err)
		return
	}
	out, err := h.Store.OverrideStateCheck(r.Context(), chi.URLParam(r, "cid"), e)
	if err != nil {
		writeStoreError(w, r, err, stateCheckNotFound)
		return
	}
	writeJSON(w, http.StatusCreated, out)
}

func (req overrideRequest) validate(now time.Time) (store.StateCheckEdit, error) {
	e := store.StateCheckEdit{Level: req.Level, BasisMode: req.BasisMode}
	var err error
	if e.BasisNote, err = text(lbl("label.basis_note"), req.BasisNote, 1, maxBasisNoteLen); err != nil {
		return e, err
	}
	if e.Reason, err = text(lbl("label.edit_reason"), req.Reason, 1, maxReasonLen); err != nil {
		return e, err
	}
	if req.ObservedAt != nil {
		day, err := pastDay(lbl("label.seen_on"), *req.ObservedAt, now)
		if err != nil {
			return e, err
		}
		e.ObservedAt = &day
	}
	return e, nil
}

// SetExcluded is PATCH /v1/state-checks/{cid}: exclude (reason) or restore.
func (h *StateHandler) SetExcluded(w http.ResponseWriter, r *http.Request) {
	var req excludeRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	reason, err := optionalText(lbl("label.exclude_reason"), req.Reason, maxReasonLen)
	if err != nil {
		badRequest(w, r, err)
		return
	}
	out, err := h.Store.SetStateCheckExcluded(r.Context(), chi.URLParam(r, "cid"), req.Excluded, deref(reason))
	if err != nil {
		writeStoreError(w, r, err, stateCheckNotFound)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

type confirmRequest struct {
	Level      *int    `json:"level"` // null = 모름
	BasisNote  string  `json:"basisNote"`
	BasisMode  string  `json:"basisMode"`
	ObservedAt *string `json:"observedAt"`
}

// ConfirmCandidate is POST /v1/state-candidates/{sid}/confirm: the user
// picks the level; only now does the candidate become a check.
func (h *StateHandler) ConfirmCandidate(w http.ResponseWriter, r *http.Request) {
	var req confirmRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	in := store.StateCandidateConfirm{Level: req.Level, BasisMode: req.BasisMode}
	var err error
	if in.BasisNote, err = text(lbl("label.basis_note"), req.BasisNote, 1, maxBasisNoteLen); err != nil {
		badRequest(w, r, err)
		return
	}
	if req.ObservedAt != nil {
		day, err := pastDay(lbl("label.seen_on"), *req.ObservedAt, h.now())
		if err != nil {
			badRequest(w, r, err)
			return
		}
		in.ObservedAt = &day
	}
	out, err := h.Store.ConfirmStateCandidate(r.Context(), chi.URLParam(r, "sid"), in)
	if err != nil {
		writeStoreError(w, r, err, "state.candidate_not_found")
		return
	}
	writeJSON(w, http.StatusCreated, out)
}

// DiscardCandidate is POST /v1/state-candidates/{sid}/discard.
func (h *StateHandler) DiscardCandidate(w http.ResponseWriter, r *http.Request) {
	out, err := h.Store.DiscardStateCandidate(r.Context(), chi.URLParam(r, "sid"))
	if err != nil {
		writeStoreError(w, r, err, "state.candidate_not_found")
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// UndoCandidate is POST /v1/state-candidates/{sid}/undo: back to pending; a
// confirmed candidate's check is deleted (unless it was already fixed).
func (h *StateHandler) UndoCandidate(w http.ResponseWriter, r *http.Request) {
	out, err := h.Store.UndoStateCandidate(r.Context(), chi.URLParam(r, "sid"))
	if err != nil {
		writeStoreError(w, r, err, "state.candidate_not_found")
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// Timeline is GET /v1/members/{id}/state/timeline?weeks=4|8|12.
func (h *StateHandler) Timeline(w http.ResponseWriter, r *http.Request) {
	weeks := 8
	if s := r.URL.Query().Get("weeks"); s != "" {
		n, err := strconv.Atoi(s)
		if err != nil || !timelineWeeks[n] {
			badRequest(w, r, fieldError("state.bad_weeks"))
			return
		}
		weeks = n
	}
	tl, err := h.Store.StateTimeline(r.Context(), chi.URLParam(r, "id"), weeks*7)
	if err != nil {
		writeStoreError(w, r, err, memberNotFound)
		return
	}
	writeJSON(w, http.StatusOK, tl)
}
