//go:build !windows

package ghq

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/testsupport/await"
)

// Attacks on ghq root --all: the bounds' edges, a child holding the pipe, odd lines.

func TestRootsAttackOutputBoundary(t *testing.T) {
	g := realDir(t, "fallback")
	a := realDir(t, "a")
	// a + "\n" followed by blank lines up to exactly maxOutput bytes, or one more.
	for _, tc := range []struct {
		total int
		want  []string
	}{{maxOutput, []string{a}}, {maxOutput + 1, []string{g}}} {
		fakeGhq(t, "printf '%s\\n' "+a+"; yes '' | head -c "+strconv.Itoa(tc.total-len(a)-1)+"\n")
		t.Setenv("GHQ_ROOT", g)
		if got := Roots(context.Background(), env.OS()); !slices.Equal(got, tc.want) {
			t.Errorf("%d bytes: Roots = %q, want %q", tc.total, got, tc.want)
		}
	}
}

// A child that keeps the pipe open after ghq has gone does not hold Roots.
func TestRootsAttackChildHoldsPipe(t *testing.T) {
	a := realDir(t, "a")
	fakeGhq(t, "echo "+a+"; sleep 30 &\nexit 0\n")
	start := time.Now()
	Roots(context.Background(), env.OS())
	if d := time.Since(start); d > 4*time.Second {
		t.Fatalf("took %v", d)
	}
}

// The context's cancel stops it at once.
func TestRootsAttackCancel(t *testing.T) {
	began := filepath.Join(t.TempDir(), "began")
	fakeGhq(t, ": > '"+began+"'\nexec sleep 10\n")
	t.Setenv("GHQ_ROOT", "")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	start := time.Now()
	go func() {
		await.Poll(func() bool { _, err := os.Stat(began); return err == nil })
		start = time.Now()
		cancel()
	}()
	Roots(ctx, env.OS())
	if d := time.Since(start); d > 3*time.Second {
		t.Fatalf("took %v", d)
	}
}

// Lines with spaces, tabs, a trailing slash, CRLF, or a folder named with spaces.
func TestRootsAttackLineSpellings(t *testing.T) {
	a := realDir(t, "a")
	sp := realDir(t, "with space")
	fakeGhq(t, "printf '%s\\r\\n' '"+a+"/' ; printf ' %s\\n' "+a+"; printf '%s\\n' '"+sp+"'; printf '%s\\t\\n' "+a+"\n")
	got := Roots(context.Background(), env.OS())
	if want := []string{a, sp}; !slices.Equal(got, want) {
		t.Errorf("Roots = %q, want %q", got, want)
	}
}

// A root that is group-writable, or the root of the file system, is not used even when
// it is the only one ghq names; a link to a good folder is given as the real folder.
func TestRootsAttackUnsafe(t *testing.T) {
	g := realDir(t, "fb")
	wide := realDir(t, "wide")
	os.Chmod(wide, 0o775)
	fakeGhq(t, "echo "+wide+"; echo /; echo /tmp\n")
	t.Setenv("GHQ_ROOT", g)
	if got := Roots(context.Background(), env.OS()); !slices.Equal(got, []string{g}) {
		t.Errorf("Roots = %q, want only the fallback %q", got, g)
	}
	good := realDir(t, "good")
	link := filepath.Join(filepath.Dir(good), "lnk")
	os.Symlink(good, link)
	fakeGhq(t, "echo "+link+"\n")
	if got := Roots(context.Background(), env.OS()); !slices.Equal(got, []string{good}) {
		t.Errorf("Roots = %q, want %q", got, good)
	}
}

// GHQ_ROOT with a relative element and an empty element gives nothing for them.
func TestRootsAttackGhqRootElements(t *testing.T) {
	g := realDir(t, "g")
	fakeGhq(t, "")
	t.Setenv("GHQ_ROOT", "rel/x"+string(os.PathListSeparator)+""+string(os.PathListSeparator)+g)
	if got := Roots(context.Background(), env.OS()); !slices.Equal(got, []string{g}) {
		t.Errorf("Roots = %q, want %q", got, g)
	}
}
