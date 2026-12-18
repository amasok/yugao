package store

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/review"
)

// change-refs (#216) attack tests: the compare-and-set of SetRefs statement by statement,
// the rows the SQL drops, and a reading of many changes (design.md 2.4・3・5 章).

// rawRef is one INSERT of a row past the CHECKs.
func rawRef(change, key, value, by string) string {
	return `INSERT INTO change_refs (change_id, key, value, written_by) VALUES ('` + change + `', ` + key + `, ` + value + `, ` + by + `)`
}

func refRows(t *testing.T, s *Store, id string) string {
	t.Helper()
	return rowsDump(t, s, `SELECT key, value, written_by FROM change_refs WHERE change_id = ? ORDER BY key`, id)
}

// Each of UPDATE, DELETE and INSERT is a compare-and-set on its own row: a row gone, a
// value written after the reading, a writer that is not the one read, a value where the
// user's clearing was read (and the other way) all meet 0 rows. The write before it, to
// another key, is rolled back with the transaction.
func TestAttackSetRefsEachStatementIsACAS(t *testing.T) {
	t.Parallel()
	type db struct{ key, value, by string } // value "NULL" is SQL NULL
	for _, tc := range []struct {
		name   string
		stored []db
		cur    review.Refs
		next   review.Refs
		want   bool // true: written
	}{
		// UPDATE
		{"update ok", []db{{"a", "'1'", "'agent'"}}, review.Refs{rf("a", "1", kA)}, review.Refs{rf("a", "2", kA)}, true},
		{"update: row gone", nil, review.Refs{rf("a", "1", kA)}, review.Refs{rf("a", "2", kA)}, false},
		{"update: value moved", []db{{"a", "'9'", "'agent'"}}, review.Refs{rf("a", "1", kA)}, review.Refs{rf("a", "2", kA)}, false},
		{"update: writer moved", []db{{"a", "'1'", "'user'"}}, review.Refs{rf("a", "1", kA)}, review.Refs{rf("a", "2", kA)}, false},
		{"update cleared row ok", []db{{"a", "NULL", "'user'"}}, review.Refs{rf("a", "", kU)}, review.Refs{rf("a", "v", kU)}, true},
		{"update: cleared row got a value", []db{{"a", "'x'", "'user'"}}, review.Refs{rf("a", "", kU)}, review.Refs{rf("a", "v", kU)}, false},
		{"update: value row was cleared", []db{{"a", "NULL", "'user'"}}, review.Refs{rf("a", "x", kU)}, review.Refs{rf("a", "v", kU)}, false},
		{"update to cleared ok", []db{{"a", "'1'", "'agent'"}}, review.Refs{rf("a", "1", kA)}, review.Refs{rf("a", "", kU)}, true},
		{"update to cleared: moved", []db{{"a", "'2'", "'agent'"}}, review.Refs{rf("a", "1", kA)}, review.Refs{rf("a", "", kU)}, false},
		// DELETE
		{"delete ok", []db{{"a", "'1'", "'agent'"}}, review.Refs{rf("a", "1", kA)}, nil, true},
		{"delete: row gone", nil, review.Refs{rf("a", "1", kA)}, nil, false},
		{"delete: value moved", []db{{"a", "'9'", "'agent'"}}, review.Refs{rf("a", "1", kA)}, nil, false},
		{"delete: writer moved", []db{{"a", "'1'", "'user'"}}, review.Refs{rf("a", "1", kA)}, nil, false},
		{"delete cleared ok", []db{{"a", "NULL", "'user'"}}, review.Refs{rf("a", "", kU)}, nil, true},
		{"delete: cleared got a value", []db{{"a", "'x'", "'user'"}}, review.Refs{rf("a", "", kU)}, nil, false},
		// INSERT of the agent
		{"agent insert ok", nil, nil, review.Refs{rf("a", "1", kA)}, true},
		{"agent insert: a row of the agent", []db{{"a", "'1'", "'agent'"}}, nil, review.Refs{rf("a", "1", kA)}, false},
		{"agent insert: a row of the user", []db{{"a", "'u'", "'user'"}}, nil, review.Refs{rf("a", "1", kA)}, false},
		{"agent insert: a cleared row", []db{{"a", "NULL", "'user'"}}, nil, review.Refs{rf("a", "1", kA)}, false},
		// INSERT of the user writes over
		{"user insert ok", nil, nil, review.Refs{rf("a", "1", kU)}, true},
		{"user insert over a row", []db{{"a", "'z'", "'agent'"}}, nil, review.Refs{rf("a", "1", kU)}, true},
		{"user insert of a cleared key over a row", []db{{"a", "'z'", "'agent'"}}, nil, review.Refs{rf("a", "", kU)}, true},
	} {
		s := newRefsStore(t)
		for _, r := range tc.stored {
			rawRefs(t, s, rawRef(chg1, "'"+r.key+"'", r.value, r.by))
		}
		// A row of another change with the same key is never touched.
		rawRefs(t, s, rawRef(chg2, `'a'`, `'other'`, `'user'`))
		before := refRows(t, s, chg1)
		// The first write (key "0") is fine and must go with the refusal.
		cur := append(review.Refs{}, tc.cur...)
		next := append(review.Refs{rf("aa", "first", kA)}, tc.next...)
		err := setRefs(s, chg1, cur, next)
		if tc.want {
			if err != nil {
				t.Errorf("%s: %v", tc.name, err)
			}
			if got, _ := refsOf(t, s, chg1).Get("aa"); got.Value != "first" {
				t.Errorf("%s: the first write is lost", tc.name)
			}
		} else {
			if !errors.Is(err, review.ErrRefsChanged) {
				t.Errorf("%s: err = %v", tc.name, err)
			}
			if after := refRows(t, s, chg1); after != before {
				t.Errorf("%s: rows moved\nbefore %q\nafter  %q", tc.name, before, after)
			}
		}
		if got := refRows(t, s, chg2); got != "key=a|value=other|written_by=user|\n" {
			t.Errorf("%s: the other change: %q", tc.name, got)
		}
	}
}

