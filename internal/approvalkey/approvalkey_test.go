package approvalkey

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/amasok/yugao/internal/testguard"
)

func TestMain(m *testing.M) { testguard.Main(m) }

func TestSignAndVerify(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "yugao")
	k := NewOutsideRepo(filepath.Join(dir, FileName))
	if _, err := k.Verify([]byte("m"), strings.Repeat("0", 64)); err != ErrNoKey {
		t.Fatalf("verify without a key: %v", err)
	}
	sig, err := k.Sign([]byte("m"))
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := k.Verify([]byte("m"), sig); !ok || err != nil {
		t.Fatalf("verify = %v, %v", ok, err)
	}
	for _, bad := range []string{"", "zz", sig[:62], strings.Repeat("0", 64)} {
		if ok, _ := k.Verify([]byte("m"), bad); ok {
			t.Errorf("%q verified", bad)
		}
	}
	if ok, _ := k.Verify([]byte("n"), sig); ok {
		t.Error("another message verified")
	}
	// The same key signs the same; another key does not.
	if again, _ := k.Sign([]byte("m")); again != sig {
		t.Error("a second key was made")
	}
	other := NewOutsideRepo(filepath.Join(t.TempDir(), FileName))
	if s2, _ := other.Sign([]byte("m")); s2 == sig {
		t.Error("two keys sign alike")
	}
	if runtime.GOOS != "windows" {
		fi, _ := os.Stat(k.Path())
		di, _ := os.Stat(dir)
		if fi.Mode().Perm() != 0o600 || di.Mode().Perm() != 0o700 {
			t.Errorf("modes %v %v", fi.Mode(), di.Mode())
		}
	}
}

// RevokedIDs reads the whole list at once: what Revoked says of each, and none without
// a list (#231).
func TestRevokedIDs(t *testing.T) {
	k := NewOutsideRepo(filepath.Join(t.TempDir(), "yugao", FileName))
	if _, err := k.Sign([]byte("m")); err != nil {
		t.Fatal(err)
	}
	if got, err := k.RevokedIDs(); err != nil || len(got) != 0 {
		t.Fatalf("no list: %v, %v", got, err)
	}
	for _, id := range []string{"apv_a", "apv_b#2"} {
		if err := k.Revoke(id); err != nil {
			t.Fatal(err)
		}
	}
	got, err := k.RevokedIDs()
	if err != nil || len(got) != 2 || !got["apv_a"] || !got["apv_b#2"] || got["apv_b"] || got[""] {
		t.Errorf("RevokedIDs = %v, %v", got, err)
	}
}

