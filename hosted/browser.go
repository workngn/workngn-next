package hosteddb

import (
	"embed"
	"io"
	"net/http"
)

//go:embed team/index.html team/style.css team/app.js
var teamAssets embed.FS

// TeamBrowser serves the same-origin staging client at /team/. Mount the
// corresponding API separately at /api/. identityModule is trusted operator
// JavaScript exporting a default async function for a fresh sign-in proof.
// Pass an empty string to keep sign-in disabled. Never embed credentials.
func TeamBrowser(host, identityModule string) http.Handler {
	if identityModule == "" {
		identityModule = "export default null;"
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		headers := w.Header()
		headers.Set("Cache-Control", "no-store")
		headers.Set("Referrer-Policy", "same-origin")
		headers.Set("X-Content-Type-Options", "nosniff")
		headers.Set("Cross-Origin-Resource-Policy", "same-origin")
		headers.Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self'; connect-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'")
		if host == "" || r.Host != host || r.TLS == nil || r.Method != http.MethodGet || r.URL.RawQuery != "" || r.URL.ForceQuery || r.URL.Path != r.URL.EscapedPath() {
			http.NotFound(w, r)
			return
		}
		path := r.URL.Path
		switch path {
		case "/team/":
			path += "index.html"
			headers.Set("Content-Type", "text/html; charset=utf-8")
		case "/team/app.js", "/team/identity.js":
			headers.Set("Content-Type", "text/javascript; charset=utf-8")
		case "/team/style.css":
			headers.Set("Content-Type", "text/css; charset=utf-8")
		default:
			http.NotFound(w, r)
			return
		}
		if path == "/team/identity.js" {
			io.WriteString(w, identityModule)
			return
		}
		data, err := teamAssets.ReadFile(path[1:])
		if err != nil {
			http.NotFound(w, r)
			return
		}
		w.Write(data)
	})
}
