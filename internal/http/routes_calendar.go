package httpapi

import (
	"github.com/forgen-team/chiron/internal/http/handlers"
	"github.com/go-chi/chi/v5"
)

// CalendarDependencies serve 캘린더 연결(019): /v1/calendar for the owner and
// /v1/collect/calendar for the Mac collector. nil → not mounted.
type CalendarDependencies struct {
	Store  handlers.CalendarStore
	Tokens handlers.CollectorTokens
}

// The collector routes below must match handlers.CollectorPaths (TestCollectorPathsMounted).
func mountCalendar(r chi.Router, d *CalendarDependencies) {
	if d == nil || d.Store == nil {
		return
	}
	h := &handlers.CalendarHandler{Store: d.Store}
	r.Route("/calendar", func(r chi.Router) {
		r.Get("/", h.Status)
		r.Put("/settings", h.PutSettings)
	})
	auth := &handlers.CollectHandler{Tokens: d.Tokens}
	r.Route("/collect/calendar", func(r chi.Router) {
		r.Use(auth.RequireCollector)
		r.Get("/targets", h.Targets)
		r.Post("/events", h.Events)
	})
}
