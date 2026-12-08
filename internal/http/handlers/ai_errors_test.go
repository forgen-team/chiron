package handlers

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/forgen-team/chiron/internal/llm"
)

// A failed model call answers 502 in plain words: the internal code
// (claude_error …) goes to the log only, never into the message (r4 B3-9).
func TestAICallFailedHidesInternalCode(t *testing.T) {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/v1/meetings/x/extract", nil)
	if !writeAIError(rec, req, &llm.LLMError{Code: "claude_error"}) {
		t.Fatal("not handled as a model error")
	}
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("status %d", rec.Code)
	}
	var body struct {
		Error struct {
			Code    string            `json:"code"`
			Message string            `json:"message"`
			Params  map[string]string `json:"params"`
		} `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(rec.Body.String(), "claude_error") {
		t.Errorf("internal code in the reply: %s", rec.Body.String())
	}
	if body.Error.Message == "" {
		t.Errorf("no message: %s", rec.Body.String())
	}
}
