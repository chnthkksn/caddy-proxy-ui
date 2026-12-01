package caddyfile

import (
	"os"
	"path/filepath"
	"testing"

	"caddy-proxy-ui/internal/store"
)

// The one promise import makes is that nothing is silently dropped: whatever
// it cannot translate comes back named, with a reason. Only a test holds that
// promise, because every branch in here returns a reason rather than failing
// — so a wrong condition does not crash, it imports a route that served more
// than a plain proxy does, or skips one it could have handled, and the user's
// answer looks equally tidy either way.
//
// testdata/adapted.json is real `caddy adapt` output for testdata/Caddyfile,
// not a hand-written approximation of it.
func TestParseAdapted(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("testdata", "adapted.json"))
	if err != nil {
		t.Fatal(err)
	}

	imported, skipped, err := ParseAdapted(raw)
	if err != nil {
		t.Fatal(err)
	}

	wantImported := map[string]string{
		"simple.example.com": "10.0.0.5:3000",
		// The scheme has to survive: it is the only thing saying "speak TLS
		// to this backend", and importing it as a bare host:port would turn
		// a working site into a plaintext proxy a TLS-only backend refuses.
		"tls-backend.example.com": "https://internal-api:8443",
	}
	gotImported := map[string]string{}
	for _, h := range imported {
		gotImported[h.Domain] = h.Upstream
	}
	for domain, want := range wantImported {
		if got, ok := gotImported[domain]; !ok || got != want {
			t.Errorf("%s imported as %q (present=%v), want %q", domain, got, ok, want)
		}
	}
	if len(gotImported) != len(wantImported) {
		t.Errorf("imported %v, want exactly %v", gotImported, wantImported)
	}

	wantSkipped := map[string]string{
		"paths.example.com":    "multiple routes (path-based handle blocks)",
		"balanced.example.com": "multiple upstreams not supported by import",
		"static.example.com":   `unsupported directive "static_response"`,
		"headers.example.com":  "reverse_proxy has advanced options not supported by import",
	}
	gotSkipped := map[string]string{}
	for _, s := range skipped {
		gotSkipped[s.Domain] = s.Reason
	}
	for domain, want := range wantSkipped {
		if got, ok := gotSkipped[domain]; !ok || got != want {
			t.Errorf("%s skipped with %q (present=%v), want %q", domain, got, ok, want)
		}
	}
	if len(gotSkipped) != len(wantSkipped) {
		t.Errorf("skipped %v, want exactly %v", gotSkipped, wantSkipped)
	}
}

// An upstream transport that is not plain-HTTP-with-TLS has no
// representation here, so it must be reported rather than imported as the
// plaintext proxy it is not.
func TestParseAdaptedRejectsOtherTransports(t *testing.T) {
	raw := []byte(`{"apps":{"http":{"servers":{"srv0":{"routes":[{` +
		`"match":[{"host":["h2.example.com"]}],` +
		`"handle":[{"handler":"subroute","routes":[{"handle":[{` +
		`"handler":"reverse_proxy",` +
		`"transport":{"protocol":"http","tls":{"insecure_skip_verify":true}},` +
		`"upstreams":[{"dial":"backend:8443"}]` +
		`}]}]}]}]}}}}}`)

	imported, skipped, err := ParseAdapted(raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(imported) != 0 {
		t.Errorf("imported %+v, want nothing", imported)
	}
	if len(skipped) != 1 || skipped[0].Reason != "reverse_proxy transport not supported by import" {
		t.Errorf("skipped = %+v", skipped)
	}
}

// Export is what the Caddyfile page shows and what someone may paste back,
// so it has to round-trip: an https:// upstream that came out as a bare
// host:port would quietly become a plaintext proxy on the way back in.
func TestExportKeepsTheTLSScheme(t *testing.T) {
	got := Export([]store.Host{
		{Domain: "simple.example.com", Upstream: "10.0.0.5:3000"},
		{Domain: "tls.example.com", Upstream: "https://internal-api:8443"},
		{Domain: "scheme.example.com", Upstream: "http://10.0.0.6:3000/"},
	})
	want := "simple.example.com {\n    reverse_proxy 10.0.0.5:3000\n}\n" +
		"\ntls.example.com {\n    reverse_proxy https://internal-api:8443\n}\n" +
		"\nscheme.example.com {\n    reverse_proxy 10.0.0.6:3000\n}\n"
	if got != want {
		t.Errorf("export =\n%s\nwant\n%s", got, want)
	}
}
