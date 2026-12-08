// Package handlers holds the /v1 API handlers.
package handlers

import (
	"encoding/json"
	"net/http"

	"github.com/forgen-team/chiron/internal/i18n"
	"github.com/go-chi/chi/v5/middleware"
)

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

// ErrorCode is the stable code in the error envelope (code, key, message, params).
type ErrorCode string

const (
	ErrorBadRequest ErrorCode = "BAD_REQUEST"
	ErrorNotFound   ErrorCode = "NOT_FOUND"
	ErrorConflict   ErrorCode = "CONFLICT"
	ErrorInternal   ErrorCode = "INTERNAL_ERROR"
)

type errorEnvelope struct {
	Error errorPayload `json:"error"`
}

// errorPayload: code is the stable class the web reads (BAD_REQUEST…), key the
// stable message key (docs/API-ERRORS.md) with its params, and message the
// key's text in the server language (i18n.Lang(), CHIRON_LANG).
type errorPayload struct {
	Code      ErrorCode         `json:"code"`
	Key       string            `json:"key"`
	Message   string            `json:"message"`
	Params    map[string]string `json:"params,omitempty"`
	RequestID string            `json:"requestId"`
}

func newErrorPayload(r *http.Request, code ErrorCode, m i18n.Msg) errorPayload {
	requestID, _ := r.Context().Value(middleware.RequestIDKey).(string)
	return errorPayload{Code: code, Key: m.Key, Message: m.Text(), Params: m.ParamMap(), RequestID: requestID}
}

// writeError writes the error envelope for a message key and its params.
func writeError(w http.ResponseWriter, r *http.Request, status int, code ErrorCode, key string, params ...i18n.Param) {
	writeErrorMsg(w, r, status, code, i18n.M(key, params...))
}

func writeErrorMsg(w http.ResponseWriter, r *http.Request, status int, code ErrorCode, m i18n.Msg) {
	writeJSON(w, status, errorEnvelope{Error: newErrorPayload(r, code, m)})
}
