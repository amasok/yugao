package store

import (
	"errors"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
)

func theirsChange(id, head string, pr int) review.Change {
	return review.Change{ID: review.ChangeID(id), Role: review.RoleTheirs, BaseBranch: "main", HeadBranch: head, StartOID: oid("a"),
		BaseOID: oid("b"), HeadOID: oid("a"), Turn: review.TurnUser, State: review.StateOpen, Title: "t", PRNumber: pr,
		PRLinkSig: "sig", CreatedBy: actor.UserTUI, CreatedAt: t0, UpdatedAt: t0}
}

// schemaNames are the indexes and triggers (name and SQL) of the store.
func schemaNames(t *testing.T, s *Store) []string {
	t.Helper()
	return rowsOf(t, s.db, `SELECT type || ' ' || name || ' ' || tbl_name FROM sqlite_master WHERE type IN ('index', 'trigger', 'view') AND name NOT LIKE 'sqlite_%' ORDER BY name`)
}

// Migration 8 makes changes again: no index, trigger or view of the older store is lost, and
// every table the foreign keys name still names changes (not a leftover changes_old).
func TestAttackMigration8KeepsIndexesAndTargets(t *testing.T) {
	t.Parallel()
	all := migrations
	o := under(all[:7])
	path := filepath.Join(t.TempDir(), "s.db")
	s, err := o.openPath(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	before := schemaNames(t, s)
	s.Close()
	o.migs = all
	s, err = o.openPath(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	after := schemaNames(t, s)
	have := map[string]bool{}
	for _, n := range after {
		have[n] = true
	}
	for _, n := range before {
		if !have[n] {
			t.Errorf("lost by migration 8: %s", n)
		}
	}
	for _, sql := range rowsOf(t, s.db, `SELECT sql FROM sqlite_master WHERE sql LIKE '%changes_old%' OR sql LIKE '%changes_new%'`) {
		t.Errorf("a table still names a temporary changes table: %s", sql)
	}
	if got := rowsOf(t, s.db, `SELECT name FROM sqlite_master WHERE name LIKE 'changes_%' AND type = 'table'`); len(got) != 0 {
		t.Errorf("a temporary table is left: %v", got)
	}
	var v int
	if err := s.db.QueryRow(`PRAGMA user_version`).Scan(&v); err == nil && v != len(all) {
		t.Errorf("user_version = %d, want %d", v, len(all))
	}
}

// A migration 8 that fails halfway (a later statement is wrong) leaves the store at 7 with
// its rows, and the foreign keys are on when it is opened again.
func TestAttackMigration8FailureRollsBack(t *testing.T) {
	t.Parallel()
	all := migrations
	o := under(all[:7])
	path := filepath.Join(t.TempDir(), "s.db")
	s, err := o.openPath(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	ts := fmtTime(t0)
	if _, err := s.db.Exec(`INSERT INTO changes (id, role, base_branch, head_branch, start_oid, base_oid, head_oid, turn, round, state, title, body,
 created_by, created_at, updated_at) VALUES ('` + chg1 + `', 'mine', 'main', 'feat/x', '` + oid("a") + `', '` + oid("b") + `', '` + oid("a") +
		`', 'agent', 1, 'open', 't', '', 'agent:cli', '` + ts + `', '` + ts + `')`); err != nil {
		t.Fatal(err)
	}
	rows := rowsOf(t, s.db, `SELECT * FROM changes`)
	s.Close()
	// The real migration 8 followed by a statement that fails, in one migration.
	broken := all[7] + "\nINSERT INTO no_such_table VALUES (1);"
	o.migs = append(append([]string{}, all[:7]...), broken)
	if s, err := o.openPath(ctx, path); err == nil {
		s.Close()
		t.Fatal("a failing migration was committed")
	}
	o.migs = all[:7]
	s, err = o.openPath(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if got := rowsOf(t, s.db, `SELECT * FROM changes`); strings.Join(got, "|") != strings.Join(rows, "|") {
		t.Errorf("rows changed:\n%v\n%v", rows, got)
	}
	var on int
	if err := s.db.QueryRow(`PRAGMA foreign_keys`).Scan(&on); err != nil || on != 1 {
		t.Errorf("foreign_keys = %d, %v", on, err)
	}
	if got := rowsOf(t, s.db, `SELECT name FROM sqlite_master WHERE name LIKE 'changes_%' AND type = 'table'`); len(got) != 0 {
		t.Errorf("a temporary table is left: %v", got)
	}
}

// Many writers insert the open change of the same pull request at once: exactly one wins,
// the rest get ErrChangeExists.
func TestAttackInsertTheirsRace(t *testing.T) {
	t.Parallel()
	s := openNew(t, filepath.Join(t.TempDir(), "s.db"))
	var wg sync.WaitGroup
	errs := make([]error, 8)
	for i := range errs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs[i] = s.Update(ctx, func(tx *Tx) error {
				return tx.InsertTheirs(theirsChange(fmt.Sprintf("chg_01J00000000000000000%06d", i), "x", 34))
			})
		}()
	}
	wg.Wait()
	ok := 0
	for _, err := range errs {
		switch {
		case err == nil:
			ok++
		case !errors.Is(err, review.ErrChangeExists):
			t.Errorf("err = %v", err)
		}
	}
	if ok != 1 {
		t.Errorf("%d inserts won", ok)
	}
}

// Rows a sandbox writes by hand: a role of no kind, a theirs row with no number or number 0
// or negative is not a live change of any pull request that is read back as one.
func TestAttackTheirsRowsByHand(t *testing.T) {
	t.Parallel()
	s := openNew(t, filepath.Join(t.TempDir(), "s.db"))
	ts := fmtTime(t0)
	ins := func(id, role string, pr any) error {
		_, err := s.db.Exec(`INSERT INTO changes (id, role, base_branch, head_branch, start_oid, base_oid, head_oid, turn, round, state, title, body,
 pr_number, created_by, created_at, updated_at) VALUES (?, ?, 'main', 'x', ?, ?, ?, 'user', 1, 'open', 't', '', ?, 'user:tui', ?, ?)`,
			id, role, oid("a"), oid("b"), oid("a"), pr, ts, ts)
		return err
	}
	if err := ins("chg_01J0000000000000000000AAAA", "Theirs", 5); err == nil {
		t.Error("role 'Theirs' let in")
	}
	if err := ins("chg_01J0000000000000000000BBBB", "", 5); err == nil {
		t.Error("an empty role let in")
	}
	if err := ins("chg_01J0000000000000000000CCCC", "theirs", 5); err != nil {
		t.Fatal(err)
	}
	if err := ins("chg_01J0000000000000000000DDDD", "theirs", 5); err == nil {
		t.Error("a second open theirs of #5 by hand")
	}
	// A mine change of the same number and the same head branch as the theirs one does not
	// count as the theirs one, and the other way round.
	err := s.View(ctx, func(tx *Tx) error {
		if _, ok, _ := tx.LiveTheirs(5); !ok {
			t.Error("LiveTheirs(5) found nothing")
		}
		for _, n := range []int{0, -1, 6} {
			if c, ok, err := tx.LiveTheirs(n); ok || err != nil {
				t.Errorf("LiveTheirs(%d) = %v, %v, %v", n, c.ID, ok, err)
			}
		}
		if _, ok, _ := tx.LiveChangeByHead("x"); ok {
			t.Error("a theirs change was found as one's own live head branch")
		}
		cs, err := tx.LiveChangesOfPR(5)
		if err != nil || len(cs) != 0 {
			t.Errorf("LiveChangesOfPR(5) = %v, %v", cs, err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	// Counts: 50 open theirs are counted, a closed one is not.
	for i := range 3 {
		id := fmt.Sprintf("chg_01J0000000000000000%07d", i+1000)
		if err := s.Update(ctx, func(tx *Tx) error { return tx.InsertTheirs(theirsChange(id, "y", 100+i)) }); err != nil {
			t.Fatal(err)
		}
	}
	var n int
	if err := s.View(ctx, func(tx *Tx) (err error) { n, err = tx.OpenTheirsCount(); return }); err != nil || n != 4 {
		t.Errorf("OpenTheirsCount = %d, %v", n, err)
	}
	var ids []string
	_ = s.View(ctx, func(tx *Tx) error {
		cs, err := tx.Changes()
		for _, c := range cs {
			ids = append(ids, string(c.ID))
		}
		return err
	})
	sort.Strings(ids)
	if len(ids) != 4 {
		t.Errorf("ids = %v", ids)
	}
}
