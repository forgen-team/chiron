package handlers

import (
	"context"
	"errors"
	"net/http"

	"github.com/forgen-team/chiron/internal/cxfeedback"
	"github.com/forgen-team/chiron/internal/store"
	"github.com/go-chi/chi/v5"
)

// /v1/cx: CX 피드백으로 본 업무 결과(016) — 설정, 기능 목록(PR 묶기), CX 글과
// AI 후보, 사람 확정(승인·고쳐서 승인·버림·되돌리기). /v1/collect/cx: 맥 수집기의 세 호출.

// CXStore is the store part of the CX API (store.SQLiteStore).
type CXStore interface {
	CXSettings(ctx context.Context) (store.CXSettings, error)
	SetCXSettings(ctx context.Context, next store.CXSettings, ack bool) (store.CXSettings, error)
	CXStatus(ctx context.Context) (store.CXStatus, error)
	ListCXFeatures(ctx context.Context) ([]store.CXFeature, error)
	CXFeatureResult(ctx context.Context, id string) (store.CXFeatureResult, error)
	CXMemberResult(ctx context.Context, memberID string) (store.CXMemberResult, error)
	RenameCXFeature(ctx context.Context, id, title string) (store.CXFeature, error)
	MergeCXFeature(ctx context.Context, id, into string) (store.CXFeature, error)
	UnmergeCXFeature(ctx context.Context, id string) (store.CXFeature, error)
	ListCXFeedback(ctx context.Context, f store.CXFeedbackFilter) ([]store.CXFeedback, error)
	DecideCXFeedback(ctx context.Context, id string, d store.CXDecision) (store.CXFeedback, error)
}

// CXHandler serves /v1/cx.
type CXHandler struct {
	Store CXStore
	Flow  *cxfeedback.Service
}

const (
	cxFeatureNotFound  = "cx.feature_not_found"
	cxFeedbackNotFound = "cx.feedback_not_found"
)

// Status is GET /v1/cx: settings and counts.
func (h *CXHandler) Status(w http.ResponseWriter, r *http.Request) {
	set, err := h.Store.CXSettings(r.Context())
	if err != nil {
		writeStoreError(w, r, err, cxFeatureNotFound)
		return
	}
	st, err := h.Store.CXStatus(r.Context())
	if err != nil {
		writeStoreError(w, r, err, cxFeatureNotFound)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"settings": set, "status": st})
}

type cxSettingsRequest struct {
	Enabled  bool     `json:"enabled"`
	Channels []string `json:"channels"`
	Repos    []string `json:"repos"`
	Days     int      `json:"days"`
	// MinSample: 판단 보류 기준 n; 0 or missing keeps the current one.
	MinSample int  `json:"minSample"`
	Ack       bool `json:"ack"`
}

// PutSettings is PUT /v1/cx/settings.
func (h *CXHandler) PutSettings(w http.ResponseWriter, r *http.Request) {
	var req cxSettingsRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	set, err := h.Store.SetCXSettings(r.Context(), store.CXSettings{Enabled: req.Enabled, Channels: req.Channels, Repos: req.Repos, Days: req.Days, MinSample: req.MinSample}, req.Ack)
	if err != nil {
		writeStoreError(w, r, err, cxFeatureNotFound)
		return
	}
	writeJSON(w, http.StatusOK, set)
}

// Features is GET /v1/cx/features.
func (h *CXHandler) Features(w http.ResponseWriter, r *http.Request) {
	list, err := h.Store.ListCXFeatures(r.Context())
	if err != nil {
		writeStoreError(w, r, err, cxFeatureNotFound)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"features": list})
}

// Feature is GET /v1/cx/features/{id}: the feature with its tally, monthly trend and evidence.
func (h *CXHandler) Feature(w http.ResponseWriter, r *http.Request) {
	f, err := h.Store.CXFeatureResult(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		writeStoreError(w, r, err, cxFeatureNotFound)
		return
	}
	writeJSON(w, http.StatusOK, f)
}

// Rename is PATCH /v1/cx/features/{id} {title}.
func (h *CXHandler) Rename(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Title string `json:"title"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	f, err := h.Store.RenameCXFeature(r.Context(), chi.URLParam(r, "id"), req.Title)
	if err != nil {
		writeStoreError(w, r, err, cxFeatureNotFound)
		return
	}
	writeJSON(w, http.StatusOK, f)
}

// Merge is POST /v1/cx/features/{id}/merge {into}: put this feature (its PRs) into another.
func (h *CXHandler) Merge(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Into string `json:"into"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	f, err := h.Store.MergeCXFeature(r.Context(), chi.URLParam(r, "id"), req.Into)
	if err != nil {
		writeStoreError(w, r, err, cxFeatureNotFound)
		return
	}
	writeJSON(w, http.StatusOK, f)
}

