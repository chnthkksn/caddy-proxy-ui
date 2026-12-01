package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"caddy-proxy-ui/internal/caddyclient"
	"caddy-proxy-ui/internal/caddyconfig"
	"caddy-proxy-ui/internal/service"
	"caddy-proxy-ui/internal/store"
	"caddy-proxy-ui/internal/update"
)

// /api/status is the one endpoint that must answer without a session — the
// login page asks it whether first-run setup is still needed. It used to hand
// a stranger the exact version running, which is what you look up to find a
// matching known vulnerability, and the number of domains this box fronts.
func TestStatusTellsAStrangerOnlyWhetherSetupIsNeeded(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	auth := service.NewAuthService(st)
	if err := auth.Setup("admin", "a-long-enough-password"); err != nil {
		t.Fatal(err)
	}
	// Port 1 so the Caddy ping fails at once rather than waiting: whether
	// Caddy is up is not what this test is about.
	proxy := service.New(st, caddyclient.New("http://127.0.0.1:1"), "127.0.0.1:2019", caddyconfig.Ports{})
	srv := NewServer(proxy, auth, false, "1.2.3", nil)

	anon := httptest.NewRecorder()
	srv.Routes().ServeHTTP(anon, httptest.NewRequest(http.MethodGet, "/api/status", nil))
	if anon.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 — the login page depends on this answering", anon.Code)
	}
	var body map[string]any
	if err := json.Unmarshal(anon.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	keys := make([]string, 0, len(body))
	for k := range body {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	if len(keys) != 1 || keys[0] != "setup_required" {
		t.Errorf("anonymous body carries %v, want only setup_required", keys)
	}
	if body["setup_required"] != false {
		t.Errorf("setup_required = %v, want false — an admin exists", body["setup_required"])
	}

	// A signed-in caller still gets the whole thing; hiding it from the
	// dashboard was never the point.
	result, err := auth.Login("admin", "a-long-enough-password")
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodGet, "/api/status", nil)
	req.AddCookie(&http.Cookie{Name: sessionCookieName, Value: result.Token})
	signedIn := httptest.NewRecorder()
	srv.Routes().ServeHTTP(signedIn, req)

	if err := json.Unmarshal(signedIn.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"setup_required", "caddy_connected", "host_count", "version"} {
		if _, ok := body[key]; !ok {
			t.Errorf("signed-in body is missing %q: %v", key, body)
		}
	}
	if body["version"] != "1.2.3" {
		t.Errorf("version = %v, want 1.2.3", body["version"])
	}
}

// The update check is a request this instance makes to a third party, so a
// caller with no session must not be able to set one off — and must not be
// told which releases exist either.
func TestAnonymousStatusNeverTriggersTheUpdateCheck(t *testing.T) {
	var hits atomic.Int32
	github := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		http.Redirect(w, r, "/releases/tag/v9.9.9", http.StatusFound)
	}))
	defer github.Close()

	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	auth := service.NewAuthService(st)
	if err := auth.Setup("admin", "a-long-enough-password"); err != nil {
		t.Fatal(err)
	}
	proxy := service.New(st, caddyclient.New("http://127.0.0.1:1"), "127.0.0.1:2019", caddyconfig.Ports{})
	srv := NewServer(proxy, auth, false, "v0.1.0", update.New("v0.1.0", github.URL, true))

	rec := httptest.NewRecorder()
	srv.Routes().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/status", nil))

	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if _, ok := body["update_available"]; ok {
		t.Errorf("anonymous body carries update_available: %v", body)
	}
	time.Sleep(100 * time.Millisecond)
	if n := hits.Load(); n != 0 {
		t.Errorf("%d requests reached GitHub for an anonymous caller, want none", n)
	}
}
