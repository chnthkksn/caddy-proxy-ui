package trafficlog

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func writeLines(t *testing.T, path string, now time.Time, hosts ...string) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	for _, h := range hosts {
		line := fmt.Sprintf(`{"logger":"http.log.access","ts":%f,"request":{"host":%q},"status":200,"duration":0.01}`+"\n",
			float64(now.UnixNano())/float64(time.Second), h)
		if _, err := f.WriteString(line); err != nil {
			t.Fatal(err)
		}
	}
}

// Caddy rotates the access log by renaming it and starting a fresh one. The
// tailer's byte offset means nothing in the new file, and a size check alone
// only notices while that file is still smaller than the old offset —
// Snapshot runs when someone opens a page, so hours can pass first. The seek
// would then land past everything already written and those requests would
// never be counted, with the Logs and Overview pages quietly reading low.
func TestSnapshotCountsEverythingAfterARotation(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "access.log")
	now := time.Now()

	// A busy first file, read to its end so the offset is well past zero.
	tail := New(path)
	before := make([]string, 0, 60)
	for range 60 {
		before = append(before, "first.example.com")
	}
	writeLines(t, path, now, before...)
	if got := tail.Snapshot(now).Total24h; got != 60 {
		t.Fatalf("first pass counted %d, want 60", got)
	}

	// Caddy's rotation: the live file is renamed and a new one takes its
	// place, already larger than where the tailer left off.
	if err := os.Rename(path, path+".2026-12-01"); err != nil {
		t.Fatal(err)
	}
	after := make([]string, 0, 90)
	for range 90 {
		after = append(after, "second.example.com")
	}
	writeLines(t, path, now, after...)

	snap := tail.Snapshot(now)
	if snap.Total24h != 150 {
		t.Errorf("total after rotation = %d, want 150 — requests from the new file were skipped", snap.Total24h)
	}
	if snap.ByDomain["second.example.com"] != 90 {
		t.Errorf("new file's host counted %d times, want 90", snap.ByDomain["second.example.com"])
	}
}

// Truncation in place (same file, smaller) still has to re-scan from the
// start — the case the original size check was written for.
func TestSnapshotRescansAfterTruncation(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "access.log")
	now := time.Now()

	tail := New(path)
	writeLines(t, path, now, "a.example.com", "a.example.com", "a.example.com")
	if got := tail.Snapshot(now).Total24h; got != 3 {
		t.Fatalf("first pass counted %d, want 3", got)
	}

	if err := os.Truncate(path, 0); err != nil {
		t.Fatal(err)
	}
	writeLines(t, path, now, "b.example.com")

	if got := tail.Snapshot(now).Total24h; got != 4 {
		t.Errorf("total after truncation = %d, want 4", got)
	}
}
