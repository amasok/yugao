//go:build !windows

package store

import (
	"testing"
	"time"
)

// ReadOnly.ApprovalCandidates of another person's pull request: when a draft counted was
// last changed, of all of them and of those an agent reaches
// (openspec/changes/archive/2026-12-25-approval-times design.md 2・3 章).

const (
	atThread2  = "th_01J0000000000000000000AT02" // a line with no comment: an agent reaches it
	atThreadGH = "th_01J0000000000000000000AT03" // GitHub's, not handed to an agent
)

func atOf(day int) string {
	return fmtTime(time.Date(2026, 12, day, 3, 4, 5, 6, time.UTC))
}

// timesStore is a change with three threads (two lines an agent reaches and one of GitHub's
// not handed) and a draft on each: rp1 changed on day 2, rp2 on day 3, rpH on day 9.
func timesStore(t *testing.T) string {
	t.Helper()
	c := gitDir(t, true)
	rawExec(t, c, theirsStmt(apC1, "42"),
		`INSERT INTO threads (id, change_id, state, path, side, start_line, line, commit_oid, created_by, created_at, updated_at)
  VALUES ('`+apThread+`','`+apC1+`','open','a.go','RIGHT',1,1,'o','agent:cli','`+apAt+`','`+apAt+`'),
         ('`+atThread2+`','`+apC1+`','open','a.go','RIGHT',2,2,'o','agent:cli','`+apAt+`','`+apAt+`')`,
		`INSERT INTO threads (id, change_id, state, path, side, start_line, line, commit_oid, created_by, created_at, updated_at,
  origin, gh_node_id, gh_subject, gh_can_reply) VALUES ('`+atThreadGH+`','`+apC1+`','open','a.go','RIGHT',3,3,'o','github:me',
  '`+apAt+`','`+apAt+`','github','PRRT_hidden','line',1)`,
		`INSERT INTO comments (id, thread_id, author, state, body, created_at, updated_at, origin, agent_visible)
  VALUES ('cm_01J0000000000000000000AT01','`+atThreadGH+`','github:me','sent_local','x','`+apAt+`','`+apAt+`','github',0)`,
		`INSERT INTO gh_replies (id, change_id, thread_id, body, written_by, picked, state, created_at, updated_at)
  VALUES ('rp1','`+apC1+`','`+apThread+`','b','agent:cli',0,'draft','`+apAt+`','`+atOf(2)+`'),
         ('rp2','`+apC1+`','`+atThread2+`','b','agent:cli',0,'draft','`+apAt+`','`+atOf(3)+`'),
         ('rpH','`+apC1+`','`+atThreadGH+`','b','user:tui',1,'draft','`+apAt+`','`+atOf(9)+`')`)
	return c
}

// wantTimes compares the two times of the drafts of apC1 ("" for none).
func wantTimes(t *testing.T, c, what, all, seen string) {
	t.Helper()
	d := readCandidates(t, c)[apC1].Drafts
	text := func(at time.Time) string {
		if at.IsZero() {
			return ""
		}
		return fmtTime(at)
	}
	if text(d.UpdatedAt) != all || text(d.UpdatedAtSeen) != seen {
		t.Errorf("%s: all %q seen %q, want %q and %q (%+v)", what, text(d.UpdatedAt), text(d.UpdatedAtSeen), all, seen, d)
	}
}

