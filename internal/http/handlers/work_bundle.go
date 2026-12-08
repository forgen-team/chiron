package handlers

import (
	"net/http"
	"strings"

	"github.com/forgen-team/chiron/internal/store"
	"github.com/forgen-team/chiron/internal/work"
	"github.com/go-chi/chi/v5"
)

// bundleRequest is POST /v1/work/bundle/simulate: tasks and up to three
// options (options[o][i] = member for task i).
type bundleRequest struct {
	Tasks    []work.BundleTask `json:"tasks"`
	Options  [][]string        `json:"options"`
	Start    string            `json:"start"`
	Seed     *uint64           `json:"seed"`
	StateOff []string          `json:"stateOff"`
}

type bundleFixRequest struct {
	bundleRequest
	Option string `json:"option"` // "A" | "B" | "C"
}

func (req bundleRequest) toWork() (work.BundleRequest, error) {
	out := work.BundleRequest{Options: req.Options, Seed: req.Seed, StateOff: req.StateOff}
	for i, t := range req.Tasks {
		startOn, err := taskStartOn(i, t.StartOn)
		if err != nil {
			return out, err
		}
		if id := strings.TrimSpace(t.WorkItemID); id != "" {
			out.Tasks = append(out.Tasks, work.BundleTask{WorkItemID: id, StartOn: startOn}) // 제목·종류·추정은 기록값(서버가 읽음)
			continue
		}
		title, err := text(nthLbl("label.task_n_title", i+1), t.Title, 1, maxWorkTitleLen)
		if err != nil {
			return out, err
		}
		if _, err := hoursField(nthLbl("label.task_n_estimate", i+1), t.EstimateHours); err != nil {
			return out, err
		}
		out.Tasks = append(out.Tasks, work.BundleTask{Title: title, TypeKey: strings.TrimSpace(t.TypeKey), EstimateHours: t.EstimateHours, StartOn: startOn})
	}
	if req.Start != "" {
		_, t, err := parseDay(lbl("label.start_date"), req.Start)
		if err != nil {
			return out, err
		}
		out.Start = t
	}
	if req.Seed != nil && *req.Seed > work.MaxSeed {
		return out, fieldError("work.seed_too_large")
	}
	return out, nil
}

// taskStartOn checks a task's own start date ("" = the bundle's start).
func taskStartOn(i int, s string) (string, error) {
	if strings.TrimSpace(s) == "" {
		return "", nil
	}
	_, t, err := parseDay(nthLbl("label.task_n_start", i+1), s)
	if err != nil {
		return "", err
	}
	return t.Format(work.DayLayout), nil
}

// SimulateBundle is POST /v1/work/bundle/simulate: options side by side, nothing stored.
func (h *WorkHandler) SimulateBundle(w http.ResponseWriter, r *http.Request) {
	var req bundleRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	in, err := req.toWork()
	if err != nil {
		badRequest(w, r, err)
		return
	}
	plan, err := h.Planner.SimulateBundle(r.Context(), in)
	if err != nil {
		writeWorkError(w, r, err, memberNotFound)
		return
	}
	writeJSON(w, http.StatusOK, plan)
}

// FixBundle is POST /v1/work/bundle/fix: the same body (with its seed) plus
// the option the user chose; the server reruns and stores that option.
func (h *WorkHandler) FixBundle(w http.ResponseWriter, r *http.Request) {
	var req bundleFixRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	in, err := req.toWork()
	if err != nil {
		badRequest(w, r, err)
		return
	}
	out, err := h.Planner.FixBundle(r.Context(), in, strings.TrimSpace(req.Option))
	if err != nil {
		writeWorkError(w, r, err, memberNotFound)
		return
	}
	writeJSON(w, http.StatusCreated, out)
}

const holidayNotFound = "work.holiday_not_found"

// ListHolidays is GET /v1/work/holidays.
func (h *WorkHandler) ListHolidays(w http.ResponseWriter, r *http.Request) {
	out, err := h.Store.Holidays(r.Context())
	if err != nil {
		writeStoreError(w, r, err, holidayNotFound)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"holidays": out})
}

// AddHoliday is POST /v1/work/holidays {date, name}.
func (h *WorkHandler) AddHoliday(w http.ResponseWriter, r *http.Request) {
	var req store.Holiday
	if !decodeJSON(w, r, &req) {
		return
	}
	_, day, err := parseDay(lbl("label.date"), req.Date)
	if err != nil {
		badRequest(w, r, err)
		return
	}
	out, err := h.Store.AddHoliday(r.Context(), store.Holiday{Date: day.Format(work.DayLayout), Name: req.Name})
	if err != nil {
		writeStoreError(w, r, err, holidayNotFound)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"holidays": out})
}

// DeleteHoliday is DELETE /v1/work/holidays/{date}.
func (h *WorkHandler) DeleteHoliday(w http.ResponseWriter, r *http.Request) {
	if _, err := h.Store.DeleteHoliday(r.Context(), chi.URLParam(r, "date")); err != nil {
		writeStoreError(w, r, err, holidayNotFound)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
