package gitrepo

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/amasok/yugao/internal/domain/anchor"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
)

// What the digest of a file is made from beside its lines (openspec/changes/archive/2026-12-26-diff-reading
// design-seen.md 1 章), as git gives it: the modes, the whole object ids and a last line with
// no line break.
func TestDiffReadsModesIDsAndNoEOL(t *testing.T) {
	t.Parallel()
	r := gitfixture.New(t)
	r.Write("text", "one\ntwo\n")
	r.Write("run.sh", "echo\n")
	r.Write("bin", "a\x00b")
	r.Write("gone", "x\n")
	r.Write("cut", "same\nlast")
	r.Write("kind", "a file\n")
	base := r.Commit("base")
	r.Branch("feat/x")
	r.Write("text", "one\nTWO\n")
	r.Write("bin", "a\x00c")
	r.Write("cut", "same\nother")
	r.Write("new", "n\n")
	if err := os.Chmod(filepath.Join(r.Dir, "run.sh"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"gone", "kind"} {
		if err := os.Remove(filepath.Join(r.Dir, p)); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink("text", filepath.Join(r.Dir, "kind")); err != nil {
		t.Fatal(err)
	}
	head := r.Commit("change")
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
	modes := func(path string, i int, from, to string) anchor.File {
		t.Helper()
		if len(by[path]) <= i {
			t.Fatalf("%s: %d files", path, len(by[path]))
		}
		f := by[path][i]
		if f.OldMode != from || f.NewMode != to {
			t.Errorf("%s: modes %q %q, want %q %q", path, f.OldMode, f.NewMode, from, to)
		}
		return f
	}
	modes("text", 0, "100644", "100644")
	modes("run.sh", 0, "100644", "100755")
	modes("new", 0, "", "100644")
	modes("gone", 0, "100644", "")
	modes("kind", 0, "100644", "")
	modes("kind", 1, "", "120000")
	bin := modes("bin", 0, "100644", "100644")
	if !bin.Binary || bin.OldOID != r.OID(base+":bin") || bin.NewOID != r.OID(head+":bin") {
		t.Errorf("bin = %+v", bin)
	}
	// Both sides of cut end with no line break; the line before does.
	ls := by["cut"][0].Hunks[0].Lines
	if len(ls) != 3 || ls[0].NoEOL || !ls[1].NoEOL || !ls[2].NoEOL {
		t.Errorf("cut = %+v", ls)
	}
	for _, l := range by["text"][0].Hunks[0].Lines {
		if l.NoEOL {
			t.Errorf("text = %+v", l)
		}
	}
}
