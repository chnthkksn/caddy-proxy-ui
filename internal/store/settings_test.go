package store

import (
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

func newTestStore(t *testing.T) *Store {
	t.Helper()
	s, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

// First-run setup writes the admin username and password hash together. The
// guard has to stop the second write too: an attacker's hash landing on top
// of the real admin's would hand them the account.
func TestSetSettingsIfUnsetLeavesAnExistingPairAlone(t *testing.T) {
	s := newTestStore(t)

	created, err := s.SetSettingsIfUnset("admin_username", "alice", "admin_password_hash", "hash-a")
	if err != nil {
		t.Fatal(err)
	}
	if !created {
		t.Fatal("the first write should have gone through")
	}

	created, err = s.SetSettingsIfUnset("admin_username", "attacker", "admin_password_hash", "hash-b")
	if err != nil {
		t.Fatal(err)
	}
	if created {
		t.Fatal("a second write must not go through")
	}

	for key, want := range map[string]string{"admin_username": "alice", "admin_password_hash": "hash-a"} {
		got, ok, err := s.GetSetting(key)
		if err != nil {
			t.Fatal(err)
		}
		if !ok || got != want {
			t.Errorf("%s = %q (present=%v), want %q — the refused write changed it", key, got, ok, want)
		}
	}
}

// Two setup requests arriving together used to both pass a separate "does an
// admin exist?" check and both write, so whoever landed second owned the
// account. Exactly one may win now.
func TestSetSettingsIfUnsetIsRaceFree(t *testing.T) {
	s := newTestStore(t)

	var wins atomic.Int32
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Go(func() {
			created, err := s.SetSettingsIfUnset("admin_username", fmt.Sprint("user-", i), "admin_password_hash", fmt.Sprint("hash-", i))
			if err != nil {
				t.Error(err)
				return
			}
			if created {
				wins.Add(1)
			}
		})
	}
	wg.Wait()

	if got := wins.Load(); got != 1 {
		t.Fatalf("%d concurrent writes reported success, want exactly 1", got)
	}

	// And the account is whole: the winner's hash, not a mix of two writers.
	username, _, err := s.GetSetting("admin_username")
	if err != nil {
		t.Fatal(err)
	}
	hash, _, err := s.GetSetting("admin_password_hash")
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimPrefix(username, "user-") != strings.TrimPrefix(hash, "hash-") {
		t.Errorf("username %q and hash %q came from different writers", username, hash)
	}
}
