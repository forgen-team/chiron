package handlers

import (
	"net/http"
	"strings"

	"github.com/forgen-team/chiron/internal/i18n"
	"github.com/forgen-team/chiron/internal/persona"
	"github.com/forgen-team/chiron/internal/store"
	"github.com/go-chi/chi/v5"
)

// purposeRequest carries the 목적: a signal rule key when the prep was
// opened from a signal, else empty (기본 '알기').
type purposeRequest struct {
	Signal string `json:"signal"`
}

func (p purposeRequest) purpose() (persona.Purpose, error) {
	sig := strings.TrimSpace(p.Signal)
	if !persona.KnownPurpose(sig) {
		return persona.Purpose{}, fieldError("prep.unknown_signal", i18n.P("signal", sig))
	}
	return persona.Purpose{Signal: sig}, nil
}

// GetPrep is GET /v1/members/{id}/prep: the planned prep (null before the first selection).
func (h *ScenariosHandler) GetPrep(w http.ResponseWriter, r *http.Request) {
	res, err := h.Store.GetPrep(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		writeStoreError(w, r, err, memberNotFound)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// Reselect is POST /v1/members/{id}/prep {"signal"?}: 처음 고르기·다시 고르기.
func (h *ScenariosHandler) Reselect(w http.ResponseWriter, r *http.Request) {
	var req purposeRequest
	if !decodeOptionalJSON(w, r, &req) {
		return
	}
	purpose, err := req.purpose()
	if err != nil {
		badRequest(w, r, err)
		return
	}
	res, err := h.Store.ReselectPrep(r.Context(), chi.URLParam(r, "id"), purpose)
	if err != nil {
		writeStoreError(w, r, err, memberNotFound)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

type addItemRequest struct {
	ScenarioID string              `json:"scenarioId"`
	New        *newScenarioRequest `json:"new"`
	// Restore: 빼기를 되돌릴 때 원래 자리·이유·결과를 그대로 돌려준다(scenarioId 와 함께만).
	Restore *restoreItemRequest `json:"restore"`
}

type restoreItemRequest struct {
	Position   int    `json:"position"`
	Reason     string `json:"reason"`
	PickedBy   string `json:"pickedBy"`
	Outcome    string `json:"outcome"`
	AnswerNote string `json:"answerNote"`
}

// AddItem is POST /v1/members/{id}/prep/items: 질문 은행에서 고르기({scenarioId}) 또는 직접 쓰기({new}).
func (h *ScenariosHandler) AddItem(w http.ResponseWriter, r *http.Request) {
	var req addItemRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	in := store.PrepAdd{ScenarioID: strings.TrimSpace(req.ScenarioID)}
	switch {
	case req.New != nil && in.ScenarioID != "":
		badRequest(w, r, fieldError("prep.one_of"))
		return
	case req.New != nil:
		ns, err := req.New.validate()
		if err != nil {
			badRequest(w, r, err)
			return
		}
		in.New = &ns
	case in.ScenarioID == "":
		badRequest(w, r, fieldError("prep.question_required"))
		return
	}
	if rs := req.Restore; rs != nil {
		if req.New != nil {
			badRequest(w, r, fieldError("prep.undo_scenario_only"))
			return
		}
		note, err := text(lbl("label.answer_note"), rs.AnswerNote, 0, maxAnswerNoteLen)
		if err != nil {
			badRequest(w, r, err)
			return
		}
		in.Restore = &store.PrepItemState{Position: rs.Position, Reason: rs.Reason, PickedBy: rs.PickedBy, Outcome: rs.Outcome, AnswerNote: note}
	}
	res, err := h.Store.AddPrepItem(r.Context(), chi.URLParam(r, "id"), in)
	if err != nil {
		writeStoreError(w, r, err, memberNotFound)
		return
	}
	writeJSON(w, http.StatusCreated, res)
}

// RemoveItem is DELETE /v1/members/{id}/prep/items/{sid}: 빼기.
func (h *ScenariosHandler) RemoveItem(w http.ResponseWriter, r *http.Request) {
	res, err := h.Store.RemovePrepItem(r.Context(), chi.URLParam(r, "id"), chi.URLParam(r, "sid"))
	if err != nil {
		writeStoreError(w, r, err, prepNotFound)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

type replaceRequest struct {
	purposeRequest
	Exclude []string `json:"exclude"`
}

// ReplaceItem is POST /v1/members/{id}/prep/items/{sid}/replace: 바꾸기.
func (h *ScenariosHandler) ReplaceItem(w http.ResponseWriter, r *http.Request) {
	var req replaceRequest
	if !decodeOptionalJSON(w, r, &req) {
		return
	}
	purpose, err := req.purpose()
	if err != nil {
		badRequest(w, r, err)
		return
	}
	if len(req.Exclude) > maxExclude {
		badRequest(w, r, fieldError("prep.exclude_too_long"))
		return
	}
	res, err := h.Store.ReplacePrepItem(r.Context(), chi.URLParam(r, "id"), chi.URLParam(r, "sid"), req.Exclude, purpose)
	if err != nil {
		writeStoreError(w, r, err, prepNotFound)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// decodeOptionalJSON is decodeJSON for endpoints whose body may be empty.
func decodeOptionalJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	if r.ContentLength == 0 {
		return true
	}
	return decodeJSON(w, r, dst)
}

// SetSchedule is PUT /v1/members/{id}/prep/schedule {"scheduledAt": "2026-12-01" | null}:
// 면담 예정일 넣기·바꾸기·지우기 (R2). A past day is allowed (the screen shows '지남').
func (h *ScenariosHandler) SetSchedule(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ScheduledAt *string `json:"scheduledAt"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	day, err := optionalDay(lbl("label.scheduled_on"), req.ScheduledAt)
	if err != nil {
		badRequest(w, r, err)
		return
	}
	res, err := h.Store.SetPrepSchedule(r.Context(), chi.URLParam(r, "id"), day)
	if err != nil {
		writeStoreError(w, r, err, memberNotFound)
		return
	}
	writeJSON(w, http.StatusOK, res)
}
