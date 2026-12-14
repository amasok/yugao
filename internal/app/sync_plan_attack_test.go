package app

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/anchor"
	"github.com/amasok/yugao/internal/domain/review"
)

// More of planSync's rules on tables of rows, the cases #145's first table left out: the
// conversation, the bounds, edited comments, another person's pull request, the order of
// the writes (#145).

func convThread(id string, state review.ThreadState) review.Thread {
	return review.Thread{ID: review.ThreadID(id), ChangeID: "CH", State: state, Origin: review.OriginGitHub, CreatedBy: "github:bob",
		GH: review.GHThread{Subject: review.SubjectConversation, CanReply: true}}
}

func TestPlanSyncAttackTable(t *testing.T) {
	t.Parallel()
	own := review.Change{ID: "CH", State: review.StatePublished, PRNumber: 7}
	theirs := review.Change{ID: "CH", State: review.StateOpen, Role: review.RoleTheirs, PRNumber: 7, Title: "old", Body: "old body"}
	snapDone := []string{"snapshot complete=true", "clear-backoff"}
	manyComments := func(n int) []review.Comment {
		var cs []review.Comment
		for i := range n {
			cs = append(cs, planComment(fmt.Sprintf("C%d", i), "T1", fmt.Sprintf("N1c%d", i)))
		}
		return cs
	}
	snapOf := func(state string) review.PRSnapshot {
		return review.PRSnapshot{State: state, ViewerLogin: "alice"}
	}
	type want struct {
		before, after []string
		complete      bool
		newTh, newCm  int
		closed        bool
		warnings      int
	}
	tests := []struct {
		name string
		st   syncState
		read review.PRRead
		want want
	}{
		{
			name: "a conversation with comments makes its thread first, then the comments, then the thread is written",
			st:   syncState{change: own},
			read: review.PRRead{Complete: true, Conversation: []review.GHCommentRead{readComment("IC1", "bob")}},
			want: want{before: []string{"insert-thread NT1 open", "insert-comment NC1 NT1 IC1 seen=false", "update-gh-thread NT1 open gone=false"},
				after: snapDone, complete: true, newCm: 1},
		},
		{
			name: "a conversation of nothing makes no thread on one's own pull request",
			st:   syncState{change: own},
			read: review.PRRead{Complete: true},
			want: want{after: snapDone, complete: true},
		},
		{
			name: "another person's pull request always has its conversation thread",
			st:   syncState{change: theirs},
			read: review.PRRead{Complete: true, Snapshot: snapOf(review.PROpen), Theirs: &review.TheirsRead{Title: "old", Body: "old body"}},
			want: want{before: []string{"insert-thread NT1 open", "update-gh-thread NT1 open gone=false"}, after: snapDone, complete: true},
		},
		{
			name: "a resolved conversation opens again at once, a held one by someone else's comment",
			st: syncState{change: own, threads: []review.Thread{func() review.Thread {
				th := convThread("T9", review.ThreadResolved)
				th.Hold = review.HoldHold
				return th
			}()}},
			read: review.PRRead{Complete: true, Snapshot: snapOf(review.PROpen), Conversation: []review.GHCommentRead{readComment("IC1", "bob")}},
			want: want{before: []string{"insert-comment NC1 T9 IC1 seen=false", "update-gh-thread T9 open gone=false", "choices T9 auto"},
				after: snapDone, complete: true, newCm: 1},
		},
		{
			name: "an addressed conversation opens again only by someone else's comment",
			st:   syncState{change: own, threads: []review.Thread{convThread("T9", review.ThreadAddressed)}},
			read: review.PRRead{Complete: true, Snapshot: snapOf(review.PROpen), Conversation: []review.GHCommentRead{readComment("IC1", "alice")}},
			want: want{before: []string{"insert-comment NC1 T9 IC1 seen=true", "update-gh-thread T9 addressed gone=false"},
				after: snapDone, complete: true},
		},
		{
			name: "a thread of the most comments takes no more: the reading is not complete",
			st: syncState{change: own, threads: []review.Thread{ghThread("T1", "N1")},
				comments: manyComments(review.MaxCommentsPerThread)},
			read: review.PRRead{Complete: true,
				Threads: []review.GHThreadRead{readThread("N1", readComment("NEW", "bob"))}},
			want: want{before: []string{"update-gh-thread T1 open gone=false"},
				after: []string{"snapshot complete=false", "clear-backoff"}, warnings: 1},
		},
		{
			name: "a thread one short of the most takes one more",
			st: syncState{change: own, threads: []review.Thread{ghThread("T1", "N1")},
				comments: manyComments(review.MaxCommentsPerThread - 1)},
			read: review.PRRead{Complete: true,
				Threads: []review.GHThreadRead{readThread("N1", readComment("NEW", "bob"), readComment("NEW2", "bob"))}},
			want: want{before: []string{"insert-comment NC1 T1 NEW seen=false", "update-gh-thread T1 open gone=false"},
				after: []string{"snapshot complete=false", "clear-backoff"}, newCm: 1, warnings: 1},
		},
		{
			name: "the change with the most threads takes none, one short takes one",
			st: syncState{change: own, threads: func() []review.Thread {
				ths := make([]review.Thread, review.MaxThreadsPerChange-1)
				for i := range ths {
					ths[i] = review.Thread{ID: review.ThreadID(fmt.Sprintf("L%d", i)), ChangeID: "CH", Origin: review.OriginLocal, State: review.ThreadOpen}
				}
				return ths
			}()},
			read: review.PRRead{Complete: true, Threads: []review.GHThreadRead{
				readThread("N1", readComment("N1c1", "bob")), readThread("N2", readComment("N2c1", "bob"))}},
			want: want{before: []string{"insert-thread NT1 open", "insert-comment NC1 NT1 N1c1 seen=false"},
				after: []string{"snapshot complete=false", "clear-backoff"}, newTh: 1, newCm: 1, warnings: 1},
		},
		{
			name: "a resolved new thread is inserted resolved",
			st:   syncState{change: own},
			read: review.PRRead{Complete: true, Threads: []review.GHThreadRead{func() review.GHThreadRead {
				th := readThread("N1", readComment("N1c1", "bob"))
				th.Resolved = true
				return th
			}()}},
			want: want{before: []string{"insert-thread NT1 resolved", "insert-comment NC1 NT1 N1c1 seen=false"},
				after: snapDone, complete: true, newTh: 1, newCm: 1},
		},
		{
			name: "an edited comment is written again and made unseen, its own writer's too",
			st: syncState{change: own, threads: []review.Thread{ghThread("T1", "N1")},
				comments: []review.Comment{func() review.Comment {
					c := planComment("C1", "T1", "N1c1")
					c.Seen, c.AgentVisible = true, true
					return c
				}()}},
			read: review.PRRead{Complete: true, Snapshot: snapOf(review.PROpen), Threads: []review.GHThreadRead{
				readThread("N1", func() review.GHCommentRead {
					c := readComment("N1c1", "alice")
					c.EditedAt = planReadAt
					return c
				}())}},
			want: want{before: []string{"update-comment C1 edited=true", "update-gh-thread T1 open gone=false"}, after: snapDone, complete: true},
		},
		{
			name: "two threads of the same node: the later one is the one written, neither is gone",
			st: syncState{change: own, threads: []review.Thread{ghThread("T1", "N1"), ghThread("T2", "N1")},
				comments: []review.Comment{planComment("C1", "T1", "N1c1")}},
			read: review.PRRead{Complete: true, ReadAt: planReadAt,
				Threads: []review.GHThreadRead{readThread("N1", readComment("N1c1", "bob"))}},
			want: want{before: []string{"insert-comment NC1 T2 N1c1 seen=false", "update-gh-thread T2 open gone=false", "delete-comment C1"},
				after: snapDone, complete: true, newCm: 1},
		},
		{
			// As on main: the comments of the thread are matched against the rows read first, so
			// the second reading of the node inserts its comment again (the importer does not
			// give a node twice).
			name: "a thread node read twice is made once and then updated",
			st:   syncState{change: own},
			read: review.PRRead{Complete: true, Threads: []review.GHThreadRead{
				readThread("N1", readComment("N1c1", "bob")), readThread("N1", readComment("N1c1", "bob"))}},
			want: want{before: []string{"insert-thread NT1 open", "insert-comment NC1 NT1 N1c1 seen=false",
				"insert-comment NC2 NT1 N1c1 seen=false", "update-gh-thread NT1 open gone=false"}, after: snapDone, complete: true, newTh: 1, newCm: 2},
		},
		{
			name: "a reply posted but not stacked, or with no node, or already submitted is left alone",
			st: syncState{change: own, threads: []review.Thread{{ID: "L1", ChangeID: "CH", State: review.ThreadResolved, Origin: review.OriginLocal, Anchor: &anchor.Anchor{}}},
				replies: []review.GHReply{
					{ID: "R1", ChangeID: "CH", ThreadID: "L1", State: review.ReplyPosted, PostedNodeID: "P1", OnPending: review.NotPending},
					{ID: "R2", ChangeID: "CH", ThreadID: "L1", State: review.ReplyPosted, PostedNodeID: "", OnPending: review.StackedPending},
					{ID: "R3", ChangeID: "CH", ThreadID: "L1", State: review.ReplyDraft, PostedNodeID: "P3", OnPending: review.StackedPending},
				}},
			read: review.PRRead{Complete: true, LocalStart: planNow},
			want: want{after: snapDone, complete: true},
		},
		{
			name: "a reply the pending review still holds is not gone",
			st: syncState{change: own, threads: []review.Thread{{ID: "L1", ChangeID: "CH", State: review.ThreadResolved, Origin: review.OriginLocal, Anchor: &anchor.Anchor{}}},
				replies: []review.GHReply{{ID: "R1", ChangeID: "CH", ThreadID: "L1", State: review.ReplyPosted, PostedNodeID: "P1",
					OnPending: review.StackedPending, UpdatedAt: planNow.Add(-time.Hour)}}},
			read: review.PRRead{Complete: true, LocalStart: planNow,
				Pending: &review.PendingReview{NodeID: "PR1", CommentIDs: []string{"P1"}}},
			want: want{after: snapDone, complete: true},
		},
		{
			name: "a gone reply opens only a resolved local line thread of the same change",
			st: syncState{change: own, threads: []review.Thread{
				{ID: "L1", ChangeID: "CH", State: review.ThreadOpen, Origin: review.OriginLocal, Anchor: &anchor.Anchor{}},
				{ID: "L2", ChangeID: "CH", State: review.ThreadResolved, Origin: review.OriginLocal},
				{ID: "L3", ChangeID: "OTHER", State: review.ThreadResolved, Origin: review.OriginLocal, Anchor: &anchor.Anchor{}},
				func() review.Thread {
					th := ghThread("T1", "N1")
					th.State = review.ThreadResolved
					th.Anchor = &anchor.Anchor{}
					return th
				}(),
			},
				replies: func() []review.GHReply {
					var rs []review.GHReply
					for i, th := range []string{"L1", "L2", "L3", "T1", "NOPE"} {
						rs = append(rs, review.GHReply{ID: fmt.Sprintf("R%d", i), ChangeID: "CH", ThreadID: review.ThreadID(th), State: review.ReplyPosted,
							PostedNodeID: fmt.Sprintf("P%d", i), OnPending: review.StackedPending, UpdatedAt: planNow.Add(-time.Hour)})
					}
					return rs
				}()},
			read: review.PRRead{Complete: true, LocalStart: planNow, ReadAt: planReadAt,
				Threads: []review.GHThreadRead{readThread("N1", readComment("N1c1", "bob"))}},
			want: want{before: []string{"insert-comment NC1 T1 N1c1 seen=false", "update-gh-thread T1 open gone=false",
				"reply-pending R0 2", "reply-pending R1 2", "reply-pending R2 2", "reply-pending R3 2", "reply-pending R4 2"},
				after: snapDone, complete: true, newCm: 1},
		},
		{
			name: "another person's pull request: its title and body, its fork, and merged or closed closes it, in this order",
			st:   syncState{change: theirs},
			read: review.PRRead{Complete: true, Snapshot: snapOf(review.PRClosed),
				Theirs: &review.TheirsRead{Title: "new", Body: "b", HeadRepo: "forker/repo"}},
			want: want{before: []string{"insert-thread NT1 open", "update-gh-thread NT1 open gone=false"},
				after:    append(slices.Clone(snapDone), "description new", "head-repo forker/repo", "update-change closed"),
				complete: true, closed: true},
		},
		{
			name: "another person's pull request: the same title, the repository's own head, an empty title write nothing",
			st:   syncState{change: review.Change{ID: "CH", State: review.StateOpen, Role: review.RoleTheirs, Title: "t", Body: "b"}, meta: review.RepoMeta{Owner: "Octo", Name: "hello"}},
			read: review.PRRead{Complete: true, Snapshot: snapOf(review.PROpen),
				Theirs: &review.TheirsRead{Title: "t", Body: "b", HeadRepo: "octo/HELLO"}},
			want: want{before: []string{"insert-thread NT1 open", "update-gh-thread NT1 open gone=false"}, after: snapDone, complete: true},
		},
		{
			name: "another person's pull request: a blank title is not written, a form-less fork is left",
			st:   syncState{change: theirs},
			read: review.PRRead{Complete: true, Snapshot: snapOf(review.PROpen),
				Theirs: &review.TheirsRead{Title: "  ", Body: "other", HeadRepo: "no-slash"}},
			want: want{before: []string{"insert-thread NT1 open", "update-gh-thread NT1 open gone=false"}, after: snapDone, complete: true},
		},
		{
			name: "another person's pull request already closed: nothing is written twice, but it is told closed",
			st:   syncState{change: review.Change{ID: "CH", State: review.StateClosed, Role: review.RoleTheirs, Title: "old", Body: "old body"}},
			read: review.PRRead{Complete: true, Snapshot: snapOf(review.PRMerged), Theirs: &review.TheirsRead{Title: "old", Body: "old body"}},
			want: want{before: []string{"insert-thread NT1 open", "update-gh-thread NT1 open gone=false"},
				after: append(slices.Clone(snapDone), "update-change closed"), complete: true, closed: true},
		},
		{
			name: "merged on one's own pull request that is already closed",
			st:   syncState{change: review.Change{ID: "CH", State: review.StateClosed}},
			read: review.PRRead{Complete: true, Snapshot: snapOf(review.PRMerged)},
			want: want{after: append(slices.Clone(snapDone), "update-change closed"), complete: true, closed: true},
		},
		{
			name: "closed (not merged) on one's own pull request does not close the change",
			st:   syncState{change: own},
			read: review.PRRead{Complete: true, Snapshot: snapOf(review.PRClosed)},
			want: want{after: snapDone, complete: true},
		},
		{
			name: "dropped values warn, and warn after an incomplete reading's warning",
			st:   syncState{change: own},
			read: review.PRRead{Complete: false, Dropped: 3},
			want: want{after: []string{"snapshot complete=false", "clear-backoff"}, warnings: 2},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if tc.read.ReadAt.IsZero() {
				tc.read.ReadAt = planReadAt
			}
			p, err := planSync(tc.st, tc.read, nil, planNow, planIDs())
			if err != nil {
				t.Fatal(err)
			}
			if got := describe(p.before); !slices.Equal(got, tc.want.before) && !(len(got) == 0 && len(tc.want.before) == 0) {
				t.Errorf("before =\n%q\nwant\n%q", got, tc.want.before)
			}
			if got := describe(p.after); !slices.Equal(got, tc.want.after) {
				t.Errorf("after =\n%q\nwant\n%q", got, tc.want.after)
			}
			r := p.res
			if r.Complete != tc.want.complete || r.NewThreads != tc.want.newTh || r.NewComments != tc.want.newCm ||
				r.Closed != tc.want.closed || len(r.Warnings) != tc.want.warnings {
				t.Errorf("res = complete %v, threads %d, comments %d, closed %v, warnings %q", r.Complete, r.NewThreads,
					r.NewComments, r.Closed, r.Warnings)
			}
		})
	}
}

