//go:build !windows

package store

import (
	"testing"
)

// A question column made by hand (the check off) does not stop the dashboard nor the list of
// approvals, read only.
func TestAttackReadOnlyBrokenQuestion(t *testing.T) {
	t.Parallel()
	for _, bad := range []string{`'x'`, `2`, `-1`, `x'00ff'`, `1.5`, `''`} {
		c := gitDir(t, true)
		const th = "th_01J0000000000000000000000Q"
		rawExec(t, c, theirsStmt(apC1, "42"), `PRAGMA ignore_check_constraints = 1`,
			`INSERT INTO threads (id, change_id, state, path, side, start_line, line, commit_oid, created_by, created_at, updated_at, origin, question)
  VALUES ('`+th+`','`+apC1+`','open','a.go','RIGHT',3,3,'`+oid("a")+`','user:chrome','`+apAt+`','`+apAt+`','local',`+bad+`)`,
			`INSERT INTO gh_replies (id, change_id, thread_id, body, written_by, picked, state, created_at, updated_at)
  VALUES ('rp_q','`+apC1+`','`+th+`','b','user:tui',1,'draft','`+apAt+`','`+apAt+`')`)
		if s := attackSummary(t, c); len(s.TheirsOpen) != 1 {
			t.Errorf("%s: summary = %+v", bad, s)
		}
		if _, ok := readCandidates(t, c)[apC1]; !ok {
			t.Errorf("%s: no candidate", bad)
		}
	}
}
