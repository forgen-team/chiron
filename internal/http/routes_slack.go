package httpapi

import (
	"github.com/forgen-team/chiron/internal/http/handlers"
	"github.com/forgen-team/chiron/internal/slackpull"
	"github.com/go-chi/chi/v5"
)

// SlackDependencies serve 연결 › 슬랙 가져오기, the Slack candidates (009) and
// the Mac collector API (012). Without a Flow (tests) nothing is mounted.
type SlackDependencies struct {
	Store  handlers.SlackStore
	Tokens handlers.CollectorTokens
	Flow   *slackpull.Service
}

// The collector routes below must match handlers.CollectorPaths (witems.Guard
// admits the collector token on exactly those; TestCollectorPathsMounted).
func mountSlack(r chi.Router, d *SlackDependencies) {
	if d == nil || d.Flow == nil {
		return
	}
	h := &handlers.SlackHandler{Store: d.Store, Flow: d.Flow}
	r.Route("/slack", func(r chi.Router) {
		r.Get("/", h.Status)
		r.Put("/settings", h.PutSettings)
		r.Post("/collector-token", h.CreateCollectorToken)
		r.Delete("/collector-token", h.RevokeCollectorToken)
		r.Get("/members/{id}", h.Member)
		r.Get("/people", h.People)
		r.Get("/people/suggested", h.SuggestedPeople)
		r.Put("/people/settings", h.PutPeopleSettings)
		r.Get("/collector", h.CollectorStatus)
		r.Get("/fetch", h.FetchStatus)
		r.Post("/fetch", h.Fetch)
		r.Route("/pulls/{pid}", func(r chi.Router) {
			r.Post("/extract", h.Extract)
			r.Post("/joins/confirm", h.ConfirmJoins)
			r.Post("/candidates/{cid}", h.Decide)
		})
	})
	c := &handlers.CollectHandler{Tokens: d.Tokens, Flow: d.Flow}
	r.Route("/collect/slack", func(r chi.Router) {
		r.Use(c.RequireCollector)
		r.Get("/targets", c.Targets)
		r.Post("/messages", c.Messages)
		r.Post("/people", c.People)
		r.Post("/mentions", c.Mentions)
		r.Get("/request", c.Request)
		r.Post("/request/start", c.StartRequest)
		r.Post("/request/finish", c.FinishRequest)
	})
}
