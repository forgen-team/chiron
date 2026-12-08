package httpapi

import (
	"github.com/forgen-team/chiron/internal/http/handlers"
	"github.com/forgen-team/chiron/internal/judgecheck"
	"github.com/go-chi/chi/v5"
)

// JudgmentDependencies serve 내 판단 · 판단 점검 · 팀원 요약 (010).
// Flow is nil in tests without AI: only the judgment and summary routes are mounted then.
type JudgmentDependencies struct {
	Store handlers.JudgmentStore
	Flow  *judgecheck.Service
}

func mountJudgment(r chi.Router, d *JudgmentDependencies) {
	if d == nil {
		return
	}
	h := &handlers.JudgmentHandler{Store: d.Store, Flow: d.Flow}
	r.Post("/members/{id}/judgments", h.AddJudgment)
	r.Get("/members/{id}/summary", h.Summary)
	if d.Flow == nil {
		return
	}
	r.Get("/members/{id}/judgment-checks", h.Checks)
	r.Post("/members/{id}/judgment-checks", h.RunCheck)
	r.Get("/members/{id}/judgment-checks/{cid}", h.Check)
	r.Post("/members/{id}/judgment-checks/{cid}/findings/{fid}/candidate", h.AddCandidate)
}