// A change that is not there: the agent's and the user's INSERT are refused, and nothing
// is written.
func TestAttackSetRefsUnknownChange(t *testing.T) {
	t.Parallel()
	s := newRefsStore(t)
	const gone = "chg_01J0000000000000000000ZZZZ"
	for by, r := range map[string]review.Ref{"agent": rf("a", "v", kA), "user": rf("a", "v", kU)} {
		if err := setRefs(s, gone, nil, review.Refs{r}); err == nil {
			t.Errorf("%s: wrote a reference of a change that is not there", by)
		}
	}
	if got := rowsDump(t, s, `SELECT count(*) AS n FROM change_refs`); got != "n=0|\n" {
		t.Errorf("rows: %q", got)
	}
}

// 8 rows are the most; 9 are refused with nothing written, and so is a bad row after a
// good one (the rows are checked before the first write).
func TestAttackSetRefsBoundariesWriteNothing(t *testing.T) {
	t.Parallel()
	s := newRefsStore(t)
	var eight, nine review.Refs
	for i := range 9 {
		r := rf(fmt.Sprintf("k%d", i), "v", kA)
		if i < 8 {
			eight = append(eight, r)
		}
		nine = append(nine, r)
	}
	if err := setRefs(s, chg1, nil, nine); !errors.Is(err, review.ErrTooManyRefs) {
		t.Errorf("9: %v", err)
	}
	for _, bad := range []review.Ref{
		rf("BAD", "v", kA), rf("z", "a b", kA), rf("z", strings.Repeat("v", 201), kA), rf("z", "a\x1b[2J", kA),
		rf("z", "a‮b", kA), rf("z", "a\x00b", kA), rf(strings.Repeat("k", 33), "v", kU), rf("z", "v", "agent:cli"),
	} {
		if err := setRefs(s, chg1, nil, review.Refs{rf("a", "1", kA), bad}); err == nil {
			t.Errorf("%+v was written", bad)
		}
	}
	if got := rowsDump(t, s, `SELECT count(*) AS n FROM change_refs`); got != "n=0|\n" {
		t.Errorf("rows after the refusals: %q", got)
	}
	if err := setRefs(s, chg1, nil, eight); err != nil {
		t.Fatalf("8: %v", err)
	}
	if got := refsOf(t, s, chg1); !got.Equal(eight) {
		t.Errorf("8: %+v", got)
	}
	// The 200 character value and the 32 character key are the longest.
	long := review.Refs{rf(strings.Repeat("k", 32), strings.Repeat("~", 200), kU)}
	if err := setRefs(s, chg2, nil, long); err != nil {
		t.Errorf("longest: %v", err)
	}
	if got := refsOf(t, s, chg2); !got.Equal(long) {
		t.Errorf("longest: %+v", got)
	}
}

