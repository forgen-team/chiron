package httpapi

import (
	"github.com/forgen-team/chiron/internal/http/handlers"
	"github.com/go-chi/chi/v5"
)

// PromiseDependencies serve 약속 (026).
type PromiseDependencies struct {
	Store handlers.PromiseStore
}

func mountPromises(r chi.Router, d *PromiseDependencies) {
	if d == nil || d.Store == nil {
		return
	}
	h := &handlers.PromisesHandler{Store: d.Store}
	r.Get("/promises", h.All)
	r.Patch("/promises/{id}", h.Update)
	r.Delete("/promises/{id}", h.Delete)
	r.Post("/promises/{id}/carry", h.Carry)
	r.Get("/members/{id}/promises", h.List)
	r.Post("/members/{id}/promises", h.Create)
	r.Get("/members/{id}/promise-repos", h.Repos)
}