// Revoke does not write the list past what is read: a list it could not read again would
// hold every approval (#231).
func TestRevokeStopsAtTheLimit(t *testing.T) {
	k := NewOutsideRepo(filepath.Join(t.TempDir(), "yugao", FileName))
	if err := k.Revoke("apv_a"); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(filepath.Dir(k.Path()), RevokedFile)
	full := strings.Repeat("apv_x\n", (maxRevoked-6)/6)
	if err := os.WriteFile(path, []byte(full), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := k.Revoke("apv_long_enough_to_pass"); err == nil {
		t.Fatal("written past the limit")
	}
	if got, err := k.RevokedIDs(); err != nil || !got["apv_x"] || got["apv_long_enough_to_pass"] {
		t.Errorf("the list after a refused revoke: %v", err)
	}
	if err := k.Revoke("apv_b"); err != nil {
		t.Errorf("one that fits: %v", err)
	}
}

// The list is told to near its limit from nearRevoked on, while it still takes ids (#239).
func TestRevokedNearFull(t *testing.T) {
	k := NewOutsideRepo(filepath.Join(t.TempDir(), "yugao", FileName))
	if k.RevokedNearFull() {
		t.Error("near full without a list")
	}
	if err := k.Revoke("apv_a"); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(filepath.Dir(k.Path()), RevokedFile)
	for size, want := range map[int]bool{6: false, nearRevoked - 1: false, nearRevoked: true, maxRevoked: true} {
		if err := os.WriteFile(path, []byte(strings.Repeat("\n", size)), 0o600); err != nil {
			t.Fatal(err)
		}
		if got := k.RevokedNearFull(); got != want {
			t.Errorf("%d bytes: near full = %v, want %v", size, got, want)
		}
	}
	if err := os.WriteFile(path, []byte(strings.Repeat("\n", nearRevoked)), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := k.Revoke("apv_b"); err != nil {
		t.Errorf("a list near its limit takes no id: %v", err)
	}
}

// Many revoking at once near the limit do not write past it together (#239), and leave no
// lock behind.
func TestRevokeAtOnceStaysInTheLimit(t *testing.T) {
	k := NewOutsideRepo(filepath.Join(t.TempDir(), "yugao", FileName))
	if _, err := k.Sign([]byte("m")); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(filepath.Dir(k.Path()), RevokedFile)
	const id = "apv_abcde" // 10 bytes with its newline
	for range 20 {
		if err := os.WriteFile(path, []byte(strings.Repeat("\n", maxRevoked-15)), 0o600); err != nil {
			t.Fatal(err)
		}
		var wg sync.WaitGroup
		var wrote atomic.Int32
		start := make(chan struct{})
		for range 8 {
			wg.Go(func() {
				<-start
				if NewOutsideRepo(k.Path()).Revoke(id) == nil {
					wrote.Add(1)
				}
			})
		}
		close(start)
		wg.Wait()
		fi, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if wrote.Load() != 1 || fi.Size() > maxRevoked {
			t.Fatalf("%d wrote; %d bytes, the limit is %d", wrote.Load(), fi.Size(), maxRevoked)
		}
	}
	if _, err := os.Lstat(path + ".lock"); err == nil {
		t.Error("the lock was left")
	}
}

// Without the lock (something odd in its place) an approval is revoked all the same.
func TestRevokeWithoutTheLock(t *testing.T) {
	k := NewOutsideRepo(filepath.Join(t.TempDir(), "yugao", FileName))
	if _, err := k.Sign([]byte("m")); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(filepath.Dir(k.Path()), RevokedFile+".lock"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := k.Revoke("apv_a"); err != nil {
		t.Fatal(err)
	}
	if got, err := k.Revoked("apv_a"); err != nil || !got {
		t.Errorf("revoked = %v, %v", got, err)
	}
}

func TestRefusesUnsafeKeys(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("modes and links")
	}
	mk := func(t *testing.T) *Key {
		k := NewOutsideRepo(filepath.Join(t.TempDir(), "yugao", FileName))
		if _, err := k.Sign([]byte("m")); err != nil {
			t.Fatal(err)
		}
		return k
	}
	t.Run("wide", func(t *testing.T) {
		k := mk(t)
		os.Chmod(k.Path(), 0o644)
		if _, err := k.Sign([]byte("m")); err == nil || !strings.Contains(err.Error(), "0600") {
			t.Errorf("err = %v", err)
		}
	})
	t.Run("link", func(t *testing.T) {
		k := mk(t)
		real := k.Path() + ".real"
		os.Rename(k.Path(), real)
		os.Symlink(real, k.Path())
		if _, err := k.Verify([]byte("m"), strings.Repeat("0", 64)); err == nil || !strings.Contains(err.Error(), "シンボリックリンク") {
			t.Errorf("err = %v", err)
		}
	})
	t.Run("size", func(t *testing.T) {
		k := mk(t)
		os.WriteFile(k.Path(), []byte("short"), 0o600)
		if _, err := k.Sign([]byte("m")); err == nil || !strings.Contains(err.Error(), "大きさ") {
			t.Errorf("err = %v", err)
		}
	})
	t.Run("other owner", func(t *testing.T) {
		k := mk(t)
		k.uid++
		if _, err := k.Sign([]byte("m")); err == nil || !strings.Contains(err.Error(), "持ち主") {
			t.Errorf("err = %v", err)
		}
	})
	t.Run("inside the repository", func(t *testing.T) {
		repo := t.TempDir()
		k := New(filepath.Join(repo, ".config", "yugao", FileName), Inside{Top: repo, Common: filepath.Join(repo, ".git")})
		if _, err := k.Sign([]byte("m")); err == nil || !strings.Contains(err.Error(), "リポジトリの中") {
			t.Errorf("err = %v", err)
		}
		if _, err := os.Stat(k.Path()); err == nil {
			t.Error("a key was made in the repository")
		}
	})
}
