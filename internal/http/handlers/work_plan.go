package handlers

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/forgen-team/chiron/internal/i18n"
	"github.com/forgen-team/chiron/internal/store"
	"github.com/forgen-team/chiron/internal/work"
	"github.com/go-chi/chi/v5"
)

// writeWorkError answers planner request problems with 400 and the rest as store errors.
func writeWorkError(w http.ResponseWriter, r *http.Request, err error, notFound string) {
	var e *i18n.Error
	if errors.Is(err, work.ErrInvalid) && errors.As(err, &e) {
		writeErrorMsg(w, r, http.StatusBadRequest, ErrorBadRequest, e.Msg)
		return
	}
	writeStoreError(w, r, err, notFound)
}

func (h *WorkHandler) ListInterruptions(w http.ResponseWriter, r *http.Request) {
	ins, err := h.Store.ListInterruptions(r.Context(), r.URL.Query().Get("member"), "")
	if err != nil {
		writeStoreError(w, r, err, memberNotFound)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"interruptions": ins})
}

func (h *WorkHandler) CreateInterruption(w http.ResponseWriter, r *http.Request) {
	var req interruptionRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	in, err := req.validate()
	if err != nil {
		badRequest(w, r, err)
		return
	}
	out, err := h.Store.CreateInterruption(r.Context(), in)
	if err != nil {
		writeStoreError(w, r, err, memberNotFound)
		return
	}
	writeJSON(w, http.StatusCreated, out)
}

