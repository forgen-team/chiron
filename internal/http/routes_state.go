package httpapi

import (
	"github.com/forgen-team/chiron/internal/http/handlers"
	"github.com/go-chi/chi/v5"
)

// StateStore serves the state axis, intervention and tuning screens (design S6.5-1~S6.5-4).
type StateStore interface {
	handlers.StateStore
	handlers.InterventionStore
	handlers.TuningStore
}

func mountState(r chi.Router, st StateStore) {
	s := &handlers.StateHandler{Store: st}
	r.Get("/members/{id}/state", s.Get)
	r.Post("/members/{id}/state/checks", s.Create)
	r.Get("/members/{id}/state/timeline", s.Timeline)
	r.Post("/state-checks/{cid}/override", s.Override)
	r.Patch("/state-checks/{cid}", s.SetExcluded)
	r.Post("/state-candidates/{sid}/confirm", s.ConfirmCandidate)
	r.Post("/state-candidates/{sid}/discard", s.DiscardCandidate)
	r.Post("/state-candidates/{sid}/undo", s.UndoCandidate)

	iv := &handlers.InterventionsHandler{Store: st}
	r.Get("/members/{id}/interventions", iv.List)
	r.Post("/members/{id}/interventions", iv.Create)
	r.Get("/interventions/{aid}", iv.Get)
	r.Patch("/interventions/{aid}", iv.Update)
	r.Delete("/interventions/{aid}", iv.Delete)

	t := &handlers.TuningHandler{Store: st}
	r.Route("/settings", func(r chi.Router) {
		r.Get("/signals", t.Signals)
		r.Post("/signals/preset", t.Preset)
		r.Put("/signals/rules/{rule}", t.SetRule)
		r.Delete("/signals/rules/{rule}", t.DeleteOverride)
		r.Put("/signals/state-link", t.StateLink)
		r.Get("/signals/preview", t.Preview)
		r.Get("/weights", t.Weights)
		r.Put("/weights/state-recency", t.StateRecency)
		r.Post("/weights/reset", t.ResetWeights)
		r.Put("/weights/{axis}", t.SetWeight)
		r.Delete("/weights/{axis}", t.DeleteWeight)
		r.Get("/reflect", t.Reflect)
		r.Put("/reflect", t.SetReflect)
		r.Get("/tuning-log", t.Log)
	})
}
