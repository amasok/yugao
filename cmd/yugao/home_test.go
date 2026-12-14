package main

import (
	"path/filepath"
	"testing"
)

// homeShort writes the home given (the Env's, from wire) as ~, and nothing without one:
// the process's own home is not read (openspec/changes/archive/2026-12-14-test-env design.md 2.1).
func TestHomeShortUsesTheHomeGiven(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	p := filepath.Join(home, "yugao", "config.toml")
	if got := homeShort(p, ""); got != p {
		t.Errorf("no home: %q, want %q", got, p)
	}
	other := t.TempDir()
	q := filepath.Join(other, "config.toml")
	if got, want := homeShort(q, other), filepath.Join("~", "config.toml"); got != want {
		t.Errorf("home given: %q, want %q", got, want)
	}
	if got := homeShort(other+"x/a", other); got != other+"x/a" {
		t.Errorf("a sibling folder: %q", got)
	}
}
