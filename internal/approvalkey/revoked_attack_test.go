package approvalkey

import (
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/filelock"
)

func attackKey(t *testing.T) (*Key, string) {
	t.Helper()
	k := NewOutsideRepo(filepath.Join(t.TempDir(), "yugao", FileName))
	if _, err := k.Sign([]byte("m")); err != nil {
		t.Fatal(err)
	}
	return k, filepath.Join(filepath.Dir(k.Path()), RevokedFile)
}

// Another process keeps the lock past the wait: the revocations are written all the same,
// after having waited for it once, not once each; and once it is free, the lock is waited
// for again (#239).
func TestAttackRevokeWithTheLockHeld(t *testing.T) {
	k, path := attackKey(t)
	unlock, err := filelock.Lock(path+".lock", time.Second, "busy")
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		start := time.Now()
		for i := range 20 {
			if err := k.Revoke("apv_more" + strconv.Itoa(i)); err != nil {
				t.Error(err)
			}
		}
		if d := time.Since(start); d >= lockWait {
			t.Errorf("20 more waited %v again", d)
		}
		unlock()
		if err := k.Revoke("apv_free"); err != nil || k.noLock.Load() {
			t.Errorf("with the lock free: %v, without the lock %v", err, k.noLock.Load())
		}
		if ids, err := k.RevokedIDs(); err != nil || len(ids) != 22 {
			t.Errorf("%d revoked, %v", len(ids), err)
		}
	}()
	start := time.Now()
	if err := k.Revoke("apv_a"); err != nil {
		t.Fatal(err)
	}
	if d := time.Since(start); d < lockWait {
		t.Errorf("wrote after %v, without waiting for the lock", d)
	}
	if got, err := k.Revoked("apv_a"); err != nil || !got {
		t.Errorf("revoked = %v, %v", got, err)
	}
}

// A link in the lock's place is not followed, and the revocation is written.
func TestAttackRevokeLockIsALink(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("links")
	}
	k, path := attackKey(t)
	victim := filepath.Join(t.TempDir(), "victim")
	if err := os.Symlink(victim, path+".lock"); err != nil {
		t.Fatal(err)
	}
	if err := k.Revoke("apv_a"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(victim); !os.IsNotExist(err) {
		t.Errorf("the link's target was made: %v", err)
	}
	if got, err := k.Revoked("apv_a"); err != nil || !got {
		t.Errorf("revoked = %v, %v", got, err)
	}
}

// Many revoking at once lose none.
func TestAttackRevokeAtOnceLosesNone(t *testing.T) {
	k, _ := attackKey(t)
	var wg sync.WaitGroup
	for i := range 32 {
		wg.Go(func() {
			if err := NewOutsideRepo(k.Path()).Revoke("apv_" + strconv.Itoa(i)); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	ids, err := k.RevokedIDs()
	if err != nil || len(ids) != 32 {
		t.Errorf("%d revoked, %v", len(ids), err)
	}
}

// A link or a folder in the list's place is not told as a full list: Revoked and Revoke
// say what is wrong with it.
func TestAttackNearFullOddList(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("links")
	}
	big := filepath.Join(t.TempDir(), "big")
	if err := os.WriteFile(big, []byte(strings.Repeat("\n", maxRevoked)), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, mk := range map[string]func(path string) error{
		"link":   func(path string) error { return os.Symlink(big, path) },
		"folder": func(path string) error { return os.Mkdir(path, 0o700) },
	} {
		k, path := attackKey(t)
		if err := mk(path); err != nil {
			t.Fatal(err)
		}
		if k.RevokedNearFull() {
			t.Errorf("%s: near full", name)
		}
		if _, err := k.Revoked("apv_a"); err == nil {
			t.Errorf("%s: read", name)
		}
		if err := k.Revoke("apv_a"); err == nil {
			t.Errorf("%s: written", name)
		}
	}
}
