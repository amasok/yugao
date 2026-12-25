//go:build !windows

package store

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/review"
)

// ReadOnly.ApprovalCandidates of another person's pull request: the proposal, the last
// approval and the drafts counted (openspec/changes/archive/2026-12-23-approval-marks design.md 7・8 章). That
// the counts are those of the screen is tested in wire (approval_marks_test.go).

const (
	apThread = "th_01J0000000000000000000AP01"
	apAt     = "2026-12-01T00:00:00.000000000Z"
)

func theirsStmt(id string, n string) string {
	return change + `('` + id + `','theirs','main','','o','o','` + oid("a") + `','user',1,'open','T','user:tui','` + apAt + `','` + apAt + `');
UPDATE changes SET pr_number = ` + n + ` WHERE id = '` + id + `'`
}

func readCandidates(t *testing.T, c string) map[string]review.ApprovalCandidate {
	t.Helper()
	r, err := OpenReadOnly(bg, foundAt(c))
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	got, err := r.ApprovalCandidates(bg, 200)
	if err != nil {
		t.Fatal(err)
	}
	by := map[string]review.ApprovalCandidate{}
	for _, ch := range got.Changes {
		by[ch.ID] = ch
	}
	return by
}

// A proposal not of its form is none, as on the change's screen; its reason never comes.
func TestApprovalCandidatesProposalRows(t *testing.T) {
	t.Parallel()
	c := gitDir(t, true)
	rawExec(t, c, theirsStmt(apC1, "42"))
	put := `DELETE FROM review_proposals; INSERT INTO review_proposals (change_id, event, send_mode, reason, head_oid, proposed_by, proposed_at)
  VALUES ('` + apC1 + `','COMMENT','','なぜなら','` + oid("a") + `','agent:mcp:claude','` + apAt + `')`
	for name, tc := range map[string]struct {
		set string
		ok  bool
	}{
		"as put":             {`event = 'COMMENT'`, true},
		"only a way":         {`event = '', send_mode = 'pending'`, true},
		"kind":               {`event = 'BOSS'`, false},
		"kind and a NUL":     {`event = 'COMMENT' || char(0) || 'BOSS'`, false},
		"writer hidden":      {`proposed_by = 'agent:mcp:clau' || char(27) || 'de'`, false},
		"writer a user":      {`proposed_by = 'user:tui'`, false},
		"writer long":        {`proposed_by = 'agent:mcp:' || replace(hex(zeroblob(200)), '0', 'x')`, false},
		"head and more":      {`head_oid = head_oid || replace(hex(zeroblob(50)), '0', 'a')`, false},
		"time":               {`proposed_at = 'zzzz'`, false},
		"reason a byte over": {`reason = CAST(replace(hex(zeroblob(512)), '0', 'x') AS TEXT) || 'x'`, false},
		"reason huge":        {`reason = replace(hex(zeroblob(300000)), '0', char(27))`, false},
		"reason 1,024":       {`reason = replace(hex(zeroblob(512)), '0', 'x')`, true},
	} {
		rawExec(t, c, `PRAGMA ignore_check_constraints = 1; `+put+`; UPDATE review_proposals SET `+tc.set)
		got := readCandidates(t, c)[apC1]
		if got.HasProposal != tc.ok || got.Proposal.Reason != "" || !tc.ok && got.Proposal != (review.ReviewProposal{}) {
			t.Errorf("%s: %v %+v", name, got.HasProposal, got.Proposal)
		}
		s, err := OpenInRepo(bg, foundAt(c))
		if err != nil {
			t.Fatal(err)
		}
		if _, ok := readReviewProposal(t, s, apC1); ok != tc.ok {
			t.Errorf("%s: the screen reads %v", name, ok)
		}
		s.Close()
	}
}

// A number out of its range is none; a draft counts only on a thread of its own change, and
// one a thread even with the index that keeps it one gone; a time not of its form does not
// hide the last approval; one's own changes have none of these.
func TestApprovalCandidatesReviewRowsNotTrusted(t *testing.T) {
	t.Parallel()
	c := gitDir(t, true)
	line := func(id, chg string) string {
		return `INSERT INTO threads (id, change_id, state, path, side, start_line, line, commit_oid, created_by, created_at, updated_at)
  VALUES ('` + id + `','` + chg + `','open','a.go','RIGHT',1,1,'o','agent:cli','` + apAt + `','` + apAt + `')`
	}
	draft := func(id, chg, th, by string) string {
		return `INSERT INTO gh_replies (id, change_id, thread_id, body, written_by, state, created_at, updated_at)
  VALUES ('` + id + `','` + chg + `','` + th + `','b','` + by + `','draft','` + apAt + `','` + apAt + `')`
	}
	op := func(n int, chg, kind, at string) string {
		return fmt.Sprintf(`INSERT INTO outbox (id, change_id, approval_id, approval_kind, seq, kind, payload, digest, approved_by, approved_at,
  viewer_id, viewer_login, state, created_at, updated_at) VALUES ('o%d','%s','a%d','%s',1,'reply_thread','{}','d','user:tui','%s','U','me','done','1','1')`,
			n, chg, n, kind, at)
	}
	rawExec(t, c, theirsStmt(apC1, "0"), theirsStmt(apC2, "9007199254740993"), theirsStmt(apC3, "'x42'"),
		change+`('`+apC4+`','mine','main','feat/a','o','o','`+oid("a")+`','user',1,'published','M','agent:cli','`+apAt+`','`+apAt+`')`,
		`UPDATE changes SET pr_number = 7 WHERE id = '`+apC4+`'`,
		`DROP INDEX gh_replies_live`,
		line(apThread, apC1), line("th_01J0000000000000000000AP02", apC4),
		draft("rp1", apC1, apThread, "agent:cli"), draft("rp2", apC1, apThread, "user:tui"),
		draft("rp3", apC2, apThread, "agent:cli"), // another change's thread
		draft("rp4", apC4, "th_01J0000000000000000000AP02", "agent:cli"),
		op(1, apC1, "review_pr", "2026-12-02T00:00:00.000000000Z"), op(2, apC1, "review_pr", "9999-99-99T00:00:00.000000000Z"),
		op(3, apC1, "review_pr", "zzzz"), op(4, apC1, "respond_pr", "2026-12-05T00:00:00.000000000Z"),
		op(5, apC4, "review_pr", "2026-12-02T00:00:00.000000000Z"),
	)
	by := readCandidates(t, c)
	for id, want := range map[string]int{apC1: 0, apC2: 0, apC3: 0, apC4: 7} {
		if by[id].PRNumber != want {
			t.Errorf("%s: number %d, want %d", id, by[id].PRNumber, want)
		}
	}
	if d := by[apC1].Drafts; d != (review.ReviewDrafts{Accepted: 1, AcceptedSeen: 1, UpdatedAt: parseTime(apAt), UpdatedAtSeen: parseTime(apAt)}) {
		t.Errorf("two drafts on a thread: %+v, want the last", d)
	}
	if d := by[apC2].Drafts; d != (review.ReviewDrafts{}) {
		t.Errorf("on another change's thread: %+v", d)
	}
	if got := fmtTime(by[apC1].ReviewApprovedAt); got != "2026-12-02T00:00:00.000000000Z" {
		t.Errorf("approved at %s", got)
	}
	if m := by[apC4]; m.Drafts != (review.ReviewDrafts{}) || !m.ReviewApprovedAt.IsZero() || m.HasProposal {
		t.Errorf("one's own: %+v", m)
	}
}

