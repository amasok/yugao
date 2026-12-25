//go:build unix

package config

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"unicode"
)

// The reason said for a hostile [open] command holds no control, direction or line break
// character, and is short (#395, design.md 2 章・3.3).
func TestAttackOpenCommandReason(t *testing.T) {
	path := filepath.Join(realDir(t), "config.toml")
	for _, mark := range []string{
		`\u001b[31m`, `\u001b]0;t\u0007`, `\u202E`, `\u2066`, `\u2028`, `\u2029`, `\u200B`, `\u0085`, `\u009B31m`, `\n`, `\u0000`,
		strings.Repeat(`\u202E`, 150), strings.Repeat("長", 300),
	} {
		writeAt(t, path, "[open]\ncommand = [\"tool\", \"{target}\", \"{"+mark+"}\"]\n")
		cfg, err := LoadFile(path)
		if err != nil {
			t.Errorf("%.30s: %v", mark, err)
			continue
		}
		why := cfg.OpenCommandRefused
		if cfg.Open.Command != nil || why == "" {
			t.Errorf("%.30s: %q refused %q", mark, cfg.Open.Command, why)
		}
		if strings.ContainsFunc(why, func(r rune) bool { return unicode.IsControl(r) || unicode.In(r, unicode.Cf, unicode.Zl, unicode.Zp) }) {
			t.Errorf("%.30s: the reason has a hidden character: %q", mark, why)
		}
		if n := len([]rune(why)); n > 100 {
			t.Errorf("%.30s: %d characters", mark, n)
		}
	}
}

// A way to config.toml of more links than are followed: refused, whatever the OS opens.
func TestAttackOpenCommandManyLinks(t *testing.T) {
	dir := realDir(t)
	// A link for each folder of the way: the OS counts them, and so does the walk.
	real := filepath.Join(dir, "real.toml")
	writeAt(t, real, openOK)
	prev := real
	for i := range 45 {
		next := filepath.Join(dir, "l"+strconv.Itoa(i))
		if err := os.Symlink(prev, next); err != nil {
			t.Fatal(err)
		}
		prev = next
	}
	cfg, err := LoadFile(prev)
	if err == nil && cfg.Open.Command != nil && len(cfg.ReadChain) == 0 {
		t.Errorf("a command with no way: %q", cfg.Open.Command)
	}
	if err == nil && len(cfg.ReadChain) == 0 && cfg.OpenCommandRefused == "" {
		t.Errorf("neither a way nor a reason: %+v", cfg.Open)
	}
}
