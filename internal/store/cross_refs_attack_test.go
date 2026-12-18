//go:build !windows

package store

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// change-refs (#216) attack tests of the cross reading (ReadOnly.CrossSummary) of a store
// rewritten from outside (design.md 5 章).
func TestAttackCrossSummaryRewrittenRefs(t *testing.T) {
	t.Parallel()
	c := gitDir(t, true)
	at := fmtTime(time.Now().UTC())
	ins := func(id, state, head string) string {
		return change + `('` + id + `','mine','main','` + head + `','o','o','o','user',1,'` + state + `','T','agent:cli','` + at + `','` + at + `')`
	}
	ref := func(id, key, value, by string) string {
		return `INSERT INTO change_refs (change_id, key, value, written_by) VALUES ('` + id + `', ` + key + `, ` + value + `, ` + by + `)`
	}
	v200 := strings.Repeat("v", 200)
	stmts := []string{ins("o1", "open", "feat/a"), ins("x1", "closed", "feat/b"), `PRAGMA ignore_check_constraints = ON`}
	for _, id := range []string{"o1", "x1"} {
		stmts = append(stmts,
			ref(id, `'good'`, `'fine'`, `'agent'`),
			ref(id, `'v201'`, `'`+v200+`v'`, `'agent'`),
			ref(id, `'esc'`, `'PRJ' || char(27) || '[2J'`, `'agent'`),
			ref(id, `'tail'`, `'`+v200+`' || char(27) || 'x'`, `'agent'`),
			ref(id, `'nul'`, `'a' || char(0) || 'b'`, `'agent'`),
			ref(id, `'bidi'`, `'a' || char(8238) || 'b'`, `'user'`),
			ref(id, `'who'`, `'v'`, `'root'`),
			ref(id, `'who2'`, `'v'`, `'User'`),
			ref(id, `'none'`, `NULL`, `'agent'`),
			ref(id, `'k' || char(27)`, `'v'`, `'agent'`),
			ref(id, `'Upper'`, `'v'`, `'user'`),
		)
	}
	rawExecOne(t, c, stmts...)
	r, err := heldDeadline(t).openReadOnly(bg, foundAt(c))
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	s, err := r.CrossSummary(bg)
	if err != nil {
		t.Fatal(err)
	}
	all := append(append([]review.CrossChange{}, s.Changes...), s.Closed...)
	if len(all) != 2 {
		t.Fatalf("%d changes", len(all))
	}
	for _, ch := range all {
		if len(ch.Refs) != 1 || ch.Refs[0].Key != "good" {
			t.Errorf("%s: %+v", ch.ID, ch.Refs)
		}
		b, _ := json.Marshal(readmodel.CrossRowOf("octo/hello", ch))
		for _, bad := range []string{`\u001b`, "bidi", "esc", "v201", "202e", "root", "refs_by"} {
			if strings.Contains(string(b), bad) {
				t.Errorf("%s: row %s has %q", ch.ID, b, bad)
			}
		}
	}
}

// 20 rows on a change, and 450 changes (read 200 at a time): every change keeps its own.
func TestAttackCrossSummaryManyChanges(t *testing.T) {
	t.Parallel()
	c := gitDir(t, true)
	at := fmtTime(time.Now().UTC())
	var stmts []string
	id := func(i int) string { return fmt.Sprintf("chg_%03d", i) }
	for i := range 450 {
		stmts = append(stmts, change+`('`+id(i)+`','mine','main','feat/`+fmt.Sprint(i)+`','o','o','o','user',1,'open','T','agent:cli','`+at+`','`+at+`')`)
	}
	ref := func(id, key, value string) string {
		return `INSERT INTO change_refs (change_id, key, value, written_by) VALUES ('` + id + `', '` + key + `', '` + value + `', 'agent')`
	}
	for _, i := range []int{0, 199, 200, 449} {
		stmts = append(stmts, ref(id(i), "n", fmt.Sprint(i)))
	}
	for k := range 20 {
		stmts = append(stmts, ref(id(300), fmt.Sprintf("m%02d", k), "v"))
	}
	rawExecOne(t, c, stmts...)
	r, err := heldDeadline(t).openReadOnly(bg, foundAt(c))
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	s, err := r.CrossSummary(bg)
	if err != nil {
		t.Fatal(err)
	}
	seen := 0
	for _, ch := range append(append([]review.CrossChange{}, s.Changes...), s.Closed...) {
		seen++
		switch ch.ID {
		case id(0), id(199), id(200), id(449):
			if len(ch.Refs) != 1 || ch.Refs[0].Value != strings.TrimLeft(strings.TrimPrefix(ch.ID, "chg_"), "0") && !(ch.ID == id(0) && ch.Refs[0].Value == "0") {
				t.Errorf("%s: %+v", ch.ID, ch.Refs)
			}
		case id(300):
			if len(ch.Refs) != review.MaxRefs || ch.Refs[0].Key != "m00" {
				t.Errorf("%s: %+v", ch.ID, ch.Refs)
			}
		default:
			if len(ch.Refs) != 0 {
				t.Errorf("%s: %+v", ch.ID, ch.Refs)
			}
		}
	}
	if seen == 0 {
		t.Fatal("no change read")
	}
}

// A table that lost a column is not read as no references: the open or the reading says
// so.
func TestAttackCrossSummaryRefsTableShape(t *testing.T) {
	t.Parallel()
	c := gitDir(t, true)
	rawExecOne(t, c, `DROP TABLE change_refs`, `CREATE TABLE change_refs (change_id TEXT, key TEXT, value TEXT)`)
	r, err := heldDeadline(t).openReadOnly(bg, foundAt(c))
	if err == nil {
		defer r.Close()
		if _, err = r.CrossSummary(bg); err == nil {
			t.Error("a change_refs without written_by was read without an error")
		}
	}
}
