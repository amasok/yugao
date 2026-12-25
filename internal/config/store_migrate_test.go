//go:build unix

package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/settings"
)

// [store] migrate (#377, openspec/changes/archive/2026-12-25-store-auto-migrate design.md 2・5.1 章): "ask" by
// default, "auto" taken only from a file no one else can write whose way is known.

const storeAuto = "[store]\nmigrate = \"auto\"\n"

func TestStoreMigrateRead(t *testing.T) {
	if d := settings.Default().Store; d.Auto() || d.Migrate != settings.StoreMigrateAsk {
		t.Fatalf("default = %+v, want ask", d)
	}
	path := filepath.Join(realDir(t), "config.toml")
	for body, want := range map[string]bool{
		"":                              false,
		"[store]\n":                     false,
		"[store]\nmigrate = \"ask\"\n":  false,
		"[store]\nmigrate = \"\"\n":     false,
		"migrate = \"auto\"\n":          false, // not in [store]
		"[ui]\nmigrate = \"auto\"\n":    false,
		storeAuto:                       true,
		"[store]\n\"migrate\" = 'auto'": true,
	} {
		writeAt(t, path, body)
		cfg, err := LoadFile(path)
		if err != nil {
			t.Fatalf("%q: %v", body, err)
		}
		if cfg.Store.Auto() != want || cfg.StoreMigrateRefused != "" {
			t.Errorf("%q: %+v, refused %q, want auto %v", body, cfg.Store, cfg.StoreMigrateRefused, want)
		}
		if !want && cfg.Store.Migrate != settings.StoreMigrateAsk {
			t.Errorf("%q: migrate = %q, want ask", body, cfg.Store.Migrate)
		}
		if want && len(cfg.ReadChain) == 0 {
			t.Errorf("%q: the way to the file is not kept", body)
		}
	}
}

// A value that is neither is a mistake of the settings (the TUI does not open), and
// nothing is migrated unasked from settings with a mistake.
func TestStoreMigrateBadValue(t *testing.T) {
	path := filepath.Join(realDir(t), "config.toml")
	for _, body := range []string{
		"[store]\nmigrate = \"always\"\n",
		"[store]\nmigrate = \"AUTO\"\n",
		"[store]\nmigrate = \"auto \"\n",
		"[store]\nmigrate = true\n",
		"[store]\nmigrate = [\"auto\"]\n",
		storeAuto + "[ui]\ntheme = \"pink\"\n",
		storeAuto + "[ui\n",
		storeAuto + "migrate = \"auto\"\n", // twice
	} {
		writeAt(t, path, body)
		cfg, err := LoadFile(path)
		if err == nil {
			t.Errorf("%q: no error", body)
		}
		if cfg.Store.Auto() || cfg.Store.Migrate != settings.StoreMigrateAsk {
			t.Errorf("%q: %+v, want ask", body, cfg.Store)
		}
		if err != nil && strings.Contains(body, "always") && !strings.Contains(err.Error(), "store.migrate") {
			t.Errorf("%q: the error does not name the setting: %v", body, err)
		}
	}
}

func TestAttackStoreMigrateWritableByOthers(t *testing.T) {
	path := filepath.Join(realDir(t), "config.toml")
	writeAt(t, path, storeAuto+"[review]\nsend = \"pending\"\n")
	for _, mode := range []os.FileMode{0o620, 0o602, 0o666} {
		if err := os.Chmod(path, mode); err != nil {
			t.Fatal(err)
		}
		cfg, err := LoadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if cfg.Store.Auto() || cfg.StoreMigrateRefused == "" || !cfg.Review.Pending() {
			t.Errorf("%o: %+v, refused %q", mode, cfg.Store, cfg.StoreMigrateRefused)
		}
		if strings.Contains(cfg.StoreMigrateRefused, filepath.Dir(path)) {
			t.Errorf("%o: the reason has a path: %q", mode, cfg.StoreMigrateRefused)
		}
	}
	// "ask" from such a file is refused nothing, and nothing is said.
	writeAt(t, path, "[store]\nmigrate = \"ask\"\n")
	if err := os.Chmod(path, 0o666); err != nil {
		t.Fatal(err)
	}
	if cfg, err := LoadFile(path); err != nil || cfg.StoreMigrateRefused != "" {
		t.Errorf("ask: refused %q, %v", cfg.StoreMigrateRefused, err)
	}
}

// The way is kept whatever became of [mcp] repos (its refusal empties it), and a file
// other than the one that was read is refused.
func TestAttackStoreMigrateTheWay(t *testing.T) {
	dir := realDir(t)
	real := filepath.Join(dir, "dots", "config.toml")
	path := filepath.Join(dir, "config.toml")
	var names []string
	for range settings.MaxMCPRepos + 1 {
		names = append(names, `"acme/r"`)
	}
	writeAt(t, real, storeAuto+"[mcp]\nrepos = ["+strings.Join(names, ",")+"]\n")
	if err := os.Symlink(real, path); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.MCPReposRefused == "" || !cfg.Store.Auto() {
		t.Fatalf("mcp refused %q, store %+v", cfg.MCPReposRefused, cfg.Store)
	}
	if len(cfg.ReadChain) != 2 || cfg.ReadChain[0] != path || cfg.ReadChain[1] != real {
		t.Errorf("way = %v, want the link and the file", cfg.ReadChain)
	}

	other := filepath.Join(dir, "other.toml")
	writeAt(t, other, "")
	fi, err := os.Stat(other)
	if err != nil {
		t.Fatal(err)
	}
	c := settings.Default()
	c.Store.Migrate = settings.StoreMigrateAuto
	checkStoreMigrate(&c, path, fi)
	if c.Store.Auto() || c.StoreMigrateRefused == "" || c.ReadChain != nil {
		t.Errorf("another file: %+v %q %v", c.Store, c.StoreMigrateRefused, c.ReadChain)
	}
}
