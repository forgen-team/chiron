package webui

import (
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"testing/fstest"
)

// Screen paths (BrowserRouter) get index.html; assets, files and the API do not.
func TestSPAFallback(t *testing.T) {
	h := handler(fstest.MapFS{
		"index.html":             {Data: []byte("<html>app")},
		"assets/app-AB12cd34.js": {Data: []byte("js")},
	})
	get := func(p string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, p, nil))
		return rec
	}
	for _, p := range []string{"/", "/members", "/members/01M/prep", "/settings/slack"} {
		if rec := get(p); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "app") {
			t.Fatalf("%s: %d %q, want index.html", p, rec.Code, rec.Body.String())
		}
	}
	if rec := get("/assets/app-AB12cd34.js"); rec.Code != http.StatusOK || rec.Body.String() != "js" {
		t.Fatalf("asset: %d %q", rec.Code, rec.Body.String())
	}
	for _, p := range []string{"/assets/missing.js", "/missing.png", "/v1", "/v1/nope"} {
		if rec := get(p); rec.Code != http.StatusNotFound {
			t.Fatalf("%s: %d, want 404", p, rec.Code)
		}
	}
}

// The page carries the server language before the first paint (oss-r7 M3):
// a Korean browser on an English server must not paint Korean first.
func TestIndexCarriesServerLang(t *testing.T) {
	h := handler(fstest.MapFS{"index.html": {Data: []byte(`<!doctype html><html lang="en"><head></head><body>app</body></html>`)}})
	for _, lang := range []string{"en", "ko"} {
		t.Setenv("CHIRON_LANG", lang)
		for _, p := range []string{"/", "/members/01M"} {
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, p, nil))
			want := `<html lang="` + lang + `" data-server-lang="` + lang + `">`
			if body := rec.Body.String(); !strings.Contains(body, want) || strings.Count(body, "<html") != 1 {
				t.Fatalf("%s %s: %q, want %s", lang, p, body, want)
			}
		}
	}
}

// withLang rewrites the exact opening tag of web/index.html; if that file
// changes its <html> tag the stamp would silently stop, so pin it here.
func TestWebIndexHTMLTag(t *testing.T) {
	src, err := os.ReadFile("../../web/index.html")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(src), htmlTag) {
		t.Fatalf("web/index.html has no %s — update htmlTag in webui.go", htmlTag)
	}
}
