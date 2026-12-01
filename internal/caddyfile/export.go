package caddyfile

import (
	"strings"

	"caddy-proxy-ui/internal/caddyconfig"
	"caddy-proxy-ui/internal/store"
)

// Export renders hosts as a clean, hand-editable Caddyfile — not a
// reflection of our internal JSON, just simple "domain { reverse_proxy X }"
// blocks in the same shape a human would write by hand.
func Export(hosts []store.Host) string {
	var b strings.Builder
	for i, h := range hosts {
		if i > 0 {
			b.WriteString("\n")
		}
		b.WriteString(h.Domain)
		b.WriteString(" {\n    reverse_proxy ")
		// An https:// upstream keeps its scheme: that is how a Caddyfile
		// says "speak TLS upstream", and a bare host:port here would
		// export a config that proxies the same host in plaintext.
		if caddyconfig.IsTLSUpstream(h.Upstream) {
			b.WriteString("https://")
		}
		b.WriteString(caddyconfig.NormalizeDial(h.Upstream))
		b.WriteString("\n}\n")
	}
	return b.String()
}
