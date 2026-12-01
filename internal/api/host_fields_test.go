package api

import (
	"net/http/httptest"
	"strings"
	"testing"
)

// Caddy's host matcher accepts any string at all — a real admin API took
// "has space.com" and "https://example.com" without complaint — so a pasted
// URL is stored, loaded and then matches no request ever, while this UI lists
// the host as live. The check refuses only characters a Host header cannot
// carry, so every domain that works today still goes through.
func TestHostFields(t *testing.T) {
	cases := []struct {
		domain string
		ok     bool
		why    string
	}{
		{"app.example.com", true, "the ordinary case"},
		{"*.example.com", true, "wildcards are a supported shape"},
		{"*", true, "a catch-all host, which Caddy accepts"},
		{"under_score.internal", true, "underscores appear in real internal names"},
		{"münchen.de", true, "Caddy matches it literally, so it must not be refused"},
		{"UPPER.example.com", true, "case is the browser's business, not ours"},
		{"app.example.com.", true, "a trailing dot is a valid absolute name"},
		{"127.0.0.1", true, "an address is a legitimate Host header"},
		{"[::1]", true, "so is a bracketed IPv6 literal"},

		{"https://app.example.com", false, "a pasted URL: the scheme can never appear in a Host header"},
		{"http://app.example.com", false, "same, without TLS"},
		{"app.example.com/admin", false, "a path, which the host matcher ignores"},
		{"has space.com", false, "a space, so it matches nothing"},
		{"two.example.com three.example.com", false, "two domains in one field"},
		{"user@app.example.com", false, "a userinfo paste"},
		{"app.example.com\nevil.example.com", false, "a newline smuggled through JSON"},
	}

	for _, c := range cases {
		w := httptest.NewRecorder()
		domain, upstream, ok := hostFields(w, hostRequest{Domain: "  " + c.domain + " ", Upstream: " 10.0.0.5:3000 "})
		if ok != c.ok {
			t.Errorf("%q accepted = %v, want %v (%s): %s", c.domain, ok, c.ok, c.why, w.Body.String())
			continue
		}
		if !ok {
			continue
		}
		if domain != c.domain || upstream != "10.0.0.5:3000" {
			t.Errorf("%q trimmed to (%q, %q)", c.domain, domain, upstream)
		}
	}

	// The two required fields keep their original answer.
	for _, req := range []hostRequest{{Domain: "", Upstream: "10.0.0.5:3000"}, {Domain: "a.example.com", Upstream: "   "}} {
		w := httptest.NewRecorder()
		if _, _, ok := hostFields(w, req); ok {
			t.Errorf("%+v was accepted", req)
		} else if !strings.Contains(w.Body.String(), "required") {
			t.Errorf("%+v answered %q, want the 'required' message", req, w.Body.String())
		}
	}
}
