package wire

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/approvalkey"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
	"github.com/amasok/yugao/internal/webauthn"
	"github.com/amasok/yugao/internal/xdg"
)

// `yugao web`'s services (openspec/changes/archive/2026-12-07-web-approval design.md 1 章): refused outside a
// repository, without the approval key, without a passkey, and while another runs on the
// repository; the passkeys connected to Publish otherwise. It writes the XDG folder's
// passkeys' file: not parallel.
func TestOpenWeb(t *testing.T) {
	t.Parallel()
	if _, err := OpenWeb(ctx, t.TempDir(), WithEnv(tenv(t))); !errors.Is(err, ErrWebOutside) {
		t.Errorf("outside = %v", err)
	}
	r := gitfixture.New(t)
	r.Write("a.go", "1\n")
	r.Commit("base")
	key := approvalkey.NewOutsideRepo(filepath.Join(xdg.ConfigDir(tenv(t)), approvalkey.FileName))
	creds := approvalkey.NewWebCredentials(key)
	t.Cleanup(func() { os.Remove(creds.Path()) })
	os.Remove(creds.Path())
	if _, err := key.Sign([]byte("m")); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenWeb(ctx, r.Dir, WithEnv(tenv(t))); !errors.Is(err, app.ErrNoWebCredentials) {
		t.Errorf("no passkey = %v", err)
	}
	pk, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	spki, _ := x509.MarshalPKIXPublicKey(pk.Public())
	if err := creds.Add(webauthn.Credential{ID: []byte("0123456789abcdef"), PublicKey: spki, Alg: webauthn.AlgES256}); err != nil {
		t.Fatal(err)
	}
	ws, err := OpenWeb(ctx, r.Dir, WithEnv(tenv(t)))
	if err != nil {
		t.Fatal(err)
	}
	if list, err := ws.Credentials.Load(); err != nil || len(list) != 1 {
		t.Errorf("credentials = %v, %v", list, err)
	}
	if _, err := OpenWeb(ctx, r.Dir, WithEnv(tenv(t))); !errors.Is(err, ErrWebRunning) {
		t.Errorf("a second yugao web = %v", err)
	}
	// The TUI runs alongside.
	tui, err := Open(ctx, r.Dir, WithEnv(tenv(t)))
	if err != nil {
		t.Fatalf("the TUI: %v", err)
	}
	tui.Close()
	if err := ws.Close(); err != nil {
		t.Fatal(err)
	}
	ws, err = OpenWeb(ctx, r.Dir, WithEnv(tenv(t)))
	if err != nil {
		t.Fatalf("after the first stopped: %v", err)
	}
	ws.Close()
	// A passkeys' file others may read: not started.
	if err := os.Chmod(creds.Path(), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenWeb(ctx, r.Dir, WithEnv(tenv(t))); err == nil {
		t.Error("started with a passkeys' file others may read")
	}
}
