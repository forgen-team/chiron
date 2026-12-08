package httpapi

import (
	"github.com/forgen-team/chiron/internal/http/handlers"
	"github.com/forgen-team/chiron/internal/rehearse"
	"github.com/go-chi/chi/v5"
)

// RehearsalDependencies serve the practice list, rehearsal steps and D1 (design S4-2, S4-3).
type RehearsalDependencies struct {
	Store handlers.RehearsalStore
	Flow  *rehearse.Service
}

func mountRehearsals(r chi.Router, d *RehearsalDependencies) {
	if d == nil {
		return
	}
	h := &handlers.RehearsalsHandler{Store: d.Store, Flow: d.Flow}
	r.Get("/rehearsals", h.List)
	r.Post("/rehearsals", h.Create)
	r.Get("/rehearsals/accuracy", h.Accuracy)
	r.Route("/rehearsals/{rid}", func(r chi.Router) {
		r.Get("/", h.Get)
		r.Delete("/", h.Delete)
		r.Put("/prediction", h.Lock)
		r.Post("/branches", h.Branches)
		r.Post("/turns", h.Speak)
		r.Post("/feedback", h.Feedback)
		r.Put("/branches/{bid}/reason-check", h.ReasonCheck)
		r.Put("/outcome", h.Outcome)
		r.Post("/extract", h.Extract)
		r.Post("/joins/confirm", h.ConfirmJoins)
		r.Post("/candidates/{cid}", h.Decide)
	})
}
