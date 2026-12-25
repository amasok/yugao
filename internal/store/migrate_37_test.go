//go:build !windows

package store

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/review"
)

// Migration 37 (#367, openspec/changes/archive/2026-12-25-stacked-prs design.md 3.1): the changes there keep
// every value, and have no lower head and no GitHub stack recorded.
func TestMigration37ChangesKept(t *testing.T) {
	t.Parallel()
	if len(migrations) < 37 {
		t.Fatalf("%d migrations", len(migrations))
	}
	path := filepath.Join(t.TempDir(), "s.db")
	s, err := openAt(36, path)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Update(ctx, func(tx *Tx) error {
		if err := tx.InsertChange(sampleChange(chg1, "feat/a")); err != nil {
			return err
		}
		return tx.InsertChange(sampleChange(chg2, "feat/b"))
	}); err != nil {
		t.Fatal(err)
	}
	const all = `SELECT id, role, base_branch, head_branch, start_oid, base_oid, head_oid, turn, round, state, title, created_by,
  created_at, updated_at FROM changes ORDER BY id`
	before := rowsDump(t, s, all)
	if _, err := s.db.Exec(`SELECT under_oid FROM changes`); err == nil {
		t.Fatal("the store before 37 has under_oid")
	}
	s.Close()

	if s, err = openAt(37, path); err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if after := rowsDump(t, s, all); after != before || strings.Count(after, "chg_") != 2 {
		t.Errorf("the rows changed:\n%s\nwere:\n%s", after, before)
	}
	if err := s.View(ctx, func(tx *Tx) error {
		cs, err := tx.Changes()
		if err != nil {
			return err
		}
		for _, c := range cs {
			if c.UnderOID != "" || c.Stack != (review.StackRef{}) {
				t.Errorf("%s: under %q, stack %+v", c.ID, c.UnderOID, c.Stack)
			}
		}
		if len(cs) != 2 {
			t.Errorf("%d changes", len(cs))
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

// The lower head and GitHub's stack of a change: written only over the head they were
// computed for, read back, and read as nothing when the row's values are not of their
// form (another process, a sandbox, may have written the file).
func TestChangeUnderAndStack(t *testing.T) {
	t.Parallel()
	s := openNew(t, filepath.Join(t.TempDir(), "s.db"))
	c := sampleChange(chg1, "feat/a")
	if err := s.Update(ctx, func(tx *Tx) error { return tx.InsertChange(c) }); err != nil {
		t.Fatal(err)
	}
	read := func() review.Change {
		t.Helper()
		var got review.Change
		if err := s.View(ctx, func(tx *Tx) error {
			var err error
			got, err = tx.Change(c.ID)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return got
	}
	set := func(head, under string) bool {
		t.Helper()
		var ok bool
		if err := s.Update(ctx, func(tx *Tx) error {
			var err error
			ok, err = tx.SetChangeUnder(c.ID, head, under)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return ok
	}
	if !set(c.HeadOID, oid("c")) {
		t.Fatal("not written over the head it was computed for")
	}
	got := read()
	if got.UnderOID != oid("c") || !got.UpdatedAt.Equal(c.UpdatedAt) {
		t.Errorf("under %q, updated %v", got.UnderOID, got.UpdatedAt)
	}
	// The head moved meanwhile: what was computed for the old one is not written.
	if set(oid("d"), oid("e")) || read().UnderOID != oid("c") {
		t.Error("written over another head")
	}
	if !set(c.HeadOID, "") || read().UnderOID != "" {
		t.Error("not emptied")
	}
	want := review.StackRef{Number: 12, Position: 2, Size: 3}
	if err := s.Update(ctx, func(tx *Tx) error { return tx.SetChangeStack(c.ID, want) }); err != nil {
		t.Fatal(err)
	}
	if got := read(); got.Stack != want {
		t.Errorf("stack %+v", got.Stack)
	}
	// What UpdateChange writes (the turn, the state) leaves both.
	set(c.HeadOID, oid("c"))
	if err := s.Update(ctx, func(tx *Tx) error {
		cur, err := tx.Change(c.ID)
		if err != nil {
			return err
		}
		cur.Turn = review.TurnAgent
		return tx.UpdateChange(cur)
	}); err != nil {
		t.Fatal(err)
	}
	if got := read(); got.UnderOID != oid("c") || got.Stack != want {
		t.Errorf("after UpdateChange: under %q, stack %+v", got.UnderOID, got.Stack)
	}
	if err := s.Update(ctx, func(tx *Tx) error { return tx.SetChangeStack(c.ID, review.StackRef{}) }); err != nil {
		t.Fatal(err)
	}
	if got := read(); got.Stack != (review.StackRef{}) {
		t.Errorf("stack not emptied: %+v", got.Stack)
	}
	// By the head branch, in any state.
	if err := s.View(ctx, func(tx *Tx) error {
		for head, n := range map[string]int{"feat/a": 1, "feat/none": 0} {
			cs, err := tx.ChangesByHead(head)
			if err != nil || len(cs) != n {
				t.Errorf("ChangesByHead(%s): %d, %v", head, len(cs), err)
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	// Values not of their form read as nothing.
	for _, q := range []string{
		`UPDATE changes SET under_oid = 'not an oid', stack_number = 12, stack_position = 4, stack_size = 3`,
		`UPDATE changes SET under_oid = x'1b5b324a', stack_number = -1, stack_position = 1, stack_size = 1`,
		`UPDATE changes SET under_oid = '` + strings.Repeat("a", 4000) + `', stack_number = 12, stack_position = 1, stack_size = 21`,
		`UPDATE changes SET under_oid = 12, stack_number = 'x', stack_position = 1.5, stack_size = x'00'`,
		`UPDATE changes SET stack_number = 9223372036854775807, stack_position = 9223372036854775807, stack_size = 9223372036854775807`,
	} {
		if _, err := s.db.Exec(q); err != nil {
			t.Fatal(err)
		}
		if got := read(); got.UnderOID != "" || got.Stack != (review.StackRef{}) {
			t.Errorf("%s: under %q, stack %+v", q, got.UnderOID, got.Stack)
		}
	}
}

// What the cross-repo view reads for joining the stacks, of a file another process may
// have written: the commits, GitHub's stack and the branches, each only in its form.
func TestCrossSummaryLayers(t *testing.T) {
	t.Parallel()
	a, b, u := oid("a"), oid("b"), oid("c")
	const cols = `, under_oid, stack_number, stack_position, stack_size) VALUES `
	mine := strings.Replace(change, `) VALUES `, cols, 1)
	row := func(id, role, head, base, state, extra string) string {
		return mine + `('` + id + `','` + role + `','` + base + `','` + head + `','o','` + b + `','` + a + `','user',1,'` + state +
			`','T','agent:cli','2031-01-02T00:00:00Z','2031-01-02T00:00:00Z',` + extra + `)`
	}
	snap := func(id, n, merge string) string {
		return `INSERT INTO pr_snapshots (` + snapshotCols12Names + `) VALUES ('` + id + `',` + n + `,'PR_1','OPEN',0,'` + a + `','main','APPROVED',NULL,'` + merge + `','[]',
  '{"state":"SUCCESS","items":[]}','[]','U','me',1,'x','x','')`
	}
	c := gitDir(t, true)
	rawExec(t, c,
		row("chg_01J0000000000000000000000A", "mine", "feat/a", "main", "published", `'`+u+`',7,1,2`),
		`UPDATE changes SET pr_number = 11 WHERE id = 'chg_01J0000000000000000000000A'`,
		snap("chg_01J0000000000000000000000A", "11", "BEHIND"),
		row("chg_01J0000000000000000000000B", "mine", "feat/b", "feat/a", "open", `'bad',7,5,2`),
		row("chg_01J0000000000000000000000C", "mine", "feat/c", "feat/b", "open", `x'1b',-3,1,1`),
		row("chg_01J0000000000000000000000D", "theirs", "feat/d", "feat/a", "open", `'`+u+`',7,2,2`),
		`UPDATE changes SET pr_number = 12 WHERE id = 'chg_01J0000000000000000000000D'`,
		snap("chg_01J0000000000000000000000D", "12", ""),
	)
	r, err := heldDeadline(t).openReadOnly(bg, foundAt(c))
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	s, err := r.CrossSummary(bg)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]review.CrossLayer{}
	for _, ch := range s.Changes {
		got[ch.ID[len(ch.ID)-1:]] = ch.Layer
	}
	if l := got["A"]; l.HeadOID != a || l.BaseOID != b || l.UnderOID != u || l.Stack != (review.StackRef{Number: 7, Position: 1, Size: 2}) ||
		l.MergeState != "BEHIND" || l.CreatedAt.IsZero() {
		t.Errorf("A: %+v", l)
	}
	if l := got["B"]; l.UnderOID != "" || l.Stack != (review.StackRef{}) || l.HeadOID != a {
		t.Errorf("B: %+v", l)
	}
	if l := got["C"]; l.UnderOID != "" || l.Stack != (review.StackRef{}) {
		t.Errorf("C: %+v", l)
	}
	if len(s.TheirsOpen) != 1 {
		t.Fatalf("%d of other people's", len(s.TheirsOpen))
	}
	if th := s.TheirsOpen[0]; th.HeadBranch != "feat/d" || th.Base != "feat/a" || th.Fork || th.ReviewDecision != "APPROVED" || th.Checks != "SUCCESS" ||
		th.Layer.UnderOID != u || th.Layer.Stack != (review.StackRef{Number: 7, Position: 2, Size: 2}) || th.Layer.HeadOID != a {
		t.Errorf("theirs: %+v", th)
	}
}
