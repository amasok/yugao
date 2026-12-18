package store

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
)

// Attacks on change-refs (#216) in the store: the CHECKs against Go's forms, SetRefs's
// comparison and rollback, and reading a rewritten row.

func refsStore(t *testing.T) *Store {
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

// Every short string over a nasty alphabet: the CHECK takes it exactly when Go's form does.
func TestAttackRefsCheckMatchesGoForms(t *testing.T) {
	t.Parallel()
	s := refsStore(t)
	alphabet := []string{"a", "Z", "0", ".", "_", "-", ":", " ", "\n", "é", "d", "desk:", "'", "%", "*", "["}
	var cands []string
	var gen func(prefix string, depth int)
	gen = func(prefix string, depth int) {
		cands = append(cands, prefix)
		if depth == 0 {
			return
		}
		for _, a := range alphabet {
			gen(prefix+a, depth-1)
		}
	}
	gen("", 3)
	cands = append(cands, "desk:abc", "desk:a1", "desk:"+strings.Repeat("z", 32), "desk:"+strings.Repeat("z", 33),
		strings.Repeat("a", 64), strings.Repeat("a", 65), strings.Repeat("7", 20), strings.Repeat("7", 21),
		"0"+strings.Repeat("7", 19), "desk:\n", "12\n", "a\n", "\na")
	for _, c := range cands {
		for _, k := range []struct {
			col   string
			valid func(string) bool
		}{{"prj", review.ValidPrj}, {"asagao", review.ValidAsagao}} {
			_, err := s.db.Exec(`UPDATE changes SET `+k.col+` = ? WHERE id = ?`, c, chg1)
			// "" is none for Go, but the column refuses it (none is NULL).
			want := k.valid(c)
			if (err == nil) != want {
				t.Fatalf("%s %q: CHECK accepted = %v, Go form = %v", k.col, c, err == nil, want)
			}
		}
	}
}

// A number bound to the column gets the TEXT affinity: what is stored is what is read, and
// whatever is stored is a value of the form (or refused).
func TestAttackRefsNumbersBecomeText(t *testing.T) {
	t.Parallel()
	s := refsStore(t)
	for _, v := range []any{int64(12), int64(-1), 1.5, 1e300, int64(0), true, float64(12)} {
		for _, col := range []string{"prj", "asagao"} {
			if _, err := s.db.Exec(`UPDATE changes SET `+col+` = NULL WHERE id = ?`, chg1); err != nil {
				t.Fatal(err)
			}
			_, err := s.db.Exec(`UPDATE changes SET `+col+` = ? WHERE id = ?`, v, chg1)
			var typ, got string
			if e := s.db.QueryRow(`SELECT typeof(`+col+`), coalesce(`+col+`, '') FROM changes WHERE id = ?`, chg1).Scan(&typ, &got); e != nil {
				t.Fatal(e)
			}
			if err != nil {
				if got != "" {
					t.Errorf("%s %v refused but stored %q", col, v, got)
				}
				continue
			}
			if typ != "text" {
				t.Errorf("%s %v stored as %s", col, v, typ)
			}
			ok := review.ValidPrj(got)
			if col == "asagao" {
				ok = review.ValidAsagao(got)
			}
			if !ok {
				t.Errorf("%s %v stored as %q, not a form", col, v, got)
			}
		}
	}
}

// The CHECK does not see past a NUL (design.md 5 章): a row rewritten that way is read as
// none (or, with a writer, as cleared), never as the part before the NUL.
func TestAttackRefsNULIsNone(t *testing.T) {
	t.Parallel()
	s := refsStore(t)
	for _, v := range []string{"ok\x00", "ok\x00\x1b[2J", "\x00ok", "12\x00ab", "desk:a\x00;"} {
		_, _ = s.db.Exec(`UPDATE changes SET prj = ?, prj_by = 'agent', asagao = ?, asagao_by = 'agent' WHERE id = ?`, v, v, chg1)
		got, err := readChange(s, chg1)
		if err != nil {
			t.Fatal(err)
		}
		if got.Refs.Prj != "" && !review.ValidPrj(got.Refs.Prj) || got.Refs.Asagao != "" && !review.ValidAsagao(got.Refs.Asagao) {
			t.Errorf("%q: read as %+v", v, got.Refs)
		}
		if strings.ContainsAny(got.Refs.Prj+got.Refs.Asagao, "\x00\x1b") {
			t.Errorf("%q: control characters read: %+v", v, got.Refs)
		}
	}
}

// A rewritten row cannot make an agent the user: the writer comes from the two columns
// only, and one the CHECK refuses (read with it ignored) is nobody.
func TestAttackScanChangeWriterOnly(t *testing.T) {
	t.Parallel()
	s := refsStore(t)
	for _, by := range []string{"user:tui", "User", "USER", " user", "agent:cli", "github", ""} {
		conn, err := s.db.Conn(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := conn.ExecContext(ctx, `PRAGMA ignore_check_constraints = ON`); err != nil {
			t.Fatal(err)
		}
		_, err = conn.ExecContext(ctx, `UPDATE changes SET prj = 'p', prj_by = ?, asagao = '12', asagao_by = ? WHERE id = ?`, by, by, chg1)
		_, _ = conn.ExecContext(ctx, `PRAGMA ignore_check_constraints = OFF`)
		conn.Close()
		if err != nil {
			t.Fatal(err)
		}
		got, err := readChange(s, chg1)
		if err != nil || got.Refs != (review.Refs{}) {
			t.Errorf("writer %q: %+v, %v", by, got.Refs, err)
		}
	}
	// Other columns of the rows are not mixed up: the other change reads none.
	if got, _ := readChange(s, chg2); got.Refs != (review.Refs{}) {
		t.Errorf("chg2: %+v", got.Refs)
	}
}

// SetRefs writes one change only, moves neither updated_at nor events, and a call that
// fails halfway (the second key) leaves the first key as it was.
func TestAttackSetRefsOnlyThatRowAndAtomic(t *testing.T) {
	t.Parallel()
	s := refsStore(t)
	eventsBefore := rowsDump(t, s, `SELECT count(*) AS n FROM events`)
	user := review.Refs{Prj: "p", PrjBy: actor.KindUser}
	if err := setRefs(s, chg1, review.Refs{}, user); err != nil {
		t.Fatal(err)
	}
	if got, _ := readChange(s, chg2); got.Refs != (review.Refs{}) {
		t.Errorf("chg2 changed: %+v", got.Refs)
	}
	if got := rowsDump(t, s, `SELECT count(*) AS n FROM events`); got != eventsBefore {
		t.Errorf("events: %q was %q", got, eventsBefore)
	}
	if got := rowsDump(t, s, `SELECT updated_at FROM changes ORDER BY id`); strings.Count(got, "\n") != 2 {
		t.Errorf("%q", got)
	}
	// prj would be written, then asagao is not of its form: nothing stays.
	err := setRefs(s, chg1, user, review.Refs{Prj: "q", PrjBy: actor.KindAgent, Asagao: "bad value", AsagaoBy: actor.KindAgent})
	if !errors.Is(err, review.ErrBadAsagao) {
		t.Fatalf("err = %v", err)
	}
	// A writer the CHECK refuses on the second key.
	err = setRefs(s, chg1, user, review.Refs{Prj: "q", PrjBy: actor.KindAgent, Asagao: "12", AsagaoBy: actor.KindGitHub})
	if err == nil {
		t.Fatal("a writer github taken")
	}
	// The second key is stale.
	if err := s.Update(ctx, func(tx *Tx) error {
		return tx.SetRefs(chg1, review.Refs{Prj: "p", PrjBy: actor.KindUser, Asagao: "99", AsagaoBy: actor.KindAgent},
			review.Refs{Prj: "q", PrjBy: actor.KindAgent, Asagao: "12", AsagaoBy: actor.KindAgent})
	}); !errors.Is(err, review.ErrRefsChanged) {
		t.Fatalf("err = %v", err)
	}
	got, _ := readChange(s, chg1)
	if got.Refs != user {
		t.Errorf("after the failures: %+v", got.Refs)
	}
	// No such change: the comparison finds no row.
	if err := setRefs(s, "chg_01J0000000000000000000ZZZZ", review.Refs{}, user); !errors.Is(err, review.ErrRefsChanged) {
		t.Errorf("missing change: %v", err)
	}
}

// A key's value moved to the same value by another writer is a change too, and the
// untouched key is not compared: a write to prj does not fail on a stale asagao.
func TestAttackSetRefsComparesOnlyWhatItWrites(t *testing.T) {
	t.Parallel()
	s := refsStore(t)
	if err := setRefs(s, chg1, review.Refs{}, review.Refs{Asagao: "12", AsagaoBy: actor.KindUser}); err != nil {
		t.Fatal(err)
	}
	// cur says asagao was none, but this call writes prj only (asagao the same in next).
	stale := review.Refs{}
	next := review.Refs{Prj: "p", PrjBy: actor.KindAgent}
	if err := setRefs(s, chg1, stale, next); err != nil {
		t.Fatalf("err = %v", err)
	}
	got, _ := readChange(s, chg1)
	if got.Refs.Asagao != "12" || got.Refs.AsagaoBy != actor.KindUser || got.Refs.Prj != "p" {
		t.Errorf("%+v", got.Refs)
	}
	// Same value, another writer: an agent's "p" read as the user's is not the same.
	if err := setRefs(s, chg1, review.Refs{Prj: "p", PrjBy: actor.KindUser}, review.Refs{Prj: "p", PrjBy: actor.KindAgent}); !errors.Is(err, review.ErrRefsChanged) {
		t.Errorf("err = %v", err)
	}
	// Only the writer changes (the user takes the agent's value as its own).
	if err := setRefs(s, chg1, review.Refs{Prj: "p", PrjBy: actor.KindAgent}, review.Refs{Prj: "p", PrjBy: actor.KindUser}); err != nil {
		t.Errorf("err = %v", err)
	}
	if got, _ := readChange(s, chg1); got.Refs.PrjBy != actor.KindUser {
		t.Errorf("%+v", got.Refs)
	}
}

// Two writers racing on one key from the same reading: exactly one lands.
func TestAttackSetRefsRaceLandsOnce(t *testing.T) {
	t.Parallel()
	s := refsStore(t)
	const n = 8
	errs := make(chan error, n)
	for i := 0; i < n; i++ {
		by := actor.KindAgent
		if i%2 == 0 {
			by = actor.KindUser
		}
		val := string(rune('a' + i))
		go func() {
			errs <- s.Update(ctx, func(tx *Tx) error {
				return tx.SetRefs(chg1, review.Refs{}, review.Refs{Prj: val, PrjBy: by})
			})
		}()
	}
	ok := 0
	for i := 0; i < n; i++ {
		err := <-errs
		switch {
		case err == nil:
			ok++
		case !errors.Is(err, review.ErrRefsChanged):
			t.Errorf("err = %v", err)
		}
	}
	if ok != 1 {
		t.Errorf("%d writers landed from the same reading", ok)
	}
}
