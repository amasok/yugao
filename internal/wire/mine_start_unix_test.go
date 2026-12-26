//go:build unix

package wire

import (
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
	"github.com/amasok/yugao/internal/testsupport/testenv"
	"github.com/amasok/yugao/internal/workspace"
)

// A git that fails while the head branch is looked up is told as it is, in one safe line:
// not as a branch that is not here. No store is made.
func TestOpenMineTellsAFailedGit(t *testing.T) {
	t.Parallel()
	folder := realTempDir(t)
	web := filepath.Join(folder, "web")
	mkRepo(t, web)
	wg := gitfixture.At(t, web)
	wg.Git("remote", "add", "origin", "https://github.com/octo/web.git")
	wg.Feature("fix-sync", "fix.go", "package fix\n")
	if err := registration(t, folder).Add([]workspace.Repo{{Name: "web", GitHub: "octo/web"}}); err != nil {
		t.Fatal(err)
	}

	real, err := exec.LookPath("git")
	if err != nil {
		t.Skip("no git")
	}
	bin := t.TempDir()
	testenv.WriteScript(t, filepath.Join(bin, "git"), "#!/bin/sh\ncase \"$*\" in *rev-parse*refs/heads/fix-sync^*) "+
		"printf 'fatal: \\033[31mstopped\\nhere\\n' >&2; exit 128;; esac\nexec '"+real+"' \"$@\"\n")
	setVar(t, "PATH", bin+":/usr/bin:/bin")
	cs, err := OpenCross(ctx, folder, WithEnv(tenv(t)))
	if err != nil {
		t.Fatal(err)
	}
	_, err = cs.OpenMine(ctx, web, 41, "fix-sync", "main")
	var me *app.MineStartError
	if err == nil || errors.As(err, &me) {
		t.Fatalf("err = %v, want git's own", err)
	}
	if s := err.Error(); !strings.Contains(s, "stopped") || strings.Contains(s, "\x1b") {
		t.Errorf("err = %q", s)
	}
	if msg := cs.MineError(web, err); !strings.HasPrefix(msg, "web を開けませんでした: git ") || strings.ContainsAny(msg, "\x1b\n") {
		t.Errorf("MineError = %q", msg)
	}
	if _, err := os.Lstat(filepath.Join(web, ".git", "yugao")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("web/.git/yugao was made: %v", err)
	}
}