// The plan's change is the one the sync leaves (closed when it closed it); the snapshot
// written is the reading's, of the change, at now, complete as the sync is.
func TestPlanSyncAttackChangeAndSnapshot(t *testing.T) {
	t.Parallel()
	own := review.Change{ID: "CH", State: review.StatePublished}
	read := review.PRRead{Complete: true, ReadAt: planReadAt, Snapshot: review.PRSnapshot{State: review.PRMerged, Number: 4}}
	p, err := planSync(syncState{change: own}, read, nil, planNow, planIDs())
	if err != nil {
		t.Fatal(err)
	}
	if p.change.State != review.StateClosed || p.change.ClosedBy != review.ClosedByGitHub {
		t.Errorf("change = %+v", p.change)
	}
	if own.State != review.StatePublished {
		t.Error("the row given was changed")
	}
	s := p.snap
	if s.ChangeID != "CH" || !s.ReadAt.Equal(planReadAt) || !s.SyncedAt.Equal(planNow) || !s.Complete || s.Number != 4 {
		t.Errorf("snap = %+v", s)
	}
	// An incomplete reading says so in the snapshot.
	read.Complete = false
	p, _ = planSync(syncState{change: own}, read, nil, planNow, planIDs())
	if p.snap.Complete {
		t.Error("snapshot of an incomplete reading says complete")
	}
}

