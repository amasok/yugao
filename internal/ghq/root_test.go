//go:build !windows

package ghq

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/testguard"
)

func TestMain(m *testing.M) { testguard.Main(m) }

// realDir is a new folder (0700) in the test's temporary folder, as its real path.
func realDir(t *testing.T, name string) string {
	t.Helper()
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(base, name)
	if err := os.MkdirAll(p, 0o700); err != nil {
		t.Fatal(err)
	}
	return p
}

// fakePath is a PATH whose first folder holds git (a link to the real one, when there is
// one) and a ghq running script (sh), or no ghq when script is "". The folders of the
// process's PATH that hold a ghq are left out, so that a ghq installed on the machine is
// not found.
func fakePath(t *testing.T, script string) string {
	t.Helper()
	bin := realDir(t, "bin")
	if script != "" {
		if err := os.WriteFile(filepath.Join(bin, "ghq"), []byte("#!/bin/sh\n"+script), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if git, err := exec.LookPath("git"); err == nil {
		if err := os.Symlink(git, filepath.Join(bin, "git")); err != nil {
			t.Fatal(err)
		}
	}
	dirs := []string{bin}
	for _, d := range filepath.SplitList(os.Getenv("PATH")) {
		if _, err := os.Stat(filepath.Join(d, "ghq")); err == nil || d == "" || !filepath.IsAbs(d) {
			continue
		}
		dirs = append(dirs, d)
	}
	return strings.Join(dirs, string(os.PathListSeparator))
}

// fakeGhq puts fakePath(script) in the process's PATH (the tests that pass env.OS()).
func fakeGhq(t *testing.T, script string) {
	t.Helper()
	t.Setenv("PATH", fakePath(t, script))
	t.Setenv("GHQ_ROOT", "")
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
}

func TestRootsFromGhq(t *testing.T) {
	a := realDir(t, "a")
	b := realDir(t, "b")
	open := realDir(t, "open")
	if err := os.Chmod(open, 0o777); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(filepath.Dir(b), "link")
	if err := os.Symlink(b, link); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(filepath.Dir(a), "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	fakeGhq(t, "printf '%s\\n' "+strings.Join([]string{
		a, "relative/x", "/does/not/exist", open, file, link, b, a, "'" + a + "\x1b'",
	}, " ")+"\n")
	got := Roots(context.Background(), env.OS())
	if want := []string{a, b}; !slices.Equal(got, want) {
		t.Fatalf("Roots = %q, want %q", got, want)
	}
}

func TestRootsAtMostSixteenLines(t *testing.T) {
	var dirs []string
	for i := range 20 {
		dirs = append(dirs, realDir(t, "r"+string(rune('a'+i))))
	}
	fakeGhq(t, "printf '%s\\n' "+strings.Join(dirs, " ")+"\n")
	got := Roots(context.Background(), env.OS())
	if !slices.Equal(got, dirs[:16]) {
		t.Fatalf("Roots = %d roots %q, want the first 16", len(got), got)
	}
}

func TestRootsFallBack(t *testing.T) {
	g := realDir(t, "fromenv")
	h := realDir(t, "fromenv2")
	cases := map[string]string{
		"no usable line":  "echo /does/not/exist\n",
		"fails":           "echo " + realDir(t, "x") + "; exit 1\n",
		"too much output": "yes " + realDir(t, "y") + " | head -c 70000\n",
	}
	for name, script := range cases {
		t.Run(name, func(t *testing.T) {
			fakeGhq(t, script)
			t.Setenv("GHQ_ROOT", g+string(os.PathListSeparator)+h)
			got := Roots(context.Background(), env.OS())
			if want := []string{g, h}; !slices.Equal(got, want) {
				t.Fatalf("Roots = %q, want %q", got, want)
			}
		})
	}
}

