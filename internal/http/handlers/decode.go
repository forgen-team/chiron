package handlers

import (
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/forgen-team/chiron/internal/i18n"
	"github.com/forgen-team/chiron/internal/store"
)

// maxBodyBytes caps every JSON request body.
const maxBodyBytes = 64 << 10

// ErrorPayloadTooLarge is the code for a body over maxBodyBytes.
const ErrorPayloadTooLarge ErrorCode = "PAYLOAD_TOO_LARGE"

// decodeJSON reads one size-limited JSON object, rejecting unknown fields and
// trailing data. It writes the error response itself and reports success.
func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBodyBytes))
	dec.DisallowUnknownFields()
	err := dec.Decode(dst)
	trailing := err == nil && dec.Decode(&struct{}{}) != io.EOF
	if err == nil && !trailing {
		return true
	}
	var tooLarge *http.MaxBytesError
	switch {
	case trailing:
		writeError(w, r, http.StatusBadRequest, ErrorBadRequest, "request.body_one_object")
	case errors.As(err, &tooLarge):
		writeError(w, r, http.StatusRequestEntityTooLarge, ErrorPayloadTooLarge, "request.body_too_large", i18n.P("maxKB", maxBodyBytes>>10))
	case errors.Is(err, io.EOF):
		writeError(w, r, http.StatusBadRequest, ErrorBadRequest, "request.body_empty")
	default:
		writeError(w, r, http.StatusBadRequest, ErrorBadRequest, "request.body_unreadable", i18n.P("detail", err.Error()))
	}
	return false
}

// writeStoreError maps store errors: not found → 404 with the notFound key,
// InvalidError → 400, else 500 (logged).
func writeStoreError(w http.ResponseWriter, r *http.Request, err error, notFound string) {
	var inv *store.InvalidError
	switch {
	case errors.Is(err, store.ErrNotFound):
		writeError(w, r, http.StatusNotFound, ErrorNotFound, notFound)
	case errors.As(err, &inv):
		writeErrorMsg(w, r, http.StatusBadRequest, ErrorBadRequest, inv.Msg)
	default:
		log.Printf("%s %s: %v", r.Method, r.URL.Path, err)
		writeError(w, r, http.StatusInternalServerError, ErrorInternal, "request.store_failed")
	}
}

// fieldError is a validation failure shown to the user: a message key and its params.
func fieldError(key string, params ...i18n.Param) error { return i18n.E(key, params...) }

// lbl is a field label (a label.* key) for the validation helpers.
func lbl(key string) i18n.Msg { return i18n.M(key) }

// nthLbl is the label of the n-th item of a list ("task 2 title").
func nthLbl(key string, n int) i18n.Msg { return i18n.M(key, i18n.P("n", n)) }

// text trims s and checks its length in characters (min 0 = optional).
func text(field i18n.Msg, s string, minLen, maxLen int) (string, error) {
	s = strings.TrimSpace(s)
	n := utf8.RuneCountInString(s)
	if n < minLen {
		return "", fieldError("field.required", i18n.L("field", field))
	}
	if n > maxLen {
		return "", fieldError("field.too_long", i18n.L("field", field), i18n.P("max", maxLen))
	}
	return s, nil
}

// optionalText is text for an optional field: nil or blank → nil.
func optionalText(field i18n.Msg, s *string, maxLen int) (*string, error) {
	if s == nil {
		return nil, nil
	}
	v, err := text(field, *s, 0, maxLen)
	if err != nil || v == "" {
		return nil, err
	}
	return &v, nil
}

// parseDay accepts "2006-01-02" (midnight UTC), the stored layout or RFC 3339,
// and returns the stored layout.
func parseDay(field i18n.Msg, s string) (string, time.Time, error) {
	s = strings.TrimSpace(s)
	for _, layout := range []string{"2006-01-02", store.TimeLayout, time.RFC3339Nano} {
		if t, err := time.Parse(layout, s); err == nil {
			t = t.UTC()
			return t.Format(store.TimeLayout), t, nil
		}
	}
	return "", time.Time{}, fieldError("field.bad_date", i18n.L("field", field))
}

// badRequest answers 400 with the message of a validation error (*i18n.Error,
// as fieldError and the domain packages make them).
func badRequest(w http.ResponseWriter, r *http.Request, err error) {
	var e *i18n.Error
	if errors.As(err, &e) {
		writeErrorMsg(w, r, http.StatusBadRequest, ErrorBadRequest, e.Msg)
		return
	}
	writeError(w, r, http.StatusBadRequest, ErrorBadRequest, "request.invalid", i18n.P("detail", err.Error()))
}