// Unmerge is POST /v1/cx/features/{id}/unmerge (되돌리기 of Merge).
func (h *CXHandler) Unmerge(w http.ResponseWriter, r *http.Request) {
	f, err := h.Store.UnmergeCXFeature(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		writeStoreError(w, r, err, cxFeatureNotFound)
		return
	}
	writeJSON(w, http.StatusOK, f)
}

// MemberResult is GET /v1/cx/members/{id}: "이 사람이 만든 기능의 피드백" — one member only
// (there is no call that returns several members' results).
func (h *CXHandler) MemberResult(w http.ResponseWriter, r *http.Request) {
	res, err := h.Store.CXMemberResult(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		writeStoreError(w, r, err, memberNotFound)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// Feedback is GET /v1/cx/feedback?state=pending|decided&feature=…&member=….
func (h *CXHandler) Feedback(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	list, err := h.Store.ListCXFeedback(r.Context(), store.CXFeedbackFilter{State: q.Get("state"), FeatureID: q.Get("feature"), MemberID: q.Get("member")})
	if err != nil {
		writeStoreError(w, r, err, cxFeatureNotFound)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"feedback": list})
}

type cxDecideRequest struct {
	Action    string  `json:"action"` // approve | edit | discard | undo
	FeatureID *string `json:"featureId"`
	Kind      *string `json:"kind"`
}

// Decide is POST /v1/cx/feedback/{id}/decide.
func (h *CXHandler) Decide(w http.ResponseWriter, r *http.Request) {
	var req cxDecideRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	fb, err := h.Store.DecideCXFeedback(r.Context(), chi.URLParam(r, "id"), store.CXDecision{Action: req.Action, FeatureID: req.FeatureID, Kind: req.Kind})
	if err != nil {
		writeStoreError(w, r, err, cxFeedbackNotFound)
		return
	}
	writeJSON(w, http.StatusOK, fb)
}

// Suggest is POST /v1/cx/suggest: one AI call for the oldest messages
// without a candidate. A hold answers 409 with the name candidates.
func (h *CXHandler) Suggest(w http.ResponseWriter, r *http.Request) {
	res, err := h.Flow.Suggest(r.Context())
	if errors.Is(err, cxfeedback.ErrUnusableReply) {
		writeError(w, r, http.StatusBadGateway, ErrorLLMFailed, "cx.suggest_unusable")
		return
	}
	if err != nil {
		if !writeAIError(w, r, err) {
			writeStoreError(w, r, err, cxFeedbackNotFound)
		}
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// ---- collector ----

// CXCollectHandler serves /v1/collect/cx (behind RequireCollector).
type CXCollectHandler struct {
	Flow *cxfeedback.Service
}

// Targets is GET /v1/collect/cx/targets.
func (h *CXCollectHandler) Targets(w http.ResponseWriter, r *http.Request) {
	t, err := h.Flow.Targets(r.Context())
	if !h.flowError(w, r, err) {
		writeJSON(w, http.StatusOK, t)
	}
}

// Feedback is POST /v1/collect/cx/feedback: a part of one channel's messages.
func (h *CXCollectHandler) Feedback(w http.ResponseWriter, r *http.Request) {
	var up cxfeedback.FeedbackUpload
	if !decodeCollect(w, r, &up) {
		return
	}
	rec, err := h.Flow.ReceiveFeedback(r.Context(), up)
	if !h.flowError(w, r, err) {
		writeJSON(w, http.StatusOK, rec)
	}
}

// PRs is POST /v1/collect/cx/prs: a part of one repository's merged PRs.
func (h *CXCollectHandler) PRs(w http.ResponseWriter, r *http.Request) {
	var up cxfeedback.PRUpload
	if !decodeCollect(w, r, &up) {
		return
	}
	rec, err := h.Flow.ReceivePRs(r.Context(), up)
	if !h.flowError(w, r, err) {
		writeJSON(w, http.StatusOK, rec)
	}
}

func (h *CXCollectHandler) flowError(w http.ResponseWriter, r *http.Request, err error) bool {
	switch {
	case err == nil:
		return false
	case errors.Is(err, cxfeedback.ErrDisabled):
		writeError(w, r, http.StatusConflict, ErrorConflict, "cx.off")
	case errors.Is(err, cxfeedback.ErrNotDesignated):
		writeError(w, r, http.StatusBadRequest, ErrorNotDesignated, "cx.not_designated")
	case errors.Is(err, cxfeedback.ErrTooMany):
		writeError(w, r, http.StatusRequestEntityTooLarge, ErrorPayloadTooLarge, "cx.too_many_items")
	default:
		writeStoreError(w, r, err, cxFeedbackNotFound)
	}
	return true
}

// ErrorNotDesignated: an upload for a channel or repository outside the settings.
const ErrorNotDesignated ErrorCode = "NOT_DESIGNATED"
