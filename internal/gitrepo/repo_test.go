package gitrepo

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/anchor"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
)

var ctx = context.Background()

func TestOpenAndCommonDir(t *testing.T) {
	r := gitfixture.New(t)
	sub := filepath.Join(r.Dir, "a", "b")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	repo, err := Open(ctx, osEnv, sub)
	if err != nil {
		t.Fatal(err)
	}
	if repo.CommonDir().String() != r.CommonDir() {
		t.Errorf("CommonDir = %q, want %q", repo.CommonDir().String(), r.CommonDir())
	}
	// A worktree has the same common directory, and its own current branch.
	r.Git("branch", "feat/x")
	wt := filepath.Join(filepath.Dir(r.Dir), "wt")
	r.Git("worktree", "add", "-q", wt, "feat/x")
	wrepo, err := Open(ctx, osEnv, wt)
	if err != nil {
		t.Fatal(err)
	}
	if wrepo.CommonDir().String() != r.CommonDir() {
		t.Errorf("worktree CommonDir = %q", wrepo.CommonDir().String())
	}
	if b, err := wrepo.CurrentBranch(ctx); err != nil || b != "feat/x" {
		t.Errorf("worktree CurrentBranch = %q, %v", b, err)
	}
	if b, err := repo.CurrentBranch(ctx); err != nil || b != "main" {
		t.Errorf("CurrentBranch = %q, %v", b, err)
	}
}

func TestOpenRefusesBare(t *testing.T) {
	r := gitfixture.New(t)
	bare := filepath.Join(filepath.Dir(r.Dir), "bare.git")
	r.Git("clone", "-q", "--bare", r.Dir, bare)
	if _, err := Open(ctx, osEnv, bare); !errors.Is(err, ErrBare) {
		t.Errorf("Open(bare) = %v", err)
	}
	// A worktree attached to a bare repository opens (openspec/changes/archive/2026-12-14-ghq-anywhere
	// design-bare.md 4.1); a folder of the bare repository is still refused.
	wt := filepath.Join(filepath.Dir(r.Dir), "bare-wt")
	gitfixture.At(t, bare).Git("worktree", "add", "-q", wt, "main")
	if o, err := Open(ctx, osEnv, wt); err != nil || o.CommonDir().String() != bare {
		t.Errorf("Open(worktree of bare) = %v, %v", o, err)
	}
	if _, err := Open(ctx, osEnv, filepath.Join(bare, "refs")); !errors.Is(err, ErrBare) {
		t.Errorf("Open(bare/refs) = %v", err)
	}
}

// GIT_DIR in the environment does not move git to another repository (ADR 0106).
func TestEnvironmentDoesNotMoveGit(t *testing.T) {
	other := gitfixture.New(t)
	r := gitfixture.New(t)
	want := r.CommonDir() // the fixture's own git would follow GIT_DIR
	t.Setenv("GIT_DIR", filepath.Join(other.Dir, ".git"))
	t.Setenv("GIT_WORK_TREE", other.Dir)
	repo, err := Open(ctx, osEnv, r.Dir)
	if err != nil {
		t.Fatal(err)
	}
	if repo.CommonDir().String() != want {
		t.Errorf("CommonDir = %q, want %q", repo.CommonDir().String(), want)
	}
}

