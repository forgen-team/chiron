package handlers

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/forgen-team/chiron/internal/i18n"
	"github.com/forgen-team/chiron/internal/meetings"
	"github.com/forgen-team/chiron/internal/store"
	"github.com/go-chi/chi/v5"
)

// MeetingStore is the part of the store the meeting-record screen reads and edits.
type MeetingStore interface {
	CreateMeetingRecord(ctx context.Context, memberID, heldAt, rawNote string) (store.Meeting, error)
	GetMeeting(ctx context.Context, id string) (store.Meeting, error)
	ListMeetings(ctx context.Context, memberID string) ([]store.Meeting, error)
	UpdateMeetingRecord(ctx context.Context, id string, p store.MeetingPatch) (store.Meeting, error)
	DeleteMeeting(ctx context.Context, id string) error
	ListMeetingItems(ctx context.Context, meetingID string) ([]store.MeetingItem, error)
	UpdateMeetingItem(ctx context.Context, meetingID, scenarioID string, p store.ItemPatch) error
	ListMeetingCandidates(ctx context.Context, meetingID string) ([]store.Candidate, error)
	ListMeetingStateCandidates(ctx context.Context, meetingID string) ([]store.StateCandidate, error)
	GetAICall(ctx context.Context, id string) (store.AICall, error)
	MeetingTalkStore
}

// MeetingsHandler serves the meeting record and candidate approval (design S3-4).
type MeetingsHandler struct {
	Store MeetingStore
	Flow  *meetings.Service
	Now   func() time.Time
}

// maxNoteLen [제안값]: a long 1:1 note, within the 64KB body limit in Korean (3 bytes a character).
const maxMeetingNoteLen = 15000

const meetingNotFound = "meeting.not_found"

type meetingRequest struct {
	HeldAt  *string `json:"heldAt"`
	RawNote *string `json:"rawNote"`
	Status  *string `json:"status"`
}

func (h *MeetingsHandler) now() time.Time {
	if h.Now != nil {
		return h.Now()
	}
	return time.Now()
}

func (h *MeetingsHandler) List(w http.ResponseWriter, r *http.Request) {
	list, err := h.Store.ListMeetings(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		writeStoreError(w, r, err, memberNotFound)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"meetings": list})
}

func (h *MeetingsHandler) Create(w http.ResponseWriter, r *http.Request) {
	var req meetingRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	p, err := req.validate(h.now())
	if err != nil {
		badRequest(w, r, err)
		return
	}
	heldAt := formatDay(h.now())
	if p.HeldAt != nil {
		heldAt = *p.HeldAt
	}
	m, err := h.Store.CreateMeetingRecord(r.Context(), chi.URLParam(r, "id"), heldAt, deref(p.RawNote))
	if err != nil {
		writeStoreError(w, r, err, memberNotFound)
		return
	}
	writeJSON(w, http.StatusCreated, m)
}

func formatDay(t time.Time) string {
	y, mo, d := t.Date()
	return time.Date(y, mo, d, 0, 0, 0, 0, time.UTC).Format(store.TimeLayout)
}

func (req meetingRequest) validate(now time.Time) (store.MeetingPatch, error) {
	var p store.MeetingPatch
	if req.HeldAt != nil {
		day, at, err := parseDay(lbl("label.held_on"), *req.HeldAt)
		if err != nil {
			return p, err
		}
		if at.After(now.Add(futureSlack)) {
			return p, fieldError("meeting.future_date")
		}
		p.HeldAt = &day
	}
	if req.RawNote != nil {
		note, err := text(lbl("label.raw_note"), *req.RawNote, 0, maxMeetingNoteLen)
		if err != nil {
			return p, err
		}
		p.RawNote = &note
	}
	if req.Status != nil {
		if *req.Status != store.MeetingHeld && *req.Status != store.MeetingRecorded {
			return p, fieldError("meeting.bad_status")
		}
		p.Status = req.Status
	}
	return p, nil
}

func (h *MeetingsHandler) Update(w http.ResponseWriter, r *http.Request) {
	var req meetingRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	p, err := req.validate(h.now())
	if err != nil {
		badRequest(w, r, err)
		return
	}
	if _, err := h.Store.UpdateMeetingRecord(r.Context(), chi.URLParam(r, "mid"), p); err != nil {
		writeStoreError(w, r, err, meetingNotFound)
		return
	}
	h.Get(w, r)
}

