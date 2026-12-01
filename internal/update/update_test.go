package update

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

// A tag is only newer if its numbers are. A string comparison gets this
// wrong the first time a component reaches double digits, which is exactly
// when people stop reading release notes.
func TestNewer(t *testing.T) {
	cases := []struct {
		current, candidate string
		want               bool
		why                string
	}{
		{"v0.1.11", "v0.1.12", true, "the ordinary case"},
		{"v0.1.9", "v0.1.10", true, "ten is newer than nine, which strings disagree with"},
		{"v0.9.0", "v0.10.0", true, "same, one component up"},
		{"v0.1.12", "v0.1.12", false, "the same release is not an update"},
		{"v0.1.12", "v0.1.11", false, "an older tag is not an update"},
		{"v1.0.0", "v0.9.9", false, "nor is a lower major"},
		{"dev", "v0.1.12", false, "a build with no release version has nothing to compare"},
		{"v0.1.12", "latest", false, "a tag that isn't a version is not trusted"},
		{"v0.1", "v0.2", false, "two components is not a tag we recognise"},
	}
	for _, c := range cases {
		if got := newer(c.current, c.candidate); got != c.want {
			t.Errorf("newer(%q, %q) = %v, want %v — %s", c.current, c.candidate, got, c.want, c.why)
		}
	}
}

// redirectServer stands in for GitHub's /releases/latest, which answers a
// redirect whose Location carries the tag and whose body is empty.
func redirectServer(t *testing.T, tag string, hits *atomic.Int32) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if ua := r.Header.Get("User-Agent"); ua != "caddy-ui" {
			t.Errorf("User-Agent = %q; it must not carry the version or anything else identifying", ua)
		}
		http.Redirect(w, r, "/chnthkksn/caddy-proxy-ui/releases/tag/"+tag, http.StatusFound)
	}))
	t.Cleanup(srv.Close)
	return srv
}

// settle starts the background refresh and waits for the server to have
// answered it. Available() kicks the check off and returns immediately —
// answering a request must never wait on GitHub — so the first call always
// reports nothing, and these tests would be racing it otherwise.
func settle(t *testing.T, c *Checker, hits *atomic.Int32) {
	t.Helper()
	if got := c.Available(); got != "" {
		t.Errorf("the first call returned %q; it must answer from cache, not wait on the network", got)
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		c.mu.Lock()
		done := !c.inflight && !c.checked.IsZero()
		c.mu.Unlock()
		if done {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("the background check never finished (server hits: %d)", hits.Load())
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestAvailableReportsANewerRelease(t *testing.T) {
	var hits atomic.Int32
	srv := redirectServer(t, "v0.1.12", &hits)
	c := New("v0.1.11", srv.URL, true)

	settle(t, c, &hits)
	if got := c.Available(); got != "v0.1.12" {
		t.Fatalf("Available() = %q, want v0.1.12", got)
	}

	// Cached: a dashboard left open polls status every 15s, and that must
	// not become a request to GitHub every 15s.
	for range 20 {
		c.Available()
	}
	if n := hits.Load(); n != 1 {
		t.Errorf("%d requests reached the server, want exactly 1 within the cache window", n)
	}
}

func TestAvailableSaysNothingWhenCurrent(t *testing.T) {
	var hits atomic.Int32
	srv := redirectServer(t, "v0.1.12", &hits)
	c := New("v0.1.12", srv.URL, true)

	settle(t, c, &hits)
	if got := c.Available(); got != "" {
		t.Errorf("Available() = %q while running the newest release, want nothing", got)
	}
	if hits.Load() == 0 {
		t.Error("the check should still have run — it is the comparison that found nothing")
	}
}

// Switched off, and a build with no release version, must both make no
// request at all — not a request whose answer is discarded.
func TestNoCheckerMeansNoRequest(t *testing.T) {
	for _, c := range []struct {
		name, version string
		enabled       bool
	}{
		{"UPDATE_CHECK=false", "v0.1.11", false},
		{"a dev build", "dev", true},
	} {
		var hits atomic.Int32
		srv := redirectServer(t, "v0.1.12", &hits)
		checker := New(c.version, srv.URL, c.enabled)
		if checker != nil {
			t.Errorf("%s: New returned a checker, want nil", c.name)
		}
		// A nil *Checker still answers, so callers need no special case.
		if got := checker.Available(); got != "" {
			t.Errorf("%s: Available() = %q, want nothing", c.name, got)
		}
		time.Sleep(50 * time.Millisecond)
		if n := hits.Load(); n != 0 {
			t.Errorf("%s: %d requests reached the server, want none", c.name, n)
		}
	}
}

// A server that is unreachable or answering nonsense must leave the UI
// saying nothing, and must not turn one outage into a request per poll.
func TestAFailedCheckIsQuietAndNotRetriedImmediately(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()

	c := New("v0.1.11", srv.URL, true)
	settle(t, c, &hits)
	for range 20 {
		c.Available()
	}
	if got := c.Available(); got != "" {
		t.Errorf("Available() = %q after a failed check, want nothing", got)
	}
	if n := hits.Load(); n != 1 {
		t.Errorf("%d requests reached the failing server, want 1 — a failed check still counts as a check", n)
	}
}
