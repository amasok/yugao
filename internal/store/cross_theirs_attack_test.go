//go:build !windows

package store

import (
	"fmt"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/review"
)

func atkTheirsFixture(t *testing.T, stmts func(id func(string) string) []string) review.CrossSummary {
	t.Helper()
	c := gitDir(t, true)
	id := func(tail string) string { return "chg_01M942345S9R3877DVM4VNZB" + tail }
	rawExec(t, c, stmts(id)...)
	r, err := heldDeadline(t).openReadOnly(bg, foundAt(c))
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	s, err := r.CrossSummary(bg)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func atkTheirsRow(id, branch, n, updated, title string) []string {
	return []string{
		change + `('` + id + `','theirs','main','` + branch + `','o','o','` + strings.Repeat("a", 40) + `','agent',0,'open',` + title + `,'agent:cli','x','` + updated + `')`,
		`UPDATE changes SET pr_number = ` + n + ` WHERE id = '` + id + `'`,
	}
}

// A sandbox may write anything in the columns screen 2 reads: a bad number or id is left
// out, a title or turn that is not text or is huge is cut, a missing snapshot is "".
func TestAttackCrossTheirsOpenHostileValues(t *testing.T) {
	t.Parallel()
	s := atkTheirsFixture(t, func(id func(string) string) []string {
		var st []string
		st = append(st, atkTheirsRow(id("A1"), "a1", "21", "2026-01-09T00:00:00Z", `char(27) || '[2J' || char(0) || 'x'`)...)
		st = append(st, atkTheirsRow(id("A2"), "a2", "'seven'", "2026-01-08T00:00:00Z", `'t'`)...)
		st = append(st, atkTheirsRow(id("A3"), "a3", "-4", "2026-01-07T00:00:00Z", `'t'`)...)
		st = append(st, atkTheirsRow(id("A4"), "a4", "23", "2026-01-06T00:00:00Z", `randomblob(5000)`)...)
		st = append(st, atkTheirsRow(id("A5"), "a5", "24", "2026-01-05T00:00:00Z", `printf('%.*c', 5000, 'x')`)...)
		st = append(st, atkTheirsRow("bad id", "a6", "25", "2026-01-04T00:00:00Z", `'t'`)...)
		st = append(st, atkTheirsRow(id("A7"), "a7", "9223372036854775807", "2026-01-03T00:00:00Z", `'t'`)...)
		// A snapshot whose state is a blob and whose head is an integer.
		st = append(st,
			`INSERT INTO pr_snapshots (`+snapshotCols12Names+`) VALUES ('`+id("A4")+`',23,'PR_1','OPEN',0,12345,'main',NULL,NULL,NULL,'[]',
  '{"state":"","items":[]}','[]','U','me',1,'x','x','')`)
		return st
	})
	byNum := map[int64]review.CrossTheirs{}
	for _, tr := range s.TheirsOpen {
		byNum[tr.Number] = tr
	}
	for _, n := range []int64{21, 23, 24} {
		if _, ok := byNum[n]; !ok {
			t.Errorf("#%d missing: %+v", n, s.TheirsOpen)
		}
	}
	for n, tr := range byNum {
		if n < 1 || n > 1<<31-1 {
			t.Errorf("an invalid number came through: %+v", tr)
		}
		if !review.ValidID(review.PrefixChange, tr.ID) {
			t.Errorf("an invalid id came through: %+v", tr)
		}
		if len([]rune(tr.Title)) > maxCrossText || len(tr.Turn) > 16 || len(tr.PRState) > 16 || len(tr.PRHead) > 64 {
			t.Errorf("an uncut value: #%d title %d turn %d state %d head %d", n, len(tr.Title), len(tr.Turn), len(tr.PRState), len(tr.PRHead))
		}
	}
	if tr := byNum[23]; tr.PRHead != "12345" || review.FetchNeeded(tr.PRState, tr.PRHead, tr.Head) {
		t.Errorf("a hostile snapshot = %+v", tr)
	}
	if _, ok := byNum[25]; ok {
		t.Error("a change with an invalid id came through")
	}
}

// Only 50 are read, the newest first, and a tie in time is broken by id, not by chance.
func TestAttackCrossTheirsOpenBoundAndOrder(t *testing.T) {
	t.Parallel()
	s := atkTheirsFixture(t, func(id func(string) string) []string {
		var st []string
		total := review.MaxOpenTheirs + 10
		for k := range total {
			i := total - 1 - k // written in reverse, so rowid order is not id order
			// The last 10 are the oldest; the first 5 tie in time.
			upd := fmt.Sprintf("2026-02-%02dT00:00:00Z", 28-min(i, 20))
			if i < 5 {
				upd = "2026-03-01T00:00:00Z"
			}
			if i >= review.MaxOpenTheirs {
				upd = "2025-01-01T00:00:00Z"
			}
			tail := fmt.Sprintf("%02d", i)
			st = append(st, atkTheirsRow(id(tail), "b"+tail, fmt.Sprint(100+i), upd, `'t'`)...)
		}
		return st
	})
	if len(s.TheirsOpen) != review.MaxOpenTheirs {
		t.Fatalf("len = %d, want %d", len(s.TheirsOpen), review.MaxOpenTheirs)
	}
	for i, tr := range s.TheirsOpen {
		if tr.Number >= 100+int64(review.MaxOpenTheirs) {
			t.Errorf("the oldest was kept over a newer one: #%d at %d", tr.Number, i)
		}
	}
	for i := range 5 {
		if got, want := s.TheirsOpen[i].Number, int64(100+i); got != want {
			t.Errorf("tie order [%d] = #%d, want #%d (by id)", i, got, want)
		}
	}
}

// Closed and merged changes, and one's own, are not theirs open.
func TestAttackCrossTheirsOpenOnlyOpenTheirs(t *testing.T) {
	t.Parallel()
	s := atkTheirsFixture(t, func(id func(string) string) []string {
		st := atkTheirsRow(id("P1"), "o1", "31", "2026-01-01T00:00:00Z", `'t'`)
		st = append(st, atkTheirsRow(id("P2"), "o2", "32", "2026-01-01T00:00:00Z", `'t'`)...)
		st = append(st, atkTheirsRow(id("P3"), "o3", "33", "2026-01-01T00:00:00Z", `'t'`)...)
		st = append(st,
			`UPDATE changes SET state = 'closed' WHERE id = '`+id("P2")+`'`,
			`UPDATE changes SET role = 'mine' WHERE id = '`+id("P3")+`'`)
		return st
	})
	if len(s.TheirsOpen) != 1 || s.TheirsOpen[0].Number != 31 {
		t.Errorf("TheirsOpen = %+v", s.TheirsOpen)
	}
}
