package handlers

import (
	"context"
	"net/http"
	"strings"

	"github.com/forgen-team/chiron/internal/i18n"
	"github.com/forgen-team/chiron/internal/persona"
	"github.com/forgen-team/chiron/internal/signals"
	"github.com/forgen-team/chiron/internal/store"
	"github.com/go-chi/chi/v5"
)

// TuningStore is the part of the store the 신호 민감도 and 축 가중치 screens
// need (S6.5-3, S6.5-4). Every change lands in tuning_log.
type TuningStore interface {
	SignalSettings(ctx context.Context) (store.SignalSettings, error)
	ApplySignalPreset(ctx context.Context, p signals.Preset, reason string) (store.SignalSettings, error)
	SetSignalRule(ctx context.Context, k signals.RuleKey, memberID string, r signals.Rule, reason string) (store.SignalSettings, error)
	DeleteSignalOverride(ctx context.Context, k signals.RuleKey, memberID, reason string) (store.SignalSettings, error)
	SetStateLink(ctx context.Context, in store.StateLinkSetting, reason string) (store.StateLinkSetting, error)
	StateSignalPreview(ctx context.Context, memberID string) ([]signals.Signal, error)
	WeightSettings(ctx context.Context) (store.WeightSettings, error)
	SetAxisWeight(ctx context.Context, axisKey, memberID string, w persona.AxisWeight, reason string) (store.WeightSettings, error)
	DeleteAxisWeight(ctx context.Context, axisKey, memberID, reason string) (store.WeightSettings, error)
	ResetAxisWeights(ctx context.Context, reason string) (store.WeightSettings, error)
	SetStateRecencyDays(ctx context.Context, days int, reason string) (store.WeightSettings, error)
	ListTuningLog(ctx context.Context, limit int) ([]store.TuningEntry, error)
	ReflectSettings(ctx context.Context) (store.ReflectSettings, error)
	SetReflectHypothesisDays(ctx context.Context, days int, reason string) (store.ReflectSettings, error)
}

// TuningHandler serves /v1/settings/signals, /v1/settings/weights and /v1/settings/tuning-log.
type TuningHandler struct{ Store TuningStore }

const tuningNotFound = "tuning.not_found"

