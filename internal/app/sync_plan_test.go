package app

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/anchor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
)

// The rules of the sync, checked on planSync's writes with no store (#145).

var (
	planNow    = time.Date(2026, 12, 12, 9, 0, 0, 0, time.UTC)
	planReadAt = planNow.Add(-time.Minute)
)

// planIDs makes ids of the right form in the order asked; describe shows them as NT1, NT2, …
// and NC1, NC2, ….
func planIDs() func(string) (string, error) {
	n := map[string]int{}
	return func(prefix string) (string, error) {
		n[prefix]++
		name := fmt.Sprintf("NC%d", n[prefix])
		if prefix == review.PrefixThread {
			name = fmt.Sprintf("NT%d", n[prefix])
		}
		return prefix + strings.Repeat("0", 26-len(name)) + name, nil
	}
}

// short is the name planIDs made an id from (other ids are shown as they are).
func short[T ~string](id T) string {
	s := string(id)
	for _, p := range []string{review.PrefixThread, review.PrefixComment} {
		if rest, ok := strings.CutPrefix(s, p); ok && len(rest) == 26 {
			return strings.TrimLeft(rest, "0")
		}
	}
	return s
}

// describe writes ops one per line, with what each writes that the tables look at.
func describe(ops []syncOp) []string {
	out := make([]string, 0, len(ops))
	for _, op := range ops {
		var s string
		switch op.kind {
		case syncInsertThread:
			s = fmt.Sprintf("insert-thread %s %s", short(op.thread.ID), op.thread.State)
		case syncUpdateGHThread:
			s = fmt.Sprintf("update-gh-thread %s %s gone=%v", short(op.thread.ID), op.thread.State, op.thread.GH.Gone)
		case syncSetThreadChoices:
			s = fmt.Sprintf("choices %s %s", short(op.thread.ID), op.thread.Hold)
		case syncUpdateThread:
			s = fmt.Sprintf("update-thread %s %s", short(op.thread.ID), op.thread.State)
		case syncInsertComment:
			s = fmt.Sprintf("insert-comment %s %s %s seen=%v", short(op.comment.ID), short(op.comment.ThreadID), op.comment.GH.NodeID, op.comment.Seen)
		case syncUpdateComment:
			s = fmt.Sprintf("update-comment %s edited=%v", short(op.comment.ID), op.comment.GH.Edited)
		case syncDeleteComment:
			s = "delete-comment " + short(op.cmID)
		case syncSetReplyPending:
			s = fmt.Sprintf("reply-pending %s %d", short(op.id), op.pending)
		case syncPutSnapshot:
			s = fmt.Sprintf("snapshot complete=%v", op.snap.Complete)
		case syncClearBackoff:
			s = "clear-backoff"
		case syncSetDescription:
			s = "description " + op.title
		case syncSetHeadRepo:
			s = "head-repo " + op.headRepo
		case syncUpdateChange:
			s = fmt.Sprintf("update-change %s", op.change.State)
		case syncPutTouched:
			s = fmt.Sprintf("touched %s %s %s", short(op.thread.ID), op.touched, op.checked)
		case syncMerged:
			s = fmt.Sprintf("merged by-yugao=%v", op.byYugao)
		default:
			s = fmt.Sprintf("? %d", op.kind)
		}
		out = append(out, s)
	}
	return out
}

func ghThread(id, node string) review.Thread {
	return review.Thread{ID: review.ThreadID(id), ChangeID: "CH", State: review.ThreadOpen, Origin: review.OriginGitHub,
		CreatedBy: "github:bob", GH: review.GHThread{NodeID: node, Subject: review.SubjectLine, FirstComment: node + "c1"}}
}

func planComment(id, threadID, node string) review.Comment {
	return review.Comment{ID: review.CommentID(id), ThreadID: review.ThreadID(threadID), Author: "github:bob", State: review.SentLocal, Origin: review.OriginGitHub,
		CreatedAt: planReadAt.Add(-time.Hour), UpdatedAt: planReadAt.Add(-time.Hour),
		GH: review.GHComment{NodeID: node, AuthorType: "User"}}
}

