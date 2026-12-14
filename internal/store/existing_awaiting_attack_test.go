//go:build !windows

package store

import (
	"strings"
	"testing"
)

// The count of 返事あり on other people's pull requests (review-others stage 4) as the
// cross-repo view reads it, from a store written as a sandbox could.
func TestAttackCrossSummaryTheirsAwaiting(t *testing.T) {
	t.Parallel()
	c := gitDir(t, true)
	// id makes a change id of the right form from a two-character tail.
	id := func(tail string) string { return "chg_01M942345S9R3877DVM4VNZB" + tail }
	th := `INSERT INTO threads (id, change_id, state, created_by, created_at, updated_at, gh_awaiting, hold) VALUES `
	row := func(tail, role, state string, n string) []string {
		return []string{
			change + `('` + id(tail) + `','` + role + `','main','b` + tail + `','o','o','o','user',0,'` + state + `','t','agent:cli','x','2026-01-01T00:00:00Z')`,
			`UPDATE changes SET pr_number = ` + n + ` WHERE id = '` + id(tail) + `'`,
		}
	}
	var stmts []string
	stmts = append(stmts, row("T1", "theirs", "open", "11")...)
	stmts = append(stmts, row("T2", "theirs", "open", "12")...)
	stmts = append(stmts, row("T3", "theirs", "closed", "13")...)
	stmts = append(stmts, row("T4", "theirs", "open", "'x'")...)
	stmts = append(stmts, row("M1", "mine", "open", "14")...)
	at := func(tail string) string { return `'` + id(tail) + `'` }
	stmts = append(stmts,
		// T1: two answered, one held, one not awaiting, one with a value that is not 1.
		th+strings.Join([]string{
			`('a1',` + at("T1") + `,'open','x','x','x',1,'auto')`,
			`('a2',` + at("T1") + `,'open','x','x','x',1,'auto')`,
			`('a3',` + at("T1") + `,'open','x','x','x',1,'hold')`,
			`('a4',` + at("T1") + `,'open','x','x','x',0,'auto')`,
			`('a5',` + at("T1") + `,'open','x','x','x',2,'auto')`,
			`('a6',` + at("T1") + `,'open','x','x','x',-1,'give')`}, ","),
		// T2: only one held.
		th+`('b1',`+at("T2")+`,'open','x','x','x',1,'hold')`,
		// T3 is closed, T4 has no usable number, M1 is the user's own.
		th+`('c1',`+at("T3")+`,'open','x','x','x',1,'auto'),('d1',`+at("T4")+`,'open','x','x','x',1,'auto'),('e1',`+at("M1")+`,'open','x','x','x',1,'auto')`,
	)
	rawExec(t, c, stmts...)
	r, err := heldDeadline(t).openReadOnly(bg, foundAt(c))
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	s, err := r.CrossSummary(bg)
	if err != nil {
		t.Fatal(err)
	}
	if got := s.TheirsAwaiting[11]; got != 2 {
		t.Errorf("#11 awaiting = %d, want 2 (%v)", got, s.TheirsAwaiting)
	}
	if len(s.TheirsAwaiting) != 1 {
		t.Errorf("TheirsAwaiting = %v", s.TheirsAwaiting)
	}
	if _, ok := s.Theirs[13]; ok || len(s.Theirs) != 2 {
		t.Errorf("Theirs = %v", s.Theirs)
	}
	if len(s.Changes) != 1 {
		t.Errorf("the own changes = %+v", s.Changes)
	}
}
