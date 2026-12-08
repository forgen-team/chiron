package handlers

import (
	"context"
	"log"
	"net/http"
	"strings"

	"github.com/forgen-team/chiron/internal/store"
	"github.com/forgen-team/chiron/internal/work"
	"github.com/go-chi/chi/v5"
)

// WorkStore is the part of the store the work API needs (S5-1, S5-3).
type WorkStore interface {
	work.Store
	CreateWorkType(ctx context.Context, label string) (store.WorkType, error)
	UpdateWorkType(ctx context.Context, key string, label *string, archived *bool) (store.WorkType, error)
	GetWorkItem(ctx context.Context, id string) (store.WorkItem, error)
	CreateWorkItem(ctx context.Context, in store.NewWorkItem) (store.WorkItem, error)
	UpdateWorkItem(ctx context.Context, id string, p store.WorkItemPatch) (before, after store.WorkItem, err error)
	DeleteWorkItem(ctx context.Context, id string) (store.WorkItemRestore, error)
	RestoreWorkItem(ctx context.Context, r store.WorkItemRestore) (store.WorkItem, error)
	CreateInterruption(ctx context.Context, in store.NewInterruption) (store.Interruption, error)
	DeleteInterruption(ctx context.Context, id string) error
	CreateEstimateReview(ctx context.Context, in store.EstimateReview) (store.EstimateReview, error)
	AddHoliday(ctx context.Context, h store.Holiday) ([]store.Holiday, error)
	DeleteHoliday(ctx context.Context, date string) ([]store.Holiday, error)
}

// WorkHandler serves /v1/work: work types, work items, interruptions,
// availability, allocation simulation, estimate reviews and the D2 check.
type WorkHandler struct {
	Store   WorkStore
	Planner *work.Planner
}

const (
	workItemNotFound = "work.item_not_found"
	workTypeNotFound = "work.type_not_found"
)

// Limits [제안값].
const (
	maxTypeLabelLen    = 40
	maxWorkTitleLen    = 120
	maxWorkHours       = 1000 // focus hours for one item; beyond this, split the work
	maxNoteLen         = 200
	maxMemberViewLen   = 500
	minRatio, maxRatio = 0.1, 10.0
)

type workTypeRequest struct {
	Label    *string `json:"label"`
	Archived *bool   `json:"archived"`
}

func (h *WorkHandler) ListTypes(w http.ResponseWriter, r *http.Request) {
	types, err := h.Store.ListWorkTypes(r.Context(), r.URL.Query().Get("archived") == "1")
	if err != nil {
		writeStoreError(w, r, err, workTypeNotFound)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"types": types})
}

func (h *WorkHandler) CreateType(w http.ResponseWriter, r *http.Request) {
	var req workTypeRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	label := ""
	if req.Label != nil {
		label = *req.Label
	}
	label, err := text(lbl("label.work_type_name"), label, 1, maxTypeLabelLen)
	if err != nil {
		badRequest(w, r, err)
		return
	}
	t, err := h.Store.CreateWorkType(r.Context(), label)
	if err != nil {
		writeStoreError(w, r, err, workTypeNotFound)
		return
	}
	writeJSON(w, http.StatusCreated, t)
}

func (h *WorkHandler) UpdateType(w http.ResponseWriter, r *http.Request) {
	var req workTypeRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.Label != nil {
		label, err := text(lbl("label.work_type_name"), *req.Label, 1, maxTypeLabelLen)
		if err != nil {
			badRequest(w, r, err)
			return
		}
		req.Label = &label
	}
	t, err := h.Store.UpdateWorkType(r.Context(), chi.URLParam(r, "key"), req.Label, req.Archived)
	if err != nil {
		writeStoreError(w, r, err, workTypeNotFound)
		return
	}
	writeJSON(w, http.StatusOK, t)
}

// ListItems is GET /v1/work/items?member=&status=planned,in_progress.
func (h *WorkHandler) ListItems(w http.ResponseWriter, r *http.Request) {
	f := store.WorkItemFilter{MemberID: r.URL.Query().Get("member")}
	if s := r.URL.Query().Get("status"); s != "" {
		f.Statuses = strings.Split(s, ",")
	}
	items, err := h.Store.ListWorkItems(r.Context(), f)
	if err != nil {
		writeStoreError(w, r, err, workItemNotFound)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (h *WorkHandler) CreateItem(w http.ResponseWriter, r *http.Request) {
	var req workItemRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	in, err := req.create()
	if err != nil {
		badRequest(w, r, err)
		return
	}
	item, err := h.Store.CreateWorkItem(r.Context(), in)
	if err != nil {
		writeStoreError(w, r, err, memberNotFound)
		return
	}
	h.snapshotIfStarted(r, store.WorkItem{}, item)
	writeJSON(w, http.StatusCreated, item)
}

func (h *WorkHandler) UpdateItem(w http.ResponseWriter, r *http.Request) {
	var req workItemRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	p, err := req.patch()
	if err != nil {
		badRequest(w, r, err)
		return
	}
	before, after, err := h.Store.UpdateWorkItem(r.Context(), chi.URLParam(r, "itemId"), p)
	if err != nil {
		writeStoreError(w, r, err, workItemNotFound)
		return
	}
	h.snapshotIfStarted(r, before, after)
	writeJSON(w, http.StatusOK, after)
}

// snapshotIfStarted fixes a forecast the moment work goes in progress (5
// D2). The item itself is already saved, so a failure here is logged rather
// than failing the request; the D2 check simply has one item fewer.
func (h *WorkHandler) snapshotIfStarted(r *http.Request, before, after store.WorkItem) {
	if after.Status != store.WorkInProgress || before.Status == store.WorkInProgress || h.Planner == nil {
		return
	}
	if _, err := h.Planner.SnapshotOnStart(r.Context(), after); err != nil {
		log.Printf("forecast snapshot for %s: %v", after.ID, err)
	}
}

// DeleteItem is DELETE /v1/work/items/{id}: the record and its fixed forecasts
// go at once; the body carries what POST /v1/work/items/restore needs to put
// them back (되돌리기). The server keeps nothing of the deleted record.
func (h *WorkHandler) DeleteItem(w http.ResponseWriter, r *http.Request) {
	snap, err := h.Store.DeleteWorkItem(r.Context(), chi.URLParam(r, "itemId"))
	if err != nil {
		writeStoreError(w, r, err, workItemNotFound)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"restore": snap})
}

// RestoreItem is POST /v1/work/items/restore: undo of DeleteItem.
func (h *WorkHandler) RestoreItem(w http.ResponseWriter, r *http.Request) {
	var snap store.WorkItemRestore
	if !decodeJSON(w, r, &snap) {
		return
	}
	if err := validRestore(snap.Item); err != nil {
		badRequest(w, r, err)
		return
	}
	item, err := h.Store.RestoreWorkItem(r.Context(), snap)
	if err != nil {
		writeStoreError(w, r, err, memberNotFound)
		return
	}
	writeJSON(w, http.StatusCreated, item)
}

// ListForecasts is GET /v1/work/forecasts?item= (fixed snapshots, oldest first).
func (h *WorkHandler) ListForecasts(w http.ResponseWriter, r *http.Request) {
	fs, err := h.Store.ListForecasts(r.Context(), r.URL.Query().Get("item"))
	if err != nil {
		writeStoreError(w, r, err, workItemNotFound)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"forecasts": fs})
}