// Each variant of a rewritten row, alone beside a good one, is dropped whole before the
// driver could wash it into a row of the form.
func TestAttackRefsForDropsEachRewrittenRow(t *testing.T) {
	t.Parallel()
	ascii200 := strings.Repeat("v", 200)
	for _, tc := range []struct{ name, key, value, by string }{
		{"value 201", `'k'`, `'` + ascii200 + `v'`, `'agent'`},
		{"value 200 then ESC then a letter", `'k'`, `'` + ascii200 + `' || char(27) || 'x'`, `'agent'`},
		{"value 199 then ESC and 2J", `'k'`, `'` + ascii200[:199] + `' || char(27) || '[2J'`, `'agent'`},
		{"PRJ ESC [2J", `'k'`, `'PRJ' || char(27) || '[2J'`, `'agent'`},
		{"NUL in the middle", `'k'`, `'abc' || char(0) || 'def'`, `'agent'`},
		{"NUL at the end", `'k'`, `'abc' || char(0)`, `'agent'`},
		{"NUL first", `'k'`, `char(0) || 'abc'`, `'agent'`},
		{"U+202E", `'k'`, `'abc' || char(8238) || 'def'`, `'agent'`},
		{"U+2066", `'k'`, `char(8294) || 'abc'`, `'agent'`},
		{"U+200B zero width", `'k'`, `'a' || char(8203) || 'b'`, `'agent'`},
		{"NBSP", `'k'`, `'a' || char(160) || 'b'`, `'agent'`},
		{"DEL", `'k'`, `'a' || char(127) || 'b'`, `'agent'`},
		{"tab", `'k'`, `'a' || char(9) || 'b'`, `'agent'`},
		{"newline", `'k'`, `'a' || char(10) || 'b'`, `'agent'`},
		{"CR at the end", `'k'`, `'abc' || char(13)`, `'agent'`},
		{"space", `'k'`, `'a b'`, `'agent'`},
		{"two byte letters in 200 bytes", `'k'`, `'` + strings.Repeat("é", 100) + `'`, `'agent'`},
		{"two byte letter", `'k'`, `'caf' || char(233)`, `'agent'`},
		{"blob value", `'k'`, `X'414243'`, `'agent'`},
		{"empty value", `'k'`, `''`, `'agent'`},
		{"empty value of the user", `'k'`, `''`, `'user'`},
		{"NULL of the agent", `'k'`, `NULL`, `'agent'`},
		{"writer root", `'k'`, `'v'`, `'root'`},
		{"writer User", `'k'`, `'v'`, `'User'`},
		{"writer AGENT", `'k'`, `'v'`, `'AGENT'`},
		{"writer agent:cli", `'k'`, `'v'`, `'agent:cli'`},
		{"writer with a space", `'k'`, `'v'`, `'agent '`},
		{"writer empty", `'k'`, `'v'`, `''`},
		{"writer a blob", `'k'`, `'v'`, `X'6167656E74'`},
		{"key 33", `'` + strings.Repeat("k", 33) + `'`, `'v'`, `'agent'`},
		{"key empty", `''`, `'v'`, `'agent'`},
		{"key upper", `'Key'`, `'v'`, `'agent'`},
		{"key digit first", `'1a'`, `'v'`, `'agent'`},
		{"key dash first", `'-a'`, `'v'`, `'agent'`},
		{"key with a dot", `'a.b'`, `'v'`, `'agent'`},
		{"key with a space", `'a b'`, `'v'`, `'agent'`},
		{"key with a newline", `'a' || char(10)`, `'v'`, `'agent'`},
		{"key with ESC", `'a' || char(27) || '[2J'`, `'v'`, `'agent'`},
		{"key with NUL", `'a' || char(0) || 'b'`, `'v'`, `'agent'`},
		{"key with a bidi", `'a' || char(8238)`, `'v'`, `'agent'`},
		{"key of a two byte letter", `char(233)`, `'v'`, `'agent'`},
		{"key full width", `char(65345)`, `'v'`, `'agent'`},
		{"key a blob", `X'6162'`, `'v'`, `'agent'`},
	} {
		s := newRefsStore(t)
		rawRefs(t, s,
			rawRef(chg1, `'good'`, `'fine'`, `'agent'`),
			rawRef(chg1, tc.key, tc.value, tc.by))
		got := refsOf(t, s, chg1)
		if !got.Equal(review.Refs{rf("good", "fine", kA)}) {
			t.Errorf("%s: refs = %+v", tc.name, got)
		}
	}
}