func TestRootsTimeout(t *testing.T) {
	g := realDir(t, "g")
	fakeGhq(t, "echo "+realDir(t, "late")+"; exec sleep 10\n")
	t.Setenv("GHQ_ROOT", g)
	start := time.Now()
	got := roots(context.Background(), env.OS(), 200*time.Millisecond)
	if d := time.Since(start); d > 5*time.Second {
		t.Fatalf("took %v", d)
	}
	if !slices.Equal(got, []string{g}) {
		t.Fatalf("Roots = %q, want %q", got, g)
	}
}

func TestRootsWithoutGhq(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	t.Run("GHQ_ROOT", func(t *testing.T) {
		g := realDir(t, "g")
		fakeGhq(t, "")
		t.Setenv("GHQ_ROOT", g)
		if got := Roots(context.Background(), env.OS()); !slices.Equal(got, []string{g}) {
			t.Fatalf("Roots = %q", got)
		}
	})
	t.Run("git config", func(t *testing.T) {
		home, err := os.UserHomeDir()
		if err != nil {
			t.Fatal(err)
		}
		home, err = filepath.EvalSymlinks(home)
		if err != nil {
			t.Fatal(err)
		}
		one := filepath.Join(home, "src-one")
		two := realDir(t, "two")
		if err := os.MkdirAll(one, 0o700); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { os.RemoveAll(one) })
		fakeGhq(t, "")
		cfg := filepath.Join(realDir(t, "cfg"), "gitconfig")
		if err := os.WriteFile(cfg, []byte("[ghq]\n\troot = ~/src-one\n\troot = "+two+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		t.Setenv("GIT_CONFIG_GLOBAL", cfg)
		// Settings given to this process only are not read.
		t.Setenv("GIT_CONFIG_COUNT", "1")
		t.Setenv("GIT_CONFIG_KEY_0", "ghq.root")
		t.Setenv("GIT_CONFIG_VALUE_0", realDir(t, "injected"))
		if got := Roots(context.Background(), env.OS()); !slices.Equal(got, []string{one, two}) {
			t.Fatalf("Roots = %q, want %q", got, []string{one, two})
		}
	})
	t.Run("home", func(t *testing.T) {
		home, err := os.UserHomeDir()
		if err != nil {
			t.Fatal(err)
		}
		fakeGhq(t, "")
		if got := Roots(context.Background(), env.OS()); len(got) != 0 {
			t.Fatalf("no ~/ghq: Roots = %q", got)
		}
		g := filepath.Join(home, "ghq")
		if err := os.MkdirAll(g, 0o700); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { os.RemoveAll(g) })
		real, _ := filepath.EvalSymlinks(g)
		if got := Roots(context.Background(), env.OS()); !slices.Equal(got, []string{real}) {
			t.Fatalf("Roots = %q, want %q", got, real)
		}
	})
}

// ghq runs in an empty temporary folder, without the variables that point git elsewhere,
// its standard input empty.
func TestRootsRunsApart(t *testing.T) {
	out := filepath.Join(realDir(t, "out"), "seen")
	fakeGhq(t, "pwd > "+out+"; ls -A >> "+out+"; echo \"dir=$GIT_DIR wt=$GIT_WORK_TREE p=$GIT_CONFIG_PARAMETERS k=$GIT_CONFIG_KEY_0\" >> "+out+
		"; if read x; then echo stdin >> "+out+"; fi\n")
	t.Setenv("GIT_DIR", "/evil")
	t.Setenv("GIT_WORK_TREE", "/evil")
	t.Setenv("GIT_CONFIG_PARAMETERS", "'ghq.root=/evil'")
	t.Setenv("GIT_CONFIG_KEY_0", "ghq.root")
	Roots(context.Background(), env.OS())
	b, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	ls := strings.Split(strings.TrimSpace(string(b)), "\n")
	wd, _ := os.Getwd()
	if len(ls) != 2 || ls[0] == wd || !strings.Contains(ls[0], "yugao-ghq-") || ls[1] != "dir= wt= p= k=" {
		t.Fatalf("ghq saw:\n%s", b)
	}
	if _, err := os.Stat(ls[0]); !os.IsNotExist(err) {
		t.Errorf("the temporary folder %s is left: %v", ls[0], err)
	}
}
