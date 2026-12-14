package gitrepo

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/testsupport/gitfixture"
)

// Folders inside a bare repository (G/refs, G/objects, G/worktrees/<id>, ...) are not
// worktrees: Open refuses them as ErrBare and Locate tells Bare (or fails), never a Top.
func TestBareSubfoldersAreNotWorktrees(t *testing.T) {
	t.Parallel()
	for name, form := range bareForms {
		t.Run(name, func(t *testing.T) {
			b := gitfixture.NewBare(t, form)
			for _, sub := range []string{"refs", "refs/heads", "objects", "info", "hooks"} {
				dir := filepath.Join(b.Common, sub)
				if _, err := os.Stat(dir); err != nil {
					continue
				}
				if _, err := Open(ctx, osEnv, dir); !errors.Is(err, ErrBare) {
					t.Errorf("Open(G/%s) = %v, want ErrBare", sub, err)
				}
				loc, err := Locate(ctx, osEnv, dir)
				if err == nil && (!loc.Bare || loc.Top.String() != "") {
					t.Errorf("Locate(G/%s) = %+v", sub, loc)
				}
			}
			entries, _ := os.ReadDir(filepath.Join(b.Common, "worktrees"))
			for _, e := range entries {
				dir := filepath.Join(b.Common, "worktrees", e.Name())
				if r, err := Open(ctx, osEnv, dir); err == nil {
					t.Errorf("Open(G/worktrees/%s) opened: %+v", e.Name(), r)
				}
				if loc, err := Locate(ctx, osEnv, dir); err == nil && loc.Top.String() != "" {
					t.Errorf("Locate(G/worktrees/%s) = %+v", e.Name(), loc)
				}
			}
			// A subfolder of a worktree is the worktree.
			sub := filepath.Join(b.Feature.Dir, "deep")
			if err := os.MkdirAll(sub, 0o755); err != nil {
				t.Fatal(err)
			}
			if loc, err := Locate(ctx, osEnv, sub); err != nil || loc.Bare || loc.Top.String() != b.Feature.Dir {
				t.Errorf("Locate(worktree/deep) = %+v, %v", loc, err)
			}
			if r, err := Open(ctx, osEnv, sub); err != nil || !r.Bare() {
				t.Errorf("Open(worktree/deep) = %v, %v", r, err)
			}
		})
	}
}

// How core.bare is written in G/config (git reads yes and a valueless key as true, 0 as
// false): the worktrees keep opening, and the bare repository itself never opens as a
// plain one with a Top.
func TestCoreBareSpellings(t *testing.T) {
	t.Parallel()
	spell := map[string][]string{
		"yes":       {"core.bare", "yes"},
		"true":      {"core.bare", "true"},
		"1":         {"core.bare", "1"},
		"0":         {"core.bare", "0"},
		"false":     {"core.bare", "false"},
		"valueless": nil, // [core] bare
	}
	for name, kv := range spell {
		t.Run(name, func(t *testing.T) {
			b := gitfixture.NewBare(t, gitfixture.FormDotGit)
			if kv != nil {
				b.Git("config", kv[0], kv[1])
			} else {
				f, err := os.OpenFile(filepath.Join(b.Common, "config"), os.O_APPEND|os.O_WRONLY, 0)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := f.WriteString("\n[core]\n\tbare\n"); err != nil {
					t.Fatal(err)
				}
				f.Close()
			}
			wantBare := name != "0" && name != "false"
			r, err := Open(ctx, osEnv, b.Feature.Dir)
			if err != nil {
				t.Fatalf("Open(worktree) = %v", err)
			}
			if r.Bare() != wantBare {
				t.Errorf("Bare() = %v, want %v", r.Bare(), wantBare)
			}
			if loc, err := Locate(ctx, osEnv, b.Feature.Dir); err != nil || loc.Top.String() != b.Feature.Dir {
				t.Errorf("Locate(worktree) = %+v, %v", loc, err)
			}
			// The bare repository itself: refused as bare when core.bare says so. When it
			// says not, gitrepo leaves it to wire's checkOwnTree (see
			// TestWireRefusesCoreBareFalseGitDir).
			if _, err := Open(ctx, osEnv, b.Common); wantBare && !errors.Is(err, ErrBare) {
				t.Errorf("Open(G) = %v, want ErrBare", err)
			}
			if loc, err := Locate(ctx, osEnv, b.Common); err == nil && loc.Top.String() != "" {
				t.Errorf("Locate(G) = %+v", loc)
			}
		})
	}
}

// What G/HEAD may point at: only a safe branch under refs/heads is the default branch;
// anything else (a tag, another namespace, a name git or the callers must not take, a
// detached HEAD, a file that is not a ref) is "main". Nothing makes git fail.
func TestDefaultBranchOddBareHEAD(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, head, want string }{
		{"branch", "ref: refs/heads/feat/x\n", "feat/x"},
		{"unborn branch", "ref: refs/heads/nope\n", "nope"},
		{"tag", "ref: refs/tags/v1\n", "main"},
		{"remotes", "ref: refs/remotes/origin/dev\n", "main"},
		{"yugao namespace", "ref: refs/yugao/pr/2/head\n", "main"},
		{"dash", "ref: refs/heads/-x\n", "main"},
		{"dotdot", "ref: refs/heads/a..b\n", "main"},
		{"lock", "ref: refs/heads/x.lock\n", "main"},
		{"empty name", "ref: refs/heads/\n", "main"},
		{"outside refs", "ref: HEAD\n", "main"},
		{"detached", strings.Repeat("a", 40) + "\n", "main"},
		{"garbage", "\x00\x01 not a ref\n", "main"},
		{"empty", "", "main"},
		{"newline in name", "ref: refs/heads/a\nb\n", "main"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := gitfixture.NewBare(t, gitfixture.FormDotGit)
			r, err := Open(ctx, osEnv, b.Feature.Dir)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(b.Common, "HEAD"), []byte(tc.head), 0o644); err != nil {
				t.Fatal(err)
			}
			got := r.DefaultBranch(ctx, "origin")
			if got != tc.want {
				t.Errorf("DefaultBranch = %q, want %q", got, tc.want)
			}
		})
	}
}

// A refs/remotes/origin/HEAD wins over G/HEAD, and is not read from a worktree's own HEAD
// (the worktree is on feat/x).
func TestDefaultBranchBareUsesCommonHEADNotWorktrees(t *testing.T) {
	t.Parallel()
	b := gitfixture.NewBare(t, gitfixture.FormDotGit)
	b.Git("branch", "dev", "main")
	b.Git("symbolic-ref", "HEAD", "refs/heads/dev")
	r, err := Open(ctx, osEnv, b.Feature.Dir) // on feat/x
	if err != nil {
		t.Fatal(err)
	}
	if got := r.DefaultBranch(ctx, "origin"); got != "dev" {
		t.Errorf("DefaultBranch = %q, want dev", got)
	}
	b.Git("update-ref", "refs/remotes/origin/rel", "main")
	b.Git("symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/rel")
	if got := r.DefaultBranch(ctx, "origin"); got != "rel" {
		t.Errorf("DefaultBranch with origin/HEAD = %q, want rel", got)
	}
	if out, err := exec.Command("git", "-C", b.Feature.Dir, "rev-parse", "--abbrev-ref", "HEAD").Output(); err != nil || strings.TrimSpace(string(out)) != "feat/x" {
		t.Errorf("the worktree moved: %s %v", out, err)
	}
}
