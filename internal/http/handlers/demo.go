package handlers

import (
	"net/http"
	"strings"
)

// ErrorDemoMode: 예시 모드(chiron --demo)에서 막은 요청 — 슬랙·GitHub·캘린더 수집.
const ErrorDemoMode ErrorCode = "DEMO_MODE"

// DemoGuard keeps the 예시 모드 from collecting anything: the Mac collector's
// upload API (/v1/collect/*) is closed, and nothing under /v1/slack and /v1/cx
// may change (가져오기·연결 토큰·설정). Reads stay open so those screens still draw.
func DemoGuard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if demoBlocked(r.Method, r.URL.Path) {
			writeError(w, r, http.StatusForbidden, ErrorDemoMode, "demo.no_import")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func demoBlocked(method, path string) bool {
	if path == "/v1/collect" || strings.HasPrefix(path, "/v1/collect/") {
		return true
	}
	if method == http.MethodGet || method == http.MethodHead {
		return false
	}
	return path == "/v1/slack" || strings.HasPrefix(path, "/v1/slack/") || path == "/v1/cx" || strings.HasPrefix(path, "/v1/cx/")
}
