package config

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/settings"
	"github.com/amasok/yugao/internal/termsafe"
	"github.com/amasok/yugao/internal/testguard"
)

func TestMain(m *testing.M) { testguard.Main(m) }

func writeConfig(t *testing.T, body string) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	path := filepath.Join(dir, "yugao", "config.toml")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// Without a file, the defaults.
func TestLoadMissingIsDefault(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	cfg, err := Load(env.OS())
	if err != nil || !reflect.DeepEqual(cfg, settings.Default()) {
		t.Fatalf("Load = %+v, %v", cfg, err)
	}
}

// Without an absolute home folder (#230) the working directory's .config/yugao/config.toml
// (a repository's, an agent's to write) is not read: the defaults, and CheckHome refuses.
func TestLoadNoHomeReadsNothing(t *testing.T) {
	wd := t.TempDir()
	if err := os.MkdirAll(filepath.Join(wd, ".config", "yugao"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wd, ".config", "yugao", "config.toml"), []byte("[agent]\ncommand = [\"/bin/sh\"]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Chdir(wd)
	for _, m := range []map[string]string{nil, {"HOME": ""}, {"HOME": "."}, {"HOME": ".", "XDG_CONFIG_HOME": ".config"}} {
		e := env.Map(m)
		cfg, err := Load(e)
		if err != nil || !reflect.DeepEqual(cfg, settings.Default()) {
			t.Errorf("%v: Load = %+v, %v", m, cfg, err)
		}
		if err := CheckHome(e); err != ErrNoHome {
			t.Errorf("%v: CheckHome = %v", m, err)
		}
	}
	if err := CheckHome(env.Map(map[string]string{"HOME": t.TempDir()})); err != nil {
		t.Errorf("absolute HOME: %v", err)
	}
	if got := i18n.Message(i18n.En, ErrNoHome); !strings.Contains(got, "absolute") {
		t.Errorf("en = %q", got)
	}
}

// The file is $XDG_CONFIG_HOME/yugao/config.toml, and what it sets wins over the defaults.
func TestLoadReadsTheFile(t *testing.T) {
	path := writeConfig(t, "[ui]\neditor = \"nvim\"\ntheme = \"dark\"\n# unknown keys are ignored\n[future]\nx = 1\n")
	if FilePath(env.OS()) != path {
		t.Errorf("FilePath = %q, want %q", FilePath(env.OS()), path)
	}
	cfg, err := Load(env.OS())
	if err != nil {
		t.Fatal(err)
	}
	if cfg.UI.Editor != "nvim" || cfg.UI.Theme != "dark" {
		t.Errorf("cfg = %+v", cfg)
	}
}

// [review] send is "submit" by default, and "pending" is read (design-pending.md 1 章).
func TestLoadReviewSend(t *testing.T) {
	if d := settings.Default(); d.Review.Send != settings.SendSubmit || d.Review.Pending() {
		t.Errorf("default send = %q", d.Review.Send)
	}
	writeConfig(t, "[review]\nsend = \"pending\"\n")
	cfg, err := Load(env.OS())
	if err != nil || !cfg.Review.Pending() {
		t.Fatalf("cfg = %+v, %v", cfg.Review, err)
	}
	writeConfig(t, "[review]\nsend = \"submit\"\n")
	if cfg, err = Load(env.OS()); err != nil || cfg.Review.Pending() {
		t.Fatalf("cfg = %+v, %v", cfg.Review, err)
	}
}

// [merge] cleanup: not there is nil (every step chosen), [] none, and a step not known is
// refused (#258).
func TestLoadMergeCleanup(t *testing.T) {
	for body, want := range map[string][]string{
		"[merge]\n":               nil,
		"[merge]\ncleanup = []\n": {},
		"[merge]\ncleanup = [\"worktree\", \"branch\", \"gh_branch\", \"base\", \"fix\"]\n": {"worktree", "branch", "gh_branch", "base", "fix"},
	} {
		writeConfig(t, body)
		cfg, err := Load(env.OS())
		if err != nil || (cfg.Merge.Cleanup == nil) != (want == nil) || !slices.Equal(cfg.Merge.Cleanup, want) {
			t.Errorf("%q: %#v, %v", body, cfg.Merge.Cleanup, err)
		}
	}
	writeConfig(t, "[merge]\ncleanup = [\"worktree\", \"home\x1b]52\"]\n")
	if _, err := Load(env.OS()); err == nil {
		t.Error("a step not known taken")
	}
	writeConfig(t, "[merge]\ncleanup = [\"worktree\", \"home\"]\n")
	if _, err := Load(env.OS()); err == nil || !strings.Contains(err.Error(), "merge.cleanup") {
		t.Errorf("err = %v", err)
	}
}

// [ui] remote_open is true when not set, and false turns the TUI's socket's opens off
// (tui-open design.md 7 章).
func TestLoadRemoteOpen(t *testing.T) {
	if !settings.Default().UI.RemoteOpens() {
		t.Error("default: off")
	}
	for body, want := range map[string]bool{"[ui]\nremote_open = false\n": false, "[ui]\nremote_open = true\n": true, "[ui]\n": true} {
		writeConfig(t, body)
		cfg, err := Load(env.OS())
		if err != nil || cfg.UI.RemoteOpens() != want {
			t.Errorf("%q: %v, %v", body, cfg.UI.RemoteOpens(), err)
		}
	}
	writeConfig(t, "[ui]\nremote_open = \"no\"\n")
	if _, err := Load(env.OS()); err == nil {
		t.Error("a string taken")
	}
}

// [ghq] protocol and bare are read (ghq-anywhere design-github.md 4 章); neither is set by
// default, and an unknown protocol is refused.
func TestLoadGhq(t *testing.T) {
	if d := settings.Default(); d.Ghq.SSH() || d.Ghq.Bare {
		t.Errorf("default ghq = %+v", d.Ghq)
	}
	writeConfig(t, "[ghq]\nprotocol = \"ssh\"\nbare = true\n")
	cfg, err := Load(env.OS())
	if err != nil || !cfg.Ghq.SSH() || !cfg.Ghq.Bare {
		t.Fatalf("cfg = %+v, %v", cfg.Ghq, err)
	}
	writeConfig(t, "[ghq]\nprotocol = \"git\"\n")
	if _, err := Load(env.OS()); err == nil || !strings.Contains(err.Error(), "ghq.protocol") {
		t.Fatalf("protocol git: err = %v", err)
	}
}

// A broken file, an unknown value, a file too large or not a regular file is an error,
// and the error is terminal-safe.
func TestLoadErrors(t *testing.T) {
	for name, body := range map[string]string{
		"not TOML":      "[ui\n",
		"wrong type":    "[ui]\ntheme = 1\n",
		"unknown theme": "[ui]\ntheme = \"neon\x1b]52;c;x\x07\"\n",
		"unknown send":  "[review]\nsend = \"draft\x1b]52;c;x\x07\"\n",
		"too large":     "# " + strings.Repeat("x", MaxFileSize) + "\n",
	} {
		t.Run(name, func(t *testing.T) {
			writeConfig(t, body)
			_, err := Load(env.OS())
			if err == nil {
				t.Fatal("no error")
			}
			if !termsafe.Safe(err.Error()) {
				t.Errorf("error is not terminal-safe: %q", err)
			}
		})
	}
	t.Run("a folder", func(t *testing.T) {
		dir := t.TempDir()
		t.Setenv("XDG_CONFIG_HOME", dir)
		if err := os.MkdirAll(filepath.Join(dir, "yugao", "config.toml"), 0o700); err != nil {
			t.Fatal(err)
		}
		if _, err := Load(env.OS()); err == nil {
			t.Fatal("a folder was read as the settings")
		}
	})
}

// The folders follow XDG.
func TestDirs(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", "/c")
	t.Setenv("XDG_DATA_HOME", "/d")
	t.Setenv("XDG_CACHE_HOME", "/k")
	if ConfigDir(env.OS()) != filepath.FromSlash("/c/yugao") || DataDir(env.OS()) != filepath.FromSlash("/d/yugao") || CacheDir(env.OS()) != filepath.FromSlash("/k/yugao") {
		t.Errorf("dirs = %q %q %q", ConfigDir(env.OS()), DataDir(env.OS()), CacheDir(env.OS()))
	}
}
