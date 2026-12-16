package app

import (
	"testing"
)

// After a force push (a rebase) the thread's commit is no ancestor of the head, but a fix
// pushed later is found from the new head (scanTouched goes on from it): its diff is shown,
// read from the change's merge-base, and the commits after the thread's are not counted.
func TestTouchedDiffAfterRebase(t *testing.T) {
	t.Parallel()
	x := newRealTouch(t)
	base := x.r.Head()
	x.r.Branch("old")
	x.r.Write("b.go", numbered(40, map[int]string{5: "old"}))
	anchorOID := x.r.Commit("the commit the thread was made on")
	x.r.Switch("main")
	x.r.Write("b.go", numbered(40, map[int]string{5: "rebased"}))
	x.r.Commit("rebased")
	x.r.Write("a.go", numbered(40, map[int]string{10: "fixed"}))
	touched := x.r.Commit("fix the line")
	x.r.Write("b.go", numbered(40, map[int]string{5: "later"}))
	head := x.r.Commit("later")

	x.use(anchorOID, head, touched, "a.go", "a.go")
	if _, err := x.f.db(t).Exec(`UPDATE changes SET base_oid = ?`, base); err != nil {
		t.Fatal(err)
	}
	d, err := x.diff()
	if err != nil {
		t.Fatal(err)
	}
	if got := paths(d); len(got) != 1 || got[0] != "a.go" || d.Diff.Note != "" {
		t.Fatalf("files %v note %q, want a.go's diff", got, d.Diff.Note)
	}
	if d.Subject.String() != "fix the line" || d.After != 0 {
		t.Errorf("subject %q after %d, want the fix's subject and no count", d.Subject, d.After)
	}

	// Without a merge-base here either, nothing to read from: a note, no made-up diff.
	if _, err := x.f.db(t).Exec(`UPDATE changes SET base_oid = ?`, "0000000000000000000000000000000000000000"); err != nil {
		t.Fatal(err)
	}
	if d, err = x.diff(); err != nil || len(d.Diff.Files) != 0 || d.Diff.Note == "" {
		t.Fatalf("no base: %v %v %q", paths(d), err, d.Diff.Note)
	}
}
