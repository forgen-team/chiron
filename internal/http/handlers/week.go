package handlers

import (
	"context"
	"net/http"

	"github.com/forgen-team/chiron/internal/store"
	"github.com/go-chi/chi/v5"
)

// WeekStore is what 이번 주(홈, v5 ⑦) needs (store.SQLiteStore).
type WeekStore interface {
	Week(ctx context.Context) (store.WeekView, error)
	SetCareLater(ctx context.Context, memberID string, on bool) error
}

// WeekHandler serves 이번 주.
type WeekHandler struct {
	Store WeekStore
}

// Get is GET /v1/week.
func (h *WeekHandler) Get(w http.ResponseWriter, r *http.Request) {
	v, err := h.Store.Week(r.Context())
	if err != nil {
		writeStoreError(w, r, err, memberNotFound)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

// Later is POST /v1/week/care/{id}/later: 챙길 사람에서 7일 동안 숨긴다('나중에').
func (h *WeekHandler) Later(w http.ResponseWriter, r *http.Request) { h.setLater(w, r, true) }

// Undo is DELETE /v1/week/care/{id}/later: '나중에' 되돌리기.
func (h *WeekHandler) Undo(w http.ResponseWriter, r *http.Request) { h.setLater(w, r, false) }

func (h *WeekHandler) setLater(w http.ResponseWriter, r *http.Request, on bool) {
	if err := h.Store.SetCareLater(r.Context(), chi.URLParam(r, "id"), on); err != nil {
		writeStoreError(w, r, err, memberNotFound)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
