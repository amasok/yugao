//go:build unix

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

// [review] approve_proposal (#303, openspec/changes/archive/2026-12-23-approve-proposal design.md 1 章): off by
// default, taken only from a file no one else can write whose way is known.

func TestApproveProposalRead(t *testing.T) {
	if settings.Default().Review.ApproveProposal {
		t.Fatal("on by default")
	}
	path := filepath.Join(realDir(t), "config.toml")
	for body, want := range map[string]bool{
		"":                                       false,
		"[review]\nsend = \"pending\"\n":         false,
		"[review]\napprove_proposal = false\n":   false,
		"approve_proposal = true\n":              false, // not in [review]
		"[agent]\napprove_proposal = true\n":     false,
		"[review]\napprove_proposal = true\n":    true,
		"[review]\n\"approve_proposal\" = true ": true,
	} {
		writeAt(t, path, body)
		cfg, err := LoadFile(path)
		if err != nil || cfg.Review.ApproveProposal != want || cfg.ApproveProposalRefused != "" {
			t.Errorf("%q: %v, refused %q, %v", body, cfg.Review.ApproveProposal, cfg.ApproveProposalRefused, err)
		}
		if want != slices.Equal(cfg.ReadChain, []string{path}) {
			t.Errorf("%q: chain = %v", body, cfg.ReadChain)
		}
	}
	// No file at all.
	if cfg, err := LoadFile(filepath.Join(realDir(t), "none.toml")); err != nil || cfg.Review.ApproveProposal {
		t.Errorf("no file: %v, %v", cfg.Review.ApproveProposal, err)
	}
}

func TestAttackApproveProposalWritableByOthers(t *testing.T) {
	path := filepath.Join(realDir(t), "config.toml")
	writeAt(t, path, "[review]\napprove_proposal = true\nsend = \"pending\"\n")
	for _, mode := range []os.FileMode{0o620, 0o602, 0o666} {
		if err := os.Chmod(path, mode); err != nil {
			t.Fatal(err)
		}
		cfg, err := LoadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if cfg.Review.ApproveProposal || cfg.ApproveProposalRefused == "" || !cfg.Review.Pending() {
			t.Errorf("%o: %+v, refused %q", mode, cfg.Review, cfg.ApproveProposalRefused)
		}
		if strings.Contains(cfg.ApproveProposalRefused, filepath.Dir(path)) {
			t.Errorf("the reason has the path: %q", cfg.ApproveProposalRefused)
		}
	}
}

// Settings with a mistake, or of another type, never turn it on.
func TestAttackApproveProposalFromBadSettings(t *testing.T) {
	path := filepath.Join(realDir(t), "config.toml")
	const on = "[review]\napprove_proposal = true\n"
	for body, refused := range map[string]bool{
		on + "[ui]\ntheme = \"pink\"\n": true, // a check fails
		on + "send = \"later\"\n":       true,
		// Not TOML: said only to who wrote that it is on.
		on + "[ui\n": true,
		"[review]\napprove_proposal = \"true\"\n":    true,
		"[review]\napprove_proposal = 1\n":           false,
		on + "approve_proposal = true\n":             true, // twice
		on + "[mcp]\nrepos = \"acme/api\"\n":         true,
		"[ui\n":                                      false,
		"[review]\napprove_proposal = false\n[ui\n":  false,
		"[review]\n# approve_proposal = true\n[ui\n": false,
		on + strings.Repeat("# x\n", MaxFileSize/4):  false,
	} {
		writeAt(t, path, body)
		cfg, err := LoadFile(path)
		if err == nil || cfg.Review.ApproveProposal || (cfg.ApproveProposalRefused != "") != refused {
			t.Errorf("%.60q: %v, refused %q, %v", body, cfg.Review.ApproveProposal, cfg.ApproveProposalRefused, err)
		}
	}
}

// A refused [mcp] repos beside it does not empty the way the setting's guard looks at
// (nor does the setting bring the refused repos back).
func TestAttackApproveProposalKeepsTheWay(t *testing.T) {
	dir := realDir(t)
	real := filepath.Join(dir, "repo", "config.toml")
	path := filepath.Join(dir, "config.toml")
	var names []string
	for i := range settings.MaxMCPRepos + 1 {
		names = append(names, fmt.Sprintf("%q", fmt.Sprintf("acme/r%d", i)))
	}
	writeAt(t, real, "[review]\napprove_proposal = true\n[mcp]\nrepos = ["+strings.Join(names, ",")+"]\n")
	if err := os.Symlink(real, path); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.Review.ApproveProposal || cfg.MCP.Repos != nil || cfg.MCPReposRefused == "" {
		t.Errorf("approve %v, repos %d, refused %q", cfg.Review.ApproveProposal, len(cfg.MCP.Repos), cfg.MCPReposRefused)
	}
	if !slices.Equal(cfg.ReadChain, []string{path, real}) {
		t.Errorf("chain = %v", cfg.ReadChain)
	}
}

// The way must end at the file that was read: one swapped in between is refused.
func TestAttackApproveProposalSwapped(t *testing.T) {
	dir := realDir(t)
	path, other := filepath.Join(dir, "config.toml"), filepath.Join(dir, "other.toml")
	writeAt(t, path, "")
	writeAt(t, other, "")
	fi, err := os.Stat(other)
	if err != nil {
		t.Fatal(err)
	}
	cfg := settings.Default()
	cfg.Review.ApproveProposal = true
	checkApproveProposal(&cfg, path, fi)
	if cfg.Review.ApproveProposal || cfg.ApproveProposalRefused == "" || cfg.ReadChain != nil {
		t.Errorf("another file: %v %q %v", cfg.Review.ApproveProposal, cfg.ApproveProposalRefused, cfg.ReadChain)
	}
}
