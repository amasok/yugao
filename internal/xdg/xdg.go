// Package xdg says where the tool's folders are, following the XDG base directories (also
// on macOS): $XDG_CONFIG_HOME/yugao or ~/.config/yugao, and the same for data and cache.
//
// It reads only environment variables and the home directory, and creates nothing, so any
// layer may use it (like termsafe).
//
// In a test binary it refuses to give the user's own folders (see guard): the tests run
// with HOME and the XDG folders moved to a temporary directory (internal/testguard), and a
// folder of the real home means that something bypassed that, which could cost a user their
// store.db.
package xdg

import (
	"fmt"
	"os/user"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/env"
)

// AppName is the name of the tool's own folder in each base directory.
const AppName = "yugao"

// ConfigHome, DataHome and CacheHome are the base directories the tool's folders are made
// in: $XDG_CONFIG_HOME, $XDG_DATA_HOME, $XDG_CACHE_HOME, or their defaults in the home
// folder (~/.config, ~/.local/share, ~/.cache). Every variable is read from e.
func ConfigHome(e env.Env) string { return base(e, "XDG_CONFIG_HOME", ".config") }
func DataHome(e env.Env) string   { return base(e, "XDG_DATA_HOME", filepath.Join(".local", "share")) }
func CacheHome(e env.Env) string  { return base(e, "XDG_CACHE_HOME", ".cache") }

// StateHome is $XDG_STATE_HOME or ~/.local/state.
func StateHome(e env.Env) string {
	return base(e, "XDG_STATE_HOME", filepath.Join(".local", "state"))
}

// RuntimeDir is $XDG_RUNTIME_DIR when it is an absolute path, else "" (it has no default:
// the caller checks the folder is its own before using it).
func RuntimeDir(e env.Env) string {
	d := env.Get(e, "XDG_RUNTIME_DIR")
	if !filepath.IsAbs(d) {
		return ""
	}
	return filepath.Clean(d)
}

// WebRunDirs are the folders the cross-repo `yugao web`'s lock and socket may be in, in the
// order they are tried (openspec/changes/archive/2026-12-15-web-anywhere design-open.md 2.1):
// $XDG_RUNTIME_DIR/yugao (when $XDG_RUNTIME_DIR is an absolute path) and
// $XDG_STATE_HOME/yugao/run. Paths only: nothing is made or checked.
func WebRunDirs(e env.Env) []string {
	var out []string
	if rt := RuntimeDir(e); rt != "" {
		out = append(out, filepath.Join(rt, AppName))
	}
	if st := StateDir(e); st != "" {
		out = append(out, filepath.Join(st, "run"))
	}
	return out
}

// StateDir is $XDG_STATE_HOME/yugao or ~/.local/state/yugao (state kept across runs, such
// as how many syncs the agents asked for).
func StateDir(e env.Env) string { return under(StateHome(e), AppName) }

// ConfigDir is $XDG_CONFIG_HOME/yugao or ~/.config/yugao.
func ConfigDir(e env.Env) string { return under(ConfigHome(e), AppName) }

// DataDir is $XDG_DATA_HOME/yugao or ~/.local/share/yugao.
func DataDir(e env.Env) string { return under(DataHome(e), AppName) }

// CacheDir is $XDG_CACHE_HOME/yugao or ~/.cache/yugao.
func CacheDir(e env.Env) string { return under(CacheHome(e), AppName) }

// ConfigFile is the settings file, config.toml in ConfigDir.
func ConfigFile(e env.Env) string { return under(ConfigDir(e), "config.toml") }

// OwnDirs is every folder that holds the tool's own files (the store, the settings, the
// cache): the config, data and cache folders. One not known is "".
func OwnDirs(e env.Env) []string { return []string{ConfigDir(e), DataDir(e), CacheDir(e)} }

// Known reports whether every base directory is known: false when one is decided by the
// home folder and e has no absolute home folder (HOME unset, empty or relative). The entry
// points refuse to run then (config.CheckHome) rather than use the working directory.
func Known(e env.Env) bool {
	return ConfigHome(e) != "" && DataHome(e) != "" && CacheHome(e) != "" && StateHome(e) != ""
}

