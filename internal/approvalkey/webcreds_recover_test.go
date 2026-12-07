package approvalkey

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// When the file cannot be trusted (its HMAC does not check, or the approval key was made
// again), the TUI's registration (Add) recovers as the message says: the file is set
// aside and a new one holds the new key only. Remove and RaiseSignCount do not recover.
func TestWebCredentialsAddRecoversFromUntrustedFile(t *testing.T) {
	for name, spoil := range map[string]func(w *WebCredentials){
		"bad mac": func(w *WebCredentials) {
			b, _ := os.ReadFile(w.Path())
			b[len(b)-3] ^= 1 // a digit of the mac
			os.WriteFile(w.Path(), b, 0o600)
		},
		"approval key made again": func(w *WebCredentials) { os.Remove(w.key.Path()) },
	} {
		w, dir := newWebCreds(t)
		w.Add(testCred("agent"))
		spoil(w)
		if _, err := w.Load(); err == nil {
			t.Fatalf("%s: loaded", name)
		}
		if err := w.Remove([]byte("agent")); err == nil {
			t.Errorf("%s: Remove wrote", name)
		}
		if err := w.RaiseSignCount([]byte("agent"), 3); err == nil {
			t.Errorf("%s: RaiseSignCount wrote", name)
		}
		if err := w.Add(testCred("mine")); err != nil {
			t.Fatalf("%s: Add: %v", name, err)
		}
		cs, err := w.Load()
		if err != nil || len(cs) != 1 || string(cs[0].ID) != "mine" {
			t.Errorf("%s: after Add: %+v, %v", name, cs, err)
		}
		if bad, _ := filepath.Glob(filepath.Join(dir, WebCredentialsFile+".bad-*")); len(bad) != 1 {
			t.Errorf("%s: set aside %v", name, bad)
		}
	}
}

// A file in an unsafe place is not replaced by Add.
func TestWebCredentialsAddDoesNotReplaceUnsafeFile(t *testing.T) {
	w, _ := newWebCreds(t)
	w.Add(testCred("a"))
	target := filepath.Join(t.TempDir(), "x.json")
	os.Rename(w.Path(), target)
	os.Symlink(target, w.Path())
	if err := w.Add(testCred("b")); err == nil {
		t.Error("Add replaced a link")
	}
	if fi, err := os.Lstat(w.Path()); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Errorf("the link was moved: %v", err)
	}
	if _, err := w.Load(); errors.Is(err, nil) {
		t.Error("loaded through a link")
	}
}
