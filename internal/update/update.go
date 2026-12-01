// Package update reports whether a newer caddy-ui release exists.
//
// It is deliberately lazy: nothing reaches GitHub on a timer, only when
// someone with a session actually has the dashboard open, and then at most
// once a day. An instance nobody looks at makes no outbound requests at
// all. This is a self-hosted tool — reaching a third party at all is a cost
// worth keeping small, and UPDATE_CHECK=false removes it entirely.
package update

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

// DefaultBaseURL is GitHub's "latest release" redirect for this project. It
// is read without following the redirect and without the API: the Location
// header alone carries the tag, the response has no body, and there is no
// rate limit to run into. Same trick install.sh's latest_version uses.
const DefaultBaseURL = "https://github.com/chnthkksn/caddy-proxy-ui/releases/latest"

// checkEvery is how long a result is trusted. A release is not news that
// needs to arrive within the hour.
const checkEvery = 24 * time.Hour

// fetchTimeout bounds one check. It runs in the background, so a slow
// answer costs nobody a page load, but it must not pile up either.
const fetchTimeout = 10 * time.Second

type Checker struct {
	current string
	baseURL string

	mu       sync.Mutex
	latest   string    // newest tag seen, "" until a check succeeds
	checked  time.Time // when that tag was read
	inflight bool
}

// New returns a Checker, or nil when checking is switched off or the running
// binary has no release version to compare against (a `go build` or a
// locally built image reports "dev"). A nil *Checker answers "no update",
// so callers need no special case.
func New(current, baseURL string, enabled bool) *Checker {
	if !enabled || parseVersion(current) == nil {
		return nil
	}
	if baseURL == "" {
		baseURL = DefaultBaseURL
	}
	return &Checker{current: current, baseURL: baseURL}
}

// Available returns the newest release tag when it is newer than the running
// one, and "" otherwise — including when no check has succeeded yet. It
// never reports "you are up to date", because a failed check and an actual
// match look identical from here and only one of them is true.
//
// It also starts a check in the background when the cached answer has aged
// out. The caller is answering a request and must not wait for GitHub.
func (c *Checker) Available() string {
	if c == nil {
		return ""
	}
	c.mu.Lock()
	latest, stale := c.latest, time.Since(c.checked) > checkEvery
	if stale && !c.inflight {
		c.inflight = true
		go c.refresh()
	}
	c.mu.Unlock()

	if latest == "" || !newer(c.current, latest) {
		return ""
	}
	return latest
}

func (c *Checker) refresh() {
	tag := c.fetch()

	c.mu.Lock()
	defer c.mu.Unlock()
	c.inflight = false
	// A failed check still counts as a check: retrying every single request
	// while GitHub is unreachable would turn one outage into a stream of
	// outbound connections. The previous answer, if any, is kept.
	c.checked = time.Now()
	if tag != "" {
		c.latest = tag
	}
}

// fetch reads the tag out of the redirect's Location header. "" on any
// problem at all — this is a nicety, and nothing it touches is worth
// surfacing an error over.
func (c *Checker) fetch() string {
	ctx, cancel := context.WithTimeout(context.Background(), fetchTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL, nil)
	if err != nil {
		return ""
	}
	// No version and nothing identifying: GitHub learns this address asked
	// which release is current, and that is all it needs to learn.
	req.Header.Set("User-Agent", "caddy-ui")

	client := &http.Client{
		Timeout: fetchTimeout,
		// The point is the Location header, so don't follow it — that would
		// fetch a full HTML release page for a string we already have.
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	resp, err := client.Do(req)
	if err != nil {
		return ""
	}
	defer resp.Body.Close()

	location := resp.Header.Get("Location")
	if location == "" {
		return ""
	}
	tag := location[strings.LastIndex(location, "/")+1:]
	if parseVersion(tag) == nil {
		return ""
	}
	return tag
}

// parseVersion splits "v1.2.3" into its three numbers, or returns nil when
// that isn't what it is — which is how "dev" and anything unexpected from
// the redirect are rejected.
func parseVersion(v string) []int {
	parts := strings.Split(strings.TrimPrefix(v, "v"), ".")
	if len(parts) != 3 {
		return nil
	}
	out := make([]int, 3)
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return nil
		}
		out[i] = n
	}
	return out
}

// newer compares by number, not by string: "v0.1.10" is newer than
// "v0.1.9", which a string comparison gets backwards.
func newer(current, candidate string) bool {
	a, b := parseVersion(current), parseVersion(candidate)
	if a == nil || b == nil {
		return false
	}
	for i := range a {
		if b[i] != a[i] {
			return b[i] > a[i]
		}
	}
	return false
}
