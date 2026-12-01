// Package api exposes the REST API over ProxyService and AuthService.
package api

import (
	"encoding/json"
	"log"
	"net/http"

	"caddy-proxy-ui/internal/service"
	"caddy-proxy-ui/internal/update"
)

type Server struct {
	proxy        *service.ProxyService
	auth         *service.AuthService
	cookieSecure bool
	version      string
	// updates may be nil — see update.New. Only ever consulted for a caller
	// that already has a session, so a stranger can't make this instance
	// reach out to GitHub.
	updates *update.Checker
}

func NewServer(proxy *service.ProxyService, auth *service.AuthService, cookieSecure bool, version string, updates *update.Checker) *Server {
	return &Server{proxy: proxy, auth: auth, cookieSecure: cookieSecure, version: version, updates: updates}
}

// Routes returns the API handler only (no static asset serving — that's
// wired up separately in cmd/caddy-ui alongside internal/webui).
func (s *Server) Routes() http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("POST /api/setup", s.handleSetup)
	mux.HandleFunc("POST /api/login", s.handleLogin)
	mux.HandleFunc("POST /api/login/totp", s.handleLoginTOTP)
	mux.HandleFunc("POST /api/logout", s.handleLogout)
	mux.HandleFunc("GET /api/status", s.handleStatus)
	mux.Handle("POST /api/change-password", s.requireAuth(http.HandlerFunc(s.handleChangePassword)))
	mux.Handle("POST /api/totp/setup", s.requireAuth(http.HandlerFunc(s.handleTOTPSetup)))
	mux.Handle("POST /api/totp/enable", s.requireAuth(http.HandlerFunc(s.handleTOTPEnable)))
	mux.Handle("POST /api/totp/disable", s.requireAuth(http.HandlerFunc(s.handleTOTPDisable)))

	mux.Handle("GET /api/hosts", s.requireAuth(http.HandlerFunc(s.handleListHosts)))
	mux.Handle("POST /api/hosts", s.requireAuth(http.HandlerFunc(s.handleCreateHost)))
	mux.Handle("GET /api/hosts/{id}", s.requireAuth(http.HandlerFunc(s.handleGetHost)))
	mux.Handle("PUT /api/hosts/{id}", s.requireAuth(http.HandlerFunc(s.handleUpdateHost)))
	mux.Handle("DELETE /api/hosts/{id}", s.requireAuth(http.HandlerFunc(s.handleDeleteHost)))
	mux.Handle("POST /api/hosts/{id}/toggle", s.requireAuth(http.HandlerFunc(s.handleToggleHost)))

	mux.Handle("GET /api/hosts/{id}/access-rules", s.requireAuth(http.HandlerFunc(s.handleListAccessRules)))
	mux.Handle("POST /api/hosts/{id}/access-rules", s.requireAuth(http.HandlerFunc(s.handleCreateAccessRule)))
	mux.Handle("DELETE /api/access-rules/{id}", s.requireAuth(http.HandlerFunc(s.handleDeleteAccessRule)))

	mux.Handle("GET /api/overview", s.requireAuth(http.HandlerFunc(s.handleOverview)))
	mux.Handle("GET /api/settings", s.requireAuth(http.HandlerFunc(s.handleSettings)))

	mux.Handle("POST /api/sync", s.requireAuth(http.HandlerFunc(s.handleSync)))
	mux.Handle("POST /api/import", s.requireAuth(http.HandlerFunc(s.handleImport)))
	mux.Handle("GET /api/export", s.requireAuth(http.HandlerFunc(s.handleExport)))

	return limitBody(mux)
}

// Request bodies are capped because every handler decodes straight off
// r.Body, and a JSON string value has to be held in memory whole — so an
// unbounded body is an out-of-memory button that /api/login and /api/setup
// expose without any login at all. These are far above any real payload: a
// host with headers is a few hundred bytes, and a Caddyfile worth importing
// is a few kilobytes.
const (
	maxBodyBytes       = 64 << 10
	maxImportBodyBytes = 1 << 20
)

func limitBody(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		limit := int64(maxBodyBytes)
		if r.URL.Path == "/api/import" {
			limit = maxImportBodyBytes
		}
		r.Body = http.MaxBytesReader(w, r.Body, limit)
		next.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if v == nil {
		return
	}
	if err := json.NewEncoder(w).Encode(v); err != nil {
		log.Printf("encode response: %v", err)
	}
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}
