package httpapi

import (
	"github.com/forgen-team/chiron/internal/cxfeedback"
	"github.com/forgen-team/chiron/internal/http/handlers"
	"github.com/go-chi/chi/v5"
)

// CXDependencies serve CX 피드백(016): /v1/cx for the owner and
// /v1/collect/cx for the Mac collector. Without a Flow nothing is mounted.
type CXDependencies struct {
	Store  handlers.CXStore
	Tokens handlers.CollectorTokens
	Flow   *cxfeedback.Service
}

// The collector routes below must match handlers.CollectorPaths (TestCollectorPathsMounted).
func mountCX(r chi.Router, d *CXDependencies) {
	if d == nil || d.Flow == nil {
		return
	}
	h := &handlers.CXHandler{Store: d.Store, Flow: d.Flow}
	r.Route("/cx", func(r chi.Router) {
		r.Get("/", h.Status)
		r.Put("/settings", h.PutSettings)
		r.Post("/suggest", h.Suggest)
		r.Get("/features", h.Features)
		r.Route("/features/{id}", func(r chi.Router) {
			r.Get("/", h.Feature)
			r.Patch("/", h.Rename)
			r.Post("/merge", h.Merge)
			r.Post("/unmerge", h.Unmerge)
		})
		r.Get("/members/{id}", h.MemberResult)
		r.Get("/feedback", h.Feedback)
		r.Post("/feedback/{id}/decide", h.Decide)
	})
	auth := &handlers.CollectHandler{Tokens: d.Tokens}
	c := &handlers.CXCollectHandler{Flow: d.Flow}
	r.Route("/collect/cx", func(r chi.Router) {
		r.Use(auth.RequireCollector)
		r.Get("/targets", c.Targets)
		r.Post("/feedback", c.Feedback)
		r.Post("/prs", c.PRs)
	})
}