// Every write of the plan is one of the kinds writeOps knows, and the awaiting marks sit
// between before and after: the snapshot, and clear-backoff right after it, are always the
// first two of after.
func TestPlanSyncAttackAfterStartsWithSnapshotThenBackoff(t *testing.T) {
	t.Parallel()
	for _, theirs := range []bool{false, true} {
		c := review.Change{ID: "CH", State: review.StatePublished}
		if theirs {
			c = review.Change{ID: "CH", State: review.StateOpen, Role: review.RoleTheirs, Title: "x"}
		}
		read := review.PRRead{Complete: true, ReadAt: planReadAt, Snapshot: review.PRSnapshot{State: review.PRMerged},
			Theirs: &review.TheirsRead{Title: "y", HeadRepo: "a/b"}}
		p, err := planSync(syncState{change: c}, read, nil, planNow, planIDs())
		if err != nil {
			t.Fatal(err)
		}
		got := describe(p.after)
		if len(got) < 2 || got[0] != "snapshot complete=true" || got[1] != "clear-backoff" {
			t.Errorf("theirs=%v: after = %q", theirs, got)
		}
		for _, op := range append(slices.Clone(p.before), p.after...) {
			if op.kind < syncInsertThread || op.kind > syncUpdateChange {
				t.Errorf("unknown kind %d", op.kind)
			}
		}
	}
}

