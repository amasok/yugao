package config

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

// A way of more than 40 links is refused, not followed for ever.
func TestMCPReposChainTooManyLinks(t *testing.T) {
	dir := realDir(t)
	writeAt(t, filepath.Join(dir, "l0"), "[mcp]\nrepos = [\"acme/api\"]\n")
	for i := 1; i <= maxChainLinks+1; i++ {
		if err := os.Symlink(fmt.Sprintf("l%d", i-1), filepath.Join(dir, fmt.Sprintf("l%d", i))); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := ReadChain(filepath.Join(dir, fmt.Sprintf("l%d", maxChainLinks+1))); err == nil {
		t.Fatal("41 links: no error")
	}
	if c, err := ReadChain(filepath.Join(dir, fmt.Sprintf("l%d", maxChainLinks))); err != nil || len(c) != maxChainLinks+1 {
		t.Fatalf("40 links: %d, %v", len(c), err)
	}
}

// A loop of links is refused.
func TestMCPReposChainLoop(t *testing.T) {
	dir := realDir(t)
	if err := os.Symlink("b", filepath.Join(dir, "a")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("a", filepath.Join(dir, "b")); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadChain(filepath.Join(dir, "a")); err == nil {
		t.Fatal("a loop: no error")
	}
}

// The file read must be the one at the end of the way: when they differ (a link moved
// between the read and the walk), [mcp] repos is not used.
func TestMCPReposReadFileIsTheChainsEnd(t *testing.T) {
	dir := realDir(t)
	a := filepath.Join(dir, "a.toml")
	b := filepath.Join(dir, "b.toml")
	writeAt(t, a, "[mcp]\nrepos = [\"acme/api\"]\n")
	writeAt(t, b, "[mcp]\nrepos = [\"acme/api\"]\n")
	link := filepath.Join(dir, "config.toml")
	if err := os.Symlink("b.toml", link); err != nil {
		t.Fatal(err)
	}
	fa, err := os.Stat(a)
	if err != nil {
		t.Fatal(err)
	}
	cfg := LoadFileForTests(t, link)
	if cfg.MCP.Repos == nil {
		t.Fatalf("the link itself: refused %q", cfg.MCPReposRefused)
	}
	// As if a.toml had been read and the link then pointed to b.toml.
	cfg.MCPReposRefused, cfg.ReadChain = "", nil
	checkMCPRepos(&cfg, link, fa)
	if cfg.MCP.Repos != nil || cfg.MCPReposRefused == "" {
		t.Errorf("swapped: repos %v, refused %q", cfg.MCP.Repos, cfg.MCPReposRefused)
	}
}

// LoadFileForTests is LoadFile that must not fail.
func LoadFileForTests(t *testing.T, path string) Config {
	t.Helper()
	cfg, err := LoadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}
