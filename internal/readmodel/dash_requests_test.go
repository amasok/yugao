package readmodel

import (
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/review"
)

// Section 4 (tui-redesign design-agent.md 4 章): a request open, one with proposals
// waiting and one ended within a day are rows; a canceled one and one ended long ago with
// nothing waiting are not. The approvals sending, held or failed, and a rewrite proposed,
// are rows too; a change with none is not. Requests come first, the open ones on top.
func TestDashRowsApprovals(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	rq := func(id, state string, waiting int, at time.Time) CrossRequest {
		return CrossRequest{ID: id, ChangeID: "chg_01J0000000000000000000000A", PR: 61, Kind: "reply", State: state,
			Waiting: waiting, CreatedAt: at, UpdatedAt: at}
	}
	api := CrossRepo{Key: "api", Name: "api", Status: CrossOK, ReadAt: now,
		Requests: []CrossRequest{
			rq("rq_open", "taken", 0, now.Add(-time.Hour)),
			rq("rq_wait", "done", 2, now.Add(-72*time.Hour)),
			rq("rq_recent", "failed", 0, now.Add(-time.Hour)),
			rq("rq_old", "done", 0, now.Add(-48*time.Hour)),
			rq("rq_cancel", "canceled", 0, now.Add(-time.Minute)),
		},
		Rows: []CrossRow{
			// The rows of approval list: failed, your turn (held is alike). Sending and the
			// agent's turn are not.
			{ChangeID: "chg_01J0000000000000000000000B", State: "published", PRNumber: 7, OpsFailed: 1, Mark: MarkFailed, Updated: now},
			{ChangeID: "chg_01J0000000000000000000000C", State: "published", PRNumber: 8, Mark: MarkUser, Updated: now},
			{ChangeID: "chg_01J0000000000000000000000D", State: "published", PRNumber: 9, Mark: MarkAgent, Updated: now},
			{ChangeID: "chg_01J0000000000000000000000E", State: "published", PRNumber: 10, OpsPending: 1, Mark: MarkSending, Updated: now},
		}}
	rows := DashRows([]CrossRepo{api}, nil, nil, nil)[DashApprovals]
	SortDash(rows, DashApprovals, false)
	var got []string
	for _, r := range rows {
		if r.Request != nil {
			got = append(got, r.Request.ID)
		} else {
			got = append(got, r.ChangeID)
		}
	}
	want := []string{"rq_open", "rq_wait", "rq_recent", "chg_01J0000000000000000000000B", "chg_01J0000000000000000000000C"}
	if len(got) != len(want) {
		t.Fatalf("rows = %v, want %v", got, want)
	}
	// The two approvals are alike in rank and time: their order is their IDs'.
	for i := range 3 {
		if got[i] != want[i] {
			t.Fatalf("rows = %v, want %v", got, want)
		}
	}
	for _, r := range rows {
		if r.Section != DashApprovals {
			t.Errorf("row %v in section %d", r.ID(), r.Section)
		}
		if r.Request != nil && (r.Kind != DashRequest || r.Number != 61 || r.Proposals != r.Request.Waiting) {
			t.Errorf("request row = %+v", r)
		}
	}
	if rows[0].ID() == rows[1].ID() {
		t.Errorf("two requests of one change share an ID: %q", rows[0].ID())
	}
}

// A store's requests are checked before they are shown: a bad id or change is left out,
// an unknown kind or state is "?", the notes are made safe and cut, the counts bounded.
func TestCrossRequestsOf(t *testing.T) {
	t.Parallel()
	good := review.CrossRequest{ID: "req_01J0000000000000000000000A", ChangeID: "chg_01J0000000000000000000000A",
		PRNumber: 61, Kind: "reply", State: "taken", Note: "a\x1b]52;c;ZXZpbA==\x07b", ResultNote: "x‮y", Threads: 2, Waiting: -3}
	odd := good
	odd.ID, odd.Kind, odd.State, odd.PRNumber, odd.Waiting = "req_01J0000000000000000000000B", "push", "sent", -1, 1<<40
	out := CrossRequestsOf([]review.CrossRequest{
		good, odd,
		{ID: "bad", ChangeID: good.ChangeID},
		{ID: "req_01J0000000000000000000000C", ChangeID: "x; DROP"},
	})
	if len(out) != 2 {
		t.Fatalf("requests = %+v, want 2", out)
	}
	g, o := out[0], out[1]
	if containsCtl(g.Note.String()) || containsCtl(g.ResultNote.String()) {
		t.Errorf("notes not made safe: %q, %q", g.Note, g.ResultNote)
	}
	if g.Waiting != 0 || g.Threads != 2 || g.PR != 61 || !g.Open() {
		t.Errorf("good = %+v", g)
	}
	if o.Kind != "?" || o.State != "?" || o.PR != 0 || o.Waiting != MaxCount+1 || o.Open() {
		t.Errorf("odd = %+v", o)
	}
}

// containsCtl reports whether s has a control character or a mark that turns the text.
func containsCtl(s string) bool {
	for _, r := range s {
		if r < 0x20 || r == 0x7f || r == '‮' {
			return true
		}
	}
	return false
}

// A taken request still for 30 minutes is maybe stuck; one queued as long is not.
func TestCrossRequestStale(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)
	q := CrossRequest{State: "taken", UpdatedAt: at}
	if q.Stale(at.Add(29 * time.Minute)) {
		t.Error("stale after 29 minutes")
	}
	if !q.Stale(at.Add(30 * time.Minute)) {
		t.Error("not stale after 30 minutes")
	}
	q.State = "queued"
	if q.Stale(at.Add(time.Hour)) {
		t.Error("a queued request is stale")
	}
}
