package qr

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// grid renders a symbol the way testdata/*.txt stores it: one line per row,
// '#' for a dark module.
func grid(c *Code) string {
	var b strings.Builder
	for _, row := range c.Modules {
		for _, dark := range row {
			if dark {
				b.WriteByte('#')
			} else {
				b.WriteByte('.')
			}
		}
		b.WriteByte('\n')
	}
	return b.String()
}

// TestGoldenSymbols locks the finished symbol for three sizes. Masking,
// format bits and the zigzag placement are most of this package and nothing
// else here tests them: a fault in any of them yields a square that renders
// perfectly and that no phone can read, and the user blames their
// authenticator app rather than this code.
//
// Each golden was confirmed to decode back to its own URI by an independent
// reader — macOS CoreImage's CIDetector, the same decoder the system camera
// uses — so these files are known-good output, not just today's output.
func TestGoldenSymbols(t *testing.T) {
	cases := []struct {
		file string
		uri  string
		why  string
	}{
		{"v1.txt", "otpauth://a", "version 1: one Reed-Solomon block, no version information"},
		{
			"v6.txt",
			"otpauth://totp/caddy-ui:admin?secret=JBSWY3DPEHPK3PXP&issuer=caddy-ui&algorithm=SHA1&digits=6&period=30",
			"version 6: four interleaved blocks, still no version information — the real two-factor URI",
		},
		{
			"v8.txt",
			"otpauth://totp/caddy-ui:administrator?secret=JBSWY3DPEHPK3PXPJBSWY3DP&issuer=caddy-proxy-ui&algorithm=SHA1&digits=6&period=30",
			"version 8: past 7, so the version information bits are drawn too",
		},
	}

	for _, c := range cases {
		want, err := os.ReadFile(filepath.Join("testdata", c.file))
		if err != nil {
			t.Fatal(err)
		}
		code, err := Encode([]byte(c.uri))
		if err != nil {
			t.Fatalf("%s: %v", c.file, err)
		}
		got := grid(code)
		if got == string(want) {
			continue
		}

		// Name the first module that moved, so a failure points at a place
		// in the symbol rather than just saying the bytes differ.
		gotRows, wantRows := strings.Split(got, "\n"), strings.Split(string(want), "\n")
		t.Errorf("%s (%s): symbol changed, size %d vs golden %d rows",
			c.file, c.why, code.Size, len(wantRows)-1)
		for y := range min(len(gotRows), len(wantRows)) {
			if gotRows[y] == wantRows[y] {
				continue
			}
			t.Errorf("  first differing row %d:\n    got  %s\n    want %s", y, gotRows[y], wantRows[y])
			break
		}
	}
}
