package handlers

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/forgen-team/chiron/internal/claudecli"
)

// /v1/status carries the loopback address the server answered on, so the Slack
// setup guide shows the real port (6라운드 감사 X9), and nothing off loopback.
func TestStatusLocalURL(t *testing.T) {
	for _, tc := range []struct {
		addr net.Addr
		want string
	}{
		{&net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 4805}, "http://127.0.0.1:4805"},
		{&net.TCPAddr{IP: net.IPv4(10, 0, 0, 7), Port: 8080}, ""},
		{nil, ""},
	} {
		req := httptest.NewRequest(http.MethodGet, "/v1/status", nil)
		if tc.addr != nil {
			req = req.WithContext(context.WithValue(req.Context(), http.LocalAddrContextKey, tc.addr))
		}
		rec := httptest.NewRecorder()
		(&StatusHandler{}).Status(rec, req)
		var body struct {
			LocalURL *string `json:"localUrl"`
		}
		if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		got := ""
		if body.LocalURL != nil {
			got = *body.LocalURL
		}
		if got != tc.want {
			t.Errorf("%v: localUrl %q, want %q", tc.addr, got, tc.want)
		}
	}
}

type recheckSource struct{ rechecked int }

func (s *recheckSource) Status(context.Context) claudecli.Status { return claudecli.Status{} }
func (s *recheckSource) Recheck()                                { s.rechecked++ }

// r7 N7: ?recheck=1 makes the source forget its cache; a plain GET does not.
func TestStatusRecheck(t *testing.T) {
	src := &recheckSource{}
	h := &StatusHandler{Claude: src}
	for _, url := range []string{"/v1/status", "/v1/status?recheck=1"} {
		h.Status(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, url, nil))
	}
	if src.rechecked != 1 {
		t.Fatalf("rechecked %d times, want 1", src.rechecked)
	}
}
