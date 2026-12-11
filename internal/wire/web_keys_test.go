package wire

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"os"
	"path/filepath"
	"testing"

	"github.com/amasok/yugao/internal/approvalkey"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
	"github.com/amasok/yugao/internal/webauthn"
	"github.com/amasok/yugao/internal/xdg"
)

// The TUI's key screen (W) and `yugao web` use the same passkeys' file: a key the TUI
// adds starts `yugao web`, one it removes is gone for it (design.md 3.1). The MCP server
// has none. It writes the XDG folder's passkeys' file: not parallel.
func TestTUIKeysAreYugaoWebs(t *testing.T) {
	t.Parallel()
	r := gitfixture.New(t)
	r.Write("a.go", "1\n")
	r.Commit("base")
	key := approvalkey.NewOutsideRepo(filepath.Join(xdg.ConfigDir(tenv(t)), approvalkey.FileName))
	path := approvalkey.NewWebCredentials(key).Path()
	os.Remove(path)
	t.Cleanup(func() { os.Remove(path) })
	if _, err := key.Sign([]byte("m")); err != nil {
		t.Fatal(err)
	}
	s, err := Open(ctx, r.Dir, WithEnv(tenv(t)))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	pk, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	spki, _ := x509.MarshalPKIXPublicKey(pk.Public())
	c := webauthn.Credential{ID: []byte("0123456789abcdef"), PublicKey: spki, Alg: webauthn.AlgES256}
	if err := s.WebCredentials().Add(c); err != nil {
		t.Fatal(err)
	}
	ws, err := OpenWeb(ctx, r.Dir, WithEnv(tenv(t)))
	if err != nil {
		t.Fatalf("yugao web after the TUI added a key: %v", err)
	}
	defer ws.Close()
	if ws.VersionChanged(ctx) {
		t.Error("the version changed on its own")
	}
	cs := &CrossServices{configDir: xdg.ConfigDir(tenv(t))} // as OpenCross makes it
	if list, err := cs.WebCredentials().Load(); err != nil || len(list) != 1 {
		t.Errorf("the cross-repo view's keys = %v, %v", list, err)
	}
	if err := cs.WebCredentials().Remove(c.ID); err != nil {
		t.Fatal(err)
	}
	if list, err := ws.Credentials.Load(); err != nil || len(list) != 0 {
		t.Errorf("yugao web's keys after the TUI removed it = %v, %v", list, err)
	}
	m, err := OpenMCP(ctx, r.Dir, WithEnv(tenv(t)))
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	if m.WebCredentials() != nil {
		t.Error("the MCP server has the passkeys' file")
	}
}
