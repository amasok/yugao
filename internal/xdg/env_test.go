package xdg

import (
	"path/filepath"
	"testing"

	"github.com/amasok/yugao/internal/env"
)

// The folders come from the Env given, not from the process's environment: the process's
// own HOME and XDG values differ and lose (openspec/changes/archive/2026-12-14-test-env design.md 2 章).
func TestDirsReadTheEnv(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("XDG_STATE_HOME", t.TempDir())

	home := t.TempDir()
	e := env.Map(map[string]string{"HOME": home})
	for name, tc := range map[string]struct {
		got  func(env.Env) string
		want string
	}{
		"config": {ConfigDir, filepath.Join(home, ".config", AppName)},
		"data":   {DataDir, filepath.Join(home, ".local", "share", AppName)},
		"cache":  {CacheDir, filepath.Join(home, ".cache", AppName)},
		"state":  {StateDir, filepath.Join(home, ".local", "state", AppName)},
	} {
		if got := tc.got(e); got != tc.want {
			t.Errorf("%s from the Env's HOME: %q, want %q", name, got, tc.want)
		}
	}

	base := t.TempDir()
	e = env.Map(map[string]string{
		"HOME":            home,
		"XDG_CONFIG_HOME": filepath.Join(base, "c"),
		"XDG_DATA_HOME":   filepath.Join(base, "d"),
		"XDG_CACHE_HOME":  filepath.Join(base, "k"),
		"XDG_STATE_HOME":  filepath.Join(base, "s"),
	})
	for name, tc := range map[string]struct {
		got  func(env.Env) string
		want string
	}{
		"config": {ConfigDir, filepath.Join(base, "c", AppName)},
		"data":   {DataDir, filepath.Join(base, "d", AppName)},
		"cache":  {CacheDir, filepath.Join(base, "k", AppName)},
		"state":  {StateDir, filepath.Join(base, "s", AppName)},
		"file":   {ConfigFile, filepath.Join(base, "c", AppName, "config.toml")},
	} {
		if got := tc.got(e); got != tc.want {
			t.Errorf("%s from the Env's XDG: %q, want %q", name, got, tc.want)
		}
	}
}