func readComment(node, login string) review.GHCommentRead {
	return review.GHCommentRead{NodeID: node, Author: review.GitHubActor(login), AuthorType: "User",
		CreatedAt: planReadAt.Add(-time.Hour)}
}

func readThread(node string, cs ...review.GHCommentRead) review.GHThreadRead {
	return review.GHThreadRead{NodeID: node, Subject: review.SubjectLine, Path: "a.go", CanReply: true,
		Starter: cs[0].Author, FirstCommentID: cs[0].NodeID, Comments: cs}
}

func TestPlanSync(t *testing.T) {
	t.Parallel()
	own := review.Change{ID: "CH", State: review.StatePublished, PRNumber: 7}
	resolvedLine := review.Thread{ID: "L1", ChangeID: "CH", State: review.ThreadResolved, Origin: review.OriginLocal,
		Anchor: &anchor.Anchor{}}
	posted := func(id, node string, on review.PendingState, at time.Time) review.GHReply {
		return review.GHReply{ID: id, ChangeID: "CH", ThreadID: "L1", State: review.ReplyPosted, PostedNodeID: node,
			OnPending: on, UpdatedAt: at}
	}
	type want struct {
		before   []string
		after    []string
		complete bool
		newTh    int
		newCm    int
		closed   bool
		warnings int
	}
	snapDone := []string{"snapshot complete=true", "clear-backoff"}
	tests := []struct {
		name string
		st   syncState
		read review.PRRead
		want want
	}{
		{
			name: "a new thread is inserted before its comments, unseen",
			st:   syncState{change: own},
			read: review.PRRead{Complete: true, Threads: []review.GHThreadRead{readThread("N1", readComment("N1c1", "bob"))}},
			want: want{before: []string{"insert-thread NT1 open", "insert-comment NC1 NT1 N1c1 seen=false"},
				after: snapDone, complete: true, newTh: 1, newCm: 1},
		},
		{
			name: "a thread not read is marked gone and its comments stay",
			st: syncState{change: own, threads: []review.Thread{ghThread("T1", "N1"), ghThread("T2", "N2")},
				comments: []review.Comment{planComment("C1", "T1", "N1c1"), planComment("C2", "T2", "N2c1")}},
			read: review.PRRead{Complete: true, Threads: []review.GHThreadRead{readThread("N1", readComment("N1c1", "bob"))}},
			want: want{before: []string{"update-gh-thread T1 open gone=false", "update-gh-thread T2 open gone=true"},
				after: snapDone, complete: true},
		},
		{
			name: "a thread already gone is not written again",
			st: syncState{change: own, threads: []review.Thread{func() review.Thread {
				th := ghThread("T2", "N2")
				th.GH.Gone = true
				return th
			}()}},
			read: review.PRRead{Complete: true},
			want: want{after: snapDone, complete: true},
		},
		{
			name: "an incomplete reading removes nothing and warns",
			st: syncState{change: own, threads: []review.Thread{ghThread("T1", "N1"), ghThread("T2", "N2")},
				comments: []review.Comment{planComment("C1", "T1", "N1c1"), planComment("C9", "T1", "N1c9")}},
			read: review.PRRead{Complete: false, Threads: []review.GHThreadRead{readThread("N1", readComment("N1c1", "bob"))}},
			want: want{before: []string{"update-gh-thread T1 open gone=false"},
				after: []string{"snapshot complete=false", "clear-backoff"}, warnings: 1},
		},
		{
			name: "a comment not read is removed, unless the outbox added it after the reading began or it was sent from here",
			st: syncState{change: own, threads: []review.Thread{ghThread("T1", "N1")},
				comments: []review.Comment{planComment("C1", "T1", "N1c1"), planComment("C2", "T1", "N1c2"),
					func() review.Comment {
						c := planComment("C3", "T1", "N1c3")
						c.GH.LocalAt = planReadAt.Add(time.Second)
						return c
					}(), planComment("C4", "T1", "N1c4")},
				posted: map[string]bool{"N1c4": true}},
			read: review.PRRead{Complete: true, ReadAt: planReadAt,
				Threads: []review.GHThreadRead{readThread("N1", readComment("N1c1", "bob"))}},
			want: want{before: []string{"update-gh-thread T1 open gone=false", "delete-comment C2"},
				after: snapDone, complete: true},
		},
		{
			name: "a GitHub comment in a local thread is removed",
			st: syncState{change: own, threads: []review.Thread{resolvedLine},
				comments: []review.Comment{planComment("C1", "L1", "X1")}},
			read: review.PRRead{Complete: true},
			want: want{before: []string{"delete-comment C1"}, after: snapDone, complete: true},
		},
		{
			name: "a held thread goes back to auto when someone else wrote in it",
			st: syncState{change: own, threads: []review.Thread{func() review.Thread {
				th := ghThread("T1", "N1")
				th.Hold = review.HoldHold
				return th
			}()}, comments: []review.Comment{planComment("C1", "T1", "N1c1")}},
			read: review.PRRead{Complete: true, Snapshot: review.PRSnapshot{ViewerLogin: "alice"},
				Threads: []review.GHThreadRead{readThread("N1", readComment("N1c1", "bob"), readComment("N1c2", "bob"))}},
			want: want{before: []string{"insert-comment NC1 T1 N1c2 seen=false", "update-gh-thread T1 open gone=false", "choices T1 auto"},
				after: snapDone, complete: true, newCm: 1},
		},
		{
			name: "a held thread stays held when only the viewer wrote",
			st: syncState{change: own, threads: []review.Thread{func() review.Thread {
				th := ghThread("T1", "N1")
				th.Hold = review.HoldHold
				return th
			}()}, comments: []review.Comment{planComment("C1", "T1", "N1c1")}},
			read: review.PRRead{Complete: true, Snapshot: review.PRSnapshot{ViewerLogin: "alice"},
				Threads: []review.GHThreadRead{readThread("N1", readComment("N1c1", "bob"), readComment("N1c2", "alice"))}},
			want: want{before: []string{"insert-comment NC1 T1 N1c2 seen=true", "update-gh-thread T1 open gone=false"},
				after: snapDone, complete: true},
		},
		{
			name: "a reply stacked on the pending review and read submitted is no longer pending",
			st: syncState{change: own, threads: []review.Thread{ghThread("T1", "N1")},
				comments: []review.Comment{planComment("C1", "T1", "N1c1")},
				replies:  []review.GHReply{posted("R1", "N1c2", review.StackedPending, planNow.Add(-2*time.Hour))}},
			read: review.PRRead{Complete: true, Snapshot: review.PRSnapshot{ViewerLogin: "alice"},
				Threads: []review.GHThreadRead{readThread("N1", readComment("N1c1", "bob"), readComment("N1c2", "alice"))}},
			want: want{before: []string{"insert-comment NC1 T1 N1c2 seen=true", "update-gh-thread T1 open gone=false",
				"reply-pending R1 0"}, after: snapDone, complete: true},
		},
		{
			name: "a reply stacked on a pending review that is gone is gone, and its line thread opens again once",
			st: syncState{change: own, threads: []review.Thread{resolvedLine},
				replies: []review.GHReply{posted("R1", "P1", review.StackedPending, planNow.Add(-2*time.Hour)),
					posted("R2", "P2", review.StackedPending, planNow.Add(-2*time.Hour))}},
			read: review.PRRead{Complete: true, LocalStart: planNow.Add(-time.Hour)},
			want: want{before: []string{"reply-pending R1 2", "update-thread L1 open", "reply-pending R2 2"},
				after: snapDone, complete: true},
		},
		{
			name: "a reply stacked after the reading began is left to the next sync",
			st: syncState{change: own, threads: []review.Thread{resolvedLine},
				replies: []review.GHReply{posted("R1", "P1", review.StackedPending, planNow)}},
			read: review.PRRead{Complete: true, LocalStart: planNow.Add(-time.Hour),
				Pending: &review.PendingReview{NodeID: "PR2", CommentIDs: []string{}}},
			want: want{after: snapDone, complete: true},
		},
		{
			name: "a stacked reply is not told gone by an incomplete reading",
			st: syncState{change: own, threads: []review.Thread{resolvedLine},
				replies: []review.GHReply{posted("R1", "P1", review.StackedPending, planNow.Add(-2*time.Hour))}},
			read: review.PRRead{Complete: false, LocalStart: planNow.Add(-time.Hour)},
			want: want{after: []string{"snapshot complete=false", "clear-backoff"}, warnings: 1},
		},
		{
			name: "no room for a new thread: the reading is not complete",
			st: syncState{change: own, threads: func() []review.Thread {
				ths := make([]review.Thread, review.MaxThreadsPerChange)
				for i := range ths {
					ths[i] = review.Thread{ID: review.ThreadID(fmt.Sprintf("L%d", i)), ChangeID: "CH", Origin: review.OriginLocal, State: review.ThreadOpen}
				}
				return ths
			}()},
			read: review.PRRead{Complete: true, Threads: []review.GHThreadRead{readThread("N1", readComment("N1c1", "bob"))}},
			want: want{after: []string{"snapshot complete=false", "clear-backoff"}, warnings: 1},
		},
		{
			name: "merged on GitHub closes the change",
			st:   syncState{change: own},
			read: review.PRRead{Complete: true, Snapshot: review.PRSnapshot{State: review.PRMerged}},
			want: want{after: append(slices.Clone(snapDone), "update-change closed", "merged by-yugao=false"), complete: true, closed: true},
		},
		{
			name: "a merge yugao made, learned of from GitHub, is told as its own",
			st:   syncState{change: own, mergeOp: true},
			read: review.PRRead{Complete: true, Snapshot: review.PRSnapshot{State: review.PRMerged}},
			want: want{after: append(slices.Clone(snapDone), "update-change closed", "merged by-yugao=true"), complete: true, closed: true},
		},
		{
			name: "merged with something still to send only warns",
			st:   syncState{change: own, unfinished: true},
			read: review.PRRead{Complete: true, Snapshot: review.PRSnapshot{State: review.PRMerged}},
			want: want{after: snapDone, complete: true, warnings: 1},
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

// TestPlanSyncIDError: an id that cannot be made stops the plan.
func TestPlanSyncIDError(t *testing.T) {
	t.Parallel()
	boom := errors.New("boom")
	read := review.PRRead{Complete: true, ReadAt: planReadAt,
		Threads: []review.GHThreadRead{readThread("N1", readComment("N1c1", "bob"))}}
	_, err := planSync(syncState{change: review.Change{ID: "CH", State: review.StatePublished}}, read, nil, planNow,
		func(string) (string, error) { return "", boom })
	if !errors.Is(err, boom) {
		t.Fatalf("err = %v, want boom", err)
	}
}

// A write of a kind writeOps does not know is an error, in both languages (#128).
func TestWriteOpsUnknownKind(t *testing.T) {
	t.Parallel()
	err := (&Sync{}).writeOps(nil, []syncOp{{kind: -1}})
	if err == nil {
		t.Fatal("an unknown write was taken")
	}
	if en, ja := i18n.Message(i18n.En, err), i18n.Message(i18n.Ja, err); i18n.HasJapanese(en) || !i18n.HasJapanese(ja) {
		t.Errorf("en %q, ja %q", en, ja)
	}
}

// TestPlanSyncLeavesRows: planSync does not change the rows it is given.
func TestPlanSyncLeavesRows(t *testing.T) {
	t.Parallel()
	st := syncState{change: review.Change{ID: "CH", State: review.StatePublished},
		threads: []review.Thread{ghThread("T1", "N1"), ghThread("T2", "N2")}}
	before := slices.Clone(st.threads)
	read := review.PRRead{Complete: true, ReadAt: planReadAt,
		Threads: []review.GHThreadRead{readThread("N1", readComment("N1c1", "bob"))}}
	if _, err := planSync(st, read, nil, planNow, planIDs()); err != nil {
		t.Fatal(err)
	}
	for i := range before {
		if st.threads[i].GH.Gone != before[i].GH.Gone || st.threads[i].UpdatedAt != before[i].UpdatedAt {
			t.Fatalf("thread %s changed", st.threads[i].ID)
		}
	}
}
