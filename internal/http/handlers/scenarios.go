package handlers

import (
	"context"
	"net/http"
	"strings"

	"github.com/forgen-team/chiron/internal/persona"
	"github.com/forgen-team/chiron/internal/store"
	"github.com/go-chi/chi/v5"
)

// ScenarioStore is the part of the store the question bank and 1:1 prep API
// needs (design S2-1, S2-3).
type ScenarioStore interface {
	ListBank(ctx context.Context, axisKey string) ([]store.Scenario, error)
	AddBankScenario(ctx context.Context, in store.NewScenario) (store.Scenario, error)
	SetScenarioEnabled(ctx context.Context, id string, enabled bool) (store.Scenario, error)
	GetPrep(ctx context.Context, memberID string) (store.PrepResult, error)
	ReselectPrep(ctx context.Context, memberID string, purpose persona.Purpose) (store.PrepResult, error)
	AddPrepItem(ctx context.Context, memberID string, in store.PrepAdd) (store.PrepResult, error)
	RemovePrepItem(ctx context.Context, memberID, scenarioID string) (store.PrepResult, error)
	ReplacePrepItem(ctx context.Context, memberID, scenarioID string, exclude []string, purpose persona.Purpose) (store.PrepResult, error)
	SetPrepSchedule(ctx context.Context, memberID string, day *string) (store.PrepResult, error)
}

// ScenariosHandler serves /v1/scenarios and /v1/members/{id}/prep.
type ScenariosHandler struct {
	Store ScenarioStore
}

// Limits [제안값]: a question is one or two spoken sentences; C items carry
// their choices inline, so the bound is generous.
const (
	maxScenarioText = 300
	maxExclude      = 100
)

const (
	scenarioNotFound = "scenario.not_found"
	prepNotFound     = "scenario.prep_not_found"
)

type newScenarioRequest struct {
	AxisKey string `json:"axisKey"`
	Kind    string `json:"kind"`
	Text    string `json:"text"`
}

func (req newScenarioRequest) validate() (store.NewScenario, error) {
	in := store.NewScenario{AxisKey: strings.TrimSpace(req.AxisKey), Kind: strings.TrimSpace(req.Kind)}
	if in.AxisKey == "" {
		return in, fieldError("evidence.axis_required")
	}
	if in.Kind == "" {
		in.Kind = string(persona.KindPref)
	}
	if !store.ValidKind(in.Kind) {
		return in, fieldError("scenario.bad_kind")
	}
	var err error
	in.Text, err = text(lbl("label.question"), req.Text, 1, maxScenarioText)
	return in, err
}

// ListBank is GET /v1/scenarios[?axis=]: the question bank, off items included.
func (h *ScenariosHandler) ListBank(w http.ResponseWriter, r *http.Request) {
	list, err := h.Store.ListBank(r.Context(), strings.TrimSpace(r.URL.Query().Get("axis")))
	if err != nil {
		writeStoreError(w, r, err, scenarioNotFound)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"scenarios": list})
}

// AddBank is POST /v1/scenarios: 설정 › 질문 은행 › 직접 추가.
func (h *ScenariosHandler) AddBank(w http.ResponseWriter, r *http.Request) {
	var req newScenarioRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	in, err := req.validate()
	if err != nil {
		badRequest(w, r, err)
		return
	}
	sc, err := h.Store.AddBankScenario(r.Context(), in)
	if err != nil {
		writeStoreError(w, r, err, scenarioNotFound)
		return
	}
	writeJSON(w, http.StatusCreated, sc)
}

// SetEnabled is PATCH /v1/scenarios/{sid} {"enabled": bool}: 끄기·다시 켜기.
func (h *ScenariosHandler) SetEnabled(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Enabled *bool `json:"enabled"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.Enabled == nil {
		badRequest(w, r, fieldError("scenario.enabled_required"))
		return
	}
	sc, err := h.Store.SetScenarioEnabled(r.Context(), chi.URLParam(r, "sid"), *req.Enabled)
	if err != nil {
		writeStoreError(w, r, err, scenarioNotFound)
		return
	}
	writeJSON(w, http.StatusOK, sc)
}
