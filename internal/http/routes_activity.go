package httpapi

import (
	"context"
	"log"

	"github.com/forgen-team/chiron/internal/http/handlers"
	"github.com/go-chi/chi/v5"
)

// ActivityDependencies serve GitHub·Jira 활동과 되긁기(024): /v1/activity, the
// member activity·backfill views, and /v1/collect/activity for the Mac collector. nil → not mounted.
type ActivityDependencies struct {
	Store  ActivityStore
	Tokens handlers.CollectorTokens
	// Kick wakes the collector's short check (standalone, same Mac); nil = it comes within 5 minutes.
	Kick func()
}

// ActivityStore is handlers.ActivityStore plus the start of a backfill.
type ActivityStore interface {
	handlers.ActivityStore
	StartBackfill(ctx context.Context, memberID string) error
}

// The collector routes below must match handlers.CollectorPaths (TestCollectorPathsMounted).
func mountActivity(r chi.Router, d *ActivityDependencies) {
	if d == nil || d.Store == nil {
		return
	}
	h := &handlers.ActivityHandler{Store: d.Store, Kick: d.Kick}
	r.Get("/activity/settings", h.Settings)
	r.Put("/activity/settings", h.PutSettings)
	r.Get("/activity/reads", h.Reads)
	r.Get("/members/{id}/activity", h.MemberActivity)
	r.Get("/members/{id}/backfill", h.Backfill)
	r.Get("/activity/code-hosts/catalog", h.Catalog)
	r.Post("/activity/code-hosts/catalog/refresh", h.RefreshCatalog)
	auth := &handlers.CollectHandler{Tokens: d.Tokens}
	r.Route("/collect/activity", func(r chi.Router) {
		r.Use(auth.RequireCollector)
		r.Get("/targets", h.Targets)
		r.Post("/events", h.Events)
		r.Post("/catalog", h.CatalogUpload)
	})
}

// backfillHook: a new member is read back BackfillDays, 56 (팀원 추가). It runs before
// the Slack '지금 가져오기' request so that request reads 56 days for them.
func backfillHook(d *ActivityDependencies) func(ctx context.Context, memberID string) {
	if d == nil || d.Store == nil {
		return nil
	}
	return func(ctx context.Context, memberID string) {
		if err := d.Store.StartBackfill(ctx, memberID); err != nil {
			log.Printf("backfill for a new member: %v", err)
			return
		}
		if d.Kick != nil {
			d.Kick()
		}
	}
}
