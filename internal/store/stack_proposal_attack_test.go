package store

import (
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/amasok/yugao/internal/domain/review"
)

// The table made again by someone who can write the .git directory, without a constraint of
// its own: whatever a column holds, the row is read as none and the read does not fail.
func TestAttackStackProposalTableRemade(t *testing.T) {
	t.Parallel()
	s := withStackProposal(t)
	exec := func(q string) {
		t.Helper()
		if _, err := s.db.Exec(q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	exec(`DROP TABLE stack_proposals`)
	exec(`CREATE TABLE stack_proposals (change_id, choice, base_branch, under_change, proposed_by, proposed_at)`)
	good := []string{`'add'`, `'feat/a'`, `'` + chg2 + `'`, `'agent:cli'`, `'2026-01-02T03:04:05.000000000Z'`}
	read := func(col int, v string) (review.StackProposal, bool) {
		t.Helper()
		row := append([]string{`'` + chg1 + `'`}, good...)
		if col > 0 {
			row[col] = v
		}
		exec(`DELETE FROM stack_proposals`)
		exec(`INSERT INTO stack_proposals VALUES (` + strings.Join(row, ",") + `)`)
		return readStackProposal(t, s)
	}
	if _, ok := read(0, ""); !ok {
		t.Fatal("the row of the form is not read")
	}
	for col := 1; col <= len(good); col++ {
		for _, v := range []string{`NULL`, `0`, `1.5e300`, `''`, `zeroblob(4000000)`, `x'c328'`, `char(27,91,50,74)`} {
			// A number is a branch's name all the same ("0"): only another base.
			if col == 2 && (v == `0` || v == `1.5e300`) {
				continue
			}
			if got, ok := read(col, v); ok {
				t.Errorf("column %d = %s: read as %+v", col, v, got)
			}
		}
	}
	// The longest branch's name there is, and one byte more (not cut into one that is).
	long := strings.Repeat("a", 255)
	if got, ok := read(2, `'`+long+`'`); !ok || got.BaseBranch != long {
		t.Errorf("255 bytes: %v %d", ok, len(got.BaseBranch))
	}
	if got, ok := read(2, `'`+long+`a'`); ok {
		t.Errorf("256 bytes: read, %d", len(got.BaseBranch))
	}
	// A writer whose name is longer than any is not cut into one.
	if got, ok := read(4, `'agent:mcp:`+strings.Repeat("a", 200)+`'`); ok {
		t.Errorf("a long writer: %s", got.ProposedBy)
	}
}

// A store of 46 opened by several at once moves to 47 once, and what the other tables had
// stays.
func TestAttackMigration47OpenedAtOnce(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "s.db")
	s, err := openAt(46, path)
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
	var tables []string
	rows, err := s.db.Query(`SELECT name FROM sqlite_master WHERE type = 'table' ORDER BY name`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			t.Fatal(err)
		}
		tables = append(tables, n)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	rows.Close()
	before := map[string]string{}
	for _, n := range tables {
		before[n] = rowsDump(t, s, `SELECT * FROM "`+n+`"`)
	}
	s.Close()

	const at = 8
	var wg sync.WaitGroup
	start := make(chan struct{})
	opened := make([]*Store, at)
	errs := make([]error, at)
	for i := range at {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			opened[i], errs[i] = openAt(47, path)
		}()
	}
	close(start)
	wg.Wait()
	for i := range at {
		if errs[i] != nil {
			t.Errorf("open %d: %v", i, errs[i])
			continue
		}
		defer opened[i].Close()
	}
	if t.Failed() {
		return
	}
	s = opened[0]
	if v := userVersion(t, s); v != 47 {
		t.Errorf("user_version = %d", v)
	}
	for _, n := range tables {
		if got := rowsDump(t, s, `SELECT * FROM "`+n+`"`); got != before[n] {
			t.Errorf("%s:\n%s\nwas\n%s", n, got, before[n])
		}
	}
	if got := rowsDump(t, s, `SELECT * FROM stack_proposals`); got != "" {
		t.Errorf("rows: %s", got)
	}
}