// AgentDrafts is whether an agent first wrote a draft counted: one waiting, taken, or edited
// by the user (which takes it), but not the user's own, a memo, one sent, nor one on a line
// resolved.
func TestApprovalCandidatesAgentDrafts(t *testing.T) {
	t.Parallel()
	c := gitDir(t, true)
	rawExec(t, c, theirsStmt(apC1, "42"),
		`INSERT INTO threads (id, change_id, state, path, side, start_line, line, commit_oid, created_by, created_at, updated_at)
  VALUES ('`+apThread+`','`+apC1+`','open','a.go','RIGHT',1,1,'o','agent:cli','`+apAt+`','`+apAt+`'),
         ('th_01J0000000000000000000AP02','`+apC1+`','open','a.go','RIGHT',2,2,'o','user:tui','`+apAt+`','`+apAt+`')`,
		`INSERT INTO gh_replies (id, change_id, thread_id, body, written_by, picked, state, created_at, updated_at)
  VALUES ('rp1','`+apC1+`','`+apThread+`','b','agent:cli',0,'draft','`+apAt+`','`+apAt+`'),
         ('rp2','`+apC1+`','th_01J0000000000000000000AP02','b','user:tui',1,'draft','`+apAt+`','`+apAt+`')`)
	const taken = `accepted_at = '` + apAt + `'`
	for _, tc := range []struct {
		name, set, thread string
		want              bool
	}{
		{"waiting", `written_by = 'agent:mcp:x'`, "open", true},
		{"taken", `written_by = 'agent:mcp:x', picked = 1, ` + taken, "open", true},
		{"edited by the user", `written_by = 'user:tui', picked = 1, ` + taken, "open", true},
		{"the user's own", `written_by = 'user:web', picked = 1, accepted_at = NULL`, "open", false},
		{"a time not of its form", `written_by = 'user:tui', accepted_at = 'zzzz'`, "open", false},
		{"a memo", `written_by = 'agent:cli', memo = 1, picked = 0, ` + taken, "open", false},
		{"sent", `written_by = 'agent:cli', memo = 0, picked = 1, state = 'posted', ` + taken, "open", false},
		{"on a line resolved", `written_by = 'agent:cli', state = 'draft'`, "resolved", false},
	} {
		rawExec(t, c, `UPDATE gh_replies SET `+tc.set+` WHERE id = 'rp1'`,
			`UPDATE threads SET state = '`+tc.thread+`' WHERE id = '`+apThread+`'`)
		got := readCandidates(t, c)[apC1]
		if got.AgentDrafts != tc.want || got.Drafts.Waiting+got.Drafts.Accepted == 0 {
			t.Errorf("%s: %v, want %v (%+v)", tc.name, got.AgentDrafts, tc.want, got.Drafts)
		}
	}
}

type countingQuerier struct {
	querier
	n int
}

func (q *countingQuerier) QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	q.n++
	return q.querier.QueryContext(ctx, query, args...)
}

// The reading takes as many queries for 200 changes as for one, and none for one's own.
func TestApprovalReviewsQueriesDoNotGrow(t *testing.T) {
	t.Parallel()
	c := gitDir(t, true)
	r, err := OpenReadOnly(bg, foundAt(c))
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	tx, end, err := r.readTx(bg)
	if err != nil {
		t.Fatal(err)
	}
	defer end()
	for n, want := range map[int]int{0: 0, 1: 3, 200: 3} {
		cs := []review.ApprovalCandidate{{ID: apC1, Role: "mine"}}
		for i := range n {
			cs = append(cs, review.ApprovalCandidate{ID: "chg_" + strings.Repeat("0", 23) + fmt.Sprintf("%03d", i), Role: "theirs"})
		}
		q := &countingQuerier{querier: tx}
		if err := approvalReviews(bg, q, cs); err != nil {
			t.Fatal(err)
		}
		if q.n != want {
			t.Errorf("%d changes: %d queries, want %d", n, q.n, want)
		}
	}
}
