package caddyconfig

import (
	"encoding/json"
	"strings"
	"testing"

	"caddy-proxy-ui/internal/store"
)

func TestBuildDefaultPorts(t *testing.T) {
	cfg := Build(nil, "127.0.0.1:2019", nil, AccessLog{}, Ports{})
	srv := cfg.Apps.HTTP.Servers[serverName]
	if got := strings.Join(srv.Listen, ","); got != ":443,:80" {
		t.Errorf("listen = %s, want :443,:80", got)
	}
	b, _ := json.Marshal(cfg)
	for _, unwanted := range []string{"https_port", "http_port", "tls-alpn"} {
		if strings.Contains(string(b), unwanted) {
			t.Errorf("default config should not mention %s: %s", unwanted, b)
		}
	}
}

func TestBuildCustomHTTPSPort(t *testing.T) {
	cfg := Build(nil, "127.0.0.1:2019", nil, AccessLog{}, Ports{HTTP: 80, HTTPS: 8443})
	srv := cfg.Apps.HTTP.Servers[serverName]
	if got := strings.Join(srv.Listen, ","); got != ":8443,:80" {
		t.Errorf("listen = %s, want :8443,:80", got)
	}
	if cfg.Apps.HTTP.HTTPSPort != 8443 {
		t.Errorf("https_port = %d, want 8443 so redirects target it", cfg.Apps.HTTP.HTTPSPort)
	}
	if cfg.Apps.TLS == nil {
		t.Fatal("TLS-ALPN must be disabled when 443 isn't ours")
	}
	b, _ := json.Marshal(cfg.Apps.TLS)
	if !strings.Contains(string(b), `"tls-alpn":{"disabled":true}`) {
		t.Errorf("tls policy = %s", b)
	}
}

// A wildcard host must not shadow the specific hosts under it. Caddy takes
// the first route that matches, and hosts arrive sorted by domain — where
// "*" sorts ahead of every letter — so the order Build emits is the whole
// mechanism here.
func TestBuildOrdersSpecificHostsBeforeWildcards(t *testing.T) {
	// The order store.ListHosts would hand over: ORDER BY domain.
	hosts := []store.Host{
		{ID: 1, Domain: "*.example.com", Upstream: "fallback:8080", Enabled: true},
		{ID: 2, Domain: "*.eu.example.com", Upstream: "eu:8080", Enabled: true},
		{ID: 3, Domain: "api.example.com", Upstream: "api:3000", Enabled: true},
		{ID: 4, Domain: "zzz.example.com", Upstream: "zzz:3000", Enabled: true},
		{ID: 5, Domain: "off.example.com", Upstream: "off:3000", Enabled: false},
	}

	cfg := Build(hosts, "127.0.0.1:2019", nil, AccessLog{}, Ports{})
	var got []string
	for _, r := range cfg.Apps.HTTP.Servers[serverName].Routes {
		got = append(got, r.Match[0].Host[0])
	}

	want := []string{
		"api.example.com",  // exact domains first...
		"zzz.example.com",  // ...keeping their alphabetical order
		"*.eu.example.com", // then the longer wildcard...
		"*.example.com",    // ...before the one that also covers it
	}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("route order = %v, want %v", got, want)
	}
	if len(got) != 4 {
		t.Errorf("the disabled host must stay out of the config: %v", got)
	}
}
