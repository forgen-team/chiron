package handlers

import (
	"net/http"

	"github.com/go-chi/chi/v5"
)

type retireRequest struct {
	Retired bool    `json:"retired"`
	Reason  *string `json:"reason"`
}

// SetRetired is PATCH /v1/members/{id}/hypotheses/{hid} {retired, reason}:
// 가설 은퇴(사유 필수)·되살리기 (R4). A retired hypothesis leaves confidence,
// scenarios and the persona; the axis cards list it folded.
func (h *EvidenceHandler) SetRetired(w http.ResponseWriter, r *http.Request) {
	var req retireRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	var reason *string
	if req.Retired {
		v, err := text(lbl("label.retire_reason"), deref(req.Reason), 1, maxReasonLen)
		if err != nil {
			badRequest(w, r, err)
			return
		}
		reason = &v
	}
	hyp, err := h.Store.SetHypothesisRetired(r.Context(), chi.URLParam(r, "id"), chi.URLParam(r, "hid"), req.Retired, reason)
	if err != nil {
		writeStoreError(w, r, err, "hypothesis.not_found")
		return
	}
	writeJSON(w, http.StatusOK, hyp)
}

// Principles is GET /v1/principles: when the principles text was
// confirmed (null = first run, show it once — R5).
func (h *MembersHandler) Principles(w http.ResponseWriter, r *http.Request) {
	at, err := h.Store.PrinciplesAck(r.Context())
	if err != nil {
		writeStoreError(w, r, err, memberNotFound)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ackAt": at})
}

// AckPrinciples is PUT /v1/principles: records the confirmation (the first
// time is kept, so 다시 보기 does not move it).
func (h *MembersHandler) AckPrinciples(w http.ResponseWriter, r *http.Request) {
	at, err := h.Store.AckPrinciples(r.Context())
	if err != nil {
		writeStoreError(w, r, err, memberNotFound)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ackAt": at})
}