func (h *MeetingsHandler) Delete(w http.ResponseWriter, r *http.Request) {
	if err := h.Store.DeleteMeeting(r.Context(), chi.URLParam(r, "mid")); err != nil {
		writeStoreError(w, r, err, meetingNotFound)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type sentView struct {
	ID        string  `json:"id"`
	Status    string  `json:"status"`
	SentText  string  `json:"sentText"`
	ErrorCode *string `json:"errorCode"`
	CreatedAt string  `json:"createdAt"`
}

type meetingView struct {
	Meeting         store.Meeting          `json:"meeting"`
	Items           []store.MeetingItem    `json:"items"`
	Candidates      []store.Candidate      `json:"candidates"`
	StateCandidates []store.StateCandidate `json:"stateCandidates"`
	Notes           meetings.Notes         `json:"notes"`
	LastCall        *sentView              `json:"lastCall"`
}

// Get is GET /v1/meetings/{mid}: the note, questions, candidates and what was sent.
func (h *MeetingsHandler) Get(w http.ResponseWriter, r *http.Request) {
	v, err := h.view(r.Context(), chi.URLParam(r, "mid"))
	if err != nil {
		writeStoreError(w, r, err, meetingNotFound)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

func (h *MeetingsHandler) view(ctx context.Context, id string) (meetingView, error) {
	var v meetingView
	var err error
	if v.Meeting, err = h.Store.GetMeeting(ctx, id); err != nil {
		return v, err
	}
	if v.Items, err = h.Store.ListMeetingItems(ctx, id); err != nil {
		return v, err
	}
	if v.Candidates, err = h.Store.ListMeetingCandidates(ctx, id); err != nil {
		return v, err
	}
	if v.StateCandidates, err = h.Store.ListMeetingStateCandidates(ctx, id); err != nil {
		return v, err
	}
	if v.Notes, err = meetings.DecodeNotes(v.Meeting.ExtractionNotes); err != nil {
		return v, err
	}
	if v.Notes.CallID != "" {
		c, err := h.Store.GetAICall(ctx, v.Notes.CallID)
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			return v, err
		}
		if err == nil {
			v.LastCall = &sentView{ID: c.ID, Status: c.Status, SentText: c.SentText, ErrorCode: c.ErrorCode, CreatedAt: c.CreatedAt}
		}
	}
	return v, nil
}

type itemRequest struct {
	Outcome    *string `json:"outcome"`
	AnswerNote *string `json:"answerNote"`
}

// maxAnswerNoteLen [제안값]: 질문별 "한 줄" 답 요지.
const maxAnswerNoteLen = 300

// UpdateItem is PATCH /v1/meetings/{mid}/items/{scenarioId}: outcome and/or the one-line answer note.
func (h *MeetingsHandler) UpdateItem(w http.ResponseWriter, r *http.Request) {
	var req itemRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	p := store.ItemPatch{Outcome: req.Outcome}
	if req.AnswerNote != nil {
		note, err := text(lbl("label.answer_note"), *req.AnswerNote, 0, maxAnswerNoteLen)
		if err != nil {
			badRequest(w, r, err)
			return
		}
		p.AnswerNote = &note
	}
	if err := h.Store.UpdateMeetingItem(r.Context(), chi.URLParam(r, "mid"), chi.URLParam(r, "scenarioId"), p); err != nil {
		writeStoreError(w, r, err, "meeting.prep_item_not_found")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// Extract is POST /v1/meetings/{mid}/extract ("후보 뽑기" / "후보 다시 뽑기").
func (h *MeetingsHandler) Extract(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 4*time.Minute)
	defer cancel()
	id := chi.URLParam(r, "mid")
	if _, err := h.Flow.Extract(ctx, id); err != nil {
		h.writeFlowError(w, r, err)
		return
	}
	h.Get(w, r)
}

func (h *MeetingsHandler) writeFlowError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, meetings.ErrEmptyNote):
		writeError(w, r, http.StatusBadRequest, ErrorBadRequest, "meeting.note_empty")
	case errors.Is(err, meetings.ErrJoinsUnconfirmed):
		writeError(w, r, http.StatusConflict, ErrorConflict, "candidate.pseudonym_review")
	case errors.Is(err, meetings.ErrQuoteNotInNote):
		writeError(w, r, http.StatusConflict, ErrorConflict, "meeting.quote_not_in_note")
	case errors.Is(err, meetings.ErrNotMeetingCandidate):
		writeError(w, r, http.StatusNotFound, ErrorNotFound, "meeting.candidate_not_found")
	case writeAIError(w, r, err):
	default:
		writeStoreError(w, r, err, meetingNotFound)
	}
}

type decisionRequest struct {
	Action     string                `json:"action"` // approve | edit | discard | undo
	Quote      *string               `json:"quote"`
	Grade      *string               `json:"grade"`
	Mode       *string               `json:"mode"`
	Situation  *string               `json:"situation"`
	Behavior   *string               `json:"behavior"`
	Polarity   *string               `json:"polarity"` // 강점/주의할 점을 고쳐서 승인
	AxisKey    *string               `json:"axisKey"`  // 성향 축을 고쳐서 승인(가장 가까운 축으로 붙은 후보)
	Hypothesis *newHypothesisRequest `json:"hypothesis"`
}

// Decide is POST /v1/meetings/{mid}/candidates/{cid}: 승인 · 고쳐서 승인 · 버림 · 되돌리기.
func (h *MeetingsHandler) Decide(w http.ResponseWriter, r *http.Request) {
	var req decisionRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	mid, cid := chi.URLParam(r, "mid"), chi.URLParam(r, "cid")
	var c store.Candidate
	var err error
	switch req.Action {
	case "approve", "edit":
		a, verr := req.approval()
		if verr != nil {
			badRequest(w, r, verr)
			return
		}
		c, err = h.Flow.Approve(r.Context(), mid, cid, a)
	case "discard":
		c, err = h.Flow.Discard(r.Context(), mid, cid)
	case "undo":
		c, err = h.Flow.Undo(r.Context(), mid, cid)
	default:
		badRequest(w, r, fieldError("candidate.bad_action"))
		return
	}
	if err != nil {
		h.writeFlowError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, c)
}

func (req decisionRequest) approval() (meetings.Approval, error) {
	a := meetings.Approval{Edited: req.Action == "edit"}
	var err error
	if req.Quote != nil {
		q, err := text(lbl("label.quote"), *req.Quote, 1, maxQuoteLen)
		if err != nil {
			return a, err
		}
		a.Quote = &q
	}
	if req.Grade != nil || req.Mode != nil {
		grade, mode, err := gradeAndMode(deref(req.Grade), deref(req.Mode))
		if err != nil {
			return a, err
		}
		a.Grade, a.Mode = &grade, &mode
	}
	if a.Situation, err = editText(lbl("label.situation"), req.Situation, maxSituationLen); err != nil {
		return a, err
	}
	if a.Behavior, err = editText(lbl("label.behavior"), req.Behavior, maxSituationLen); err != nil {
		return a, err
	}
	if req.Polarity != nil {
		p, err := polarity(*req.Polarity)
		if err != nil {
			return a, err
		}
		a.Polarity = &p
	}
	if req.AxisKey != nil {
		k := strings.TrimSpace(*req.AxisKey)
		if k == "" {
			return a, fieldError("candidate.axis_required")
		}
		a.AxisKey = &k
	}
	if req.Hypothesis != nil {
		nh, err := hypothesisInput(req.Hypothesis.Statement, req.Hypothesis.Situation, req.Hypothesis.Polarity)
		if err != nil {
			return a, err
		}
		a.Hypothesis = &nh
	}
	return a, nil
}

// editText is an optional edit: nil keeps the value, "" clears it.
func editText(field i18n.Msg, s *string, maxLen int) (*string, error) {
	if s == nil {
		return nil, nil
	}
	v, err := text(field, *s, 0, maxLen)
	return &v, err
}

// ConfirmJoins is POST /v1/meetings/{mid}/joins/confirm.
func (h *MeetingsHandler) ConfirmJoins(w http.ResponseWriter, r *http.Request) {
	if _, err := h.Flow.ConfirmJoins(r.Context(), chi.URLParam(r, "mid")); err != nil {
		h.writeFlowError(w, r, err)
		return
	}
	h.Get(w, r)
}
