package handlers

import (
	"context"
	"net/http"
	"strconv"
	"time"

	"github.com/forgen-team/chiron/internal/i18n"
	"github.com/forgen-team/chiron/internal/statetrack"
	"github.com/forgen-team/chiron/internal/store"
	"github.com/go-chi/chi/v5"
)

// InterventionStore is the part of the store the 조치 screens need (S6.5-3).
type InterventionStore interface {
	CreateIntervention(ctx context.Context, in store.NewIntervention) (store.Intervention, error)
	ListInterventions(ctx context.Context, memberID string) ([]store.Intervention, error)
	UpdateIntervention(ctx context.Context, id string, p store.InterventionPatch) (store.Intervention, error)
	DeleteIntervention(ctx context.Context, id string) error
	InterventionComparison(ctx context.Context, id string, w statetrack.Windows) (store.Intervention, statetrack.Comparison, error)
}

// InterventionsHandler serves /v1/members/{id}/interventions and /v1/interventions/{aid}.
type InterventionsHandler struct {
	Store InterventionStore
	Now   func() time.Time
}

// Limits [제안값].
const (
	maxSummaryLen    = 80
	maxReflectionLen = 2000
)

const interventionNotFound = "intervention.not_found"

func (h *InterventionsHandler) now() time.Time {
	if h.Now != nil {
		return h.Now()
	}
	return time.Now()
}

type interventionRequest struct {
	Kind              *string `json:"kind"`
	Summary           *string `json:"summary"`
	Reason            *string `json:"reason"`
	StartedOn         *string `json:"startedOn"`
	EndedOn           *string `json:"endedOn"`
	Reflection        *string `json:"reflection"`
	RelatedWorkItemID *string `json:"relatedWorkItemId"`
}

// List is GET /v1/members/{id}/interventions (one member only).
func (h *InterventionsHandler) List(w http.ResponseWriter, r *http.Request) {
	out, err := h.Store.ListInterventions(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		writeStoreError(w, r, err, memberNotFound)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"interventions": out})
}

// Create is POST /v1/members/{id}/interventions.
func (h *InterventionsHandler) Create(w http.ResponseWriter, r *http.Request) {
	var req interventionRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	p, err := req.patch(h.now())
	if err != nil {
		badRequest(w, r, err)
		return
	}
	if p.Kind == nil || p.Summary == nil || p.StartedOn == nil {
		badRequest(w, r, fieldError("intervention.fields_required"))
		return
	}
	in := store.NewIntervention{MemberID: chi.URLParam(r, "id"), Kind: *p.Kind, Summary: *p.Summary, Reason: emptyNil(p.Reason),
		StartedOn: *p.StartedOn, EndedOn: emptyNil(p.EndedOn), RelatedWorkItemID: trimmed(req.RelatedWorkItemID)}
	out, err := h.Store.CreateIntervention(r.Context(), in)
	if err != nil {
		writeStoreError(w, r, err, memberNotFound)
		return
	}
	writeJSON(w, http.StatusCreated, out)
}

func emptyNil(s *string) *string {
	if s == nil || *s == "" {
		return nil
	}
	return s
}

// patch validates the sent fields; "" clears reason, end and reflection.
func (req interventionRequest) patch(now time.Time) (store.InterventionPatch, error) {
	p := store.InterventionPatch{Kind: trimmed(req.Kind)}
	var err error
	if req.Summary != nil {
		s, err := text(lbl("label.intervention_summary"), *req.Summary, 1, maxSummaryLen)
		if err != nil {
			return p, err
		}
		p.Summary = &s
	}
	if p.Reason, err = clearableText(lbl("label.reason"), req.Reason, maxReasonLen); err != nil {
		return p, err
	}
	if p.Reflection, err = clearableText(lbl("label.my_note"), req.Reflection, maxReflectionLen); err != nil {
		return p, err
	}
	if req.StartedOn != nil {
		day, err := pastDay(lbl("label.start_date"), *req.StartedOn, now)
		if err != nil {
			return p, err
		}
		p.StartedOn = &day
	}
	if req.EndedOn != nil {
		p.EndedOn = req.EndedOn
		if *req.EndedOn != "" {
			day, err := pastDay(lbl("label.ended_on"), *req.EndedOn, now)
			if err != nil {
				return p, err
			}
			p.EndedOn = &day
		}
	}
	return p, nil
}

// clearableText keeps nil as "not sent" and "" as "clear".
func clearableText(field i18n.Msg, s *string, maxLen int) (*string, error) {
	if s == nil {
		return nil, nil
	}
	v, err := text(field, *s, 0, maxLen)
	return &v, err
}

// Update is PATCH /v1/interventions/{aid} ("끝남 표시", 내 메모, 고치기).
func (h *InterventionsHandler) Update(w http.ResponseWriter, r *http.Request) {
	var req interventionRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	p, err := req.patch(h.now())
	if err != nil {
		badRequest(w, r, err)
		return
	}
	out, err := h.Store.UpdateIntervention(r.Context(), chi.URLParam(r, "aid"), p)
	if err != nil {
		writeStoreError(w, r, err, interventionNotFound)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// Delete is DELETE /v1/interventions/{aid}.
func (h *InterventionsHandler) Delete(w http.ResponseWriter, r *http.Request) {
	if err := h.Store.DeleteIntervention(r.Context(), chi.URLParam(r, "aid")); err != nil {
		writeStoreError(w, r, err, interventionNotFound)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// Get is GET /v1/interventions/{aid}?before=14&after=14&later=28: the
// intervention with the side-by-side view (O19: windows can change).
func (h *InterventionsHandler) Get(w http.ResponseWriter, r *http.Request) {
	win, err := windowsFrom(r)
	if err != nil {
		badRequest(w, r, err)
		return
	}
	iv, cmp, err := h.Store.InterventionComparison(r.Context(), chi.URLParam(r, "aid"), win)
	if err != nil {
		writeStoreError(w, r, err, interventionNotFound)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"intervention": iv, "comparison": cmp})
}

func windowsFrom(r *http.Request) (statetrack.Windows, error) {
	win := statetrack.DefaultWindows()
	q := r.URL.Query()
	for key, dst := range map[string]*int{"before": &win.Before, "after": &win.After, "later": &win.Later} {
		if s := q.Get(key); s != "" {
			n, err := strconv.Atoi(s)
			if err != nil {
				return win, fieldError("intervention.window_not_number")
			}
			*dst = n
		}
	}
	if err := win.Validate(); err != nil {
		return win, err
	}
	return win, nil
}
