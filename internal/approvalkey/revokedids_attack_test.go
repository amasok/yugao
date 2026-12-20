package approvalkey

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func revokedKey(t *testing.T) (*Key, string) {
	t.Helper()
	k := NewOutsideRepo(filepath.Join(t.TempDir(), "yugao", FileName))
	if _, err := k.Sign([]byte("m")); err != nil {
		t.Fatal(err)
	}
	return k, filepath.Join(filepath.Dir(k.Path()), RevokedFile)
}

// A list over the limit is refused, not read in part; so is a link in its place.
func TestAttackRevokedIDsRefusesBadFiles(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("modes and links")
	}
	k, path := revokedKey(t)
	if err := os.WriteFile(path, []byte(strings.Repeat("apv_a\n", maxRevoked/6+10)), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := k.RevokedIDs(); err == nil || got != nil {
		t.Errorf("a file over the limit: %v, %v", got, err)
	}
	if _, err := k.Revoked("apv_a"); err == nil {
		t.Error("Revoked read a file over the limit")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(t.TempDir(), "t")
	if err := os.WriteFile(target, []byte("apv_x\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, path); err != nil {
		t.Fatal(err)
	}
	if got, err := k.RevokedIDs(); err == nil {
		t.Errorf("a link was read: %v", got)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("apv_x\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0o666); err != nil {
		t.Fatal(err)
	}
	if got, err := k.RevokedIDs(); err == nil {
		t.Errorf("a list the others can write was read: %v", got)
	}
}

// A damaged list (blank lines, CRLF, junk, no final newline) never makes up an id, and the
// ids that are whole are found.
func TestAttackRevokedIDsDamagedList(t *testing.T) {
	k, path := revokedKey(t)
	if err := os.WriteFile(path, []byte("\n\napv_a\r\n\x00\xff junk\napv_b#2\n\napv_c"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := k.RevokedIDs()
	if err != nil {
		t.Fatal(err)
	}
	if got[""] || !got["apv_a"] && !got["apv_a\r"] || !got["apv_b#2"] || !got["apv_c"] {
		t.Errorf("RevokedIDs = %v", got)
	}
	for id := range got {
		if r, _ := k.Revoked(id); !r {
			t.Errorf("RevokedIDs has %q, Revoked does not", id)
		}
	}
	for _, id := range []string{"apv_a", "apv_b#2", "apv_c", "apv_d"} {
		r, _ := k.Revoked(id)
		if r != got[id] {
			t.Errorf("%s: Revoked %v, RevokedIDs %v", id, r, got[id])
		}
	}
}
