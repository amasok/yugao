package store

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
)

// change-refs (#216): the table change_refs, design.md 2.4・3 章.

const (
	kU = actor.KindUser
	kA = actor.KindAgent
)

func rf(key, value string, by actor.Kind) review.Ref {
	return review.Ref{Key: key, Value: value, By: by}
}

func setRefs(s *Store, id string, cur, next review.Refs) error {
	return s.Update(ctx, func(tx *Tx) error { return tx.SetRefs(review.ChangeID(id), cur, next) })
}

func newRefsStore(t *testing.T) *Store {
	t.Helper()
	s := openNew(t, filepath.Join(t.TempDir(), "s.db"))
	if err := s.Update(ctx, func(tx *Tx) error {
		if err := tx.InsertChange(sampleChange(chg1, "feat/a")); err != nil {
			return err
		}
		return tx.InsertChange(sampleChange(chg2, "feat/b"))
	}); err != nil {
		t.Fatal(err)
	}
	return s
}

func refsOf(t *testing.T, s *Store, id string) review.Refs {
	t.Helper()
	c, err := readChange(s, id)
	if err != nil {
		t.Fatal(err)
	}
	return c.Refs
}

// rawRefs runs stmts on one connection of s with the CHECKs off (a store rewritten from a
// sandbox).
func rawRefs(t *testing.T, s *Store, stmts ...string) {
	t.Helper()
	conn, err := s.db.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	for _, q := range append(append([]string{`PRAGMA ignore_check_constraints = ON`}, stmts...), `PRAGMA ignore_check_constraints = OFF`) {
		if _, err := conn.ExecContext(ctx, q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
}

func TestMigration22AddsChangeRefsAndKeepsTheChanges(t *testing.T) {
	t.Parallel()
	all := migrations
	if len(all) < 22 {
		t.Fatalf("%d migrations: this test knows 22", len(all))
	}
	all = all[:22]
	o := under(all[:21])
	path := filepath.Join(t.TempDir(), "s.db")
	s, err := o.openPath(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	c := sampleChange(chg1, "feat/a")
	c.PRNumber, c.PRNodeID, c.PRURL = 7, "PR_x", "https://github.com/octo/hello/pull/7"
	if err := s.Update(ctx, func(tx *Tx) error { return tx.InsertChange(c) }); err != nil {
		t.Fatal(err)
	}
	before := rowsDump(t, s, `SELECT * FROM changes`)
	s.Close()

	o.migs = all
	s, err = o.openPath(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if userVersion(t, s) != 22 {
		t.Fatalf("user_version = %d", userVersion(t, s))
	}
	if got := rowsDump(t, s, `SELECT * FROM changes`); got != before {
		t.Errorf("the row changed:\n%s\nwas\n%s", got, before)
	}
	if got := rowsDump(t, s, `SELECT name FROM pragma_table_info('change_refs') ORDER BY cid`); got != "name=change_id|\nname=key|\nname=value|\nname=written_by|\n" {
		t.Errorf("columns: %q", got)
	}
	if got := rowsDump(t, s, `PRAGMA foreign_key_check`); got != "" {
		t.Errorf("foreign_key_check: %q", got)
	}
	// The refs are read without the change (a later migration's columns are not here).
	if r, err := refsFor(ctx, s.db, []string{chg1}); err != nil || len(r) != 0 {
		t.Errorf("refs = %+v, %v", r, err)
	}
}

func TestSetRefsWritesAndReads(t *testing.T) {
	t.Parallel()
	s := newRefsStore(t)
	one := review.Refs{rf("asana", "https://app.asana.com/0/1/2", kA), rf("jira", "", kU), rf("prj", "prj-sec", kU)}
	if err := setRefs(s, chg1, nil, one); err != nil {
		t.Fatal(err)
	}
	if got := refsOf(t, s, chg1); !got.Equal(one) {
		t.Errorf("refs = %+v", got)
	}
	if got := refsOf(t, s, chg2); len(got) != 0 {
		t.Errorf("the other change: %+v", got)
	}
	// Changed, taken away, added; the rest left.
	two := review.Refs{rf("asana", "https://x/3", kU), rf("desk", "d1", kA), rf("prj", "prj-sec", kU)}
	if err := setRefs(s, chg1, one, two); err != nil {
		t.Fatal(err)
	}
	if got := refsOf(t, s, chg1); !got.Equal(two) {
		t.Errorf("refs = %+v", got)
	}
	// Nothing to write is nothing.
	if err := setRefs(s, chg1, two, two); err != nil {
		t.Error(err)
	}
	// The other readers fill them too.
	err := s.View(ctx, func(tx *Tx) error {
		all, err := tx.Changes()
		if err != nil {
			return err
		}
		for _, c := range all {
			if c.ID == chg1 && !c.Refs.Equal(two) || c.ID == chg2 && len(c.Refs) != 0 {
				t.Errorf("Changes: %s %+v", c.ID, c.Refs)
			}
		}
		c, ok, err := tx.LiveChangeByHead("feat/a")
		if err != nil || !ok || !c.Refs.Equal(two) {
			t.Errorf("LiveChangeByHead: %+v %v %v", c.Refs, ok, err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	// updated_at does not move.
	if got := rowsDump(t, s, `SELECT updated_at FROM changes WHERE id = ?`, chg1); got != rowsDump(t, s, `SELECT created_at AS updated_at FROM changes WHERE id = ?`, chg1) {
		t.Errorf("updated_at: %s", got)
	}
}

// A row written after the reading is never overwritten: UPDATE, DELETE and the agent's
// INSERT each meet 0 rows and are ErrRefsChanged, the whole transaction rolled back.
func TestSetRefsComparesWithTheReading(t *testing.T) {
	t.Parallel()
	s := newRefsStore(t)
	base := review.Refs{rf("a", "1", kA), rf("b", "2", kA)}
	if err := setRefs(s, chg1, nil, base); err != nil {
		t.Fatal(err)
	}
	// The user writes after the agent read base.
	now := review.Refs{rf("a", "u", kU), rf("b", "u", kU), rf("c", "u", kU)}
	if err := setRefs(s, chg1, base, now); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		next review.Refs
	}{
		{"update", review.Refs{rf("a", "9", kA), rf("b", "2", kA)}},
		{"delete", review.Refs{rf("b", "2", kA)}},
		{"insert", review.Refs{rf("a", "1", kA), rf("b", "2", kA), rf("c", "x", kA)}},
	} {
		if err := setRefs(s, chg1, base, tc.next); !errors.Is(err, review.ErrRefsChanged) {
			t.Errorf("%s: err = %v", tc.name, err)
		}
		if got := refsOf(t, s, chg1); !got.Equal(now) {
			t.Errorf("%s: refs = %+v", tc.name, got)
		}
	}
	// A write that went through first is rolled back with the one refused: d's INSERT
	// runs, then c's meets the user's row.
	if err := setRefs(s, chg1, now, review.Refs{rf("a", "u", kU), rf("b", "u", kU), rf("d", "x", kA)}); err != nil {
		t.Fatal(err)
	}
	read := review.Refs{rf("a", "u", kU), rf("b", "u", kU)} // read before d, then c was put
	if err := setRefs(s, chg1, nil, review.Refs{rf("c", "u", kU)}); err != nil {
		t.Fatal(err)
	}
	now = review.Refs{rf("a", "u", kU), rf("b", "u", kU), rf("c", "u", kU), rf("d", "x", kA)}
	if err := setRefs(s, chg1, read, review.Refs{rf("a", "u", kU), rf("b", "u", kU), rf("bb", "y", kA), rf("c", "z", kA)}); !errors.Is(err, review.ErrRefsChanged) {
		t.Errorf("rolled back: err = %v", err)
	}
	if got := refsOf(t, s, chg1); !got.Equal(now) {
		t.Errorf("rolled back: refs = %+v", got)
	}
	// The writer alone counts: the same value by another kind is not what was read.
	if err := setRefs(s, chg1, review.Refs{rf("a", "u", kA)}, review.Refs{rf("a", "v", kA)}); !errors.Is(err, review.ErrRefsChanged) {
		t.Errorf("writer: %v", err)
	}
	// The user's insert over a row it did not read writes over it.
	if err := setRefs(s, chg1, nil, review.Refs{rf("c", "w", kU)}); err != nil {
		t.Errorf("user insert: %v", err)
	}
	if x, _ := refsOf(t, s, chg1).Get("c"); x.Value != "w" {
		t.Errorf("c = %+v", x)
	}
}

// SetRefs refuses a row the store would read otherwise.
func TestSetRefsRefusesBadRows(t *testing.T) {
	t.Parallel()
	s := newRefsStore(t)
	var nine review.Refs
	for i := range 9 {
		nine = append(nine, review.Ref{Key: fmt.Sprintf("k%d", i), Value: "v", By: kA})
	}
	for _, tc := range []struct {
		next review.Refs
		err  error
	}{
		{review.Refs{rf("BAD", "v", kU)}, review.ErrBadRefKey},
		{review.Refs{rf("a", "x y", kU)}, review.ErrBadRefValue},
		{review.Refs{rf("a", "", kA)}, review.ErrBadRefValue},
		{review.Refs{rf("a", "v", "root")}, actor.ErrUnknownActor},
		{review.Refs{rf("a", "v", "")}, actor.ErrUnknownActor},
		{review.Refs{rf("a", "v", kU), rf("a", "w", kU)}, review.ErrDupRefKey},
		{nine, review.ErrTooManyRefs},
	} {
		if err := setRefs(s, chg1, nil, tc.next); !errors.Is(err, tc.err) {
			t.Errorf("%+v: %v, want %v", tc.next, err, tc.err)
		}
	}
	if got := rowsDump(t, s, `SELECT count(*) AS n FROM change_refs`); got != "n=0|\n" {
		t.Errorf("rows: %q", got)
	}
}

// The CHECKs refuse a row not of its form, whoever writes it.
func TestChangeRefsCheck(t *testing.T) {
	t.Parallel()
	s := newRefsStore(t)
	ins := func(key, by string, value any) error {
		_, err := s.db.Exec(`INSERT INTO change_refs (change_id, key, value, written_by) VALUES (?, ?, ?, ?)`, chg1, key, value, by)
		if err == nil {
			_, _ = s.db.Exec(`DELETE FROM change_refs`)
		}
		return err
	}
	for _, tc := range []struct {
		key, by string
		value   any
		ok      bool
	}{
		{"prj", "user", "prj-x", true},
		{"jira-key", "agent", "https://x/1?a=b", true},
		{"desk_task", "agent", strings.Repeat("v", 200), true},
		{strings.Repeat("k", 32), "user", nil, true},
		{strings.Repeat("k", 33), "user", "v", false},
		{"", "user", "v", false},
		{"0a", "user", "v", false},
		{"_a", "user", "v", false},
		{"-a", "user", "v", false},
		{"pRJ", "user", "v", false},
		{"a.b", "user", "v", false},
		{"a", "user", strings.Repeat("v", 201), false},
		{"a", "user", "", false},
		{"a", "user", "a b", false},
		{"a", "user", "a\x1b[2J", false},
		{"a", "user", "a‮", false},
		{"a", "user", []byte("blob"), false},
		{"a", "root", "v", false},
		{"a", "agent:cli", "v", false},
		{"a", "agent", nil, false},
	} {
		if err := ins(tc.key, tc.by, tc.value); (err == nil) != tc.ok {
			t.Errorf("%q %q %q: %v", tc.key, tc.by, tc.value, err)
		}
	}
	if _, err := s.db.Exec(`INSERT INTO change_refs (change_id, key, value, written_by) VALUES (?, 'a', 'v', 'user')`, chg1); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`INSERT INTO change_refs (change_id, key, value, written_by) VALUES (?, 'a', 'w', 'agent')`, chg1); err == nil {
		t.Error("the second row of a key")
	}
}

// A store rewritten from a sandbox: refsFor drops what is not of its form before the
// driver could wash it into the form, and reads 8 rows a change at most.
func TestRefsForDropsRewrittenRows(t *testing.T) {
	t.Parallel()
	s := newRefsStore(t)
	row := func(key, value, by string) string {
		return `INSERT INTO change_refs (change_id, key, value, written_by) VALUES ('` + chg1 + `', ` + key + `, ` + value + `, ` + by + `)`
	}
	rawRefs(t, s,
		row(`'ok'`, `'fine'`, `'agent'`),
		row(`'cleared'`, `NULL`, `'user'`),
		row(`'long'`, `'`+strings.Repeat("v", 201)+`'`, `'agent'`),
		row(`'esc'`, `'PRJ' || char(27) || '[2J'`, `'agent'`),
		row(`'esckey' || char(27)`, `'v'`, `'agent'`),
		row(`'tail'`, `'`+strings.Repeat("v", 200)+`' || char(27) || 'x'`, `'agent'`),
		row(`'nul'`, `'a' || char(0) || 'b'`, `'agent'`),
		row(`'bidi'`, `'a' || char(8238) || 'b'`, `'agent'`),
		row(`'root'`, `'v'`, `'root'`),
		row(`'agentnull'`, `NULL`, `'agent'`),
		row(`'blob'`, `X'414243'`, `'agent'`),
		row(`'UP'`, `'v'`, `'user'`),
	)
	if got := refsOf(t, s, chg1); !got.Equal(review.Refs{rf("cleared", "", kU), rf("ok", "fine", kA)}) {
		t.Errorf("refs = %+v", got)
	}
	// 20 rows of the form: the first 8 by key.
	var many []string
	for i := range 20 {
		many = append(many, row(fmt.Sprintf("'m%02d'", i), `'v'`, `'agent'`))
	}
	rawRefs(t, s, many...)
	got := refsOf(t, s, chg2)
	if len(got) != 0 {
		t.Errorf("chg2: %+v", got)
	}
	got = refsOf(t, s, chg1)
	if len(got) != review.MaxRefs || got[0].Key != "cleared" || got[review.MaxRefs-1].Key != "m06" {
		t.Errorf("refs = %+v", got)
	}
}

// A key whose row was rewritten out of its form reads as none: the user may write over
// it, an agent meets it (ErrRefsChanged), so that no rewritten row keeps a key from all.
func TestSetRefsOverARewrittenRow(t *testing.T) {
	t.Parallel()
	s := newRefsStore(t)
	rawRefs(t, s, `INSERT INTO change_refs (change_id, key, value, written_by) VALUES ('`+chg1+`', 'prj', 'a b', 'agent')`)
	cur := refsOf(t, s, chg1)
	if len(cur) != 0 {
		t.Fatalf("refs = %+v", cur)
	}
	if err := setRefs(s, chg1, cur, review.Refs{rf("prj", "x", kA)}); !errors.Is(err, review.ErrRefsChanged) {
		t.Errorf("agent: %v", err)
	}
	if err := setRefs(s, chg1, cur, review.Refs{rf("prj", "x", kU)}); err != nil {
		t.Errorf("user: %v", err)
	}
	if got := refsOf(t, s, chg1); !got.Equal(review.Refs{rf("prj", "x", kU)}) {
		t.Errorf("refs = %+v", got)
	}
}
