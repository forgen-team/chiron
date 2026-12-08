package handlers

import (
	"context"
	"net/http"
	"strconv"
	"strings"

	"github.com/forgen-team/chiron/internal/store"
	"github.com/go-chi/chi/v5"
)

// PseudonymStore is the dictionary, exception list and send log (설정 › 가명 처리).
type PseudonymStore interface {
	ListPseudonyms(ctx context.Context) ([]store.PseudonymEntry, error)
	AddPseudonym(ctx context.Context, in store.NewPseudonym) (store.PseudonymEntry, error)
	DeletePseudonym(ctx context.Context, id string) error
	ListPseudonymExceptions(ctx context.Context) ([]store.PseudonymException, error)
	AddPseudonymException(ctx context.Context, word string) (store.PseudonymException, error)
	DeletePseudonymException(ctx context.Context, id string) error
	ListMaskedWords(ctx context.Context) ([]store.MaskedWord, error)
	DeleteMaskedWord(ctx context.Context, word string) error
	ListAICalls(ctx context.Context, limit int) ([]store.AICall, error)
	GetAICall(ctx context.Context, id string) (store.AICall, error)
}

// PseudonymsHandler serves /v1/pseudonyms, /v1/pseudonym-exceptions and /v1/ai-calls.
type PseudonymsHandler struct {
	Store PseudonymStore
}

// Limits [제안값].
const (
	maxSurfaceLen       = 60
	defaultAICallsLimit = 50
	maxAICallsLimit     = 200
)

type addPseudonymRequest struct {
	Kind     string  `json:"kind"`
	Surface  string  `json:"surface"`
	MemberID *string `json:"memberId"`
	Token    *string `json:"token"`
	Self     bool    `json:"self"`
}

type exceptionRequest struct {
	Word string `json:"word"`
}

func (h *PseudonymsHandler) List(w http.ResponseWriter, r *http.Request) {
	entries, err := h.Store.ListPseudonyms(r.Context())
	if err != nil {
		writeStoreError(w, r, err, "")
		return
	}
	exceptions, err := h.Store.ListPseudonymExceptions(r.Context())
	if err != nil {
		writeStoreError(w, r, err, "")
		return
	}
	masked, err := h.Store.ListMaskedWords(r.Context())
	if err != nil {
		writeStoreError(w, r, err, "")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"entries": entries, "exceptions": exceptions, "masked": masked})
}

// DismissMasked is POST /v1/pseudonyms/masked/dismiss {word}: takes a 가린 낱말 off
// the list without registering it (the word goes in the body, not the URL — it can be a real name).
func (h *PseudonymsHandler) DismissMasked(w http.ResponseWriter, r *http.Request) {
	var req exceptionRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	if err := h.Store.DeleteMaskedWord(r.Context(), req.Word); err != nil {
		writeStoreError(w, r, err, "pseudonym.masked_not_found")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *PseudonymsHandler) Add(w http.ResponseWriter, r *http.Request) {
	var req addPseudonymRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	surface, err := text(lbl("label.surface"), req.Surface, 2, maxSurfaceLen)
	if err != nil {
		badRequest(w, r, err)
		return
	}
	in := store.NewPseudonym{Kind: strings.TrimSpace(req.Kind), Surface: surface, MemberID: req.MemberID, Token: req.Token, Self: req.Self}
	if in.Kind == "" {
		in.Kind = "person"
	}
	if req.Self && (req.MemberID != nil || req.Token != nil || in.Kind != "person") {
		badRequest(w, r, fieldError("pseudonym.self_rules"))
		return
	}
	e, err := h.Store.AddPseudonym(r.Context(), in)
	if err != nil {
		writeStoreError(w, r, err, memberNotFound)
		return
	}
	writeJSON(w, http.StatusCreated, e)
}

func (h *PseudonymsHandler) Delete(w http.ResponseWriter, r *http.Request) {
	if err := h.Store.DeletePseudonym(r.Context(), chi.URLParam(r, "pid")); err != nil {
		writeStoreError(w, r, err, "pseudonym.entry_not_found")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *PseudonymsHandler) AddException(w http.ResponseWriter, r *http.Request) {
	var req exceptionRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	word, err := text(lbl("label.word"), req.Word, 1, maxSurfaceLen)
	if err != nil {
		badRequest(w, r, err)
		return
	}
	e, err := h.Store.AddPseudonymException(r.Context(), word)
	if err != nil {
		writeStoreError(w, r, err, "")
		return
	}
	writeJSON(w, http.StatusCreated, e)
}

func (h *PseudonymsHandler) DeleteException(w http.ResponseWriter, r *http.Request) {
	if err := h.Store.DeletePseudonymException(r.Context(), chi.URLParam(r, "xid")); err != nil {
		writeStoreError(w, r, err, "pseudonym.exception_not_found")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// AICalls is GET /v1/ai-calls?limit=: the send log, newest first (전송 기록).
func (h *PseudonymsHandler) AICalls(w http.ResponseWriter, r *http.Request) {
	limit := defaultAICallsLimit
	if v := r.URL.Query().Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > maxAICallsLimit {
			badRequest(w, r, fieldError("pseudonym.bad_limit"))
			return
		}
		limit = n
	}
	calls, err := h.Store.ListAICalls(r.Context(), limit)
	if err != nil {
		writeStoreError(w, r, err, "")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"calls": calls})
}

func (h *PseudonymsHandler) AICall(w http.ResponseWriter, r *http.Request) {
	c, err := h.Store.GetAICall(r.Context(), chi.URLParam(r, "cid"))
	if err != nil {
		writeStoreError(w, r, err, "pseudonym.send_not_found")
		return
	}
	writeJSON(w, http.StatusOK, c)
}
