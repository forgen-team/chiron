package handlers

import (
	"context"
	"net/http"

	"github.com/forgen-team/chiron/internal/store"
)

// NotifyStore is what 맥 알림(v5 ⑦) needs (store.SQLiteStore).
type NotifyStore interface {
	NotifySettings(ctx context.Context) (store.NotifySettings, error)
	SetNotifySettings(ctx context.Context, next store.NotifySettings) (store.NotifySettings, error)
	DailySummary(ctx context.Context) (store.DailySummary, error)
}

// NotifyHandler serves the 맥 알림 switch and the collector's daily summary.
type NotifyHandler struct {
	Store NotifyStore
}

// Settings is GET /v1/notify/settings.
func (h *NotifyHandler) Settings(w http.ResponseWriter, r *http.Request) {
	v, err := h.Store.NotifySettings(r.Context())
	if err != nil {
		writeStoreError(w, r, err, memberNotFound)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

// PutSettings is PUT /v1/notify/settings ({"dailySummary": bool}).
func (h *NotifyHandler) PutSettings(w http.ResponseWriter, r *http.Request) {
	var req store.NotifySettings
	if !decodeJSON(w, r, &req) {
		return
	}
	v, err := h.Store.SetNotifySettings(r.Context(), req)
	if err != nil {
		writeStoreError(w, r, err, memberNotFound)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

// DailySummary is GET /v1/collect/daily-summary (collector token): counts only, or
// {send:false, reason:off|empty}.
func (h *NotifyHandler) DailySummary(w http.ResponseWriter, r *http.Request) {
	v, err := h.Store.DailySummary(r.Context())
	if err != nil {
		writeStoreError(w, r, err, memberNotFound)
		return
	}
	writeJSON(w, http.StatusOK, v)
}
