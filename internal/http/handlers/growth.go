package handlers

import (
	"context"
	"net/http"

	"github.com/forgen-team/chiron/internal/store"
	"github.com/go-chi/chi/v5"
)

// GrowthStore is what the 성장 기록 tab needs (store.SQLiteStore, 027).
type GrowthStore interface {
	GetGrowth(ctx context.Context, memberID string) (store.Growth, error)
	SetGrowthGoal(ctx context.Context, memberID, title, body string) (store.Growth, error)
	AddGrowthNote(ctx context.Context, memberID string, in store.NewGrowthNote) (store.Growth, error)
	DeleteGrowthNote(ctx context.Context, memberID, noteID string) error
}

// GrowthHandler serves 성장 기록(v5 ⑦): 이번 분기 목표, 종류별 근거 칸, 직접 적은 기록.
// 마크다운 복사는 화면이 클립보드에 넣는다 — 서버는 아무 데도 보내지 않는다.
type GrowthHandler struct {
	Store GrowthStore
}

const (
	growthNoteNotFound = "growth.note_not_found"
	maxGrowthTitle     = 80
	maxGrowthBody      = 300
	maxGrowthNote      = 200
)

// Get is GET /v1/members/{id}/growth.
func (h *GrowthHandler) Get(w http.ResponseWriter, r *http.Request) {
	g, err := h.Store.GetGrowth(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		writeStoreError(w, r, err, memberNotFound)
		return
	}
	writeJSON(w, http.StatusOK, g)
}

// SetGoal is PUT /v1/members/{id}/growth {title, body?}: 이번 분기 목표.
func (h *GrowthHandler) SetGoal(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Title *string `json:"title"`
		Body  *string `json:"body"`
	}
	if !decodeJSON(w, r, &b) {
		return
	}
	title, err := text(lbl("label.growth_title"), deref(b.Title), 1, maxGrowthTitle)
	if err != nil {
		badRequest(w, r, err)
		return
	}
	body, err := text(lbl("label.growth_body"), deref(b.Body), 0, maxGrowthBody)
	if err != nil {
		badRequest(w, r, err)
		return
	}
	g, err := h.Store.SetGrowthGoal(r.Context(), chi.URLParam(r, "id"), title, body)
	if err != nil {
		writeStoreError(w, r, err, memberNotFound)
		return
	}
	writeJSON(w, http.StatusOK, g)
}

// AddNote is POST /v1/members/{id}/growth/notes {kind: thx|did|hard, text}.
func (h *GrowthHandler) AddNote(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Kind string  `json:"kind"`
		Text *string `json:"text"`
	}
	if !decodeJSON(w, r, &b) {
		return
	}
	t, err := text(lbl("label.growth_note"), deref(b.Text), 1, maxGrowthNote)
	if err != nil {
		badRequest(w, r, err)
		return
	}
	g, err := h.Store.AddGrowthNote(r.Context(), chi.URLParam(r, "id"), store.NewGrowthNote{Kind: b.Kind, Text: t})
	if err != nil {
		writeStoreError(w, r, err, memberNotFound)
		return
	}
	writeJSON(w, http.StatusCreated, g)
}

// DeleteNote is DELETE /v1/members/{id}/growth/notes/{noteId}: a note written by mistake.
func (h *GrowthHandler) DeleteNote(w http.ResponseWriter, r *http.Request) {
	if err := h.Store.DeleteGrowthNote(r.Context(), chi.URLParam(r, "id"), chi.URLParam(r, "noteId")); err != nil {
		writeStoreError(w, r, err, growthNoteNotFound)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
