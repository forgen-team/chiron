package handlers

import (
	"context"
	"errors"
	"net/http"

	"github.com/forgen-team/chiron/internal/store"
	"github.com/go-chi/chi/v5"
)

// GitHub·Jira 활동과 되긁기(024, v5 ④).
// /v1/activity/settings: 연결 › 읽는 범위(GitHub 조직·저장소, Jira 사이트·프로젝트).
// /v1/members/{id}/activity: 활동 탭(30일 시간순). /v1/members/{id}/backfill: 팀원 추가 창의 진행 네 줄.
// /v1/collect/activity/{targets,events}: 맥 수집기의 두 호출(메타데이터만 — 본문·코드·댓글 칸은 계약에 없다).

// ActivityStore is the store part of the activity API (store.SQLiteStore).
type ActivityStore interface {
	ActivitySettings(ctx context.Context) (store.ActivitySettings, error)
	SetActivitySettings(ctx context.Context, next store.ActivitySettings) (store.ActivitySettings, error)
	ActivityTargets(ctx context.Context, backfillOnly bool) (store.ActivityTargets, error)
	ReceiveActivity(ctx context.Context, up store.ActivityUpload) (store.ActivityReceipt, error)
	MemberActivity(ctx context.Context, memberID string) (store.MemberActivityView, error)
	MemberBackfill(ctx context.Context, memberID string) (store.Backfill, error)
	CodeHostCatalog(ctx context.Context) (store.CatalogView, error)
	ActivityReads(ctx context.Context) (store.ActivityReads, error)
	RequestCodeHostCatalog(ctx context.Context, kind, host string) (store.CatalogHost, error)
	SaveCodeHostCatalog(ctx context.Context, up store.CatalogUpload) (store.CatalogReceipt, error)
}

// ActivityHandler serves the activity API.
type ActivityHandler struct {
	Store ActivityStore
	// Kick wakes the collector's short check after a list request; nil = it comes within 5 minutes.
	Kick func()
}

const activityNotFound = "member.not_found"

// Settings is GET /v1/activity/settings.
func (h *ActivityHandler) Settings(w http.ResponseWriter, r *http.Request) {
	v, err := h.Store.ActivitySettings(r.Context())
	if err != nil {
		writeStoreError(w, r, err, activityNotFound)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

// Reads is GET /v1/activity/reads: per source with a reading scope, whether the collector has read it yet
// (연결 화면 배지 — 범위만 정함 · 연결됨 · 못 읽음).
func (h *ActivityHandler) Reads(w http.ResponseWriter, r *http.Request) {
	v, err := h.Store.ActivityReads(r.Context())
	if err != nil {
		writeStoreError(w, r, err, activityNotFound)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

// PutSettings is PUT /v1/activity/settings. An empty source is off and forgets what was read from it.
func (h *ActivityHandler) PutSettings(w http.ResponseWriter, r *http.Request) {
	// 지금 값 위에 읽는다 — 보내지 않은 칸(예: 027 이전 화면이 모르는 GitLab·Bitbucket)은 그대로 둔다.
	req, err := h.Store.ActivitySettings(r.Context())
	if err != nil {
		writeStoreError(w, r, err, activityNotFound)
		return
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	v, err := h.Store.SetActivitySettings(r.Context(), req)
	if err != nil {
		writeStoreError(w, r, err, activityNotFound)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

// MemberActivity is GET /v1/members/{id}/activity.
func (h *ActivityHandler) MemberActivity(w http.ResponseWriter, r *http.Request) {
	v, err := h.Store.MemberActivity(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		writeStoreError(w, r, err, activityNotFound)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

// Backfill is GET /v1/members/{id}/backfill.
func (h *ActivityHandler) Backfill(w http.ResponseWriter, r *http.Request) {
	v, err := h.Store.MemberBackfill(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		writeStoreError(w, r, err, activityNotFound)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

// Targets is GET /v1/collect/activity/targets[?backfill=1] (the short check asks for waiting backfills only).
func (h *ActivityHandler) Targets(w http.ResponseWriter, r *http.Request) {
	t, err := h.Store.ActivityTargets(r.Context(), r.URL.Query().Get("backfill") == "1")
	if err != nil {
		writeStoreError(w, r, err, activityNotFound)
		return
	}
	writeJSON(w, http.StatusOK, t)
}

// Events is POST /v1/collect/activity/events: one member's events of one source.
func (h *ActivityHandler) Events(w http.ResponseWriter, r *http.Request) {
	var up store.ActivityUpload
	if !decodeCollect(w, r, &up) {
		return
	}
	rec, err := h.Store.ReceiveActivity(r.Context(), up)
	switch {
	case errors.Is(err, store.ErrActivityOff):
		writeError(w, r, http.StatusConflict, ErrorConflict, "activity.off")
	case errors.Is(err, store.ErrActivityNotTarget):
		writeError(w, r, http.StatusBadRequest, ErrorNotDesignated, "activity.not_target")
	case err != nil:
		writeStoreError(w, r, err, activityNotFound)
	default:
		writeJSON(w, http.StatusOK, rec)
	}
}

// Catalog is GET /v1/activity/code-hosts/catalog: every asked-for host's owners, repositories and accounts (031).
func (h *ActivityHandler) Catalog(w http.ResponseWriter, r *http.Request) {
	v, err := h.Store.CodeHostCatalog(r.Context())
	if err != nil {
		writeStoreError(w, r, err, activityNotFound)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

// RefreshCatalog is POST /v1/activity/code-hosts/catalog/refresh {kind, host}: the collector reads that host's list next.
func (h *ActivityHandler) RefreshCatalog(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Kind string `json:"kind"`
		Host string `json:"host"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	v, err := h.Store.RequestCodeHostCatalog(r.Context(), req.Kind, req.Host)
	if err != nil {
		writeStoreError(w, r, err, activityNotFound)
		return
	}
	if h.Kick != nil {
		h.Kick()
	}
	writeJSON(w, http.StatusOK, v)
}

// CatalogUpload is POST /v1/collect/activity/catalog: one host's list from the collector.
func (h *ActivityHandler) CatalogUpload(w http.ResponseWriter, r *http.Request) {
	var up store.CatalogUpload
	if !decodeCollect(w, r, &up) {
		return
	}
	rec, err := h.Store.SaveCodeHostCatalog(r.Context(), up)
	if err != nil {
		writeStoreError(w, r, err, activityNotFound)
		return
	}
	writeJSON(w, http.StatusOK, rec)
}
