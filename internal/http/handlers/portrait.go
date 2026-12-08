package handlers

import (
	"context"
	"errors"
	"net/http"

	"github.com/forgen-team/chiron/internal/i18n"
	"github.com/forgen-team/chiron/internal/portrait"
	"github.com/go-chi/chi/v5"
)

// PortraitHandler serves 성향 표현 (022): label chips + a behaviour line,
// 대하는 법, 피드백 주는 법 and 밀어줄 방향.
type PortraitHandler struct {
	Flow *portrait.Service
}

// Limits for what the owner writes (longer than a draft's: the owner's own words).
const (
	maxPortraitLabel = 30
	maxPortraitItem  = 200
	maxPortraitLine  = 200
	maxPortraitNote  = 200
	maxPortraitTitle = 60
	maxPortraitBody  = 300
	maxPortraitItems = 8
)

// Get is GET /v1/members/{id}/portrait.
func (h *PortraitHandler) Get(w http.ResponseWriter, r *http.Request) {
	v, err := h.Flow.Get(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		writeStoreError(w, r, err, memberNotFound)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

// List is GET /v1/portraits: every active member's chips and line (lists, home).
func (h *PortraitHandler) List(w http.ResponseWriter, r *http.Request) {
	list, err := h.Flow.Summaries(r.Context())
	if err != nil {
		writeStoreError(w, r, err, memberNotFound)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"portraits": list})
}

// Put is PUT /v1/members/{id}/portrait: the whole portrait as the owner left
// it. What changed becomes the owner's (a later draft leaves it).
func (h *PortraitHandler) Put(w http.ResponseWriter, r *http.Request) {
	var e portrait.Edit
	if !decodeJSON(w, r, &e) {
		return
	}
	if err := checkPortraitEdit(&e); err != nil {
		badRequest(w, r, err)
		return
	}
	v, err := h.Flow.Save(r.Context(), chi.URLParam(r, "id"), e)
	if errors.Is(err, portrait.ErrUnknownAxis) {
		badRequest(w, r, fieldError("portrait.axis_required"))
		return
	}
	if err != nil {
		writeStoreError(w, r, err, memberNotFound)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

// Draft is POST /v1/members/{id}/portrait/draft {ai}: drafts again from the
// approved evidence (AI off or failing → the rule-based draft, fallback says
// why) and stores it; what the owner wrote stays.
func (h *PortraitHandler) Draft(w http.ResponseWriter, r *http.Request) {
	var req portrait.DraftRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), aiTimeout)
	defer cancel()
	res, err := h.Flow.Make(ctx, chi.URLParam(r, "id"), req)
	if err != nil {
		writeStoreError(w, r, err, memberNotFound)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func checkPortraitEdit(e *portrait.Edit) error {
	var err error
	if e.Line, err = text(lbl("label.portrait_line"), e.Line, 0, maxPortraitLine); err != nil {
		return err
	}
	for _, part := range []struct {
		label string
		list  []portrait.EditItem
		max   int
		runes int
	}{
		{"label.portrait_label", e.Labels, portrait.MaxLabels, maxPortraitLabel},
		{"label.portrait_works", e.Works, maxPortraitItems, maxPortraitItem},
		{"label.portrait_avoid", e.Avoid, maxPortraitItems, maxPortraitItem},
	} {
		if len(part.list) > part.max {
			return fieldError("portrait.too_many", i18n.L("field", lbl(part.label)), i18n.P("max", part.max))
		}
		for i := range part.list {
			if part.list[i].Text, err = text(lbl(part.label), part.list[i].Text, 0, part.runes); err != nil {
				return err
			}
		}
	}
	fb := &e.Feedback
	if !portrait.ValidChoice("where", fb.Where) || !portrait.ValidChoice("how", fb.How) || !portrait.ValidChoice("medium", fb.Medium) {
		return fieldError("portrait.choice_invalid")
	}
	if fb.Note, err = text(lbl("label.portrait_note"), fb.Note, 0, maxPortraitNote); err != nil {
		return err
	}
	if e.Push.Title, err = text(lbl("label.portrait_push_title"), e.Push.Title, 0, maxPortraitTitle); err != nil {
		return err
	}
	e.Push.Body, err = text(lbl("label.portrait_push_body"), e.Push.Body, 0, maxPortraitBody)
	return err
}
