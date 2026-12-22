package gitrepo

import (
	"fmt"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/testsupport/gitfixture"
)

func touchedRepo(t *testing.T) (*gitfixture.Repo, *Repo) {
	t.Helper()
	r := gitfixture.New(t)
	repo, err := Open(ctx, osEnv, r.Dir)
	if err != nil {
		t.Fatal(err)
	}
	return r, repo
}

// Each file has the newest commit of the range that changed it: changed twice, removed,
// moved, and named so that its name could be read as something else.
func TestLastTouched(t *testing.T) {
	t.Parallel()
	r, repo := touchedRepo(t)
	hexName := strings.Repeat("ab", 20)
	r.Commits(gitfixture.Change{Msg: "base", Files: []gitfixture.File{
		{Path: "twice.go", Content: "1\n"}, {Path: "gone.go", Content: "gone\n"}, {Path: "old.go", Content: "a\nb\nc\nd\n"},
		{Path: "same.go", Content: "same\n"}}})
	base := r.Head()
	oids := r.Commits(
		gitfixture.Change{Msg: "one", Files: []gitfixture.File{{Path: "twice.go", Content: "2\n"}, {Path: hexName, Content: "x\n"}}},
		gitfixture.Change{Msg: "two", Files: []gitfixture.File{{Path: "gone.go", Delete: true}, {Path: "日本語 の.go", Content: "x\n"}}},
		gitfixture.Change{Msg: "three", Files: []gitfixture.File{{Path: "twice.go", Content: "3\n"}, {Path: "dir/:100644", Content: "x\n"}}},
		gitfixture.Change{Msg: "four", Files: []gitfixture.File{{Path: "old.go", Delete: true}, {Path: "new.go", Content: "a\nb\nc\nd\n"}}},
	)
	odd := "a\tb\x1b[31m\n\".go"
	r.Write(odd, "x\n")
	oddOID := r.Commit("five \x1b[2Jodd")
	got, err := repo.LastTouched(ctx, base, r.Head())
	if err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string][2]string{
		"twice.go": {oids[2], "three"}, hexName: {oids[0], "one"}, "gone.go": {oids[1], "two"}, "日本語 の.go": {oids[1], "two"},
		"dir/:100644": {oids[2], "three"}, "old.go": {oids[3], "four"}, "new.go": {oids[3], "four"}, odd: {oddOID, ""},
	} {
		c, ok := got[path]
		if !ok || c.OID != want[0] || want[1] != "" && c.Subject != want[1] || strings.Contains(c.Subject, "\x1b") {
			t.Errorf("%q: %+v (%v), want %v", path, c, ok, want)
		}
		delete(got, path)
	}
	if len(got) != 0 {
		t.Errorf("also %+v", got)
	}
	// The paths are the diff's own.
	files, err := repo.Diff(ctx, base, r.Head())
	if err != nil {
		t.Fatal(err)
	}
	again, _ := repo.LastTouched(ctx, base, r.Head())
	for _, f := range files {
		if _, ok := again[f.Path]; !ok {
			t.Errorf("the diff's %q has no commit", f.Path)
		}
	}
	if none, err := repo.LastTouched(ctx, base, base); err != nil || len(none) != 0 {
		t.Errorf("an empty range: %+v %v", none, err)
	}
	if _, err := repo.LastTouched(ctx, "HEAD", "--all"); err == nil {
		t.Error("names that are no oids were taken")
	}
}

// A merge is no file's commit: what it brings is in the commits merged. A root commit (a
// history joined in) gives its files.
func TestLastTouchedMergeAndRoot(t *testing.T) {
	t.Parallel()
	r, repo := touchedRepo(t)
	base := r.Head()
	r.Branch("feat/x")
	r.Write("mine.go", "1\n")
	mine := r.Commit("mine")
	r.Git("checkout", "-q", "--orphan", "other")
	r.Git("rm", "-rfq", ".")
	r.Write("root.go", "1\n")
	root := r.Commit("root")
	r.Switch("feat/x")
	r.Git("merge", "-q", "--allow-unrelated-histories", "-m", "merge", "other")
	got, err := repo.LastTouched(ctx, base, r.Head())
	if err != nil || len(got) != 2 || got["mine.go"].OID != mine || got["root.go"].OID != root {
		t.Fatalf("%+v %v", got, err)
	}
}

