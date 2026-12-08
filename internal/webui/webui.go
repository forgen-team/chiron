// Package webui serves the built frontend (web/ → internal/webui/dist,
// produced by `make web`) embedded into the binary.
package webui

import (
	"bytes"
	"embed"
	"io/fs"
	"net/http"
	"path"
	"strings"

	"github.com/forgen-team/chiron/internal/i18n"
)

//go:embed all:dist
var dist embed.FS

const placeholder = `<!doctype html><html lang="ko"><meta charset="utf-8"><title>chiron</title>
<body style="font-family:system-ui;padding:2rem">
<h1>프론트엔드가 포함되지 않은 빌드입니다</h1>
<p><code>make build</code> 로 다시 빌드해 주세요 (web/ 빌드 결과가 바이너리에 들어갑니다).</p></body></html>`

// Handler serves static assets and falls back to index.html for client-side
// routes (React Router's BrowserRouter: /members/3 opens the app). Hashed
// assets are cached; index.html is not. The router hands it every unmatched
// request, so an unknown API path (/v1/…) stays 404 instead of getting HTML.
func Handler() http.Handler {
	sub, err := fs.Sub(dist, "dist")
	if err != nil {
		panic(err)
	}
	return handler(sub)
}

func handler(sub fs.FS) http.Handler {
	files := http.FileServer(http.FS(sub))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.NotFound(w, r)
			return
		}
		name := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if name == "v1" || strings.HasPrefix(name, "v1/") {
			http.NotFound(w, r)
			return
		}
		if name != "" && name != "index.html" {
			if fi, err := fs.Stat(sub, name); err == nil && !fi.IsDir() {
				if strings.HasPrefix(name, "assets/") {
					w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
				}
				if path.Ext(name) == ".webmanifest" {
					w.Header().Set("Content-Type", "application/manifest+json")
				}
				files.ServeHTTP(w, r)
				return
			}
			if strings.HasPrefix(name, "assets/") || path.Ext(name) != "" {
				http.NotFound(w, r)
				return
			}
		}
		index, err := fs.ReadFile(sub, "index.html")
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		if err != nil {
			_, _ = w.Write([]byte(placeholder))
			return
		}
		_, _ = w.Write(withLang(index, i18n.Lang()))
	})
}

// htmlTag is the opening tag of web/index.html (and so of the built
// dist/index.html). withLang rewrites it; webui_test pins it in web/index.html.
const htmlTag = `<html lang="en">`

// withLang stamps the server language on the page before the first paint:
// <html lang="ko" data-server-lang="ko">. The web reads data-server-lang
// (i18n/core.ts guessLang) so a first visit does not paint in the browser
// language and then switch once /v1/status answers. The Witems app mode never
// serves this page (its host document has no data-server-lang), so it keeps
// guessing as before.
func withLang(index []byte, lang string) []byte {
	tag := `<html lang="` + lang + `" data-server-lang="` + lang + `">`
	return bytes.Replace(index, []byte(htmlTag), []byte(tag), 1)
}