// An id that cannot be made fails the plan at the comment of a thread already there too,
// and at the conversation's thread.
func TestPlanSyncAttackIDErrorEverywhere(t *testing.T) {
	t.Parallel()
	boom := fmt.Errorf("boom")
	fails := func(prefix string) func(string) (string, error) {
		return func(p string) (string, error) {
			if p == prefix {
				return "", boom
			}
			return "X", nil
		}
	}
	own := review.Change{ID: "CH", State: review.StatePublished}
	cases := map[string]struct {
		st   syncState
		read review.PRRead
		fail string
	}{
		"comment of an old thread": {syncState{change: own, threads: []review.Thread{ghThread("T1", "N1")}},
			review.PRRead{Complete: true, Threads: []review.GHThreadRead{readThread("N1", readComment("N1c1", "bob"))}}, review.PrefixComment},
		"conversation thread": {syncState{change: own},
			review.PRRead{Complete: true, Conversation: []review.GHCommentRead{readComment("IC", "bob")}}, review.PrefixThread},
		"conversation comment": {syncState{change: own, threads: []review.Thread{convThread("T9", review.ThreadOpen)}},
			review.PRRead{Complete: true, Conversation: []review.GHCommentRead{readComment("IC", "bob")}}, review.PrefixComment},
	}
	for name, tc := range cases {
		tc.read.ReadAt = planReadAt
		if _, err := planSync(tc.st, tc.read, nil, planNow, fails(tc.fail)); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}
