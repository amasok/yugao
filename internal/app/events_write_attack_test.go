package app

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/store"
)

// Attacks on the events written for the tools outside (#197 stage 1, design.md 2.1): the
// paths events_write_test.go does not go through.

// eventLines are all of st's events as "kind/approval/reason/request_kind/count/by" lines,
// of any change.
func eventLines(t *testing.T, st *store.Store) []string {
	t.Helper()
	var es []review.Event
	if err := st.View(context.Background(), func(tx *store.Tx) error {
		var err error
		es, _, err = tx.Events(0, store.MaxEventsRead)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	out := make([]string, 0, len(es))
	for _, e := range es {
		out = append(out, fmt.Sprintf("%s/%s/%s/%s/%d/%s", e.Kind, e.Approval, e.Reason, e.RequestKind, e.Count, e.By))
	}
	return out
}

func sameLines(t *testing.T, what string, got []string, want ...string) {
	t.Helper()
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("%s:\n%s\nwant:\n%s", what, strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// An approval sent is found sent by another approval's look (recordFound): its last
// operation done by the find is one approval_sent of its own, and the approval that found it
// is another; the sending run again adds none.
func TestAttackEventsRecordFoundSent(t *testing.T) {
	t.Parallel()
	f, _, _ := fixed(t)
	f.approveRespond(t, false)
	f.hub.cutAfter("AddThreadReply", 1) // the reply went, its answer lost
	f.send(t)
	f.exec(t, `UPDATE outbox SET state = 'held' WHERE kind = 'reply_thread'`)
	if err := f.publish.Discard(context.Background(), pubUser, f.change); err != nil {
		t.Fatal(err)
	}
	// The rest of the first approval is done, so that the reply found is its last.
	f.exec(t, `UPDATE outbox SET state = 'done' WHERE approval_kind = 'respond_pr' AND kind != 'reply_thread'`)
	before := eventLines(t, f.st)
	f.approveRespond(t, false)
	f.send(t)
	f.send(t)
	f.send(t)
	got := eventLines(t, f.st)[len(before):]
	// The first approval's four operations are found sent once; the second's three, once.
	sameLines(t, "events", got, "approval_sent/respond_pr///4/user", "approval_sent/respond_pr///3/user")
	if n := f.hub.wrote("AddThreadReply"); n != 1 {
		t.Errorf("replied %d times", n)
	}
}

// Found sent while the approval has another operation not done: no approval_sent yet.
func TestAttackEventsRecordFoundWithAnotherOpPending(t *testing.T) {
	t.Parallel()
	f, _, _ := fixed(t)
	f.approveRespond(t, false)
	f.hub.cutAfter("AddThreadReply", 1)
	f.send(t)
	f.exec(t, `UPDATE outbox SET state = 'held' WHERE kind = 'reply_thread'`)
	if err := f.publish.Discard(context.Background(), pubUser, f.change); err != nil {
		t.Fatal(err)
	}
	f.approveRespond(t, false)
	f.send(t)
	f.send(t)
	got := eventLines(t, f.st)
	n := 0
	for _, l := range got {
		if strings.HasPrefix(l, "approval_sent/respond_pr") {
			n++
		}
	}
	if n != 1 {
		t.Errorf("approval_sent of respond_pr %d times:\n%s", n, strings.Join(got, "\n"))
	}
}

// Held (not failed): reason held; the approval's other operation held in the same send, and
// the send run again, add no second line.
func TestAttackEventsHeldIsOneLine(t *testing.T) {
	t.Parallel()
	f := newSendFix(t)
	f.approve(t)
	f.setLang(t, "create_pr", "xx-bad")
	f.send(t)
	f.send(t)
	f.send(t)
	var held []string
	for _, l := range eventLines(t, f.st) {
		if strings.HasPrefix(l, "approval_failed") {
			held = append(held, l)
		}
	}
	sameLines(t, "failed events", held, "approval_failed/publish_pr/held//0/user")
	for _, l := range eventLines(t, f.st) {
		if strings.HasPrefix(l, "approval_sent") {
			t.Errorf("sent although held: %s", l)
		}
	}
}

// Another person's pull request started at the user's turn: its review's screen waits, by
// the one who started it; started again, synced and followed write none.
func TestAttackEventsStartTheirs(t *testing.T) {
	t.Parallel()
	f := newOthersFix(t)
	c := f.startC(t)
	sameLines(t, "after start", eventLines(t, f.st), "approval_queued/review_pr///0/user")
	f.startC(t) // the same change again
	f.syncTheirs(t, string(c.ID))
	f.syncTheirs(t, string(c.ID))
	f.push(addedFile("c.go", 1))
	f.syncTheirs(t, string(c.ID))
	sameLines(t, "after syncs", eventLines(t, f.st), "approval_queued/review_pr///0/user")
}

// A start refused (the user's own pull request) leaves none.
func TestAttackEventsStartTheirsRefusedLeavesNone(t *testing.T) {
	t.Parallel()
	f := newOthersFix(t)
	f.reads.setEdit(func(r *review.PRRead) { r.Theirs.ViewerDidAuthor = true })
	if _, _, err := f.sync.StartTheirs(context.Background(), pubUser, "", 2, nil); !errors.Is(err, review.ErrOwnPR) {
		t.Fatalf("start = %v", err)
	}
	sameLines(t, "events", eventLines(t, f.st))
}

// The agent's proposal of the review's kind: approval_queued review_pr by the agent, each
// time; its being taken away writes none; refused (bad kind) writes none.
func TestAttackEventsProposeReview(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w, id, _ := drafted(t)
	before := eventLines(t, w.st)
	w.propose(t, id, ProposeReviewInput{Event: review.EventRequestChanges, SendMode: review.SendModePending, Reason: "秘密の理由 token=ghp_x"})
	after := eventLines(t, w.st)
	sameLines(t, "propose", after[len(before):], "approval_queued/review_pr///0/agent")
	if _, err := w.review.DiscardReviewProposal(ctx, pubAgent, id); err != nil {
		t.Fatal(err)
	}
	_, _ = w.review.DiscardReviewProposal(ctx, pubUser, id) // the user's is refused: none either
	sameLines(t, "discard", eventLines(t, w.st), after...)
	// Refused: the transaction rolled back, no event.
	if _, err := w.review.ProposeReview(ctx, pubAgent, "", id, ProposeReviewInput{Event: "NOPE"}); err == nil {
		t.Fatal("a bad kind was accepted")
	}
	sameLines(t, "refused", eventLines(t, w.st), after...)
	// The reason's words are in no column.
	for _, l := range eventLines(t, w.st) {
		if strings.Contains(l, "ghp_x") || strings.Contains(l, "秘密") {
			t.Errorf("text in %q", l)
		}
	}
}

// The agent proposes to link a change to the user's own pull request (prepareLinkStart makes
// the change in the same move): link_pr queued by the agent; the agent cannot discard it;
// the user's discarding writes rejected, once; discarding none writes none.
func TestAttackEventsLinkProposal(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := readyForMCP(t)
	f.reg.set("octo/hello")
	f.git.setBranch("mine", f.git.oid("main"))
	f.git.commit("mine", "mine")
	f.reads.setEdit(func(r *review.PRRead) {
		r.Theirs.ViewerDidAuthor = true
		r.Theirs.HeadRepo = "octo/hello"
		r.Theirs.HeadRef = "mine"
	})
	before := eventLines(t, f.st)
	mcp := f.mcp(fakeLinks{})
	c, _, err := mcp.StartTheirs(ctx, syncMCP, "", 2, nil)
	if err != nil {
		t.Fatalf("propose: %v", err)
	}
	sameLines(t, "propose", eventLines(t, f.st)[len(before):], "approval_queued/link_pr///0/agent")
	if err := mcp.DiscardLinkProposal(ctx, syncMCP, string(c.ID)); err == nil {
		t.Fatal("the agent discarded the proposal")
	}
	sameLines(t, "agent discard", eventLines(t, f.st)[len(before):], "approval_queued/link_pr///0/agent")
	if err := f.sync.DiscardLinkProposal(ctx, pubUser, string(c.ID)); err != nil {
		t.Fatal(err)
	}
	sameLines(t, "user discard", eventLines(t, f.st)[len(before):], "approval_queued/link_pr///0/agent", "approval_rejected/link_pr///0/user")
	// None left: refused, and none written.
	if err := f.sync.DiscardLinkProposal(ctx, pubUser, string(c.ID)); !errors.Is(err, review.ErrNoLinkProposal) {
		t.Fatalf("discard again = %v", err)
	}
	sameLines(t, "discard again", eventLines(t, f.st)[len(before):], "approval_queued/link_pr///0/agent", "approval_rejected/link_pr///0/user")
}

// ProposeReview of a change closed or unknown writes none.
func TestAttackEventsProposeReviewRefused(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w, id, _ := drafted(t)
	if err := w.review.Close(ctx, pubUser, id); err != nil {
		t.Fatal(err)
	}
	before := eventLines(t, w.st)
	if _, err := w.review.ProposeReview(ctx, pubAgent, "", id, ProposeReviewInput{Event: review.EventComment}); err == nil {
		t.Fatal("proposed on a closed change")
	}
	if _, err := w.review.ProposeReview(ctx, pubAgent, "", "chg_01HZZZZZZZZZZZZZZZZZZZZZZZ", ProposeReviewInput{Event: review.EventComment}); err == nil {
		t.Fatal("proposed on an unknown change")
	}
	sameLines(t, "events", eventLines(t, w.st), before...)
}
