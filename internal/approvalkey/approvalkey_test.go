package approvalkey

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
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
