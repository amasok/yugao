//go:build unix

package wire

import (
	"path/filepath"
	"testing"

	"github.com/amasok/yugao/internal/env"
)

func realTemp(t *testing.T) string {
	t.Helper()
	d, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// The home of Services built without HOME in the Env is none: building them neither fails
// nor reads the process's HOME (newOptions, once).
func TestAttackNewOptionsHomeDecidedOnce(t *testing.T) {
	t.Parallel()
	e := noHomeEnv(t)
	o := newOptions([]Option{WithEnv(e)})
	if o.home != "" {
		t.Fatalf("home %q", o.home)
	}
	// An empty HOME is the same as none.
	if o := newOptions([]Option{WithEnv(env.Map(map[string]string{"HOME": ""}))}); o.home != "" {
		t.Errorf("empty HOME: home %q", o.home)
	}
	// A relative HOME is none too: not the working directory (#230).
	if o := newOptions([]Option{WithEnv(env.Map(map[string]string{"HOME": "."}))}); o.home != "" {
		t.Errorf("relative HOME: home %q", o.home)
	}
	// The Env decides, not the process's HOME (testguard's private folder).
	mine := t.TempDir()
	o = newOptions([]Option{WithEnv(env.Map(map[string]string{"HOME": mine}))})
	if reg, err := o.registry(); o.home != mine || reg == nil || err != nil {
		t.Errorf("home %q, want %q (registry %v)", o.home, mine, err)
	}
	// WithEnv(nil) falls back to the process's environment and does not panic.
	if o := newOptions([]Option{WithEnv(nil)}); o.env == nil {
		t.Error("WithEnv(nil) left no Env")
	}
}