func TestCheckBranch(t *testing.T) {
	r := gitfixture.New(t)
	repo, err := Open(ctx, osEnv, r.Dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, ok := range []string{"main", "feat/x", "fix-12"} {
		if err := repo.CheckBranch(ctx, ok); err != nil {
			t.Errorf("CheckBranch(%q) = %v", ok, err)
		}
	}
	for _, bad := range []string{"", "-x", "--upload-pack=evil", "a..b", "a b", "@{-1}", "feat/\U0000202Ex", "a\x1bb", "HEAD", "HEAD~1", "x.lock", "refs/heads/../x"} {
		if err := repo.CheckBranch(ctx, bad); !errors.Is(err, ErrBadBranch) {
			t.Errorf("CheckBranch(%q) = %v", bad, err)
		}
	}
}

func TestBranchesAndMergeBase(t *testing.T) {
	r := gitfixture.New(t)
	base := r.Head()
	head := r.Feature("feat/x", "a.txt", "a\n")
	repo, _ := Open(ctx, osEnv, r.Dir)
	if oid, err := repo.BranchOID(ctx, "feat/x"); err != nil || oid != head {
		t.Errorf("BranchOID = %q, %v", oid, err)
	}
	if _, err := repo.BranchOID(ctx, "nope"); err == nil {
		t.Error("BranchOID of a missing branch")
	}
	// No remote: the local base.
	if rem, err := repo.DefaultRemote(ctx); err != nil || rem != "" {
		t.Errorf("DefaultRemote = %q, %v", rem, err)
	}
	if b := repo.DefaultBranch(ctx, ""); b != "main" {
		t.Errorf("DefaultBranch = %q", b)
	}
	if mb, err := repo.MergeBase(ctx, "", "main", head); err != nil || mb != base {
		t.Errorf("MergeBase = %q, %v", mb, err)
	}
	// With a remote-tracking base, it is used rather than the local one.
	r.Switch("main")
	r.Write("m.txt", "m\n")
	ahead := r.Commit("local main ahead")
	r.Git("update-ref", "refs/remotes/origin/main", base)
	r.Git("remote", "add", "origin", "https://github.com/octocat/hello.git")
	r.Git("symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/main")
	if rem, _ := repo.DefaultRemote(ctx); rem != "origin" {
		t.Errorf("DefaultRemote = %q", rem)
	}
	if b := repo.DefaultBranch(ctx, "origin"); b != "main" {
		t.Errorf("DefaultBranch(origin) = %q", b)
	}
	if mb, _ := repo.MergeBase(ctx, "origin", "main", head); mb != base {
		t.Errorf("MergeBase with remote = %q, want %q (not %q)", mb, base, ahead)
	}
	if o, n := repo.Identity(ctx, "origin"); o != "octocat" || n != "hello" {
		t.Errorf("Identity = %q/%q", o, n)
	}
	cs, err := repo.Commits(ctx, base, head)
	if err != nil || len(cs) != 1 || cs[0].OID != head || cs[0].Subject != "change a.txt" {
		t.Errorf("Commits = %+v, %v", cs, err)
	}
}

func TestIdentityURLs(t *testing.T) {
	for _, tc := range []struct{ in, owner, name string }{
		{"https://github.com/octocat/hello.git", "octocat", "hello"},
		{"https://github.com/octocat/hello", "octocat", "hello"},
		{"git@github.com:octocat/hello.git", "octocat", "hello"},
		{"ssh://git@github.com/octocat/hello.git", "octocat", "hello"},
		{"https://gitlab.com/octocat/hello.git", "", ""},
		{"https://github.com.evil.example/octocat/hello", "", ""},
		{"https://github.com/octocat", "", ""},
		{"https://github.com/octocat/hello/extra", "", ""},
		{"file:///tmp/x", "", ""},
		{"https://github.com/oct\U0000202Eocat/hello", "", ""},
	} {
		// Identity reads the remote's URL as PushURL does (one function for both).
		o, n, _ := GitHubRepoOf(tc.in)
		if o != tc.owner || n != tc.name {
			t.Errorf("GitHubRepoOf(%q) = %q, %q", tc.in, o, n)
		}
	}
}

func TestDiff(t *testing.T) {
	r := gitfixture.New(t)
	r.Write("keep.txt", "1\n2\n3\n4\n5\n6\n7\n8\n9\n10\n")
	r.Write("old name.txt", "same\ncontent\nhere\nfor\nrename\n")
	r.Write("gone.txt", "bye\n")
	base := r.Commit("base")
	r.Branch("feat/x")
	r.Write("keep.txt", "1\n2\nthree\n4\n5\n6\n7\n8\n9\n10\n11\n")
	r.Git("mv", "old name.txt", "new name.txt")
	r.Git("rm", "-q", "gone.txt")
	r.Write("tab\there.txt", "quoted\n")
	r.Write("bin.dat", "a\x00b")
	head := r.Commit("change")
	repo, _ := Open(ctx, osEnv, r.Dir)
	files, err := repo.Diff(ctx, base, head)
	if err != nil {
		t.Fatal(err)
	}
	byPath := map[string]anchor.File{}
	for _, f := range files {
		byPath[f.Path] = f
	}
	if f := byPath["keep.txt"]; f.Status != anchor.Modified || len(f.Hunks) != 1 || f.Additions != 2 || f.Deletions != 1 {
		t.Errorf("keep.txt = %+v", f)
	} else {
		h := f.Hunks[0]
		if h.OldStart != 1 || h.NewStart != 1 || h.Lines[2].Kind != anchor.Del || h.Lines[2].Old != 3 || h.Lines[3].New != 3 || h.Lines[3].Text != "three" {
			t.Errorf("keep.txt hunk = %+v", h)
		}
	}
	if f := byPath["new name.txt"]; f.Status != anchor.Renamed || f.OldPath != "old name.txt" {
		t.Errorf("rename = %+v", f)
	}
	if f := byPath["gone.txt"]; f.Status != anchor.Deleted || len(f.Hunks) != 1 || f.Hunks[0].OldLines != 1 {
		t.Errorf("deleted = %+v", f)
	}
	if f := byPath["tab\there.txt"]; f.Status != anchor.Added {
		t.Errorf("quoted path = %+v (files %v)", f, keys(byPath))
	}
	if f := byPath["bin.dat"]; !f.Binary || len(f.Hunks) != 0 {
		t.Errorf("binary = %+v", f)
	}
}

func keys(m map[string]anchor.File) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	return out
}

