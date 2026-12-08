package httpapi

import (
	"io/fs"

	"github.com/forgen-team/chiron/internal/http/handlers"
	"github.com/go-chi/chi/v5"
)

// DataDependencies serve the home signals and 설정 › 데이터 (design S6-1, S6-2).
type DataDependencies struct {
	Signals handlers.SignalStore
	Data    handlers.DataStore
	// Migrations rebuild the schema after 전체 삭제.
	Migrations fs.FS
}

func mountSignalsData(r chi.Router, d *DataDependencies) {
	if d == nil {
		return
	}
	s := &handlers.SignalsHandler{Store: d.Signals}
	r.Get("/today", s.Today)
	r.Get("/today-cards", s.TodayCards)
	r.Get("/members/{id}/drift", s.Drift)
	r.Get("/candidates", s.ReviewCandidates)
	r.Get("/reflect", s.Reflect)
	r.Post("/signals/{sid}/{action}", s.Act)
	r.Post("/archived/{id}/later", s.ArchivedLater)
	h := &handlers.DataHandler{Store: d.Data, Migrations: d.Migrations}
	r.Get("/export", h.Export)
	r.Get("/data/retention", h.Retention)
	r.Patch("/data/retention", h.SetRetention)
	r.Post("/data/reset", h.Reset)
}
