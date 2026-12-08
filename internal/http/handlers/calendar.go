package handlers

import (
	"context"
	"errors"
	"net/http"

	"github.com/forgen-team/chiron/internal/store"
)

// /v1/calendar: 설정 › 캘린더 연결(019) — 켜고 끄기와 상태. /v1/collect/calendar: 맥 수집기의 두 호출
// (대상 받기, 1:1 일정 메타데이터 올리기). 일정 본문(제목·설명·장소·참석자 목록)은 계약에 칸이 없다 —
// decodeCollect 가 모르는 필드를 400 으로 거른다.

// CalendarStore is the store part of the calendar API (store.SQLiteStore).
type CalendarStore interface {
	CalendarStatus(ctx context.Context) (store.CalendarStatus, error)
	SetCalendarEnabled(ctx context.Context, on bool) (store.CalendarStatus, error)
	CalendarTargets(ctx context.Context) (store.CalendarTargets, error)
	ReceiveCalendar(ctx context.Context, up store.CalendarUpload) (store.CalendarReceipt, error)
}

// CalendarHandler serves /v1/calendar and, behind RequireCollector, /v1/collect/calendar.
type CalendarHandler struct {
	Store CalendarStore
}

const calendarNotFound = "calendar.event_not_found"

// Status is GET /v1/calendar.
func (h *CalendarHandler) Status(w http.ResponseWriter, r *http.Request) {
	st, err := h.Store.CalendarStatus(r.Context())
	if err != nil {
		writeStoreError(w, r, err, calendarNotFound)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

// PutSettings is PUT /v1/calendar/settings {"enabled": bool}. Off forgets the stored 1:1s.
func (h *CalendarHandler) PutSettings(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Enabled bool `json:"enabled"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	st, err := h.Store.SetCalendarEnabled(r.Context(), req.Enabled)
	if err != nil {
		writeStoreError(w, r, err, calendarNotFound)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

// Targets is GET /v1/collect/calendar/targets (409 when off).
func (h *CalendarHandler) Targets(w http.ResponseWriter, r *http.Request) {
	t, err := h.Store.CalendarTargets(r.Context())
	if !h.collectError(w, r, err) {
		writeJSON(w, http.StatusOK, t)
	}
}

// Events is POST /v1/collect/calendar/events: the window's matched 1:1s (metadata only).
func (h *CalendarHandler) Events(w http.ResponseWriter, r *http.Request) {
	var up store.CalendarUpload
	if !decodeCollect(w, r, &up) {
		return
	}
	rec, err := h.Store.ReceiveCalendar(r.Context(), up)
	if !h.collectError(w, r, err) {
		writeJSON(w, http.StatusOK, rec)
	}
}

func (h *CalendarHandler) collectError(w http.ResponseWriter, r *http.Request, err error) bool {
	switch {
	case err == nil:
		return false
	case errors.Is(err, store.ErrCalendarOff):
		writeError(w, r, http.StatusConflict, ErrorConflict, "calendar.off")
	case errors.Is(err, store.ErrCalendarNotTarget):
		writeError(w, r, http.StatusBadRequest, ErrorNotDesignated, "calendar.not_designated")
	default:
		writeStoreError(w, r, err, calendarNotFound)
	}
	return true
}
