package handlers

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"time"

	"github.com/forgen-team/chiron/internal/store"
)

// DataStore is the part of the store 설정 › 데이터 needs (design).
type DataStore interface {
	ExportAll(ctx context.Context) (store.Export, error)
	ExportMember(ctx context.Context, memberID string) (store.Export, error)
	ExportMarkdown(ctx context.Context, memberID string) (string, error)
	GetRetention(ctx context.Context) (store.Retention, error)
	SetRawNotePolicy(ctx context.Context, policy string) (store.Retention, error)
	ResetAll(ctx context.Context, migrations fs.FS) error
}

// DataHandler serves export, retention and 전체 삭제.
type DataHandler struct {
	Store      DataStore
	Migrations fs.FS
	Now        func() time.Time
}

// ResetConfirm must be sent to 전체 삭제, so a stray request cannot wipe the data.
// It is a fixed token, the same in every language: the word the person types
// ("delete everything" / "전체 삭제") is checked by the screen, in its language.
const ResetConfirm = "RESET_ALL"

// ResetConfirmLegacy is what screens before the web dictionary (A3-0) sent.
// Accepted for one release so an open old tab still works; remove it in the
// release after A3 (with the line in Reset and TestResetConfirm's legacy case).
const ResetConfirmLegacy = "전체 삭제"

// Export is GET /v1/export?format=json|md&member={id}: a file download
// (Content-Disposition attachment) carrying the O3 warning inside.
func (h *DataHandler) Export(w http.ResponseWriter, r *http.Request) {
	format, member := r.URL.Query().Get("format"), r.URL.Query().Get("member")
	var body []byte
	var err error
	switch format {
	case "", "json":
		format = "json"
		body, err = h.exportJSON(r.Context(), member)
	case "md":
		var text string
		text, err = h.Store.ExportMarkdown(r.Context(), member)
		body = []byte(text)
	default:
		badRequest(w, r, fieldError("data.bad_format"))
		return
	}
	if err != nil {
		writeStoreError(w, r, err, memberNotFound)
		return
	}
	name := "chiron-" + h.now().UTC().Format("20060102")
	if member != "" {
		name += "-" + member
	}
	contentType := map[string]string{"json": "application/json; charset=utf-8", "md": "text/markdown; charset=utf-8"}[format]
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s.%s"`, name, format))
	w.Header().Set("Cache-Control", "no-store")
	if _, err := w.Write(body); err != nil {
		log.Printf("export write: %v", err)
	}
}

func (h *DataHandler) exportJSON(ctx context.Context, member string) ([]byte, error) {
	var ex store.Export
	var err error
	if member == "" {
		ex, err = h.Store.ExportAll(ctx)
	} else {
		ex, err = h.Store.ExportMember(ctx, member)
	}
	if err != nil {
		return nil, err
	}
	return json.MarshalIndent(ex, "", "  ")
}

func (h *DataHandler) now() time.Time {
	if h.Now != nil {
		return h.Now()
	}
	return time.Now()
}

// Retention is GET /v1/data/retention.
func (h *DataHandler) Retention(w http.ResponseWriter, r *http.Request) {
	ret, err := h.Store.GetRetention(r.Context())
	if err != nil {
		writeStoreError(w, r, err, memberNotFound)
		return
	}
	writeJSON(w, http.StatusOK, ret)
}

type retentionRequest struct {
	RawNote string `json:"rawNote"`
}

// SetRetention is PATCH /v1/data/retention (O5: keep | purge_90d).
func (h *DataHandler) SetRetention(w http.ResponseWriter, r *http.Request) {
	var req retentionRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	ret, err := h.Store.SetRawNotePolicy(r.Context(), req.RawNote)
	if err != nil {
		writeStoreError(w, r, err, memberNotFound)
		return
	}
	writeJSON(w, http.StatusOK, ret)
}

type resetRequest struct {
	Confirm string `json:"confirm"`
}

// Reset is POST /v1/data/reset: 전체 삭제, only with {"confirm": "RESET_ALL"}
// (or, for one release, the old {"confirm": "전체 삭제"}).
func (h *DataHandler) Reset(w http.ResponseWriter, r *http.Request) {
	var req resetRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.Confirm != ResetConfirm && req.Confirm != ResetConfirmLegacy {
		badRequest(w, r, fieldError("data.reset_unconfirmed"))
		return
	}
	if err := h.Store.ResetAll(r.Context(), h.Migrations); err != nil {
		writeStoreError(w, r, err, memberNotFound)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
