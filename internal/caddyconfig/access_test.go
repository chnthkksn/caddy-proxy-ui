package caddyconfig

import (
	"encoding/json"
	"strings"
	"testing"

	"caddy-proxy-ui/internal/store"
)

// A host's access rules are the only thing standing between the internet and
// a backend the user chose to restrict, and the order they are emitted in is
// the whole mechanism: Caddy takes the first subroute that matches and never
// falls through to the ones after it, so a blocking route placed after the
// proxy never runs at all. A config with the order wrong, or with the allow
// matcher's negation dropped, is one Caddy accepts happily and that blocks
// nobody — while the UI still lists the rules as in force.
func TestBuildAccessRuleOrder(t *testing.T) {
	host := store.Host{ID: 1, Domain: "app.example.com", Upstream: "10.0.0.5:3000", Enabled: true}
	rules := map[int64][]store.AccessRule{1: {
		{ID: 1, HostID: 1, Kind: store.AccessRuleBasicAuth, Value: `{"username":"ops","bcrypt_hash":"$2a$10$abcdefghijklmnopqrstuv"}`},
		{ID: 2, HostID: 1, Kind: store.AccessRuleIPAllow, Value: "10.0.0.0/8"},
		{ID: 3, HostID: 1, Kind: store.AccessRuleIPDeny, Value: "203.0.113.7"},
	}}

	cfg := Build([]store.Host{host}, "127.0.0.1:2019", rules, AccessLog{}, Ports{})
	routes := cfg.Apps.HTTP.Servers[serverName].Routes
	if len(routes) != 1 || len(routes[0].Handle) != 1 {
		t.Fatalf("want one host route with one handler, got %+v", routes)
	}
	outer := routes[0].Handle[0]
	if outer.Handler != "subroute" {
		t.Fatalf("a host with rules must be wrapped in a subroute, got %q", outer.Handler)
	}
	if len(outer.Routes) != 3 {
		t.Fatalf("want deny, allow and serve routes, got %d: %s", len(outer.Routes), mustJSON(t, outer.Routes))
	}

	deny, allow, serve := outer.Routes[0], outer.Routes[1], outer.Routes[2]

	// Deny comes first, so a denied address is turned away even when it
	// would also pass the allow list.
	if deny.Match[0].RemoteIP == nil || deny.Match[0].RemoteIP.Ranges[0] != "203.0.113.7" {
		t.Errorf("first route must match the denied range, got %s", mustJSON(t, deny.Match))
	}
	if deny.Match[0].Not != nil {
		t.Error("the deny matcher must not be negated — that would block everything else instead")
	}
	if deny.Handle[0].Handler != "static_response" || deny.Handle[0].StatusCode != 403 {
		t.Errorf("deny route must answer 403, got %s", mustJSON(t, deny.Handle))
	}

	// The allow route blocks everything *outside* the list, so its matcher
	// has to be negated. Without the negation it blocks exactly the
	// addresses meant to be let in, and lets everyone else through.
	if len(allow.Match[0].Not) != 1 || allow.Match[0].Not[0].RemoteIP == nil {
		t.Fatalf("allow route must negate a remote_ip matcher, got %s", mustJSON(t, allow.Match))
	}
	if allow.Match[0].Not[0].RemoteIP.Ranges[0] != "10.0.0.0/8" {
		t.Errorf("allow route negates the wrong range: %s", mustJSON(t, allow.Match))
	}
	if allow.Match[0].RemoteIP != nil {
		t.Error("the allow route must carry only the negated matcher")
	}
	if allow.Handle[0].StatusCode != 403 {
		t.Errorf("allow route must answer 403, got %s", mustJSON(t, allow.Handle))
	}

	// The serving route matches everything left and runs basic auth before
	// the proxy — after it, the request would already be on its way.
	if len(serve.Match) != 0 {
		t.Errorf("the serving route must match whatever is left, got %s", mustJSON(t, serve.Match))
	}
	if len(serve.Handle) != 2 {
		t.Fatalf("want authentication then reverse_proxy, got %s", mustJSON(t, serve.Handle))
	}
	if serve.Handle[0].Handler != "authentication" || serve.Handle[1].Handler != "reverse_proxy" {
		t.Errorf("handler order = %q, %q; want authentication before reverse_proxy",
			serve.Handle[0].Handler, serve.Handle[1].Handler)
	}
	basic := serve.Handle[0].Providers.HTTPBasic
	if basic.Accounts[0].Username != "ops" || !strings.HasPrefix(basic.Accounts[0].Password, "$2a$") {
		t.Errorf("basic auth account = %s", mustJSON(t, basic.Accounts))
	}
	if basic.Hash.Algorithm != "bcrypt" {
		t.Errorf("hash algorithm = %q, want bcrypt — Caddy would reject the stored hashes otherwise", basic.Hash.Algorithm)
	}
}

// A host with no rules keeps the flat shape: no subroute wrapper, nothing
// between the host matcher and the proxy.
func TestBuildNoAccessRulesStaysFlat(t *testing.T) {
	host := store.Host{ID: 1, Domain: "app.example.com", Upstream: "10.0.0.5:3000", Enabled: true}
	cfg := Build([]store.Host{host}, "127.0.0.1:2019", nil, AccessLog{}, Ports{})

	route := cfg.Apps.HTTP.Servers[serverName].Routes[0]
	if len(route.Handle) != 1 || route.Handle[0].Handler != "reverse_proxy" {
		t.Fatalf("want a single reverse_proxy handler, got %s", mustJSON(t, route.Handle))
	}
	if route.Handle[0].Upstreams[0].Dial != "10.0.0.5:3000" {
		t.Errorf("dial = %q", route.Handle[0].Upstreams[0].Dial)
	}
	if route.Handle[0].Transport != nil {
		t.Error("a plain host:port upstream must not carry a TLS transport")
	}
}

// An https:// upstream has to keep speaking TLS. The scheme is the only
// thing that says so and NormalizeDial strips it for the dial field, so
// without the transport Caddy sends plaintext to a TLS-only backend, which
// refuses it and explains nothing. Shape confirmed against `caddy adapt`.
func TestBuildTLSUpstream(t *testing.T) {
	host := store.Host{ID: 1, Domain: "app.example.com", Upstream: "https://internal-api:8443", Enabled: true}
	cfg := Build([]store.Host{host}, "127.0.0.1:2019", nil, AccessLog{}, Ports{})

	proxy := cfg.Apps.HTTP.Servers[serverName].Routes[0].Handle[0]
	if proxy.Upstreams[0].Dial != "internal-api:8443" {
		t.Errorf("dial = %q, want the bare host:port", proxy.Upstreams[0].Dial)
	}
	if got := mustJSON(t, proxy.Transport); got != `{"protocol":"http","tls":{}}` {
		t.Errorf("transport = %s", got)
	}
}

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
