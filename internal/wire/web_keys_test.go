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

	"github.com/amasok/yugao/internal/approvalkey"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
	"github.com/amasok/yugao/internal/webauthn"
	"github.com/amasok/yugao/internal/workspace"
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
	cs, err := OpenCross(ctx, t.TempDir(), WithEnv(tenv(t)))
	if err != nil {
		t.Fatal(err)
	}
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

// The cross-repo view's key screen does not use the keys of a settings' folder inside a
// repository (#128): a registered one, also when it was registered while the view was open,
// or the one the TUI started in. Nothing is made there.
func TestCrossKeysInsideARepositoryAreRefused(t *testing.T) {
	t.Parallel()
	refused := func(t *testing.T, cs *CrossServices, cfg string) {
		t.Helper()
		creds := cs.WebCredentials()
		_, err := creds.Load()
		for what, err := range map[string]error{
			"Load":           err,
			"Add":            creds.Add(webauthn.Credential{ID: []byte("0123456789abcdef"), PublicKey: []byte("pk"), Alg: webauthn.AlgES256}),
			"Remove":         creds.Remove([]byte("0123456789abcdef")),
			"RaiseSignCount": creds.RaiseSignCount([]byte("0123456789abcdef"), 1),
		} {
			if !errors.Is(err, errCrossKeysPlace) {
				t.Errorf("%s = %v, want refused for where the keys are", what, err)
			}
		}
		for _, n := range []string{approvalkey.FileName, approvalkey.WebCredentialsFile} {
			if _, err := os.Lstat(filepath.Join(cfg, n)); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("%s was made in the repository: %v", n, err)
			}
		}
	}
	t.Run("registered", func(t *testing.T) {
		t.Parallel()
		dir := filepath.Join(t.TempDir(), "repo")
		mkRepo(t, dir)
		reg := workspace.NewRegistry(xdg.ConfigDir(tenv(t)), tget(t, "HOME"))
		if err := reg.Add(workspace.Entry{GitHub: "octo/inside", Path: dir}, false); err != nil {
			t.Fatal(err)
		}
		list, err := os.ReadFile(filepath.Join(xdg.ConfigDir(tenv(t)), workspace.ReposFile))
		if err != nil {
			t.Fatal(err)
		}
		setVar(t, "XDG_CONFIG_HOME", filepath.Join(dir, "conf"))
		cfg := xdg.ConfigDir(tenv(t))
		cs, err := OpenCross(ctx, t.TempDir(), WithEnv(tenv(t)))
		if err != nil {
			t.Fatal(err)
		}
		if got, err := cs.WebCredentials().Load(); err != nil || len(got) != 0 {
			t.Fatalf("before the registration: %v, %v", got, err)
		}
		if err := os.MkdirAll(cfg, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(cfg, workspace.ReposFile), list, 0o600); err != nil {
			t.Fatal(err)
		}
		refused(t, cs, cfg)
	})
	t.Run("started in", func(t *testing.T) {
		t.Parallel()
		dir := filepath.Join(t.TempDir(), "repo")
		mkRepo(t, dir)
		cfg := filepath.Join(dir, "conf", "yugao")
		reg := workspace.NewRegistry(cfg, tget(t, "HOME"))
		refused(t, &CrossServices{configDir: cfg, book: workspace.NewBook(reg, nil),
			here: &hereEntry{key: dir, path: dir, common: filepath.Join(dir, ".git")}}, cfg)
		refused(t, &CrossServices{configDir: cfg, book: workspace.NewBook(reg, nil),
			started: &workspace.Entry{Path: dir}}, cfg)
	})
}
