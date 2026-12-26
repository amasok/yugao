package gitrepo

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/anchor"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
)

// Attacks on the digest of a file's diff (#432) as git and ParseDiff give it.

// digestsOf are the digests of the diff base head by path (the files of one path together).
func digestsOf(t *testing.T, r *gitfixture.Repo, base, head string) map[string][32]byte {
	t.Helper()
	repo, err := Open(t.Context(), osEnv, r.Dir)
	if err != nil {
		t.Fatal(err)
	}
	files, err := repo.Diff(t.Context(), base, head)
	if err != nil {
		t.Fatal(err)
	}
	by := map[string][]anchor.File{}
	for _, f := range files {
		by[f.Path] = append(by[f.Path], f)
	}
	out := map[string][32]byte{}
	for p, fs := range by {
		out[p] = anchor.FileDigest(fs...)
	}
	return out
}

// Names git quotes, and lines that look like git's headers, change nothing of what is read:
// a rebase that leaves every file's diff leaves every digest, and each file has its own.
func TestAttackDigestOddNamesAndLinesOverRebase(t *testing.T) {
	t.Parallel()
	names := []string{"plain", "sp ace", "a b/c", `q"uote`, `back\slash`, "tab\there", "new\nline", "日本語.go", "index 1111..2222 100644", "\u202ercs.go"}
	body := "index 0000000..1111111 100644\nold mode 100755\n\\ No newline at end of file\ndiff --git a/x b/x\n--- a/x\n+++ b/x\n@@ -1 +1 @@\n"
	r := gitfixture.New(t)
	var top strings.Builder
	for range 20 {
		top.WriteString("filler\n")
	}
	for _, n := range names {
		r.Write(n, top.String()+body+"end\n")
	}
	base := r.Commit("base")
	r.Branch("feat/x")
	for _, n := range names {
		r.Write(n, top.String()+body+"END\n")
	}
	head := r.Commit("change")
	before := digestsOf(t, r, base, head)
	if len(before) != len(names) {
		t.Fatalf("%d files, want %d: %q", len(before), len(names), before)
	}
	seen := map[[32]byte]string{}
	for p, d := range before {
		if q, ok := seen[d]; ok {
			t.Errorf("%q has the digest of %q", p, q)
		}
		seen[d] = p
	}
	// The base gains lines at the top of every file, far from the change.
	r.Switch("main")
	for _, n := range names {
		r.Write(n, "more\nmore\n"+top.String()+body+"end\n")
	}
	base2 := r.Commit("on main")
	r.Switch("feat/x")
	r.Git("rebase", "main")
	after := digestsOf(t, r, base2, r.OID("HEAD"))
	for p, d := range before {
		if after[p] != d {
			t.Errorf("%q: another digest after a rebase that leaves its diff", p)
		}
	}
}

// Each of these pairs of changes to one path shows another diff: none has the other's digest.
func TestAttackDigestTellsChangesApart(t *testing.T) {
	t.Parallel()
	r := gitfixture.New(t)
	r.Write("f", "a\nb\n")
	r.Write("bin", "\x00one")
	base := r.Commit("base")
	seen := map[[32]byte]string{}
	commit := func(name, path string, change func()) {
		t.Helper()
		r.Git("checkout", "-q", "-B", "t", base)
		change()
		head := r.Commit(name)
		d, ok := digestsOf(t, r, base, head)[path]
		if !ok {
			t.Fatalf("%s: no diff of %s", name, path)
		}
		if was, ok := seen[d]; ok {
			t.Errorf("%s has the digest of %s", name, was)
		}
		seen[d] = name
	}
	chmod := func(p string) {
		if err := os.Chmod(filepath.Join(r.Dir, p), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	commit("a line added", "f", func() { r.Write("f", "a\nb\nc\n") })
	commit("added with no line break", "f", func() { r.Write("f", "a\nb\nc") })
	commit("added with CR", "f", func() { r.Write("f", "a\nb\nc\r\n") })
	commit("the last line break taken", "f", func() { r.Write("f", "a\nb") })
	commit("mode only", "f", func() { chmod("f") })
	commit("mode and a line", "f", func() { r.Write("f", "a\nb\nc\n"); chmod("f") })
	commit("deleted", "f", func() { r.Git("rm", "-q", "f") })
	commit("emptied", "f", func() { r.Write("f", "") })
	commit("renamed as it is", "g", func() { r.Git("mv", "f", "g") })
	commit("renamed with a mode", "g", func() { r.Git("mv", "f", "g"); chmod("g") })
	commit("an empty file added", "e", func() { r.Write("e", "") })
	commit("another binary", "bin", func() { r.Write("bin", "\x00two") })
	commit("a third binary", "bin", func() { r.Write("bin", "\x00six") })
	commit("a binary's mode", "bin", func() { chmod("bin") })
	commit("a binary renamed", "bin2", func() { r.Git("mv", "bin", "bin2") })
	// A submodule is put in the index alone (r.Commit adds what the folder has).
	r.Git("checkout", "-q", "-B", "t", base)
	for _, oid := range []string{base, strings.Repeat("1", len(base))} {
		r.Git("update-index", "--add", "--cacheinfo", "160000,"+oid+",sub")
		r.Git("commit", "-q", "-m", "sub")
		d, ok := digestsOf(t, r, base, r.Head())["sub"]
		if !ok {
			t.Fatal("no diff of sub")
		}
		if was, ok := seen[d]; ok {
			t.Errorf("a submodule at %s has the digest of %s", oid, was)
		}
		seen[d] = "a submodule at " + oid
	}
}
