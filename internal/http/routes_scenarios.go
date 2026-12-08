package httpapi

import (
	"github.com/forgen-team/chiron/internal/http/handlers"
	"github.com/go-chi/chi/v5"
)

// mountScenarios registers the question bank and the 1:1 prep API (design
// S2-1, S2-3). The team store serves it when it implements ScenarioStore
// (the SQLite store does), so RouterDependencies needs no new field.
func mountScenarios(r chi.Router, team handlers.TeamStore) {
	st, ok := team.(handlers.ScenarioStore)
	if !ok {
		return
	}
	h := &handlers.ScenariosHandler{Store: st}
	r.Route("/scenarios", func(r chi.Router) {
		r.Get("/", h.ListBank)
		r.Post("/", h.AddBank)
		r.Patch("/{sid}", h.SetEnabled)
	})
	r.Route("/members/{id}/prep", func(r chi.Router) {
		r.Get("/", h.GetPrep)
		r.Post("/", h.Reselect)
		r.Put("/schedule", h.SetSchedule)
		r.Post("/items", h.AddItem)
		r.Delete("/items/{sid}", h.RemoveItem)
		r.Post("/items/{sid}/replace", h.ReplaceItem)
	})
}
