package wire

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/config"
	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
)

// #232: with no absolute home folder (and no XDG folder set), yugao's folders are not
// known: the settings' and the state's folder, and the registration, are config.ErrNoHome,
// never "" (a path relative to the working directory, a repository a sandbox may write).
func TestNoDirsAreAnError(t *testing.T) {
	t.Parallel()
	for name, vars := range map[string]map[string]string{
		"no HOME":       {"PATH": tget(t, "PATH")},
		"relative HOME": {"PATH": tget(t, "PATH"), "HOME": "."},
		// The state's folder alone not known: the settings' is.
		"config only": {"PATH": tget(t, "PATH"), "XDG_CONFIG_HOME": t.TempDir()},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			o := newOptions([]Option{WithEnv(env.Map(vars))})
			if _, err := stateDirOf(o); !errors.Is(err, config.ErrNoHome) {
				t.Errorf("stateDirOf = %v, want config.ErrNoHome", err)
			}
			if _, err := o.registry(); !errors.Is(err, config.ErrNoHome) {
				t.Errorf("registry = %v, want config.ErrNoHome", err)
			}
			if vars["XDG_CONFIG_HOME"] == "" {
				if d, err := o.configDir(); !errors.Is(err, config.ErrNoHome) || d != "" {
					t.Errorf("configDir = %q, %v, want config.ErrNoHome", d, err)
				}
			}
			if err := AgentSeen(WithEnv(env.Map(vars)))(time.Now()); !errors.Is(err, config.ErrNoHome) {
				t.Errorf("AgentSeen = %v, want config.ErrNoHome", err)
			}
			if _, err := OpenRepos(context.Background(), WithEnv(env.Map(vars))); !errors.Is(err, config.ErrNoHome) {
				t.Errorf("OpenRepos = %v, want config.ErrNoHome", err)
			}
		})
	}
}

// #232: Open refuses before it opens anything, and writes nothing in the repository (no
// approval.key, agent-sync.json or repos.toml relative to it).
func TestOpenWithNoDirsRefused(t *testing.T) {
	t.Parallel()
	r := gitfixture.New(t)
	r.Write("a.txt", "a\n")
	r.Commit("base")
	vars := map[string]string{"PATH": tget(t, "PATH")}
	for k, v := range gitfixture.Vars() {
		vars[k] = v
	}
	for _, agent := range []bool{false, true} {
		asAgent := func(o *options) { o.agent = agent }
		if s, err := Open(context.Background(), r.Dir, WithEnv(env.Map(vars)), asAgent); !errors.Is(err, config.ErrNoHome) {
			if s != nil {
				s.Close()
			}
			t.Errorf("Open (agent %v) = %v, want config.ErrNoHome", agent, err)
		}
	}
	for _, name := range []string{"approval.key", "agent-sync.json", "repos.toml", "yugao"} {
		if _, err := os.Lstat(filepath.Join(r.Dir, name)); err == nil {
			t.Errorf("%s made in the repository", name)
		}
	}
	if _, err := os.Lstat(filepath.Join(r.Dir, ".git", "yugao")); err == nil {
		t.Error("the store was made without yugao's folders")
	}
}
