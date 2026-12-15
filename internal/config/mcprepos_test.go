package config

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/settings"
)

// realDir is t.TempDir() with its links resolved (macOS's /var is a link).
func realDir(t *testing.T) string {
	t.Helper()
	d, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func writeAt(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

// [mcp] repos is empty by default, and read with the way to the file when set.
func TestMCPReposRead(t *testing.T) {
	if d := settings.Default(); len(d.MCP.Repos) != 0 {
		t.Fatalf("default repos = %v", d.MCP.Repos)
	}
	dir := realDir(t)
	path := filepath.Join(dir, "config.toml")
	writeAt(t, path, "[mcp]\nrepos = [\"acme/api\", \"acme/web\"]\n")
	cfg, err := LoadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(cfg.MCP.Repos, []string{"acme/api", "acme/web"}) || cfg.MCPReposRefused != "" {
		t.Fatalf("repos = %v, refused %q", cfg.MCP.Repos, cfg.MCPReposRefused)
	}
	if !slices.Equal(cfg.ReadChain, []string{path}) {
		t.Errorf("chain = %v, want [%s]", cfg.ReadChain, path)
	}

	// No [mcp]: no chain either.
	writeAt(t, path, "[ui]\ntheme = \"dark\"\n")
	cfg, err = LoadFile(path)
	if err != nil || cfg.MCP.Repos != nil || cfg.ReadChain != nil || cfg.MCPReposRefused != "" {
		t.Fatalf("cfg = %+v, %v", cfg, err)
	}
}

// The way lists every link passed, a folder's and a file's, then the real file.
func TestMCPReposChainThroughLinks(t *testing.T) {
	dir := realDir(t)
	real := filepath.Join(dir, "dotfiles", "yugao.toml")
	writeAt(t, real, "[mcp]\nrepos = [\"acme/api\"]\n")
	// config/yugao -> other (a folder's link), other/config.toml -> ../dotfiles/yugao.toml
	if err := os.MkdirAll(filepath.Join(dir, "other"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join("..", "dotfiles", "yugao.toml"), filepath.Join(dir, "other", "config.toml")); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "config"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(dir, "other"), filepath.Join(dir, "config", "yugao")); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadFile(filepath.Join(dir, "config", "yugao", "config.toml"))
	if err != nil {
		t.Fatal(err)
	}
	want := []string{filepath.Join(dir, "config", "yugao"), filepath.Join(dir, "other", "config.toml"), real}
	if !slices.Equal(cfg.ReadChain, want) {
		t.Errorf("chain = %v, want %v", cfg.ReadChain, want)
	}
	if len(cfg.MCP.Repos) != 1 {
		t.Errorf("repos = %v", cfg.MCP.Repos)
	}
}

// More than MaxMCPRepos, or a file others can write: none is used, and the other settings
// still are.
func TestMCPReposRefused(t *testing.T) {
	dir := realDir(t)
	path := filepath.Join(dir, "config.toml")
	var names []string
	for i := range settings.MaxMCPRepos + 1 {
		names = append(names, fmt.Sprintf("%q", fmt.Sprintf("acme/r%d", i)))
	}
	writeAt(t, path, "[ui]\ntheme = \"dark\"\n[mcp]\nrepos = ["+strings.Join(names, ",")+"]\n")
	cfg, err := LoadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.MCP.Repos != nil || cfg.MCPReposRefused == "" || cfg.UI.Theme != "dark" || cfg.ReadChain != nil {
		t.Errorf("101: repos %d, refused %q, theme %q", len(cfg.MCP.Repos), cfg.MCPReposRefused, cfg.UI.Theme)
	}

	writeAt(t, path, "[mcp]\nrepos = [\"acme/api\"]\n")
	if err := os.Chmod(path, 0o666); err != nil {
		t.Fatal(err)
	}
	cfg, err = LoadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.MCP.Repos != nil || cfg.MCPReposRefused == "" {
		t.Errorf("0666: repos %v, refused %q", cfg.MCP.Repos, cfg.MCPReposRefused)
	}
	if strings.Contains(cfg.MCPReposRefused, dir) {
		t.Errorf("the reason has the path: %q", cfg.MCPReposRefused)
	}
}

// Settings refused by their checks use no [mcp] repos.
func TestMCPReposNotFromInvalidSettings(t *testing.T) {
	path := filepath.Join(realDir(t), "config.toml")
	writeAt(t, path, "[ui]\ntheme = \"pink\"\n[mcp]\nrepos = [\"acme/api\"]\n")
	cfg, err := LoadFile(path)
	if err == nil || cfg.MCP.Repos != nil {
		t.Fatalf("repos = %v, err %v", cfg.MCP.Repos, err)
	}
}
