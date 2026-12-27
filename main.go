// Workngn serves a personal workspace or a Git checkout on loopback.
package main

import (
	"context"
	"embed"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/workngn/workngn-next/internal/providers"
)

//go:embed web
var assets embed.FS

func main() {
	if len(os.Args) == 2 && os.Args[1] == "-validate-personal-backup" {
		os.Exit(backupStatus(os.Stdin, io.Discard))
	}
	if len(os.Args) == 2 && os.Args[1] == "-check-personal-backup" {
		os.Exit(backupStatus(os.Stdin, os.Stdout))
	}
	limit := flag.Int("desktop-request-limit", 0, "maximum dispatched Codex requests for this desktop session (1 to 9999, 0 disables the limit)")
	gitCodex := flag.Bool("desktop-git-codex", false, "enable supervised source edits in the Mac Git window")
	handoff := flag.Bool("desktop-handoff", false, "allow native file handoffs in the desktop Git helper")
	jobs := flag.Int("local-jobs", 1, "maximum simultaneous built-in offline Git jobs (1 or 2)")
	repo := flag.String("repo", "", "optional absolute Git checkout path for code review")
	data := flag.String("data", "", "private data directory outside the checkout (default: user configuration directory per project)")
	listen := flag.String("listen", "127.0.0.1:8787", "IPv4 loopback address and port")
	binary := flag.String("codex-bin", "", "opt in with an absolute path to a trusted Codex executable")
	profile := flag.String("codex-home", "", "absolute path to a dedicated Workngn Codex profile")
	receipts := flag.Bool("receipts", false, "show a private terminal link for saved GitHub results without enabling Codex")
	signIn := flag.Bool("codex-login", false, "sign in with ChatGPT through the system browser, then exit")
	desktop := flag.Bool("desktop", false, "report the local workspace URL and stop when standard input closes")
	flag.Parse()
	if *desktop {
		if flag.NArg() != 0 {
			fmt.Println("unavailable")
			os.Exit(1)
		}
		// An empty checkout selection must not open the personal workspace.
		flag.Visit(func(f *flag.Flag) {
			if f.Name == "repo" && *repo == "" {
				fmt.Println("invalid-repo")
				os.Exit(1)
			}
		})
	}
	if err := start(*repo, *data, *listen, providers.Codex{Binary: *binary, Home: *profile}, *signIn, *receipts, *desktop, *jobs, *handoff, *gitCodex, *limit); err != nil {
		if *desktop {
			switch {
			case errors.Is(err, errMissingGit):
				fmt.Println("git-missing")
			case errors.Is(err, errInvalidRepo):
				fmt.Println("invalid-repo")
			case errors.Is(err, errDataBusy):
				fmt.Println("busy")
			case errors.Is(err, providers.ErrProfileBusy):
				fmt.Println("profile-busy")
			case errors.Is(err, errLoginRequired):
				fmt.Println("login-required")
			default:
				fmt.Println("unavailable")
			}
			os.Exit(1)
		}
		log.Fatal(err)
	}
}

func serve(repo, data, listen string) error {
	return start(repo, data, listen, providers.Codex{}, false, false, false, 1, false, false, 0)
}

func start(repo, data, listen string, cli providers.Codex, signIn, receipts, desktop bool, jobs int, handoff, gitCodex bool, limit int) error {
	if jobs < 1 || jobs > 2 || (repo == "" && jobs != 1) {
		return errors.New("use -local-jobs 1 or 2 with a Git checkout. Two jobs require -repo")
	}
	desktopGit := desktop && repo != ""
	if (handoff && !desktopGit) || (gitCodex && (!handoff || cli.Binary == "" || cli.Home == "")) {
		return errNativeUnavailable
	}
	if desktopGit && (listen != "127.0.0.1:0" || data != "" || signIn || receipts || !gitCodex && (cli.Binary != "" || cli.Home != "")) {
		return errNativeUnavailable
	}
	host, _, err := net.SplitHostPort(listen)
	if err != nil || host != "127.0.0.1" {
		return errors.New("-listen must use 127.0.0.1 and a port")
	}
	if repo == "" && receipts {
		return errors.New("GitHub receipts require -repo")
	}
	native := desktop && (signIn || cli.Binary != "" || cli.Home != "")
	if limit < 0 || limit > 9999 || (limit > 0 && !native) {
		return errors.New("use -desktop-request-limit from 1 to 9999 with a desktop Codex connection")
	}
	if native && (listen != "127.0.0.1:0" || !desktopGit && data == "" || cli.Binary == "" || cli.Home == "") {
		return errNativeUnavailable
	}
	var app *app
	if desktopGit {
		app, err = openCheckout(repo, "", true)
	} else {
		app, err = openApp(repo, data)
	}
	if err != nil {
		return err
	}
	defer app.close()
	app.receiptsOnly = receipts
	app.desktop = desktop
	app.codex.requests.Limit = limit
	app.localJobLimit = jobs
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	var owner [32]byte
	if gitCodex {
		keys, keyErr := desktopKeys(ctx, stop, os.Stdin, true)
		if keyErr != nil {
			return keyErr
		}
		app.handoffKey, owner = keys[0], keys[1]
		if err = desktopGitProfile(cli.Home); err != nil {
			return err
		}
	} else if native || handoff {
		owner, err = desktopOwner(ctx, stop, os.Stdin)
		if err != nil {
			return err
		}
	}
	if handoff && !gitCodex {
		app.handoffKey = owner
	}
	if signIn || cli.Binary != "" || cli.Home != "" {
		if receipts {
			return errors.New("use -receipts alone or start with Codex to see saved GitHub results")
		}
		if err := app.configure(cli); err != nil {
			return err
		}
		if native {
			lock, err := app.codex.cli.LockDesktop()
			if err != nil {
				return err
			}
			defer lock.Close()
			if err := app.connectDesktop(ctx, owner, signIn, desktopBrowser); err != nil {
				return err
			}
		} else if signIn {
			return login(ctx, app.codex.cli)
		}
	}
	listener, err := net.Listen("tcp4", listen)
	if err != nil {
		return err
	}
	defer listener.Close()
	if !native && app.codex.cli.Binary != "" {
		app.refresh(ctx)
	}
	if !desktop && (app.receiptsOnly || app.codex.cli.Binary != "") {
		if err := app.launchLink(listener.Addr().String()); err != nil {
			return err
		}
	}
	server := &http.Server{
		Handler:           app.handler(listener.Addr().String()),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      3 * time.Minute,
		IdleTimeout:       time.Minute,
		MaxHeaderBytes:    16 << 10,
	}

	if desktop {
		if ctx.Err() != nil {
			return errNativeUnavailable
		}
		server.BaseContext = func(net.Listener) context.Context { return ctx }
		// The desktop parent owns this pipe. Its disappearance must not leave
		// a detached local service holding the private data lock.
		if _, err := fmt.Printf("http://%s/\n", listener.Addr()); err != nil {
			return err
		}
		if handoff && desktopGit {
			app.startDraftControl(ctx, os.Stdout)
		}
		if !native && !handoff {
			go func() { _, _ = io.Copy(io.Discard, os.Stdin); stop() }()
		}
	}
	done := make(chan error, 1)
	go func() {
		done <- server.Serve(listener)
	}()
	log.Printf("Workngn is ready at http://%s/", listener.Addr())
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		app.stopRuns(native)
		shutdown, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		defer cancel()
		return server.Shutdown(shutdown)
	}
}