// The newest commit of a file is the one with the others in its history, whatever the
// clocks said: here the child's is behind its parent's, in a history with a merge.
func TestLastTouchedClockSkew(t *testing.T) {
	t.Parallel()
	r, repo := touchedRepo(t)
	base := r.Head()
	r.Branch("feat/x")
	r.Date = "2021-05-01T00:00:00Z"
	r.Write("f.go", "parent\n")
	r.Commit("parent")
	r.Branch("side")
	r.Date = "2021-06-01T00:00:00Z"
	r.Write("side.go", "side\n")
	r.Commit("side")
	r.Switch("feat/x")
	r.Date = "2021-01-01T00:00:00Z"
	r.Write("f.go", "child\n")
	child := r.Commit("child")
	r.Date = "2021-07-01T00:00:00Z"
	r.Git("merge", "-q", "--no-ff", "-m", "merge", "side")
	got, err := repo.LastTouched(ctx, base, r.Head())
	if err != nil || got["f.go"].OID != child {
		t.Errorf("f.go was last changed by %+v (%v), want the child %s", got["f.go"], err, child)
	}
}

// Past the most commits read, a file changed only before them has none.
func TestLastTouchedCommitLimit(t *testing.T) {
	t.Parallel()
	r, repo := touchedRepo(t)
	base := r.Head()
	cs := []gitfixture.Change{{Msg: "first", Files: []gitfixture.File{{Path: "first.go", Content: "x\n"}, {Path: "f.go", Content: "x\n"}}}}
	for i := range maxTouchedCommits {
		cs = append(cs, gitfixture.Change{Msg: fmt.Sprintf("c%d", i), Files: []gitfixture.File{{Path: "f.go", Content: fmt.Sprintln(i)},
			{Path: fmt.Sprintf("n%d.go", i), Content: "x\n"}}})
	}
	oids := r.Commits(cs...)
	got, err := repo.LastTouched(ctx, base, r.Head())
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := got["first.go"]; ok {
		t.Error("the commit past the limit was read")
	}
	if got["f.go"].OID != oids[len(oids)-1] || got["n0.go"].OID != oids[1] {
		t.Errorf("f.go %+v, n0.go %+v", got["f.go"], got["n0.go"])
	}
}

// Output cut at the limit gives what came whole; output that is no diff-tree's is refused.
func TestParseDiffTrees(t *testing.T) {
	t.Parallel()
	a, b := strings.Repeat("a", 40), strings.Repeat("b", 40)
	raw := ":100644 100644 " + a + " " + b + " M\x00"
	whole := a + "\x00" + raw + "x\x00" + raw + a + "\x00" + b + "\x00" + raw + "x\x00" + raw + "yy\x00"
	want := map[string]string{"x": a, a: a, "yy": b}
	for n := range len(whole) + 1 {
		got, err := parseDiffTrees(whole[:n], []string{a, b})
		if err != nil {
			t.Fatalf("cut at %d: %v", n, err)
		}
		for p, oid := range got {
			if want[p] != oid {
				t.Fatalf("cut at %d: %q is %q", n, p, oid)
			}
		}
		if n == len(whole) && len(got) != len(want) {
			t.Errorf("whole: %v", got)
		}
	}
	for _, bad := range []string{raw + "x\x00", strings.Repeat("c", 40) + "\x00", "x\x00"} {
		if _, err := parseDiffTrees(bad, []string{a, b}); err == nil {
			t.Errorf("%q was read", bad)
		}
	}

	r, repo := touchedRepo(t)
	r.Write("one.go", "1\n")
	one := r.Commit("one")
	r.Write("two.go", "2\n")
	two := r.Commit("two")
	full, err := repo.diffTrees(ctx, []string{two, one}, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	cut, err := repo.diffTrees(ctx, []string{two, one}, len(full)-1)
	if err != nil || len(cut) >= len(full) {
		t.Errorf("over the limit: %d of %d bytes, %v", len(cut), len(full), err)
	}
}
