package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"caddy-proxy-ui/internal/api"
	"caddy-proxy-ui/internal/caddyclient"
	"caddy-proxy-ui/internal/caddyconfig"
	"caddy-proxy-ui/internal/service"
	"caddy-proxy-ui/internal/store"
	"caddy-proxy-ui/internal/webui"
)

func runServe() {
	dbPath := envOr("DB_PATH", "./data/caddy-ui.db")
	// Defaults assume the primary deployment: caddy-ui and Caddy as two plain
	// processes on the same host (see contrib/systemd/caddy-ui.service), so
	// the admin API only ever needs loopback — never 0.0.0.0. Docker Compose
	// overrides both of these explicitly since it needs the cross-container
	// hop instead.
	caddyAdminURL := envOr("CADDY_ADMIN_URL", "http://localhost:2019")
	// Re-asserted on every pushed config — see the comment on
	// caddyconfig.Admin for why that's necessary regardless of deployment.
	caddyAdminListen := envOr("CADDY_ADMIN_LISTEN", "127.0.0.1:2019")
	listenAddr := envOr("LISTEN_ADDR", ":8080")
	cookieSecure := envOr("COOKIE_SECURE", "false") == "true"
	accessLogPath := envOr("ACCESS_LOG_PATH", "./data/access.log")
	// Total disk the access log may occupy, across the live file and its
	// rotations. Bounded by default: the target is a small VPS, where Caddy's
	// own multi-gigabyte ceiling is not a sensible answer.
	accessLogMaxMB := envIntOr("ACCESS_LOG_MAX_MB", 50)
	// Public ports Caddy listens on. Change HTTPS_PORT when something else
	// (3x-ui/xray, say) already owns 443; HTTP stays on 80 for ACME HTTP-01.
	ports := caddyconfig.Ports{
		HTTP:  envIntOr("HTTP_PORT", caddyconfig.DefaultPorts.HTTP),
		HTTPS: envIntOr("HTTPS_PORT", caddyconfig.DefaultPorts.HTTPS),
	}
	// Native/systemd default (apt/dnf's Caddy package sets no XDG_DATA_HOME,
	// so certmagic falls back to this path); Docker Compose overrides it to
	// the read-only-mounted caddy_data volume's path instead.
	certStoragePath := envOr("CADDY_STORAGE_PATH", "/var/lib/caddy/.local/share/caddy")

	st, err := store.Open(dbPath)
	if err != nil {
		log.Fatalf("open store: %v", err)
	}
	defer st.Close()

	// Access logging is optional, so a directory we can't create must not be
	// fatal: carry on with traffic features switched off. Taking the whole
	// proxy manager down over an optional page is the wrong trade — and it
	// is exactly what happened to upgrades whose unit file predated
	// ACCESS_LOG_PATH, where this fell back to a relative path that
	// DynamicUser cannot write.
	if accessLogPath != "" {
		if err := os.MkdirAll(filepath.Dir(accessLogPath), 0o755); err != nil {
			log.Printf("access logging disabled (%s is not writable: %v)", filepath.Dir(accessLogPath), err)
			accessLogPath = ""
		}
	}

	caddy := caddyclient.New(caddyAdminURL)
	proxy := service.New(st, caddy, caddyAdminListen,
		caddyconfig.AccessLog{Path: accessLogPath, MaxMB: accessLogMaxMB},
		ports, certStoragePath)
	auth := service.NewAuthService(st)

	// Best-effort initial push so a caddy-ui restart re-applies existing
	// hosts to Caddy even if Caddy started with an empty bootstrap config.
	if result := proxy.Sync(context.Background()); !result.Synced {
		log.Printf("initial sync to caddy failed (retrying every %s, or via /api/sync or the next mutation): %s", service.ResyncEvery, result.Error)
	}

	// And keep pushing it: a Caddy that restarts on its own comes back on its
	// bootstrap config with no sites, and nothing else would notice.
	resyncCtx, stopResync := context.WithCancel(context.Background())
	resyncDone := make(chan struct{})
	go func() {
		defer close(resyncDone)
		proxy.Resync(resyncCtx, service.ResyncEvery)
	}()
	// Runs before the deferred st.Close() above: a push still in flight
	// would otherwise find the database shut under it and log "database is
	// closed" as the last line of a clean stop. Bounded, because a close
	// that waits forever would be the worse bug.
	defer func() {
		stopResync()
		select {
		case <-resyncDone:
		case <-time.After(2 * time.Second):
			log.Print("periodic sync did not stop in time; closing the database anyway")
		}
	}()

	apiServer := api.NewServer(proxy, auth, cookieSecure, version)
	spaHandler, err := webui.Handler()
	if err != nil {
		log.Fatalf("build web ui handler: %v", err)
	}

	mux := http.NewServeMux()
	mux.Handle("/api/", apiServer.Routes())
	mux.Handle("/", spaHandler)

	srv := &http.Server{
		Addr:    listenAddr,
		Handler: mux,
		// ReadTimeout covers the body too, so a caller can't hold a
		// connection open by dribbling one out slowly. Nothing here streams
		// or long-polls — the dashboard polls on a timer instead — so every
		// request is comfortably short.
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       30 * time.Second,
	}

	go func() {
		log.Printf("caddy-ui %s listening on %s (caddy admin: %s)", version, listenAddr, caddyAdminURL)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("serve: %v", err)
		}
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	<-stop

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := srv.Shutdown(ctx); err != nil {
		log.Printf("graceful shutdown failed: %v", err)
	}
}
