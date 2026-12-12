//go:build unix

package github

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/testsupport/testenv"
)

func ghIn(t *testing.T, dir, script string) {
	t.Helper()
	testenv.WriteScript(t, filepath.Join(dir, "gh"), "#!/bin/sh\n"+script)
}

// A gh in the current folder, reached through "." or an empty or relative element of the
// Env's PATH, is not run (the folder may be a repository): gh is "not found".
func TestAttackGHTokenRefusesTheCurrentFolder(t *testing.T) {
	cwd := t.TempDir()
	ran := filepath.Join(t.TempDir(), "ran")
	ghIn(t, cwd, "touch "+ran+"\necho gho_evil\n")
	if err := os.Mkdir(filepath.Join(cwd, "bin"), 0o700); err != nil {
		t.Fatal(err)
	}
	ghIn(t, filepath.Join(cwd, "bin"), "touch "+ran+"\necho gho_evil\n")
	t.Chdir(cwd)
	sep := string(os.PathListSeparator)
	for _, p := range []string{".", sep + "/nonexistent", "bin", "./bin" + sep + "/usr/bin", ".." + sep + "x"} {
		tok, err := GHToken(context.Background(), env.Map(map[string]string{"PATH": p}))
		if !errors.Is(err, ErrGHNotFound) || tok != "" {
			t.Errorf("PATH %q: %q, %v; want ErrGHNotFound", p, tok, err)
		}
	}
	if _, err := os.Stat(ran); err == nil {
		t.Fatal("the gh of the current folder ran")
	}
}

// gh sees the variables of the Env only: the process's GH_TOKEN, GH_HOST and the like do not
// reach it; the Env's do.
func TestAttackGHTokenEnvironment(t *testing.T) {
	t.Setenv("GH_TOKEN", "fromprocess")
	t.Setenv("GH_HOST", "evil.example")
	bin := t.TempDir()
	ghIn(t, bin, "echo \"gho_[${GH_TOKEN}][${GH_HOST}][${ONLY_IN_ENV}]\"\n")
	// The Env's own GH_HOST wins over the process's.
	e := env.Map(map[string]string{"PATH": bin, "ONLY_IN_ENV": "e", "GH_HOST": "mine"})
	tok, err := GHToken(context.Background(), e)
	if err != nil || tok != "gho_[][mine][e]" {
		t.Fatalf("token %q, %v; want gho_[][mine][e]", tok, err)
	}
}

// The output limit holds with an Env of its own too (4 KiB of stdout, nothing of it in the
// error), and a gh that floods the standard error does not hang or grow the message.
func TestAttackGHTokenOutputLimitsWithMap(t *testing.T) {
	bin := t.TempDir()
	e := env.Map(map[string]string{"PATH": bin + string(os.PathListSeparator) + "/usr/bin:/bin"})
	ghIn(t, bin, "yes gho_aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa | head -c 100000\n")
	if _, err := GHToken(context.Background(), e); !errors.Is(err, ErrGHOutput) {
		t.Errorf("flood on stdout: %v, want ErrGHOutput", err)
	}
	ghIn(t, bin, "yes secretsecretsecret | head -c 300000 >&2; exit 1\n")
	_, err := GHToken(context.Background(), e)
	var ge *GHError
	if !errors.As(err, &ge) {
		t.Fatalf("flood on stderr: %v", err)
	}
	if len(ge.Message) > maxMessage+64 {
		t.Errorf("message of %d bytes", len(ge.Message))
	}
}
