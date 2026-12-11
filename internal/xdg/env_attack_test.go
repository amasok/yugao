package xdg

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/amasok/yugao/internal/env"
)

// The guard that keeps tests away from the user's own folders works on an Env made with
// env.Map too, whatever the process's HOME and XDG variables are: the real home through the
// Env's HOME, the real XDG folders through the Env's XDG variables, and a link to them.
func TestAttackGuardWorksOnMap(t *testing.T) {
	home := realHome(t)
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	cases := map[string]env.Env{
		"HOME":            env.Map(map[string]string{"HOME": home}),
		"XDG_CONFIG_HOME": env.Map(map[string]string{"HOME": t.TempDir(), "XDG_CONFIG_HOME": filepath.Join(home, ".config")}),
		"XDG_DATA_HOME":   env.Map(map[string]string{"HOME": t.TempDir(), "XDG_DATA_HOME": filepath.Join(home, ".local", "share")}),
		"XDG_CACHE_HOME":  env.Map(map[string]string{"HOME": t.TempDir(), "XDG_CACHE_HOME": filepath.Join(home, ".cache")}),
		"XDG_STATE_HOME":  env.Map(map[string]string{"HOME": t.TempDir(), "XDG_STATE_HOME": filepath.Join(home, ".local", "state")}),
		"unclean":         env.Map(map[string]string{"HOME": home + "/../" + filepath.Base(home) + "/."}),
	}
	for name, e := range cases {
		for fn, f := range map[string]func(env.Env) string{
			"ConfigDir": ConfigDir, "DataDir": DataDir, "CacheDir": CacheDir, "StateDir": StateDir, "ConfigFile": ConfigFile,
		} {
			// Only the folder the variable names is the real one: the others are under a
			// temporary HOME. HOME makes every one real.
			real := name == "HOME" || name == "unclean" ||
				(name == "XDG_CONFIG_HOME" && (fn == "ConfigDir" || fn == "ConfigFile")) ||
				(name == "XDG_DATA_HOME" && fn == "DataDir") || (name == "XDG_CACHE_HOME" && fn == "CacheDir") ||
				(name == "XDG_STATE_HOME" && fn == "StateDir")
			if real {
				wantPanic(t, name+" "+fn, func() string { return f(e) })
			} else if got := f(e); got == "" {
				t.Errorf("%s %s: empty", name, fn)
			}
		}
	}
}

// A link to the real home as the Env's HOME is caught too.
func TestAttackGuardResolvesLinksOnMap(t *testing.T) {
	home := realHome(t)
	if _, err := os.Stat(filepath.Join(home, ".config")); err != nil {
		t.Skip("no ~/.config to resolve")
	}
	link := filepath.Join(t.TempDir(), "home")
	if err := os.Symlink(home, link); err != nil {
		t.Fatal(err)
	}
	wantPanic(t, "linked HOME", func() string { return ConfigDir(env.Map(map[string]string{"HOME": link})) })
	linkCfg := filepath.Join(t.TempDir(), "cfg")
	if err := os.Symlink(filepath.Join(home, ".config"), linkCfg); err != nil {
		t.Fatal(err)
	}
	wantPanic(t, "linked XDG_CONFIG_HOME", func() string {
		return ConfigDir(env.Map(map[string]string{"HOME": t.TempDir(), "XDG_CONFIG_HOME": linkCfg}))
	})
}

// An Env without HOME (and without XDG variables) gives folders under ".", not the real
// ones, and does not panic; temporary folders pass the guard.
func TestAttackNoHomeInMap(t *testing.T) {
	t.Setenv("HOME", realHome(t)) // the process's HOME is not used
	e := env.Map(nil)
	for _, got := range []string{ConfigDir(e), DataDir(e), CacheDir(e), StateDir(e), ConfigFile(e)} {
		if filepath.IsAbs(got) {
			t.Errorf("%q is absolute: it was made from some home", got)
		}
	}
	if got := OwnDirs(e); len(got) != 3 {
		t.Errorf("OwnDirs = %q", got)
	}
	tmp := t.TempDir()
	if got := ConfigDir(env.Map(map[string]string{"XDG_CONFIG_HOME": tmp})); got != filepath.Join(tmp, AppName) {
		t.Errorf("ConfigDir = %q", got)
	}
}
