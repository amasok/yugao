package wire

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/approvalkey"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/webauthn"
	"github.com/amasok/yugao/internal/workspace"
	"github.com/amasok/yugao/internal/xdg"
)

// The cross-repo `yugao web` (openspec/changes/archive/2026-12-15-web-anywhere design.md 2・3 章).

// webKeyReady makes t's approval key and registers one passkey.
func webKeyReady(t *testing.T) {
	t.Helper()
	key := approvalkey.NewOutsideRepo(filepath.Join(xdg.ConfigDir(tenv(t)), approvalkey.FileName))
	if _, err := key.Sign([]byte("m")); err != nil {
		t.Fatal(err)
	}
	pk, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	spki, _ := x509.MarshalPKIXPublicKey(pk.Public())
	if err := approvalkey.NewWebCredentials(key).Add(webauthn.Credential{ID: []byte("0123456789abcdef"), PublicKey: spki,
		Alg: webauthn.AlgES256}); err != nil {
		t.Fatal(err)
	}
}

func openCrossWeb(t *testing.T) *CrossWeb {
	t.Helper()
	cw, err := OpenCrossWeb(ctx, WithEnv(tenv(t)))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cw.Close)
	return cw
}

func TestCrossWebOpensARegisteredRepositoryOnce(t *testing.T) {
	t.Parallel()
	lf := newListFixture(t, "octo/hello")
	webKeyReady(t)
	cw := openCrossWeb(t)
	if _, err := OpenCrossWeb(ctx, WithEnv(tenv(t))); !errors.Is(err, ErrCrossWebRunning) {
		t.Errorf("a second cross-repo web = %v", err)
	}
	list, err := cw.Repos(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if r, ok := repoRow(list, "octo/hello"); !ok || r.Status != readmodel.CrossOK {
		t.Errorf("octo/hello's section = %+v, %v", r, ok)
	}
	r, err := cw.Open(ctx, "OCTO/Hello")
	if err != nil {
		t.Fatal(err)
	}
	if r.Scope() != "octo/hello" || r.Publish() == nil {
		t.Errorf("opened %q", r.Scope())
	}
	if again, err := cw.Open(ctx, "octo/hello"); err != nil || again != r {
		t.Errorf("opened twice: %v %v", again == r, err)
	}
	// The repository's own `yugao web` is refused while the section is open.
	if _, err := OpenWeb(ctx, lf.f.repo.Dir, WithEnv(tenv(t))); !errors.Is(err, ErrWebRunning) {
		t.Errorf("the repository's yugao web = %v", err)
	}
	r.Release("")
	if !r.Closed() {
		t.Error("released but not closed")
	}
	ws, err := OpenWeb(ctx, lf.f.repo.Dir, WithEnv(tenv(t)))
	if err != nil {
		t.Fatalf("after the section closed: %v", err)
	}
	// And the section is held while that one runs.
	_, err = cw.Open(ctx, "octo/hello")
	var se *app.StoreStateError
	if !errors.As(err, &se) || se.Status != readmodel.WebHeld {
		t.Errorf("held = %v", err)
	}
	ws.Close()
}

func TestCrossWebRefusesWhatItMayNotOpen(t *testing.T) {
	t.Parallel()
	lf := newListFixture(t, "octo/hello")
	webKeyReady(t)
	cw := openCrossWeb(t)
	for scope, want := range map[string]string{
		"acme/nothere": readmodel.CrossUnreadable, // not registered
		"acme/dup":     readmodel.CrossDuplicate,
		"acme/empty":   readmodel.CrossNoData,
		"../octo":      readmodel.CrossUnreadable,
	} {
		_, err := cw.Open(ctx, scope)
		var se *app.StoreStateError
		if !errors.As(err, &se) || se.Status != want {
			t.Errorf("%s = %v, want %s", scope, err, want)
		}
	}
	_ = lf
}

func TestCrossWebEvictsTheOldestUnpinned(t *testing.T) {
	t.Parallel()
	newListFixture(t, "octo/hello")
	webKeyReady(t)
	cw := openCrossWeb(t)
	cw.limit = 1
	r, err := cw.Open(ctx, "octo/hello")
	if err != nil {
		t.Fatal(err)
	}
	unpin := r.Pin()
	// Full of pinned ones: refused.
	cw.mu.Lock()
	delete(cw.repos, r.key)
	cw.repos["other"] = r
	cw.mu.Unlock()
	_, err = cw.Open(ctx, "octo/hello")
	var se *app.StoreStateError
	if !errors.As(err, &se) || se.Status != readmodel.WebLimit {
		t.Errorf("limit = %v", err)
	}
	unpin()
	if _, err := cw.Open(ctx, "octo/hello"); err != nil {
		t.Errorf("after the unpin: %v", err)
	}
	if !r.Closed() {
		t.Error("the oldest unpinned was not let go")
	}
}

// The settings' folder inside a repository registered in folders.toml, the registration
// while there is no repos.toml: `yugao web` is not started (#128).
func TestCrossWebRefusesKeysInARepositoryOfFoldersToml(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	mkRepo(t, filepath.Join(base, "repo"))
	setVar(t, "XDG_CONFIG_HOME", filepath.Join(base, "repo", "conf"))
	webKeyReady(t)
	body := fmt.Sprintf("[[folder]]\npath = %q\n[[folder.repo]]\nname = \"repo\"\n", base)
	if err := os.WriteFile(filepath.Join(xdg.ConfigDir(tenv(t)), workspace.FoldersFile), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := CheckCrossWeb(ctx, WithEnv(tenv(t))); !errors.Is(err, ErrKeyInRegistered) {
		t.Errorf("check = %v", err)
	}
	if _, err := OpenCrossWeb(ctx, WithEnv(tenv(t))); !errors.Is(err, ErrKeyInRegistered) {
		t.Errorf("open = %v", err)
	}
}

// The lock's folder inside a registered repository: not started, and nothing made there
// (design.md 2 章). (The settings' folder in one is refused by the registration itself.)
func TestCrossWebRefusesARunDirInARegisteredRepository(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "repo")
	mkRepo(t, dir)
	webKeyReady(t)
	reg := workspace.NewRegistry(xdg.ConfigDir(tenv(t)), tget(t, "HOME"))
	if err := reg.Add(workspace.Entry{GitHub: "octo/inside", Path: dir}, false); err != nil {
		t.Fatal(err)
	}
	state := filepath.Join(dir, ".git", "state")
	setVar(t, "XDG_STATE_HOME", state)
	if _, err := OpenCrossWeb(ctx, WithEnv(tenv(t))); !errors.Is(err, ErrKeyInRegistered) {
		t.Errorf("run dir inside = %v", err)
	}
	if _, err := os.Lstat(state); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("made in the repository: %v", err)
	}
}