// under is elem in folder b, or "" when b is not known ("": never a path relative to the
// working directory).
func under(b string, elem ...string) string {
	if b == "" {
		return ""
	}
	return filepath.Join(append([]string{b}, elem...)...)
}

// base is $name when it is an absolute path, else fallback in the home folder, read from
// e. A relative $name or home folder is ignored, as the XDG base directory specification
// says for the variables: it would be read from the working directory, a repository an
// agent may write to (#230). With no absolute home folder it is "" (not known).
func base(e env.Env, name, fallback string) string {
	b := env.Get(e, name)
	if b == "" || !filepath.IsAbs(b) {
		home, err := env.Home(e)
		if err != nil || !filepath.IsAbs(home) {
			return ""
		}
		b = filepath.Join(home, fallback)
	}
	guard(b)
	return b
}

// TestguardEnv is testguard.EnvDir (xdg uses the standard library only, so it is repeated
// here; a test of testguard checks that they are the same).
const TestguardEnv = "YUGAO_TESTGUARD_DIR"

// realDirs are, in a test binary, the tool's folders of the user who runs the tests, as
// they were before any test could move HOME or the XDG folders: package variables are set
// before TestMain runs. Outside tests it is empty.
var realDirs = userDirs()

// userDirs returns the tool's folders under the default base directories of the real home
// (from $HOME and from the user database, in case they differ) and under the XDG folders
// set when the test binary started (unless it was started by a guarded test), with
// symbolic links resolved as well. It returns nil outside a test binary.
func userDirs() []string {
	if !testing.Testing() {
		return nil
	}
	// The process's own environment, whatever Env the callers are given: this guards the
	// real folders of the person running the tests (openspec/changes/archive/2026-12-14-test-env design.md
	// 2 章, the one exception).
	osEnv := env.OS()
	var bases []string
	var homes []string
	if h, err := env.Home(osEnv); err == nil {
		homes = append(homes, h)
	}
	if u, err := user.Current(); err == nil && u.HomeDir != "" {
		homes = append(homes, u.HomeDir)
	}
	for _, h := range homes {
		bases = append(bases, filepath.Join(h, ".config"), filepath.Join(h, ".local", "share"), filepath.Join(h, ".cache"),
			filepath.Join(h, ".local", "state"))
	}
	// A process started by a guarded test (testguard) inherits the test's XDG folders:
	// they are temporary, not the user's.
	if env.Get(osEnv, TestguardEnv) == "" {
		for _, name := range []string{"XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_CACHE_HOME", "XDG_STATE_HOME"} {
			if v := env.Get(osEnv, name); v != "" {
				bases = append(bases, v)
			}
		}
	}
	var out []string
	add := func(d string) {
		d = filepath.Clean(d)
		for _, o := range out {
			if o == d {
				return
			}
		}
		out = append(out, d)
	}
	for _, b := range bases {
		d := filepath.Join(b, AppName)
		add(d)
		if r, err := filepath.EvalSymlinks(b); err == nil {
			add(filepath.Join(r, AppName))
		}
	}
	return out
}

// guard panics, in a test binary, when the base directory b would put one of the tool's
// folders at (or inside) one of the user's own (realDirs): a test must never read or write
// the user's store or settings. The tests point HOME and the XDG folders at a temporary
// directory first (internal/testguard); a test that sets its own XDG folders uses
// t.TempDir. Symbolic links in b are resolved too, so a link to the real folder is caught.
func guard(b string) {
	if len(realDirs) == 0 {
		return
	}
	cands := []string{filepath.Clean(b)}
	if r, err := filepath.EvalSymlinks(b); err == nil {
		cands = append(cands, r)
	}
	for _, c := range cands {
		d := filepath.Join(c, AppName)
		for _, real := range realDirs {
			if within(d, real) {
				panic(fmt.Sprintf("xdg: a test reached the user's own folder %s (base directory %q): point HOME and the XDG folders at a temporary directory (internal/testguard)", real, b))
			}
		}
	}
}

// within reports whether path p is dir or inside it.
func within(p, dir string) bool {
	rel, err := filepath.Rel(dir, p)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}
