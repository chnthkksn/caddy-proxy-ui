package service

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"caddy-proxy-ui/internal/caddyclient"
	"caddy-proxy-ui/internal/caddyconfig"
	"caddy-proxy-ui/internal/store"
)

// A push that read the store before a mutation must not land after that
// mutation's own push, or a host just deleted stays served. Serialising the
// whole read -> build -> load is what prevents it, so no two pushes may ever
// be in flight at once.
func TestSyncPushesOneAtATime(t *testing.T) {
	var inFlight, maxInFlight atomic.Int32
	caddy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/load" {
			n := inFlight.Add(1)
			for {
				peak := maxInFlight.Load()
				if n <= peak || maxInFlight.CompareAndSwap(peak, n) {
					break
				}
			}
			time.Sleep(5 * time.Millisecond)
			inFlight.Add(-1)
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer caddy.Close()

	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })

	p := New(st, caddyclient.New(caddy.URL), "127.0.0.1:2019",
		caddyconfig.AccessLog{}, caddyconfig.Ports{}, "")

	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() { p.Sync(context.Background()) })
	}
	wg.Wait()

	if got := maxInFlight.Load(); got != 1 {
		t.Fatalf("pushes overlapped: %d were in flight at once, want 1", got)
	}
}

// Resync is the only thing that repairs a Caddy which restarted onto its
// bootstrap config, so it has to keep pushing on its own — and it has to stop
// when the process is shutting down.
func TestResyncPushesUntilCancelled(t *testing.T) {
	var loads atomic.Int32
	caddy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/load" {
			loads.Add(1)
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer caddy.Close()

	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })

	p := New(st, caddyclient.New(caddy.URL), "127.0.0.1:2019",
		caddyconfig.AccessLog{}, caddyconfig.Ports{}, "")

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		p.Resync(ctx, 10*time.Millisecond)
		close(done)
	}()

	deadline := time.After(2 * time.Second)
	for loads.Load() < 2 {
		select {
		case <-deadline:
			t.Fatalf("want at least 2 pushes, got %d", loads.Load())
		default:
			time.Sleep(5 * time.Millisecond)
		}
	}

	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("Resync kept running after its context was cancelled")
	}
}
