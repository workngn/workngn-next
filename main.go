// Workngn serves one local Git checkout and its ticket history on loopback.
package main

import (
	"context"
	"embed"
	"errors"
	"flag"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"time"
)

//go:embed web
var assets embed.FS

func main() {
	repo := flag.String("repo", "", "absolute path to the root of a Git checkout (required)")
	data := flag.String("data", "", "private data directory outside the checkout (default: user configuration directory per project)")
	listen := flag.String("listen", "127.0.0.1:8787", "IPv4 loopback address and port")
	flag.Parse()
	if err := serve(*repo, *data, *listen); err != nil {
		log.Fatal(err)
	}
}

func serve(repo, data, listen string) error {
	host, _, err := net.SplitHostPort(listen)
	if err != nil || host != "127.0.0.1" {
		return errors.New("-listen must use 127.0.0.1 and a port")
	}
	app, err := openApp(repo, data)
	if err != nil {
		return err
	}
	defer app.close()
	listener, err := net.Listen("tcp4", listen)
	if err != nil {
		return err
	}
	defer listener.Close()
	server := &http.Server{
		Handler:           app.handler(listener.Addr().String()),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      2 * time.Minute,
		IdleTimeout:       time.Minute,
		MaxHeaderBytes:    16 << 10,
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	done := make(chan error, 1)
	go func() {
		done <- server.Serve(listener)
	}()
	log.Printf("Workngn is ready at http://%s/", listener.Addr())
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		defer cancel()
		return server.Shutdown(shutdown)
	}
}

func (a *app) handler(authority string) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" || r.URL.Path == "/index.html" {
			page, err := assets.ReadFile("web/index.html")
			if err != nil {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Write(page)
			return
		}
		http.ServeFileFS(w, r, assets, "web"+r.URL.Path)
	})
	mux.HandleFunc("GET /api/state", a.state)
	mux.HandleFunc("POST /api/tickets", a.create)
	mux.HandleFunc("POST /api/tickets/{id}/run", a.run)
	mux.HandleFunc("POST /api/tickets/{id}/accept", a.accept)

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Cache-Control", "no-store")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cross-Origin-Resource-Policy", "same-origin")
		h.Set("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; base-uri 'none'; object-src 'none'; frame-ancestors 'none'; form-action 'self'")
		// A malicious hostname can resolve to loopback. Never infer the allowed
		// host or origin from the incoming request.
		if r.Host != authority || !sameOrigin(r, authority) {
			problem(w, http.StatusForbidden, "Open Workngn at its local address.")
			return
		}
		if strings.HasPrefix(r.URL.Path, "/api/") && !a.sameFolders() {
			problem(w, http.StatusConflict, "The checkout or data folder changed. Restart Workngn.")
			return
		}
		mux.ServeHTTP(w, r)
	})
}

func sameOrigin(r *http.Request, authority string) bool {
	if origins := r.Header.Values("Origin"); len(origins) != 0 {
		if len(origins) != 1 || origins[0] != "http://"+authority {
			return false
		}
	}
	if sites := r.Header.Values("Sec-Fetch-Site"); len(sites) != 0 {
		if len(sites) != 1 || (sites[0] != "same-origin" && !(sites[0] == "none" && r.Method == http.MethodGet)) {
			return false
		}
	}
	return true
}

func (a *app) state(w http.ResponseWriter, r *http.Request) {
	project, err := describe(r.Context(), a.repo)
	if err != nil {
		problem(w, http.StatusServiceUnavailable, "Cannot read the Git checkout. Check the repository and try again.")
		return
	}
	writeJSON(w, http.StatusOK, a.snapshot(project))
}

func problem(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}
