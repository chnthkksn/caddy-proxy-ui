package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"testing"

	"caddy-proxy-ui/internal/caddyclient"
	"caddy-proxy-ui/internal/caddyconfig"
	"caddy-proxy-ui/internal/service"
	"caddy-proxy-ui/internal/store"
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
	proxy := service.New(st, caddyclient.New("http://127.0.0.1:1"), "127.0.0.1:2019",
		caddyconfig.AccessLog{}, caddyconfig.Ports{}, t.TempDir())
	srv := NewServer(proxy, auth, false, "1.2.3")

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