// What is of the form at its limits is read.
func TestAttackRefsForKeepsTheLimits(t *testing.T) {
	t.Parallel()
	s := newRefsStore(t)
	rawRefs(t, s,
		rawRef(chg1, `'`+strings.Repeat("k", 32)+`'`, `'`+strings.Repeat("~", 200)+`'`, `'agent'`),
		rawRef(chg1, `'a'`, `'!'`, `'user'`),
		rawRef(chg1, `'z9_-'`, `NULL`, `'user'`),
	)
	got := refsOf(t, s, chg1)
	if len(got) != 3 || got[0].Key != "a" || got[1].Key != strings.Repeat("k", 32) || got[2].Key != "z9_-" || got[2].Value != "" || got[2].By != kU {
		t.Errorf("refs = %+v", got)
	}
}

// Rewritten rows past the CHECKs, 20 on one change: the first 8 of the good ones by key,
// and a dropped row does not take one of the 8 places.
func TestAttackRefsForCutsAtEightAfterDropping(t *testing.T) {
	t.Parallel()
	s := newRefsStore(t)
	var stmts []string
	for i := range 4 { // bad rows sorted before the good ones
		stmts = append(stmts, rawRef(chg1, fmt.Sprintf("'a%d'", i), `'a b'`, `'agent'`))
	}
	for i := range 20 {
		stmts = append(stmts, rawRef(chg1, fmt.Sprintf("'m%02d'", i), `'v'`, `'agent'`))
	}
	rawRefs(t, s, stmts...)
	got := refsOf(t, s, chg1)
	if len(got) != review.MaxRefs || got[0].Key != "m00" || got[7].Key != "m07" {
		t.Errorf("refs = %+v", got)
	}
}

// A reading of 450 changes asks 200 at a time; the references on both sides of each
// boundary reach their change, and a change after one with 20 rows keeps its own.
func TestAttackRefsForChunks(t *testing.T) {
	t.Parallel()
	s := openNew(t, t.TempDir()+"/s.db")
	const n = 450
	id := func(i int) string { return fmt.Sprintf("chg_01J%023d", i) }
	if err := s.Update(ctx, func(tx *Tx) error {
		for i := range n {
			if err := tx.InsertChange(sampleChange(id(i), fmt.Sprintf("feat/%d", i))); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	marked := []int{0, 1, 199, 200, 201, 399, 400, 449}
	for _, i := range marked {
		if err := setRefs(s, id(i), nil, review.Refs{rf("n", fmt.Sprint(i), kA)}); err != nil {
			t.Fatal(err)
		}
	}
	var many []string
	for k := range 20 {
		many = append(many, rawRef(id(200), fmt.Sprintf("'x%02d'", k), `'v'`, `'agent'`))
	}
	rawRefs(t, s, many...)
	want := map[string]string{}
	for _, i := range marked {
		want[id(i)] = fmt.Sprint(i)
	}
	err := s.View(ctx, func(tx *Tx) error {
		all, err := tx.Changes()
		if err != nil {
			return err
		}
		if len(all) != n {
			t.Fatalf("%d changes", len(all))
		}
		for _, c := range all {
			w, marked := want[string(c.ID)]
			switch {
			case c.ID == review.ChangeID(id(200)):
				if len(c.Refs) != review.MaxRefs || c.Refs[0].Key != "n" || c.Refs[0].Value != "200" {
					t.Errorf("the change with 20 rows: %+v", c.Refs)
				}
			case marked:
				if len(c.Refs) != 1 || c.Refs[0].Value != w {
					t.Errorf("%s: %+v, want %s", c.ID, c.Refs, w)
				}
			case len(c.Refs) != 0:
				t.Errorf("%s: %+v", c.ID, c.Refs)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