func (h *TuningHandler) Signals(w http.ResponseWriter, r *http.Request) {
	out, err := h.Store.SignalSettings(r.Context())
	if err != nil {
		writeStoreError(w, r, err, tuningNotFound)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

type presetRequest struct {
	Preset string `json:"preset"`
	Reason string `json:"reason"`
}

// Preset is POST /v1/settings/signals/preset (also "기본값으로" = normal).
func (h *TuningHandler) Preset(w http.ResponseWriter, r *http.Request) {
	var req presetRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	reason, err := text(lbl("label.reason_short"), req.Reason, 0, maxReasonLen)
	if err != nil {
		badRequest(w, r, err)
		return
	}
	out, err := h.Store.ApplySignalPreset(r.Context(), signals.Preset(strings.TrimSpace(req.Preset)), reason)
	if err != nil {
		writeStoreError(w, r, err, tuningNotFound)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

type ruleRequest struct {
	MemberID string         `json:"memberId"`
	Enabled  bool           `json:"enabled"`
	Params   signals.Params `json:"params"`
	Reason   string         `json:"reason"`
}

// SetRule is PUT /v1/settings/signals/rules/{rule}: base (memberId "") or
// one member's override (reason required).
func (h *TuningHandler) SetRule(w http.ResponseWriter, r *http.Request) {
	var req ruleRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	reason, err := text(lbl("label.reason_short"), req.Reason, 0, maxReasonLen)
	if err != nil {
		badRequest(w, r, err)
		return
	}
	out, err := h.Store.SetSignalRule(r.Context(), signals.RuleKey(chi.URLParam(r, "rule")), strings.TrimSpace(req.MemberID),
		signals.Rule{Enabled: req.Enabled, Params: req.Params}, reason)
	if err != nil {
		writeStoreError(w, r, err, memberNotFound)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// DeleteOverride is DELETE /v1/settings/signals/rules/{rule}?member=.
func (h *TuningHandler) DeleteOverride(w http.ResponseWriter, r *http.Request) {
	out, err := h.Store.DeleteSignalOverride(r.Context(), signals.RuleKey(chi.URLParam(r, "rule")), r.URL.Query().Get("member"), i18n.T("screen.tuning.override_removed"))
	if err != nil {
		writeStoreError(w, r, err, "tuning.override_not_found")
		return
	}
	writeJSON(w, http.StatusOK, out)
}

type stateLinkRequest struct {
	Enabled     bool    `json:"enabled"`
	SigmaFactor float64 `json:"sigmaFactor"`
	Reason      string  `json:"reason"`
}

// StateLink is PUT /v1/settings/signals/state-link (배분 연결).
func (h *TuningHandler) StateLink(w http.ResponseWriter, r *http.Request) {
	var req stateLinkRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	reason, err := text(lbl("label.reason_short"), req.Reason, 0, maxReasonLen)
	if err != nil {
		badRequest(w, r, err)
		return
	}
	out, err := h.Store.SetStateLink(r.Context(), store.StateLinkSetting{Enabled: req.Enabled, SigmaFactor: req.SigmaFactor}, reason)
	if err != nil {
		writeStoreError(w, r, err, tuningNotFound)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// Preview is GET /v1/settings/signals/preview?member=: the state signals the
// saved setting raises for that member now (nothing is stored).
func (h *TuningHandler) Preview(w http.ResponseWriter, r *http.Request) {
	sigs, err := h.Store.StateSignalPreview(r.Context(), r.URL.Query().Get("member"))
	if err != nil {
		writeStoreError(w, r, err, memberNotFound)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"signals": sigs})
}

func (h *TuningHandler) Weights(w http.ResponseWriter, r *http.Request) {
	out, err := h.Store.WeightSettings(r.Context())
	if err != nil {
		writeStoreError(w, r, err, tuningNotFound)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

type weightRequest struct {
	MemberID     string                    `json:"memberId"`
	Importance   *float64                  `json:"importance"`
	GradeWeights map[persona.Grade]float64 `json:"gradeWeights"`
	Reason       string                    `json:"reason"`
}

// SetWeight is PUT /v1/settings/weights/{axis}.
func (h *TuningHandler) SetWeight(w http.ResponseWriter, r *http.Request) {
	var req weightRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	reason, err := text(lbl("label.reason_short"), req.Reason, 0, maxReasonLen)
	if err != nil {
		badRequest(w, r, err)
		return
	}
	out, err := h.Store.SetAxisWeight(r.Context(), chi.URLParam(r, "axis"), strings.TrimSpace(req.MemberID),
		persona.AxisWeight{Importance: req.Importance, GradeWeights: req.GradeWeights}, reason)
	if err != nil {
		writeStoreError(w, r, err, memberNotFound)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// DeleteWeight is DELETE /v1/settings/weights/{axis}?member=.
func (h *TuningHandler) DeleteWeight(w http.ResponseWriter, r *http.Request) {
	out, err := h.Store.DeleteAxisWeight(r.Context(), chi.URLParam(r, "axis"), r.URL.Query().Get("member"), i18n.T("screen.tuning.weight_default"))
	if err != nil {
		writeStoreError(w, r, err, "tuning.weight_not_found")
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// ResetWeights is POST /v1/settings/weights/reset ("기본값으로").
func (h *TuningHandler) ResetWeights(w http.ResponseWriter, r *http.Request) {
	out, err := h.Store.ResetAxisWeights(r.Context(), i18n.T("screen.tuning.weights_reset"))
	if err != nil {
		writeStoreError(w, r, err, tuningNotFound)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

type recencyRequest struct {
	Days   int    `json:"days"`
	Reason string `json:"reason"`
}

// StateRecency is PUT /v1/settings/weights/state-recency (상태 최근성).
func (h *TuningHandler) StateRecency(w http.ResponseWriter, r *http.Request) {
	var req recencyRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	reason, err := text(lbl("label.reason_short"), req.Reason, 0, maxReasonLen)
	if err != nil {
		badRequest(w, r, err)
		return
	}
	out, err := h.Store.SetStateRecencyDays(r.Context(), req.Days, reason)
	if err != nil {
		writeStoreError(w, r, err, tuningNotFound)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// Reflect is GET /v1/settings/reflect (판단 기준 › 가설 다시 보기).
func (h *TuningHandler) Reflect(w http.ResponseWriter, r *http.Request) {
	out, err := h.Store.ReflectSettings(r.Context())
	if err != nil {
		writeStoreError(w, r, err, tuningNotFound)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

type reflectSettingsRequest struct {
	HypothesisDays int    `json:"hypothesisDays"`
	Reason         string `json:"reason"`
}

// SetReflect is PUT /v1/settings/reflect (사유 필수, tuning_log 에 남음).
func (h *TuningHandler) SetReflect(w http.ResponseWriter, r *http.Request) {
	var req reflectSettingsRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	reason, err := text(lbl("label.reason_short"), req.Reason, 0, maxReasonLen)
	if err != nil {
		badRequest(w, r, err)
		return
	}
	out, err := h.Store.SetReflectHypothesisDays(r.Context(), req.HypothesisDays, reason)
	if err != nil {
		writeStoreError(w, r, err, tuningNotFound)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// Log is GET /v1/settings/tuning-log.
func (h *TuningHandler) Log(w http.ResponseWriter, r *http.Request) {
	out, err := h.Store.ListTuningLog(r.Context(), 200)
	if err != nil {
		writeStoreError(w, r, err, tuningNotFound)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"entries": out})
}
