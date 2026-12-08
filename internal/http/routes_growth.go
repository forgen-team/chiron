package httpapi

import (
	"github.com/forgen-team/chiron/internal/http/handlers"
	"github.com/go-chi/chi/v5"
)

// GrowthDependencies serve 성장 기록 (027).
type GrowthDependencies struct {
	Store handlers.GrowthStore
}

func mountGrowth(r chi.Router, d *GrowthDependencies) {
	if d == nil || d.Store == nil {
		return
	}
	h := &handlers.GrowthHandler{Store: d.Store}
	r.Get("/members/{id}/growth", h.Get)
	r.Put("/members/{id}/growth", h.SetGoal)
	r.Post("/members/{id}/growth/notes", h.AddNote)
	r.Delete("/members/{id}/growth/notes/{noteId}", h.DeleteNote)
}
