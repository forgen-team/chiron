package httpapi

import (
	"github.com/forgen-team/chiron/internal/http/handlers"
	"github.com/forgen-team/chiron/internal/portrait"
	"github.com/go-chi/chi/v5"
)

// PortraitDependencies serve 성향 표현 (022). Flow without a Sender still drafts by rules.
type PortraitDependencies struct {
	Flow *portrait.Service
}

func mountPortraits(r chi.Router, d *PortraitDependencies) {
	if d == nil || d.Flow == nil {
		return
	}
	h := &handlers.PortraitHandler{Flow: d.Flow}
	r.Get("/portraits", h.List)
	r.Get("/members/{id}/portrait", h.Get)
	r.Put("/members/{id}/portrait", h.Put)
	r.Post("/members/{id}/portrait/draft", h.Draft)
}
