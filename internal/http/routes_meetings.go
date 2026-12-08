package httpapi

import (
	"github.com/forgen-team/chiron/internal/http/handlers"
	"github.com/forgen-team/chiron/internal/meetings"
	"github.com/go-chi/chi/v5"
)

// MeetingDependencies serve the meeting record, candidate approval and the
// pseudonym dictionary / send log (design S3-2, S3-4).
type MeetingDependencies struct {
	Store      handlers.MeetingStore
	Pseudonyms handlers.PseudonymStore
	Flow       *meetings.Service
}

func mountMeetings(r chi.Router, d *MeetingDependencies) {
	if d == nil {
		return
	}
	m := &handlers.MeetingsHandler{Store: d.Store, Flow: d.Flow}
	r.Get("/members/{id}/meetings", m.List)
	r.Post("/members/{id}/meetings", m.Create)
	r.Route("/meetings/{mid}", func(r chi.Router) {
		r.Get("/", m.Get)
		r.Patch("/", m.Update)
		r.Delete("/", m.Delete)
		r.Patch("/items/{scenarioId}", m.UpdateItem)
		r.Post("/extract", m.Extract)
		r.Post("/joins/confirm", m.ConfirmJoins)
		r.Post("/candidates/{cid}", m.Decide)
		r.Get("/talk", m.Talk)
		r.Post("/talk/items", m.AddTopic)
		r.Patch("/talk/items/{tid}", m.SetTopic)
		r.Put("/talk/checks/{key}", m.Check)
		r.Delete("/talk/checks/{key}", m.Check)
		r.Put("/private-note", m.PrivateNote)
		r.Post("/finish", m.Finish)
	})
	p := &handlers.PseudonymsHandler{Store: d.Pseudonyms}
	r.Get("/pseudonyms", p.List)
	r.Post("/pseudonyms", p.Add)
	r.Delete("/pseudonyms/{pid}", p.Delete)
	r.Post("/pseudonyms/masked/dismiss", p.DismissMasked)
	r.Post("/pseudonym-exceptions", p.AddException)
	r.Delete("/pseudonym-exceptions/{xid}", p.DeleteException)
	r.Get("/ai-calls", p.AICalls)
	r.Get("/ai-calls/{cid}", p.AICall)
}
