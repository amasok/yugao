//go:build unix

package wire

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/settings"
)

func askRefusedAsHome(t *testing.T, e env.Env, dir string) (refused bool, err error) {
	t.Helper()
	a, err := Asker(settings.Config{Agent: settings.AgentConfig{ExchangeDir: dir, Timeout: "10s"}}, WithEnv(e))
	if err != nil {
		t.Fatalf("Asker: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	_, err = a.Ask(ctx, "q")
	return err != nil && strings.Contains(err.Error(), "ホームフォルダ"), err
}

// The exchange folder is refused as the home folder by the Env's HOME: the Env's home is
// refused, the process's own HOME is not (it is just a folder), and without HOME in the Env
// no folder is taken for the home.
func TestAttackExchangeDirHomeIsTheEnvs(t *testing.T) {
	t.Parallel()
	envHome := realTemp(t)
	// The process's HOME (testguard's private folder), read and not set: the test runs in
	// parallel.
	procHome, err := filepath.EvalSymlinks(os.Getenv("HOME"))
	if err != nil {
		t.Fatal(err)
	}
	base := t.TempDir()
	cfg := map[string]string{"XDG_CONFIG_HOME": filepath.Join(base, "c"), "XDG_DATA_HOME": filepath.Join(base, "d"), "XDG_CACHE_HOME": filepath.Join(base, "k")}
	with := func(m map[string]string) env.Env {
		out := map[string]string{}
		for k, v := range cfg {
			out[k] = v
		}
		for k, v := range m {
			out[k] = v
		}
		return env.Map(out)
	}

	if refused, err := askRefusedAsHome(t, with(map[string]string{"HOME": envHome}), envHome); !refused {
		t.Errorf("the Env's home as exchange_dir: %v, want refused", err)
	}
	if refused, err := askRefusedAsHome(t, with(map[string]string{"HOME": envHome}), procHome); refused {
		t.Errorf("the process's home was taken for the home: %v", err)
	}
	// "~" and "~/x" expand with the Env's home.
	if refused, err := askRefusedAsHome(t, with(map[string]string{"HOME": envHome}), "~"); !refused {
		t.Errorf("~ with the Env's HOME: %v, want refused as home", err)
	}
	// No home in the Env: no folder is the home (the process's is just a folder).
	if refused, err := askRefusedAsHome(t, with(nil), procHome); refused {
		t.Errorf("without HOME in the Env, a folder was refused as the home: %v", err)
	}
	// ~/Library of the Env's home is refused as such; without HOME it is just a folder.
	lib := filepath.Join(envHome, "Library", "x")
	if err := os.MkdirAll(lib, 0o700); err != nil {
		t.Fatal(err)
	}
	a, err := Asker(settings.Config{Agent: settings.AgentConfig{ExchangeDir: lib}}, WithEnv(with(map[string]string{"HOME": envHome})))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	if _, err := a.Ask(ctx, "q"); err == nil || !strings.Contains(err.Error(), "Library") {
		t.Errorf("~/Library of the Env's home: %v", err)
	}
}

func realTemp(t *testing.T) string {
	t.Helper()
	d, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// The home of Services built without HOME in the Env is none: building them neither fails
// nor reads the process's HOME (newOptions, once).
func TestAttackNewOptionsHomeDecidedOnce(t *testing.T) {
	t.Parallel()
	e := noHomeEnv(t)
	o := newOptions([]Option{WithEnv(e)})
	if o.home != "" {
		t.Fatalf("home %q", o.home)
	}
	// An empty HOME is the same as none.
	if o := newOptions([]Option{WithEnv(env.Map(map[string]string{"HOME": ""}))}); o.home != "" {
		t.Errorf("empty HOME: home %q", o.home)
	}
	// A relative HOME is none too: not the working directory (#230).
	if o := newOptions([]Option{WithEnv(env.Map(map[string]string{"HOME": "."}))}); o.home != "" {
		t.Errorf("relative HOME: home %q", o.home)
	}
	// The Env decides, not the process's HOME (testguard's private folder).
	mine := t.TempDir()
	o = newOptions([]Option{WithEnv(env.Map(map[string]string{"HOME": mine}))})
	if reg, err := o.registry(); o.home != mine || reg == nil || err != nil {
		t.Errorf("home %q, want %q (registry %v)", o.home, mine, err)
	}
	// WithEnv(nil) falls back to the process's environment and does not panic.
	if o := newOptions([]Option{WithEnv(nil)}); o.env == nil {
		t.Error("WithEnv(nil) left no Env")
	}
}
