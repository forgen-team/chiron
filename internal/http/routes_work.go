package httpapi

import (
	"github.com/forgen-team/chiron/internal/http/handlers"
	"github.com/forgen-team/chiron/internal/work"
	"github.com/go-chi/chi/v5"
)

// mountWork registers /v1/work (design S5-1 일 기록·가용 시간, S5-3 배분 시뮬레이션·추정 확인·추정 점검, R1 배분안·공휴일).
// Per-member reads live under /v1/work/members/{id} so /v1/members stays with mountTeam.
func mountWork(r chi.Router, st handlers.WorkStore) {
	planner := &work.Planner{Store: st}
	if src, ok := st.(work.StateSource); ok {
		planner.State = src // 상태 연결
	}
	h := &handlers.WorkHandler{Store: st, Planner: planner}
	r.Route("/work", func(r chi.Router) {
		r.Get("/types", h.ListTypes)
		r.Post("/types", h.CreateType)
		r.Patch("/types/{key}", h.UpdateType)
		r.Get("/items", h.ListItems)
		r.Post("/items", h.CreateItem)
		r.Patch("/items/{itemId}", h.UpdateItem)
		r.Delete("/items/{itemId}", h.DeleteItem)
		r.Post("/items/restore", h.RestoreItem)
		r.Get("/interruptions", h.ListInterruptions)
		r.Post("/interruptions", h.CreateInterruption)
		r.Delete("/interruptions/{interruptionId}", h.DeleteInterruption)
		r.Get("/availability", h.Availability)
		r.Post("/simulate", h.Simulate)
		r.Post("/fix", h.Fix)
		r.Post("/bundle/simulate", h.SimulateBundle)
		r.Post("/bundle/fix", h.FixBundle)
		r.Get("/holidays", h.ListHolidays)
		r.Post("/holidays", h.AddHoliday)
		r.Delete("/holidays/{date}", h.DeleteHoliday)
		r.Get("/forecasts", h.ListForecasts)
		r.Get("/check", h.Check)
		r.Get("/members/{id}/ratios", h.Ratios)
		r.Get("/members/{id}/reviews", h.ListReviews)
		r.Post("/members/{id}/reviews", h.CreateReview)
	})
}