// The time is the latest of the drafts counted: an edit and a taking move it, a draft on a
// thread not handed moves only the user's, and discarding the newest takes it back.
func TestApprovalCandidatesDraftTimes(t *testing.T) {
	t.Parallel()
	c := timesStore(t)
	if d := readCandidates(t, c)[apC1].Drafts; d.Waiting != 2 || d.Accepted != 1 || d.WaitingSeen != 2 || d.AcceptedSeen != 0 {
		t.Fatalf("counts: %+v", d)
	}
	wantTimes(t, c, "as put", atOf(9), atOf(3))
	// An edit of the body.
	rawExec(t, c, `UPDATE gh_replies SET body = 'c', updated_at = '`+atOf(4)+`' WHERE id = 'rp1'`)
	wantTimes(t, c, "edited", atOf(9), atOf(4))
	// Only taken (accepted_at goes with updated_at).
	rawExec(t, c, `UPDATE gh_replies SET picked = 1, accepted_at = '`+atOf(5)+`', updated_at = '`+atOf(5)+`' WHERE id = 'rp2'`)
	wantTimes(t, c, "taken", atOf(9), atOf(5))
	// The user edits the draft not handed: an agent's time stays.
	rawExec(t, c, `UPDATE gh_replies SET updated_at = '`+atOf(10)+`' WHERE id = 'rpH'`)
	wantTimes(t, c, "not handed, edited", atOf(10), atOf(5))
	// Handed, it is an agent's too.
	rawExec(t, c, `UPDATE comments SET agent_visible = 1 WHERE thread_id = '`+atThreadGH+`'`)
	wantTimes(t, c, "handed", atOf(10), atOf(10))
	rawExec(t, c, `UPDATE comments SET agent_visible = 0 WHERE thread_id = '`+atThreadGH+`'`)
	// The newest an agent reaches is discarded (its row goes): back to the one before.
	rawExec(t, c, `DELETE FROM gh_replies WHERE id = 'rp2'`)
	wantTimes(t, c, "discarded", atOf(10), atOf(4))
	rawExec(t, c, `DELETE FROM gh_replies WHERE id = 'rpH'`)
	wantTimes(t, c, "the hidden one discarded", atOf(4), atOf(4))
	rawExec(t, c, `DELETE FROM gh_replies`)
	wantTimes(t, c, "none", "", "")
}

// A draft not counted gives no time: a memo, one sent, one on a line resolved, an older row
// of a thread. A time not of its form is none, and does not hide the others.
func TestApprovalCandidatesDraftTimesNotCounted(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		stmt      string
		all, seen string
	}{
		"a memo":          {`UPDATE gh_replies SET memo = 1 WHERE id = 'rpH'`, atOf(3), atOf(3)},
		"sent":            {`UPDATE gh_replies SET state = 'posted' WHERE id = 'rpH'`, atOf(3), atOf(3)},
		"a memo of two":   {`UPDATE gh_replies SET memo = 1 WHERE id = 'rp2'`, atOf(9), atOf(2)},
		"a line resolved": {`UPDATE threads SET state = 'resolved' WHERE id = '` + atThread2 + `'`, atOf(9), atOf(2)},
		"a thread gone":   {`UPDATE threads SET gh_gone = 1 WHERE id = '` + atThreadGH + `'`, atOf(3), atOf(3)},
		"an older row of the thread": {`DROP INDEX gh_replies_live; INSERT INTO gh_replies (id, change_id, thread_id, body, written_by,
  picked, state, created_at, updated_at) VALUES ('rp3','` + apC1 + `','` + atThread2 + `','b','agent:cli',0,'draft','` + apAt + `','` + apAt + `')`,
			atOf(9), atOf(2)},
		"no time":           {`UPDATE gh_replies SET updated_at = 'zzzz' WHERE id = 'rpH'`, atOf(3), atOf(3)},
		"a number":          {`UPDATE gh_replies SET updated_at = 99999999999 WHERE id = 'rpH'`, atOf(3), atOf(3)},
		"a blob":            {`UPDATE gh_replies SET updated_at = CAST('9999-12-31T00:00:00Z' AS BLOB) WHERE id = 'rpH'`, atOf(3), atOf(3)},
		"sorts after all":   {`UPDATE gh_replies SET updated_at = '~' WHERE id = 'rp2'`, atOf(9), atOf(2)},
		"no day":            {`UPDATE gh_replies SET updated_at = '9999-99-99T00:00:00.000000000Z' WHERE id = 'rp2'`, atOf(9), atOf(2)},
		"long":              {`UPDATE gh_replies SET updated_at = '9999-12-31T' || replace(hex(zeroblob(4096)), '0', '1') || 'Z' WHERE id = 'rp2'`, atOf(9), atOf(2)},
		"all of them wrong": {`UPDATE gh_replies SET updated_at = 'zzzz'`, "", ""},
	} {
		c := timesStore(t)
		rawExec(t, c, `PRAGMA ignore_check_constraints = 1; `+tc.stmt)
		wantTimes(t, c, name, tc.all, tc.seen)
	}
}