func (a *app) handler(authority string) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
		root := r.URL.Path == "/" || r.URL.Path == "/index.html"
		workspace := r.URL.Path == "/workspace/" || r.URL.Path == "/workspace/index.html"
		if root || workspace {
			path := "web/index.html"
			if workspace || a.repo == "" {
				path = "web/workspace/index.html"
			}
			page, err := assets.ReadFile(path)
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
	mux.HandleFunc("GET /api/workspace", a.workspaceState)
	mux.HandleFunc("POST /api/workspace/items/{id}/plan", a.createPlan)
	mux.HandleFunc("POST /api/workspace/items/{id}/checklist", a.checklist)
	mux.HandleFunc("POST /api/workspace/{kind}", a.workspaceChange)
	mux.HandleFunc("POST /api/workspace/{kind}/{id}", a.workspaceChange)
	if a.desktop && a.repo != "" && a.codex.cli.Binary == "" {
		mux.HandleFunc("POST /api/codex/check", http.NotFound)
	} else {
		mux.HandleFunc("POST /api/codex/check", a.checkCodex)
	}
	if a.desktop {
		mux.HandleFunc("POST /api/codex/unlock", http.NotFound)
	} else {
		mux.HandleFunc("POST /api/codex/unlock", a.unlock)
	}
	if a.repo == "" {
		mux.HandleFunc("POST /api/workspace/items/{id}/progress", a.shareProgress)
		mux.HandleFunc("POST /api/workspace/projects/{id}/sprints", a.projectSprints)
		mux.HandleFunc("POST /api/workspace/projects/{id}/views", a.projectViews)
		mux.HandleFunc("POST /api/workspace/channels/{id}/read", a.markChannelRead)
		mux.HandleFunc("POST /api/workspace/items/{id}/codex", a.personalTask)
		mux.HandleFunc("POST /api/workspace/items/{id}/handoff", a.personalHandoff)
	} else {
		if a.desktop && a.handoffKey != [32]byte{} {
			mux.HandleFunc("POST /api/desktop/import", a.importTicket)
			mux.HandleFunc("POST /api/tickets/{id}/handoff", a.fileHandoff)
			if a.codex.cli.Binary != "" {
				mux.HandleFunc("POST /api/tickets/{id}/edit", a.selectLinkedEdit)
				mux.HandleFunc("POST /api/tickets/{id}/share", a.shareLinkedEdit)
			}
		}
		mux.HandleFunc("POST /api/workspace/items/{id}/review", a.projectReview)
		mux.HandleFunc("POST /api/workspace/items/{id}/briefs", a.goalBriefs)
		mux.HandleFunc("POST /api/workspace/items/{id}/brief-review", a.goalReview)
		mux.HandleFunc("GET /api/state", a.state)
		mux.HandleFunc("POST /api/tickets", a.create)
		mux.HandleFunc("POST /api/tickets/{id}/preview", a.preview)
		mux.HandleFunc("POST /api/tickets/{id}/cancel", a.cancelRun)
		mux.HandleFunc("POST /api/tickets/{id}/run", a.run)
		mux.HandleFunc("POST /api/tickets/{id}/accept", a.accept)
		mux.HandleFunc("POST /api/tickets/{id}/revise", a.revise)
	}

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
		if a.desktop && a.repo != "" && len(r.Header.Values("X-Workngn-Owner")) > 0 && len(r.Header.Values("X-Workngn-Handoff")) > 0 {
			problem(w, 403, "Use a single Mac window action.")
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
	if a.repo == "" {
		a.workspaceState(w, r)
		return
	}
	project, err := describe(r.Context(), a.repo)
	if err != nil {
		problem(w, http.StatusServiceUnavailable, "Cannot read the Git checkout. Check the repository and try again.")
		return
	}
	writeJSON(w, http.StatusOK, a.snapshot(r.Context(), project, a.unlocked(r)))
}

func problem(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}
