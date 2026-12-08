package httpapi

import (
	"github.com/forgen-team/chiron/internal/http/handlers"
	"github.com/go-chi/chi/v5"
)

// NotifyDependencies serve 맥 알림(v5 ⑦): the switch on 연결 (/v1/notify/settings) and
// the collector's daily summary (/v1/collect/daily-summary). nil → not mounted.
type NotifyDependencies struct {
	Store  handlers.NotifyStore
	Tokens handlers.CollectorTokens
}

// The collector route below must match handlers.CollectorPaths (TestCollectorPathsMounted).
func mountNotify(r chi.Router, d *NotifyDependencies) {
	if d == nil || d.Store == nil {
		return
	}
	h := &handlers.NotifyHandler{Store: d.Store}
	r.Get("/notify/settings", h.Settings)
	r.Put("/notify/settings", h.PutSettings)
	auth := &handlers.CollectHandler{Tokens: d.Tokens}
	r.With(auth.RequireCollector).Get("/collect/daily-summary", h.DailySummary)
}
