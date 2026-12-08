package handlers

import (
	"context"
	"net/http"

	"github.com/forgen-team/chiron/internal/store"
	"github.com/go-chi/chi/v5"
)

// SignalStore is the part of the store the home ('오늘') needs (design S6-1).
type SignalStore interface {
	Today(ctx context.Context, expandMember string) (store.TodayView, error)
	TodayCards(ctx context.Context) ([]store.TodayCard, error)
	ListReviewCandidates(ctx context.Context, f store.ReviewFilter) (store.ReviewList, error)
	ActOnSignal(ctx context.Context, id string, action store.SignalAction, reason *string) (store.SignalView, error)
	LaterArchivedNotice(ctx context.Context, memberID string) error
	Reflect(ctx context.Context) (store.ReflectView, error)
	MemberDrift(ctx context.Context, memberID string) (store.Drift, error)
}

// SignalsHandler serves /v1/today and the signal actions.
type SignalsHandler struct {
	Store SignalStore
}

const signalNotFound = "signal.not_found"

// maxDismissReasonLen [제안값]: one line, like a basis note.
const maxDismissReasonLen = 300

// Today recomputes the signals ("앱을 열 때") and returns the home.
func (h *SignalsHandler) Today(w http.ResponseWriter, r *http.Request) {
	v, err := h.Store.Today(r.Context(), r.URL.Query().Get("member"))
	if err != nil {
		writeStoreError(w, r, err, memberNotFound)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

// Drift is GET /v1/members/{id}/drift: 요즘 변화 — 본인의 평소와 다른 것(22시
// 이후·주말 기준 포함)만 문장 하나씩, 각 문장의 근거 글.
func (h *SignalsHandler) Drift(w http.ResponseWriter, r *http.Request) {
	v, err := h.Store.MemberDrift(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		writeStoreError(w, r, err, memberNotFound)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

// TodayCards is GET /v1/today-cards: the summary cards of the Witems home
// computed from the same Today as /v1/today. Cards with no rows
// are left out, so the body is [] when there is nothing to do.
func (h *SignalsHandler) TodayCards(w http.ResponseWriter, r *http.Request) {
	cards, err := h.Store.TodayCards(r.Context())
	if err != nil {
		writeStoreError(w, r, err, memberNotFound)
		return
	}
	writeJSON(w, http.StatusOK, cards)
}

// Reflect is GET /v1/reflect: 내 관리 돌아보기 — 팀장 자신의 돌아보기 목록(이름순·오래된 순,
// 순위·점수·팀원 비교 없음). 셸 오늘 카드에는 넣지 않는다.
func (h *SignalsHandler) Reflect(w http.ResponseWriter, r *http.Request) {
	v, err := h.Store.Reflect(r.Context())
	if err != nil {
		writeStoreError(w, r, err, memberNotFound)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

// ReviewCandidates is GET /v1/candidates?member=&source=&state=: the
// evidence and state candidates of every source in one list.
// Deciding stays on each source's own address.
func (h *SignalsHandler) ReviewCandidates(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	list, err := h.Store.ListReviewCandidates(r.Context(), store.ReviewFilter{
		MemberID: q.Get("member"), Source: q.Get("source"), State: q.Get("state")})
	if err != nil {
		writeStoreError(w, r, err, memberNotFound)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

type signalActionRequest struct {
	Reason *string `json:"reason"`
}

var signalActions = map[string]store.SignalAction{
	"dismiss": store.SignalDismiss, "snooze": store.SignalSnooze, "ack": store.SignalAck, "reopen": store.SignalReopen,
}

// Act is POST /v1/signals/{sid}/{action}: dismiss(이유는 선택)·snooze·ack·reopen.
func (h *SignalsHandler) Act(w http.ResponseWriter, r *http.Request) {
	action, ok := signalActions[chi.URLParam(r, "action")]
	if !ok {
		writeError(w, r, http.StatusNotFound, ErrorNotFound, "signal.unknown_action")
		return
	}
	var req signalActionRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	reason, err := optionalText(lbl("label.dismiss_reason"), req.Reason, maxDismissReasonLen)
	if err != nil {
		badRequest(w, r, err)
		return
	}
	v, err := h.Store.ActOnSignal(r.Context(), chi.URLParam(r, "sid"), action, reason)
	if err != nil {
		writeStoreError(w, r, err, signalNotFound)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

// ArchivedLater hides one O6 delete notice for 30 days ("나중에").
func (h *SignalsHandler) ArchivedLater(w http.ResponseWriter, r *http.Request) {
	if err := h.Store.LaterArchivedNotice(r.Context(), chi.URLParam(r, "id")); err != nil {
		writeStoreError(w, r, err, memberNotFound)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
