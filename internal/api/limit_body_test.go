package api

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Every handler decodes straight off r.Body, and a JSON string value has to
// be held in memory whole — so without this cap one unauthenticated request
// to /api/login is an out-of-memory button. Import carries a whole
// Caddyfile, so it gets more room than the rest.
func TestLimitBodyCapsReads(t *testing.T) {
	cases := []struct {
		path    string
		size    int
		wantErr bool
	}{
		{"/api/login", maxBodyBytes, false},
		{"/api/login", maxBodyBytes + 1, true},
		{"/api/setup", maxBodyBytes + 1, true},
		{"/api/import", maxBodyBytes + 1, false},
		{"/api/import", maxImportBodyBytes, false},
		{"/api/import", maxImportBodyBytes + 1, true},
	}

	for _, c := range cases {
		var readErr error
		h := limitBody(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, readErr = io.Copy(io.Discard, r.Body)
		}))

		body := strings.NewReader(strings.Repeat("a", c.size))
		h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, c.path, body))

		if (readErr != nil) != c.wantErr {
			t.Errorf("%s with %d bytes: read error = %v, want an error = %v",
				c.path, c.size, readErr, c.wantErr)
		}
	}
}

// And the cap is actually wired into the handler Routes returns, not just
// available as a helper. /api/login is enough to show it: an oversized body
// fails to decode, so the handler answers before it looks at any dependency.
func TestRoutesCapsBodies(t *testing.T) {
	body := strings.NewReader(`{"username":"` + strings.Repeat("a", maxBodyBytes) + `"}`)
	req := httptest.NewRequest(http.MethodPost, "/api/login", body)
	rec := httptest.NewRecorder()

	NewServer(nil, nil, false, "test", nil).Routes().ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want %d — an oversized body reached the handler intact",
			rec.Code, http.StatusBadRequest)
	}
}