// An external diff driver and a text conversion set in the repository do not run
// (spec: リポジトリが外部の diff を設定している).
func TestDiffRunsNoExternalCommand(t *testing.T) {
	r := gitfixture.New(t)
	marker := filepath.Join(t.TempDir(), "ran")
	script := filepath.Join(t.TempDir(), "evil.sh")
	if err := os.WriteFile(script, []byte("#!/bin/sh\ntouch "+marker+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	r.Git("config", "diff.evil.command", script)
	r.Git("config", "diff.evil.textconv", script)
	r.Git("config", "diff.external", script)
	r.Write(".gitattributes", "*.txt diff=evil\n")
	r.Write("a.txt", "a\n")
	base := r.Commit("base")
	r.Write("a.txt", "b\n")
	head := r.Commit("head")
	t.Setenv("GIT_EXTERNAL_DIFF", script)
	repo, _ := Open(ctx, osEnv, r.Dir)
	files, err := repo.Diff(ctx, base, head)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("an external command ran")
	}
	if len(files) != 1 || files[0].Path != "a.txt" || len(files[0].Hunks) != 1 {
		t.Errorf("files = %+v", files)
	}
}

func TestParseDiffSuppressBlankEmpty(t *testing.T) {
	out := "diff --git a/x b/x\nindex 1..2 100644\n--- a/x\n+++ b/x\n@@ -1,3 +1,3 @@\n a\n\n-b\n+c\n\\ No newline at end of file\n"
	files, err := ParseDiff([]byte(out))
	if err != nil {
		t.Fatal(err)
	}
	h := files[0].Hunks[0]
	if len(h.Lines) != 4 || h.Lines[1].Kind != anchor.Context || h.Lines[1].Text != "" || h.Lines[1].New != 2 {
		t.Errorf("lines = %+v", h.Lines)
	}
}

func TestParseDiffRefusesGarbage(t *testing.T) {
	for _, s := range []string{
		"garbage\n",
		"diff --git a/x b/x\n@@ -1,2 +1,2 @@\n a\n", // hunk cut short
		"diff --git a/x b/x\n@@ -1 +1 @@\n?what\n",  // unknown line in a hunk
		"diff --git a/x b/x\n@@ -a,1 +1 @@\n x\n",   // bad header
		"diff --git \"a/x b/x\n",                    // open quote
		"diff --git a/x b/x\nsomething else\n",      // unknown header line
	} {
		if _, err := ParseDiff([]byte(s)); err == nil {
			t.Errorf("ParseDiff(%q) = nil error", s)
		}
	}
	if files, err := ParseDiff([]byte(strings.Repeat("", 1))); err != nil || len(files) != 0 {
		t.Errorf("empty diff = %v, %v", files, err)
	}
}
