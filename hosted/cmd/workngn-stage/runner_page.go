package main

import (
	"embed"
	"net/http"
)

//go:embed runners/index.html runners/style.css runners/app.js
var runnerAssets embed.FS

func runnerPage(host string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", "default-src 'none'; style-src 'self'; script-src 'self'; connect-src 'self'; base-uri 'none'; frame-ancestors 'none'; form-action 'none'")
		h.Set("Referrer-Policy", "same-origin")
		h.Set("Cache-Control", "no-store")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Cross-Origin-Resource-Policy", "same-origin")
		if r.TLS == nil || r.Host != host || r.Method != "GET" || r.URL.RequestURI() != r.URL.Path {
			w.WriteHeader(403)
			return
		}
		file := r.URL.Path[1:]
		switch file {
		case "runners/":
			file += "index.html"
			h.Set("Content-Type", "text/html; charset=utf-8")
		case "runners/app.js":
			h.Set("Content-Type", "text/javascript; charset=utf-8")
		case "runners/style.css":
			h.Set("Content-Type", "text/css; charset=utf-8")
		default:
			w.WriteHeader(404)
			return
		}
		data, err := runnerAssets.ReadFile(file)
		if err != nil {
			w.WriteHeader(500)
			return
		}
		w.Write(data)
	})
}
