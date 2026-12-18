package config

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/env"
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
