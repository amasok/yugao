//go:build !windows

package ghq

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/env"
)

// Roots reads PATH, GHQ_ROOT and HOME from the Env it is given, not from the process: the
// process holds other values, and the Env's win (openspec/changes/archive/2026-12-14-test-env tasks.md 1.10).
func TestRootsReadsTheEnv(t *testing.T) {
	t.Run("ghq in the Env's PATH", func(t *testing.T) {
		mine := realDir(t, "mine")
		other := realDir(t, "other")
		fakeGhq(t, "echo "+other+"\n") // the process's PATH
		e := env.Map(map[string]string{"PATH": fakePath(t, "echo "+mine+"\n"), "GIT_CONFIG_GLOBAL": os.DevNull})
		if got := Roots(context.Background(), e); !slices.Equal(got, []string{mine}) {
			t.Fatalf("Roots = %q, want %q", got, mine)
		}
	})
	t.Run("GHQ_ROOT", func(t *testing.T) {
		mine := realDir(t, "mine")
		fakeGhq(t, "")
		t.Setenv("GHQ_ROOT", realDir(t, "other"))
		e := env.Map(map[string]string{"PATH": fakePath(t, ""), "GHQ_ROOT": mine, "GIT_CONFIG_GLOBAL": os.DevNull})
		if got := Roots(context.Background(), e); !slices.Equal(got, []string{mine}) {
			t.Fatalf("Roots = %q, want %q", got, mine)
		}
	})
	t.Run("home", func(t *testing.T) {
		home := realDir(t, "home")
		g := filepath.Join(home, "ghq")
		if err := os.Mkdir(g, 0o700); err != nil {
			t.Fatal(err)
		}
		fakeGhq(t, "")
		t.Setenv("GHQ_ROOT", realDir(t, "other"))
		e := env.Map(map[string]string{"PATH": fakePath(t, ""), "HOME": home, "GIT_CONFIG_GLOBAL": os.DevNull})
		if got := Roots(context.Background(), e); !slices.Equal(got, []string{g}) {
			t.Fatalf("Roots = %q, want %q", got, g)
		}
		// No HOME in the Env: no ~/ghq, though the process has a home.
		e = env.Map(map[string]string{"PATH": fakePath(t, ""), "GIT_CONFIG_GLOBAL": os.DevNull})
		if got := Roots(context.Background(), e); len(got) != 0 {
			t.Fatalf("no home: Roots = %q", got)
		}
	})
}

// ghq is given the Env's variables (without those that point git elsewhere), not the
// process's.
func TestRootsGivesTheEnvToGhq(t *testing.T) {
	out := filepath.Join(realDir(t, "out"), "seen")
	t.Setenv("YUGAO_PROCESS_ONLY", "process")
	e := env.Map(map[string]string{
		"PATH":             fakePath(t, "echo \"dir=$GIT_DIR k=$GIT_CONFIG_KEY_0 mine=$YUGAO_MINE proc=$YUGAO_PROCESS_ONLY\" > "+out+"\n"),
		"GIT_DIR":          "/evil",
		"GIT_CONFIG_KEY_0": "ghq.root",
		"YUGAO_MINE":       "mine",
	})
	Roots(context.Background(), e)
	b, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(string(b)); got != "dir= k= mine=mine proc=" {
		t.Fatalf("ghq saw %q", got)
	}
}