func (h *WorkHandler) DeleteInterruption(w http.ResponseWriter, r *http.Request) {
	if err := h.Store.DeleteInterruption(r.Context(), chi.URLParam(r, "interruptionId")); err != nil {
		writeStoreError(w, r, err, "work.interruption_not_found")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// Availability is GET /v1/work/availability?from=2026-12-01&days=14.
func (h *WorkHandler) Availability(w http.ResponseWriter, r *http.Request) {
	from := time.Now()
	if s := r.URL.Query().Get("from"); s != "" {
		_, t, err := parseDay(lbl("label.start_date"), s)
		if err != nil {
			badRequest(w, r, err)
			return
		}
		from = t
	}
	days := 14 // [제안값] two weeks ahead by default
	if s := r.URL.Query().Get("days"); s != "" {
		n, err := strconv.Atoi(s)
		if err != nil {
			badRequest(w, r, fieldError("work.days_not_number"))
			return
		}
		days = n
	}
	out, err := h.Planner.Availability(r.Context(), from, days)
	if err != nil {
		writeWorkError(w, r, err, memberNotFound)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"members": out, "flowShareLimit": work.FlowShareLimit, "flowWindowDays": work.FlowWindowDays})
}

type simulateRequest struct {
	WorkItemID    string   `json:"workItemId"`
	Title         string   `json:"title"`
	TypeKey       string   `json:"typeKey"`
	EstimateHours float64  `json:"estimateHours"`
	Start         string   `json:"start"`
	StartOn       string   `json:"startOn"` // 이 일이 시작할 수 있는 첫날(없으면 start)
	Candidates    []string `json:"candidates"`
	Seed          *uint64  `json:"seed"`
	StateOff      []string `json:"stateOff"`
}

type fixRequest struct {
	simulateRequest
	AssigneeID string `json:"assigneeId"`
}

func (req simulateRequest) toWork() (work.Request, error) {
	out := work.Request{WorkItemID: strings.TrimSpace(req.WorkItemID), TypeKey: strings.TrimSpace(req.TypeKey),
		EstimateHours: req.EstimateHours, Candidates: req.Candidates, Seed: req.Seed, StateOff: req.StateOff}
	if out.WorkItemID == "" {
		title, err := text(lbl("label.work_title"), req.Title, 1, maxWorkTitleLen)
		if err != nil {
			return out, err
		}
		out.Title = title
		if _, err := hoursField(lbl("label.estimate_hours"), req.EstimateHours); err != nil {
			return out, err
		}
	}
	if req.Start != "" {
		_, t, err := parseDay(lbl("label.start_date"), req.Start)
		if err != nil {
			return out, err
		}
		out.Start = t
	}
	if req.StartOn != "" {
		_, t, err := parseDay(lbl("label.task_start_date"), req.StartOn)
		if err != nil {
			return out, err
		}
		out.StartOn = t
	}
	if req.Seed != nil && *req.Seed > work.MaxSeed {
		return out, fieldError("work.seed_too_large")
	}
	return out, nil
}

// Simulate is POST /v1/work/simulate: ranges only, nothing is stored.
func (h *WorkHandler) Simulate(w http.ResponseWriter, r *http.Request) {
	var req simulateRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	in, err := req.toWork()
	if err != nil {
		badRequest(w, r, err)
		return
	}
	plan, err := h.Planner.Simulate(r.Context(), in)
	if err != nil {
		writeWorkError(w, r, err, workItemNotFound)
		return
	}
	writeJSON(w, http.StatusOK, plan)
}

// Fix is POST /v1/work/fix: "결과 고정" — same body as simulate (with its
// seed) plus the member the user chose; stores the forecast.
func (h *WorkHandler) Fix(w http.ResponseWriter, r *http.Request) {
	var req fixRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	in, err := req.toWork()
	if err != nil {
		badRequest(w, r, err)
		return
	}
	out, err := h.Planner.Fix(r.Context(), in, strings.TrimSpace(req.AssigneeID))
	if err != nil {
		writeWorkError(w, r, err, workItemNotFound)
		return
	}
	writeJSON(w, http.StatusCreated, out)
}

// Check is GET /v1/work/check (D2 추정 점검).
func (h *WorkHandler) Check(w http.ResponseWriter, r *http.Request) {
	out, err := h.Planner.Check(r.Context())
	if err != nil {
		writeWorkError(w, r, err, workItemNotFound)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// Ratios is GET /v1/work/members/{id}/ratios — one member only, for 추정 확인.
func (h *WorkHandler) Ratios(w http.ResponseWriter, r *http.Request) {
	out, err := h.Planner.Ratios(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		writeWorkError(w, r, err, memberNotFound)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ratios": out})
}

type estimateReviewRequest struct {
	TypeKey        string   `json:"typeKey"`
	ShownRatio     float64  `json:"shownRatio"`
	MemberView     string   `json:"memberView"`
	CorrectedRatio *float64 `json:"correctedRatio"`
	ReviewedAt     string   `json:"reviewedAt"`
}

func ratioField(field i18n.Msg, v float64) error {
	if !(v >= minRatio) || v > maxRatio {
		return fieldError("field.ratio_range", i18n.L("field", field))
	}
	return nil
}

func (req estimateReviewRequest) validate(memberID string) (store.EstimateReview, error) {
	out := store.EstimateReview{MemberID: memberID, TypeKey: strings.TrimSpace(req.TypeKey), ShownRatio: req.ShownRatio,
		CorrectedRatio: req.CorrectedRatio, ReviewedAt: time.Now().UTC().Format(store.TimeLayout)}
	if err := ratioField(lbl("label.shown_ratio"), req.ShownRatio); err != nil {
		return out, err
	}
	if req.CorrectedRatio != nil {
		if err := ratioField(lbl("label.corrected_ratio"), *req.CorrectedRatio); err != nil {
			return out, err
		}
	}
	view, err := text(lbl("label.member_view"), req.MemberView, 1, maxMemberViewLen)
	if err != nil {
		return out, err
	}
	out.MemberView = view
	if req.ReviewedAt != "" {
		if out.ReviewedAt, _, err = parseDay(lbl("label.reviewed_on"), req.ReviewedAt); err != nil {
			return out, err
		}
	}
	return out, nil
}

func (h *WorkHandler) ListReviews(w http.ResponseWriter, r *http.Request) {
	out, err := h.Store.ListEstimateReviews(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		writeStoreError(w, r, err, memberNotFound)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"reviews": out})
}

func (h *WorkHandler) CreateReview(w http.ResponseWriter, r *http.Request) {
	var req estimateReviewRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	in, err := req.validate(chi.URLParam(r, "id"))
	if err != nil {
		badRequest(w, r, err)
		return
	}
	out, err := h.Store.CreateEstimateReview(r.Context(), in)
	if err != nil {
		writeStoreError(w, r, err, memberNotFound)
		return
	}
	writeJSON(w, http.StatusCreated, out)
}
