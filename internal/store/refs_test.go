package store

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
)

// change-refs (#216): the references outside a change, design.md 2.4・3 章.

func refsColumns(t *testing.T, s *Store) int {
	t.Helper()
	var n int
	if err := s.db.QueryRow(`SELECT count(*) FROM pragma_table_info('changes') WHERE name IN ('prj','prj_by','asagao','asagao_by')`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func setRefs(s *Store, id string, cur, next review.Refs) error {
	return s.Update(ctx, func(tx *Tx) error { return tx.SetRefs(review.ChangeID(id), cur, next) })
}

func TestMigration22AddsRefsAndKeepsTheChanges(t *testing.T) {
	all := migrations
	if len(all) < 22 {
		t.Fatalf("%d migrations", len(all))
	}
	withMigrations(t, all[:21])
	path := filepath.Join(t.TempDir(), "s.db")
	s, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	if refsColumns(t, s) != 0 {
		t.Fatal("the columns before migration 22")
	}
	c := sampleChange(chg1, "feat/a")
	c.PRNumber, c.PRNodeID, c.PRURL = 7, "PR_x", "https://github.com/octo/hello/pull/7"
	if err := s.Update(ctx, func(tx *Tx) error { return tx.InsertChange(c) }); err != nil {
		t.Fatal(err)
	}
	before := rowsDump(t, s, `SELECT * FROM changes`)
	s.Close()

	migrations = all
	s, err = Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if userVersion(t, s) != len(all) || refsColumns(t, s) != 4 {
		t.Fatalf("user_version = %d, columns %d", userVersion(t, s), refsColumns(t, s))
	}
	// The new columns come last: the row before them is as it was.
	if !strings.HasPrefix(rowsDump(t, s, `SELECT * FROM changes`), strings.TrimSuffix(before, "\n")) {
		t.Errorf("the row changed:\n%s\nwas\n%s", rowsDump(t, s, `SELECT * FROM changes`), before)
	}
	if got := rowsDump(t, s, `SELECT prj IS NULL AS a, prj_by IS NULL AS b, asagao IS NULL AS c, asagao_by IS NULL AS d FROM changes`); got != "a=1|b=1|c=1|d=1|\n" {
		t.Errorf("the new columns: %q", got)
	}
	if got := rowsDump(t, s, `PRAGMA foreign_key_check`); got != "" {
		t.Errorf("foreign_key_check: %q", got)
	}
	got, err := readChange(s, chg1)
	if err != nil || got.Refs != (review.Refs{}) {
		t.Errorf("refs = %+v, %v", got.Refs, err)
	}
}

func TestSetRefsWritesAndReads(t *testing.T) {
	t.Parallel()
	s := openNew(t, filepath.Join(t.TempDir(), "s.db"))
	c := sampleChange(chg1, "feat/a")
	if err := s.Update(ctx, func(tx *Tx) error { return tx.InsertChange(c) }); err != nil {
		t.Fatal(err)
	}
	next := review.Refs{Prj: "web.v2", PrjBy: actor.KindAgent, Asagao: "desk:3f9a0c1d2e4b5a69", AsagaoBy: actor.KindUser}
	if err := setRefs(s, chg1, review.Refs{}, next); err != nil {
		t.Fatal(err)
	}
	got, err := readChange(s, chg1)
	if err != nil || got.Refs != next {
		t.Fatalf("refs = %+v, %v", got.Refs, err)
	}
	if !got.UpdatedAt.Equal(t0) {
		t.Errorf("updated_at moved: %v", got.UpdatedAt)
	}
	// The user clears prj: no value, the user as its writer.
	cleared := next
	cleared.Prj, cleared.PrjBy = "", actor.KindUser
	if err := setRefs(s, chg1, next, cleared); err != nil {
		t.Fatal(err)
	}
	if got, _ := readChange(s, chg1); got.Refs != cleared {
		t.Errorf("refs = %+v", got.Refs)
	}
	if got := rowsDump(t, s, `SELECT prj, prj_by FROM changes`); got != "prj=<nil>|prj_by=user|\n" {
		t.Errorf("%q", got)
	}
	// An agent takes its own away: nobody's.
	none := cleared
	none.Asagao, none.AsagaoBy = "", ""
	cur := cleared
	cur.AsagaoBy = actor.KindAgent
	if _, err := s.db.Exec(`UPDATE changes SET asagao_by = 'agent'`); err != nil {
		t.Fatal(err)
	}
	if err := setRefs(s, chg1, cur, none); err != nil {
		t.Fatal(err)
	}
	if got := rowsDump(t, s, `SELECT asagao, asagao_by FROM changes`); got != "asagao=<nil>|asagao_by=<nil>|\n" {
		t.Errorf("%q", got)
	}
	// Nothing changed is nothing written, even on no row.
	if err := setRefs(s, chg2, none, none); err != nil {
		t.Errorf("same: %v", err)
	}
}

// A key written after the reading is never overwritten: the update compares with what was
// read and is ErrRefsChanged, the whole transaction rolled back.
func TestSetRefsComparesWithTheReading(t *testing.T) {
	t.Parallel()
	s := openNew(t, filepath.Join(t.TempDir(), "s.db"))
	if err := s.Update(ctx, func(tx *Tx) error { return tx.InsertChange(sampleChange(chg1, "feat/a")) }); err != nil {
		t.Fatal(err)
	}
	read := review.Refs{} // what the agent read
	// The user writes prj after the agent read it.
	user := review.Refs{Prj: "mine", PrjBy: actor.KindUser}
	if err := setRefs(s, chg1, review.Refs{}, user); err != nil {
		t.Fatal(err)
	}
	agent := review.Refs{Prj: "theirs", PrjBy: actor.KindAgent, Asagao: "12", AsagaoBy: actor.KindAgent}
	if err := setRefs(s, chg1, read, agent); !errors.Is(err, review.ErrRefsChanged) {
		t.Fatalf("err = %v", err)
	}
	if got, _ := readChange(s, chg1); got.Refs != user {
		t.Errorf("refs = %+v", got.Refs)
	}
	// The user cleared asagao after the reading; prj written first is rolled back with it.
	if err := setRefs(s, chg1, user, review.Refs{Prj: "mine", PrjBy: actor.KindUser, AsagaoBy: actor.KindUser}); err != nil {
		t.Fatal(err)
	}
	stale := user // read before the clearing
	next := review.Refs{Prj: "other", PrjBy: actor.KindUser, Asagao: "13", AsagaoBy: actor.KindAgent}
	if err := setRefs(s, chg1, stale, next); !errors.Is(err, review.ErrRefsChanged) {
		t.Fatalf("err = %v", err)
	}
	if got := rowsDump(t, s, `SELECT prj, prj_by, asagao, asagao_by FROM changes`); got != "prj=mine|prj_by=user|asagao=<nil>|asagao_by=user|\n" {
		t.Errorf("%q", got)
	}
	// The writer alone counts too: the same value by another kind is not what was read.
	if err := setRefs(s, chg1, review.Refs{Prj: "mine", PrjBy: actor.KindAgent, AsagaoBy: actor.KindUser},
		review.Refs{Prj: "x", PrjBy: actor.KindAgent, AsagaoBy: actor.KindUser}); !errors.Is(err, review.ErrRefsChanged) {
		t.Errorf("err = %v", err)
	}
}

// The CHECKs refuse a value not of its form and a writer that is neither the user nor an
// agent, whoever writes the row.
func TestRefsCheck(t *testing.T) {
	t.Parallel()
	s := openNew(t, filepath.Join(t.TempDir(), "s.db"))
	if err := s.Update(ctx, func(tx *Tx) error { return tx.InsertChange(sampleChange(chg1, "feat/a")) }); err != nil {
		t.Fatal(err)
	}
	set := func(col string, v any) error {
		_, err := s.db.Exec(`UPDATE changes SET `+col+` = ? WHERE id = ?`, v, chg1)
		return err
	}
	for _, v := range []any{"", strings.Repeat("a", 65), ".a", "-a", "_a", "Ab", "a b", "a\nb", "a/b", "a:b", []byte("ab")} {
		if err := set("prj", v); err == nil {
			t.Errorf("prj %q taken", v)
		}
	}
	for _, v := range []any{strings.Repeat("a", 64), "a.b_c-d", "0", nil} {
		if err := set("prj", v); err != nil {
			t.Errorf("prj %q: %v", v, err)
		}
	}
	for _, v := range []any{"", strings.Repeat("1", 21), "desk:", "desk:" + strings.Repeat("a", 33), "desk:A", "desk:a.b", "desk:a-b",
		"Desk:a", "1 2", "12\n", "-1", []byte("12"), "https://app.asana.com/0/1/2"} {
		if err := set("asagao", v); err == nil {
			t.Errorf("asagao %q taken", v)
		}
	}
	for _, v := range []any{strings.Repeat("1", 20), "desk:a", "desk:" + strings.Repeat("a", 32), nil} {
		if err := set("asagao", v); err != nil {
			t.Errorf("asagao %q: %v", v, err)
		}
	}
	for _, col := range []string{"prj_by", "asagao_by"} {
		for _, v := range []any{"", "github", "user:tui", "agent:cli", "unknown", "User"} {
			if err := set(col, v); err == nil {
				t.Errorf("%s %q taken", col, v)
			}
		}
		for _, v := range []any{"user", "agent", nil} {
			if err := set(col, v); err != nil {
				t.Errorf("%s %q: %v", col, v, err)
			}
		}
	}
	// SetRefs refuses a bad form before the CHECK.
	if err := setRefs(s, chg1, review.Refs{}, review.Refs{Prj: "A", PrjBy: actor.KindAgent}); !errors.Is(err, review.ErrBadPrj) {
		t.Errorf("err = %v", err)
	}
	if err := setRefs(s, chg1, review.Refs{}, review.Refs{Asagao: "x", AsagaoBy: actor.KindAgent}); !errors.Is(err, review.ErrBadAsagao) {
		t.Errorf("err = %v", err)
	}
}

// A store rewritten past the CHECKs (design.md 5 章) is read with the bad values as none.
func TestScanChangeChecksTheRefsAgain(t *testing.T) {
	t.Parallel()
	s := openNew(t, filepath.Join(t.TempDir(), "s.db"))
	if err := s.Update(ctx, func(tx *Tx) error { return tx.InsertChange(sampleChange(chg1, "feat/a")) }); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name                         string
		prj, prjBy, asagao, asagaoBy any
		want                         review.Refs
	}{
		{"65 good characters", strings.Repeat("a", 65), "agent", strings.Repeat("1", 21), "agent", review.Refs{}},
		{"control characters", "p\x1b[2J", "user", "desk:a b", "agent", review.Refs{PrjBy: actor.KindUser}},
		{"upper case and a URL", "Prj", "agent", "https://app.asana.com/0/1/2", "user", review.Refs{AsagaoBy: actor.KindUser}},
		{"another writer", "p", "user:tui", "12", "github", review.Refs{}},
		{"value without a writer", "p", nil, "12", nil, review.Refs{}},
		{"good", "p", "user", "12", "agent", review.Refs{Prj: "p", PrjBy: actor.KindUser, Asagao: "12", AsagaoBy: actor.KindAgent}},
	} {
		conn, err := s.db.Conn(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := conn.ExecContext(ctx, `PRAGMA ignore_check_constraints = ON`); err != nil {
			t.Fatal(err)
		}
		_, err = conn.ExecContext(ctx, `UPDATE changes SET prj = ?, prj_by = ?, asagao = ?, asagao_by = ? WHERE id = ?`,
			tc.prj, tc.prjBy, tc.asagao, tc.asagaoBy, chg1)
		if _, err2 := conn.ExecContext(ctx, `PRAGMA ignore_check_constraints = OFF`); err2 != nil {
			t.Fatal(err2)
		}
		conn.Close()
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		got, err := readChange(s, chg1)
		if err != nil || got.Refs != tc.want {
			t.Errorf("%s: %+v, %v", tc.name, got.Refs, err)
		}
	}
}

// A row rewritten into what reads as none (an agent without a value, a bad value of the
// user's) can still be written over by what was read: SetRefs compares with the reading,
// not with the raw columns.
func TestSetRefsOverARewrittenRow(t *testing.T) {
	t.Parallel()
	s := openNew(t, filepath.Join(t.TempDir(), "s.db"))
	if err := s.Update(ctx, func(tx *Tx) error { return tx.InsertChange(sampleChange(chg1, "feat/a")) }); err != nil {
		t.Fatal(err)
	}
	// Passes the CHECKs: read as nobody's.
	if _, err := s.db.Exec(`UPDATE changes SET prj = NULL, prj_by = 'agent'`); err != nil {
		t.Fatal(err)
	}
	read, err := readChange(s, chg1)
	if err != nil || read.Refs != (review.Refs{}) {
		t.Fatalf("read %+v, %v", read.Refs, err)
	}
	next := review.Refs{Prj: "p", PrjBy: actor.KindAgent}
	if err := setRefs(s, chg1, read.Refs, next); err != nil {
		t.Fatalf("over agent without a value: %v", err)
	}
	if got, _ := readChange(s, chg1); got.Refs != next {
		t.Errorf("refs = %+v", got.Refs)
	}
	// A bad value of the user's reads as cleared by the user; the user writes over it.
	conn, err := s.db.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{`PRAGMA ignore_check_constraints = ON`, `UPDATE changes SET prj = 'BAD', prj_by = 'user'`,
		`PRAGMA ignore_check_constraints = OFF`} {
		if _, err := conn.ExecContext(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	conn.Close()
	cleared := review.Refs{PrjBy: actor.KindUser}
	if got, _ := readChange(s, chg1); got.Refs != cleared {
		t.Fatalf("refs = %+v", got.Refs)
	}
	if err := setRefs(s, chg1, cleared, review.Refs{Prj: "q", PrjBy: actor.KindUser}); err != nil {
		t.Fatalf("over a bad value: %v", err)
	}
	if got := rowsDump(t, s, `SELECT prj, prj_by FROM changes`); got != "prj=q|prj_by=user|\n" {
		t.Errorf("%q", got)
	}
}

// SetRefs refuses a pair the store would read otherwise, and a change that is not there.
func TestSetRefsRefusesBadPairs(t *testing.T) {
	t.Parallel()
	s := openNew(t, filepath.Join(t.TempDir(), "s.db"))
	if err := s.Update(ctx, func(tx *Tx) error { return tx.InsertChange(sampleChange(chg1, "feat/a")) }); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		next review.Refs
		err  error
	}{
		{"value without a writer", review.Refs{Prj: "p"}, actor.ErrUnknownActor},
		{"asagao without a writer", review.Refs{Asagao: "12"}, actor.ErrUnknownActor},
		{"agent without a value", review.Refs{PrjBy: actor.KindAgent}, review.ErrBadPrj},
		{"agent without asagao", review.Refs{AsagaoBy: actor.KindAgent}, review.ErrBadAsagao},
		{"another writer", review.Refs{Prj: "p", PrjBy: actor.KindGitHub}, actor.ErrUnknownActor},
		{"another writer clearing", review.Refs{AsagaoBy: "user:tui"}, actor.ErrUnknownActor},
	} {
		if err := setRefs(s, chg1, review.Refs{}, tc.next); !errors.Is(err, tc.err) {
			t.Errorf("%s: %v", tc.name, err)
		}
	}
	if got := rowsDump(t, s, `SELECT prj, prj_by, asagao, asagao_by FROM changes`); got != "prj=<nil>|prj_by=<nil>|asagao=<nil>|asagao_by=<nil>|\n" {
		t.Errorf("written: %q", got)
	}
	if err := setRefs(s, chg2, review.Refs{}, review.Refs{Prj: "p", PrjBy: actor.KindUser}); !errors.Is(err, review.ErrNotFound) {
		t.Errorf("no change: %v", err)
	}
}
