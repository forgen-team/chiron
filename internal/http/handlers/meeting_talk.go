package handlers

import (
	"context"
	"net/http"

	"github.com/forgen-team/chiron/internal/store"
	"github.com/go-chi/chi/v5"
)

// 1:1 준비 → 진행 → 후속(025, v5 ⑤).
// GET /v1/meetings/{mid}/talk: 이야깃거리·안건 체크·나만 보는 메모·그 사이 활동.
// POST /v1/meetings/{mid}/talk/items, PATCH /v1/meetings/{mid}/talk/items/{tid}: 팀원 안건·이야기할 것 더하기·빼기.
// PUT/DELETE /v1/meetings/{mid}/talk/checks/{key}: 진행의 안건 체크. PUT /v1/meetings/{mid}/private-note.
// POST /v1/meetings/{mid}/finish: 1:1 마치기(면담한 날·다음 1:1 날짜, 못 다룬 안건 넘기기).
// 함께 보는 메모는 기존 PATCH /v1/meetings/{mid} 의 rawNote 다.

// MeetingTalkStore is the store part of the 1:1 talk API.
type MeetingTalkStore interface {
	MeetingTalk(ctx context.Context, meetingID string) (store.MeetingTalk, error)
	AddMeetingTopic(ctx context.Context, meetingID, section, text string) (store.MeetingTopic, error)
	SetTopicRemoved(ctx context.Context, meetingID, topicID string, removed bool) error
	SetAgendaCheck(ctx context.Context, meetingID, key string, checked bool) error
	SetPrivateNote(ctx context.Context, meetingID, note string) error
	FinishMeeting(ctx context.Context, meetingID, heldAt string, nextDay *string) (store.MeetingFinish, error)
}

// Talk is GET /v1/meetings/{mid}/talk.
func (h *MeetingsHandler) Talk(w http.ResponseWriter, r *http.Request) {
	v, err := h.Store.MeetingTalk(r.Context(), chi.URLParam(r, "mid"))
	if err != nil {
		writeStoreError(w, r, err, meetingNotFound)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

// AddTopic is POST /v1/meetings/{mid}/talk/items {section: member|talk, text}.
func (h *MeetingsHandler) AddTopic(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Section string `json:"section"`
		Text    string `json:"text"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	t, err := h.Store.AddMeetingTopic(r.Context(), chi.URLParam(r, "mid"), req.Section, req.Text)
	if err != nil {
		writeStoreError(w, r, err, meetingNotFound)
		return
	}
	writeJSON(w, http.StatusCreated, t)
}

// SetTopic is PATCH /v1/meetings/{mid}/talk/items/{tid} {removed} — 빼기·되돌리기 (적은 줄은 빼면 지운다).
func (h *MeetingsHandler) SetTopic(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Removed bool `json:"removed"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	if err := h.Store.SetTopicRemoved(r.Context(), chi.URLParam(r, "mid"), chi.URLParam(r, "tid"), req.Removed); err != nil {
		writeStoreError(w, r, err, meetingNotFound)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// Check is PUT (checked) / DELETE (unchecked) /v1/meetings/{mid}/talk/checks/{key}.
func (h *MeetingsHandler) Check(w http.ResponseWriter, r *http.Request) {
	err := h.Store.SetAgendaCheck(r.Context(), chi.URLParam(r, "mid"), chi.URLParam(r, "key"), r.Method == http.MethodPut)
	if err != nil {
		writeStoreError(w, r, err, meetingNotFound)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// PrivateNote is PUT /v1/meetings/{mid}/private-note {note}. It is never sent to an AI.
func (h *MeetingsHandler) PrivateNote(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Note string `json:"note"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	if err := h.Store.SetPrivateNote(r.Context(), chi.URLParam(r, "mid"), req.Note); err != nil {
		writeStoreError(w, r, err, meetingNotFound)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// Finish is POST /v1/meetings/{mid}/finish {heldAt?, nextDay?}.
func (h *MeetingsHandler) Finish(w http.ResponseWriter, r *http.Request) {
	var req struct {
		HeldAt  *string `json:"heldAt"`
		NextDay *string `json:"nextDay"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	p, err := meetingRequest{HeldAt: req.HeldAt}.validate(h.now())
	if err != nil {
		badRequest(w, r, err)
		return
	}
	held := formatDay(h.now())
	if p.HeldAt != nil {
		held = *p.HeldAt
	}
	var next *string
	if req.NextDay != nil {
		day, _, err := parseDay(lbl("label.next_meeting"), *req.NextDay)
		if err != nil {
			badRequest(w, r, err)
			return
		}
		next = &day
	}
	v, err := h.Store.FinishMeeting(r.Context(), chi.URLParam(r, "mid"), held, next)
	if err != nil {
		writeStoreError(w, r, err, meetingNotFound)
		return
	}
	writeJSON(w, http.StatusOK, v)
}
