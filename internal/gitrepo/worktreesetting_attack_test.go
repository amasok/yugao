package gitrepo

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/amasok/yugao/internal/testsupport/gitfixture"
)

// More cases of WorkTreeSetting (#54).

// A GIT_DIR / GIT_CONFIG in the environment does not decide which config is read.
func TestWorkTreeSettingAttackEnvironment(t *testing.T) {
	needGit(t)
	other := gitfixture.New(t)
	other.Git("config", "core.worktree", "/somewhere/else")
	r := gitfixture.New(t) // (before the environment below: the fixture's git uses the process's)
	t.Setenv("GIT_DIR", filepath.Join(other.Dir, ".git"))
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(other.Dir, ".git", "config"))
	t.Setenv("GIT_CONFIG_COUNT", "1")
	t.Setenv("GIT_CONFIG_KEY_0", "core.worktree")
	t.Setenv("GIT_CONFIG_VALUE_0", "/from/env")
	got, err := WorkTreeSetting(context.Background(), osEnv, filepath.Join(r.Dir, ".git"))
	if err != nil || got != "" {
		t.Errorf("WorkTreeSetting = %q, %v; want \"\"", got, err)
	}
}

// A value set twice, or with a space inside, comes out in a defined way (the last one;
// git's --get gives the last), spaces inside kept.
func TestWorkTreeSettingAttackValues(t *testing.T) {
	needGit(t)
	r := gitfixture.New(t)
	g := filepath.Join(r.Dir, ".git")
	dir := filepath.Join(t.TempDir(), "with space")
	r.Git("config", "--add", "core.worktree", "/first")
	r.Git("config", "--add", "core.worktree", dir)
	got, err := WorkTreeSetting(context.Background(), osEnv, g)
	if err != nil || got != dir {
		t.Errorf("WorkTreeSetting = %q, %v; want %q", got, err, dir)
	}
}

// A relative value is made absolute against the git directory, with ".." not collapsed
// beyond Join's cleaning, and the same for a config in a folder whose path has a link.
func TestWorkTreeSettingAttackRelativeThroughLink(t *testing.T) {
	needGit(t)
	r := gitfixture.New(t)
	link := filepath.Join(t.TempDir(), "l")
	if err := os.Symlink(r.Dir, link); err != nil {
		t.Fatal(err)
	}
	g := filepath.Join(link, ".git")
	// A worktree that is not there: git cannot go to it, so an error (not confirmed).
	m := gitfixture.New(t)
	m.Git("config", "core.worktree", "../../escape")
	if got, err := WorkTreeSetting(context.Background(), osEnv, filepath.Join(m.Dir, ".git")); err == nil {
		t.Errorf("a missing worktree: %q, no error", got)
	}
	if err := os.Mkdir(filepath.Join(r.Dir, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	r.Git("config", "core.worktree", "../sub")
	got, err := WorkTreeSetting(context.Background(), osEnv, g)
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(g, "../sub"); got != want {
		t.Errorf("WorkTreeSetting = %q, want %q", got, want)
	}
}

// A config file that is not a config (binary, or a directory) is an error or "", never a
// panic or a value made up.
func TestWorkTreeSettingAttackBadConfig(t *testing.T) {
	needGit(t)
	for name, put := range map[string]func(p string){
		"garbage": func(p string) { os.WriteFile(p, []byte("\x00\x01[core\n worktree"), 0o600) },
		"dir":     func(p string) { os.Mkdir(p, 0o700) },
		"absent":  func(p string) {},
	} {
		t.Run(name, func(t *testing.T) {
			r := gitfixture.New(t)
			g := filepath.Join(r.Dir, ".git")
			p := filepath.Join(g, "config")
			os.Remove(p)
			put(p)
			got, _ := WorkTreeSetting(context.Background(), osEnv, g)
			if got != "" {
				t.Errorf("WorkTreeSetting = %q", got)
			}
		})
	}
}

// A cancelled context is an error, not "" (which would say "no core.worktree").
func TestWorkTreeSettingAttackCancelled(t *testing.T) {
	needGit(t)
	r := gitfixture.New(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if got, err := WorkTreeSetting(ctx, osEnv, filepath.Join(r.Dir, ".git")); err == nil {
		t.Errorf("WorkTreeSetting = %q, no error", got)
	}
}
