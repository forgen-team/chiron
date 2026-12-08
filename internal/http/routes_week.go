package httpapi

import (
	"github.com/forgen-team/chiron/internal/http/handlers"
	"github.com/go-chi/chi/v5"
)

// WeekDependencies serve 이번 주(홈, v5 ⑦).
type WeekDependencies struct {
	Store handlers.WeekStore
}

func mountWeek(r chi.Router, d *WeekDependencies) {
	if d == nil || d.Store == nil {
		return
	}
	h := &handlers.WeekHandler{Store: d.Store}
	r.Get("/week", h.Get)
	r.Post("/week/care/{id}/later", h.Later)
	r.Delete("/week/care/{id}/later", h.Undo)
}
