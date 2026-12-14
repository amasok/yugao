package app

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// Attacks on replying to and resolving the viewer's threads on another person's pull request
// (review-others stage 4, design-review.md 4 章) on the ports' fakes.

// approvedRespond drafts and picks a reply to the viewer's thread, chooses to resolve it,
// and approves the screen (the kind comment, nothing else written).
func (w *threadsFix) approvedRespond(t *testing.T, mode string) readmodel.ReviewPreview {
	t.Helper()
	ctx := context.Background()
	mine := w.thread(t, "PRRT_mine")
	if _, err := w.review.DraftReply(ctx, pubUser, mine.ID, "確認しました"); err != nil {
		t.Fatalf("draft: %v", err)
	}
	if _, err := w.review.PickReply(ctx, pubUser, mine.ID, true); err != nil {
		t.Fatalf("pick: %v", err)
	}
	if _, err := w.review.SetResolveOnSend(ctx, pubUser, mine.ID, true); err != nil {
		t.Fatalf("resolve: %v", err)
	}
	pv := w.prepareReview(t, w.id)
	if mode != "" {
		pv.SendMode = mode
	}
	if _, err := w.publish.ApproveReview(ctx, pubUser, pv); err != nil {
		t.Fatalf("approve: %v", err)
	}
	return pv
}

// Resolve choices written straight into the store for every thread (a sandbox can) do not
// make the screen offer, or the send resolve, a thread the viewer did not start.
func TestAttackThreadsResolveOnSendForgedInStore(t *testing.T) {
	t.Parallel()
	w := newThreadsFix(t)
	w.exec(t, `UPDATE threads SET resolve_on_send = 1`)
	pv := w.prepareReview(t, w.id)
	for _, it := range pv.Resolves {
		if it.NodeID == "PRRT_alice" && (it.CanSend || it.Selected || it.Mine) {
			t.Errorf("alice's thread offered: %+v", it)
		}
	}
	for i := range pv.Resolves {
		pv.Resolves[i].Selected = true // as a process that writes the screen's values could
	}
	_, _ = w.publish.ApproveReview(context.Background(), pubUser, pv)
	w.send(t)
	for _, x := range w.writesTo("ResolveThread") {
		if x.target == "PRRT_alice" {
			t.Fatalf("alice's thread was resolved: %+v", x)
		}
	}
}

// A resolve whose thread and node id do not go together (alice's thread with the viewer's
// node, or the reverse) is refused when approving.
func TestAttackThreadsCrossedNodeIDs(t *testing.T) {
	t.Parallel()
	w := newThreadsFix(t)
	mine, alice := w.thread(t, "PRRT_mine"), w.thread(t, "PRRT_alice")
	for _, tc := range []struct{ name, thread, node string }{
		{"alice's thread, my node", alice.ID, "PRRT_mine"},
		{"my thread, alice's node", mine.ID, "PRRT_alice"},
		{"my thread, no node", mine.ID, ""},
		{"my thread, a node of nothing", mine.ID, "PRRT_nothing"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pv := w.prepareReview(t, w.id)
			pv.Resolves = append(pv.Resolves, readmodel.RespondItem{ThreadID: tc.thread, NodeID: tc.node, Kind: "resolve_thread",
				CanSend: true, CanResolve: true, Mine: true, Selected: true})
			if _, err := w.publish.ApproveReview(context.Background(), pubUser, pv); err == nil {
				t.Error("approved")
			}
			w.send(t)
			if n := len(w.writesTo("ResolveThread")); n != 0 {
				t.Errorf("%d resolves reached GitHub", n)
			}
		})
	}
}

// A reply to alice's thread with the resolve flag forged on its item: the reply may go, the
// resolve never.
func TestAttackThreadsResolveFlagOnAlicesReply(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w := newThreadsFix(t)
	alice := w.thread(t, "PRRT_alice")
	if _, err := w.review.DraftReply(ctx, pubUser, alice.ID, "ありがとう"); err != nil {
		t.Fatal(err)
	}
	if _, err := w.review.PickReply(ctx, pubUser, alice.ID, true); err != nil {
		t.Fatal(err)
	}
	pv := w.prepareReview(t, w.id)
	if len(pv.Replies) != 1 || pv.Replies[0].Mine || pv.Replies[0].CanResolve {
		t.Fatalf("replies = %+v", pv.Replies)
	}
	pv.Replies[0].Resolve, pv.Replies[0].CanResolve, pv.Replies[0].Mine = true, true, true
	_, _ = w.publish.ApproveReview(ctx, pubUser, pv)
	w.send(t)
	if n := len(w.writesTo("ResolveThread")); n != 0 {
		t.Fatalf("alice's thread was resolved (%d)", n)
	}
}

// What GitHub says at send time, not the store's and not the screen's, decides.
func TestAttackThreadsGitHubChangedAfterApproval(t *testing.T) {
	t.Parallel()
	first := func(w *threadsFix, fn func(th *hubThread)) { w.hub.editThread(2, "PRRT_mine", fn) }
	for _, tc := range []struct {
		name         string
		change       func(t *testing.T, w *threadsFix)
		replies, res int
	}{
		{"thread removed", func(t *testing.T, w *threadsFix) {
			w.hub.edit(2, func(p *hubPR) { p.threads = p.threads[1:] })
		}, 0, 0},
		{"thread's node id changed", func(t *testing.T, w *threadsFix) {
			first(w, func(th *hubThread) { th.id = "PRRT_other" })
		}, 0, 0},
		{"starter changed", func(t *testing.T, w *threadsFix) {
			first(w, func(th *hubThread) { th.comments[0].login, th.comments[0].userID = "alice", "U_alice" })
		}, -1, 0},
		{"first comment became a deleted account", func(t *testing.T, w *threadsFix) {
			first(w, func(th *hubThread) { th.comments[0].login, th.comments[0].userID = "", "" })
		}, -1, 0},
		{"viewer changed", func(t *testing.T, w *threadsFix) { w.remote.setViewer("U_eve", "eve") }, 0, 0},
		{"reply draft edited in the store", func(t *testing.T, w *threadsFix) {
			w.exec(t, `UPDATE gh_replies SET body = '別の本文'`)
		}, 0, 0},
		{"thread cannot be replied to now", func(t *testing.T, w *threadsFix) {
			first(w, func(th *hubThread) { th.cannotReply = true })
		}, 0, -1},
		{"pull request closed", func(t *testing.T, w *threadsFix) { w.hub.setState(2, review.PRClosed) }, 0, -1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			w := newThreadsFix(t)
			w.approvedRespond(t, "")
			tc.change(t, w)
			w.send(t)
			if n := len(w.writesTo("AddThreadReply")); tc.replies >= 0 && n != tc.replies {
				t.Errorf("replies = %d, want %d", n, tc.replies)
			}
			if n := len(w.writesTo("ResolveThread")); tc.res >= 0 && n != tc.res {
				t.Errorf("resolves = %d, want %d", n, tc.res)
			}
			if len(w.hub.reviewWrites()) != 0 {
				t.Errorf("a review was made")
			}
			for _, o := range w.reviewOps(t, w.id) {
				if o.State == "done" && tc.replies == 0 && tc.res == 0 {
					t.Errorf("op %s %s done", o.Kind, o.ID)
				}
			}
		})
	}
}

// The same reply or resolve twice on the screen (a forged one) is refused or sent once.
func TestAttackThreadsDuplicateItems(t *testing.T) {
	t.Parallel()
	for _, what := range []string{"reply", "resolve", "both"} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			w := newThreadsFix(t)
			mine := w.thread(t, "PRRT_mine")
			if _, err := w.review.DraftReply(ctx, pubUser, mine.ID, "確認しました"); err != nil {
				t.Fatal(err)
			}
			if _, err := w.review.PickReply(ctx, pubUser, mine.ID, true); err != nil {
				t.Fatal(err)
			}
			if _, err := w.review.SetResolveOnSend(ctx, pubUser, mine.ID, true); err != nil {
				t.Fatal(err)
			}
			pv := w.prepareReview(t, w.id)
			if len(pv.Replies) != 1 {
				t.Fatalf("replies = %+v", pv.Replies)
			}
			if what != "resolve" {
				pv.Replies = append(pv.Replies, pv.Replies[0])
			}
			if what != "reply" {
				r := pv.Replies[0]
				r.Kind = "resolve_thread"
				pv.Resolves = append(pv.Resolves, r, r)
			}
			_, _ = w.publish.ApproveReview(ctx, pubUser, pv)
			for i := 0; i < 3; i++ {
				w.send(t)
			}
			if n := len(w.writesTo("AddThreadReply")); n > 1 {
				t.Errorf("replies = %d", n)
			}
			if n := len(w.writesTo("ResolveThread")); n > 1 {
				t.Errorf("resolves = %d", n)
			}
		})
	}
}

// The approved thread's node id now belongs to another pull request on GitHub: nothing goes.
func TestAttackThreadsNodeOfAnotherPullRequest(t *testing.T) {
	t.Parallel()
	w := newThreadsFix(t)
	w.approvedRespond(t, "")
	var moved *hubThread
	w.hub.edit(2, func(p *hubPR) {
		moved = p.threads[0]
		p.threads = p.threads[1:]
	})
	w.hub.add(&hubPR{number: 3, head: "other", base: "main", headOID: w.head, theirs: true, threads: []*hubThread{moved},
		author: review.PRAuthor{Login: "x"}, title: "Other"})
	w.send(t)
	if n := len(w.hub.writesOf()); n != 0 {
		t.Fatalf("writes = %+v", w.hub.writesOf())
	}
}

// The answer of the reply is lost: the next sends find it and neither reply nor resolve is
// sent twice.
func TestAttackThreadsLostReplyAnswer(t *testing.T) {
	t.Parallel()
	w := newThreadsFix(t)
	w.approvedRespond(t, "")
	w.hub.cutAfter("AddThreadReply", 1)
	for i := 0; i < 3; i++ {
		w.send(t)
	}
	if n := len(w.writesTo("AddThreadReply")); n != 1 {
		t.Errorf("replies = %d", n)
	}
	if n := len(w.writesTo("ResolveThread")); n != 1 {
		t.Errorf("resolves = %d", n)
	}
	for _, o := range w.reviewOps(t, w.id) {
		if o.State != "done" {
			t.Errorf("op %s is %s", o.Kind, o.State)
		}
	}
}

// The answer of the resolve is lost: it is found resolved on GitHub and not sent again.
func TestAttackThreadsLostResolveAnswer(t *testing.T) {
	t.Parallel()
	w := newThreadsFix(t)
	w.approvedRespond(t, "")
	w.hub.cutAfter("ResolveThread", 1)
	for i := 0; i < 3; i++ {
		w.send(t)
	}
	if n := len(w.writesTo("AddThreadReply")); n != 1 {
		t.Errorf("replies = %d", n)
	}
	if n := len(w.writesTo("ResolveThread")); n != 1 {
		t.Errorf("resolves = %d", n)
	}
	for _, o := range w.reviewOps(t, w.id) {
		if o.State != "done" {
			t.Errorf("op %s is %s", o.Kind, o.State)
		}
	}
}

// Resolved by someone on GitHub before the send: nothing is sent for the resolve and it is
// not a failure.
func TestAttackThreadsAlreadyResolved(t *testing.T) {
	t.Parallel()
	w := newThreadsFix(t)
	w.approvedRespond(t, "")
	w.hub.editThread(2, "PRRT_mine", func(th *hubThread) { th.resolved = true })
	w.send(t)
	if n := len(w.writesTo("ResolveThread")); n != 0 {
		t.Errorf("resolves = %d", n)
	}
	for _, o := range w.reviewOps(t, w.id) {
		if o.State == "failed" {
			t.Errorf("op %s failed", o.Kind)
		}
	}
}

// The same approved screen cannot be approved again once sent, and sending again sends
// nothing.
func TestAttackThreadsApproveTwiceSendTwice(t *testing.T) {
	t.Parallel()
	w := newThreadsFix(t)
	pv := w.approvedRespond(t, "")
	w.send(t)
	w.send(t)
	if _, err := w.publish.ApproveReview(context.Background(), pubUser, pv); err == nil {
		t.Error("the same screen was approved again")
	}
	w.send(t)
	if r, s := len(w.writesTo("AddThreadReply")), len(w.writesTo("ResolveThread")); r != 1 || s != 1 {
		t.Errorf("replies %d, resolves %d", r, s)
	}
}

// Pending mode: the reply goes onto the pending review, the resolve at once; again and with
// a lost answer, not twice.
func TestAttackThreadsPendingMode(t *testing.T) {
	t.Parallel()
	for _, cut := range []string{"", "AddPendingReview", "AddThreadReply", "ResolveThread"} {
		t.Run("cut "+cut, func(t *testing.T) {
			t.Parallel()
			w := newThreadsFix(t)
			w.approvedRespond(t, readmodel.SendPending)
			if cut != "" {
				w.hub.cutAfter(cut, 1)
			}
			for i := 0; i < 4; i++ {
				w.send(t)
			}
			if n := len(w.writesTo("AddThreadReply")); n != 1 || w.hub.pendingIn(2, "PRRT_mine") == nil {
				t.Errorf("replies = %d, on the pending review %+v", n, w.hub.pendingIn(2, "PRRT_mine"))
			}
			if n := w.hub.wrote("AddPendingReview"); n != 1 {
				t.Errorf("pending reviews made = %d", n)
			}
			if n := len(w.writesTo("ResolveThread")); n != 1 {
				t.Errorf("resolves = %d", n)
			}
			if len(w.hub.reviewWrites()) != 0 {
				t.Errorf("review writes: %s", w.hub.opsOf())
			}
		})
	}
}

// Only replies stacked on a pending review (nothing submitted, no line) do not make the head
// reviewed, as replies sent without a review do not (design-review.md 3.4).
func TestAttackThreadsPendingRepliesOnlyNotReviewed(t *testing.T) {
	t.Parallel()
	w := newThreadsFix(t)
	w.approvedRespond(t, readmodel.SendPending)
	w.send(t)
	ov, err := w.query.Overview(context.Background(), pubUser, w.id)
	if err != nil {
		t.Fatal(err)
	}
	if ov.ReviewedOID == w.head {
		t.Error("replies on a pending review marked the head reviewed")
	}
}

// A comment with nothing at all is still refused; so is one with only unselected items.
func TestAttackThreadsNothingSelected(t *testing.T) {
	t.Parallel()
	w := newThreadsFix(t)
	mine := w.thread(t, "PRRT_mine")
	if _, err := w.review.SetResolveOnSend(context.Background(), pubUser, mine.ID, true); err != nil {
		t.Fatal(err)
	}
	pv := w.prepareReview(t, w.id)
	for i := range pv.Resolves {
		pv.Resolves[i].Selected = false
	}
	if _, err := w.publish.ApproveReview(context.Background(), pubUser, pv); !errors.Is(err, outbox.ErrReviewEmpty) {
		t.Errorf("approve = %v", err)
	}
	if len(w.hub.writesOf()) != 0 {
		t.Error("something was written")
	}
}

// The agent can neither approve a resolve nor open the screen.
func TestAttackThreadsAgentCannotApprove(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w := newThreadsFix(t)
	mine := w.thread(t, "PRRT_mine")
	if _, err := w.review.SetResolveOnSend(ctx, pubAgent, mine.ID, true); err == nil {
		t.Error("the agent chose a resolve")
	}
	if _, err := w.review.SetResolveOnSend(ctx, pubUser, mine.ID, true); err != nil {
		t.Fatal(err)
	}
	pv := w.prepareReview(t, w.id)
	if _, err := w.publish.ApproveReview(ctx, pubAgent, pv); err == nil {
		t.Error("the agent approved")
	}
}

// --- the diff since a thread -------------------------------------------------------------

// Paths that a pathspec would mangle (a space, a glob, a magic prefix, a leading dash, a
// non-ASCII name, quotes) are compared as strings: the thread's file and only it.
func TestAttackThreadsDiffSpecialPaths(t *testing.T) {
	t.Parallel()
	for i, p := range []string{"sp ace.go", "a*b.go", "-n.go", ":x.go", "日本語.go", "q\"uote.go", "dir/sub dir/x.go", "[a].go"} {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			t.Parallel()
			w, id, first := pathFix(t, p, "")
			d, err := w.sinceThread(t, id)
			if err != nil {
				t.Fatal(err)
			}
			if d.BaseOID != first || len(d.Files) != 1 || string(d.Files[0].Path) != p {
				t.Fatalf("path %q: diff = base %s files %+v note %q", p, d.BaseOID, d.Files, d.Note)
			}
		})
	}
}

// The file was renamed by the author's push: the thread's old path still finds its diff.
func TestAttackThreadsDiffRenamedFile(t *testing.T) {
	t.Parallel()
	w, id, first := pathFix(t, "old.go", "new.go")
	d, err := w.sinceThread(t, id)
	if err != nil {
		t.Fatal(err)
	}
	if d.BaseOID != first || len(d.Files) != 1 || d.Files[0].Path != "new.go" {
		t.Fatalf("diff = base %s files %+v note %q", d.BaseOID, d.Files, d.Note)
	}
}

// A force push: the old commit is still here (kept) or not here at all; neither is an error
// and the second gives only a note.
func TestAttackThreadsDiffForcePush(t *testing.T) {
	t.Parallel()
	w, id, first := pathFix(t, "p.go", "")
	// The author's commits rewritten: a new head from the first one's parent.
	w.git.setBranch("pr2", w.git.oid("main"))
	w.push(addedFile("p.go", 1))
	w.syncTheirs(t, id)
	d, err := w.sinceThread(t, id)
	if err != nil {
		t.Fatal(err)
	}
	if d.HeadOID != w.head || d.BaseOID != first || len(d.Files) != 1 {
		t.Errorf("kept: diff = base %s head %s files %+v note %q", d.BaseOID, d.HeadOID, d.Files, d.Note)
	}
	for _, oid := range []string{strings.Repeat("a", 40), strings.ToUpper(first), "--output=/x", "", "HEAD", "main", strings.Repeat("a", 39)} {
		w.exec(t, `UPDATE threads SET commit_oid = '`+oid+`' WHERE origin = 'github'`)
		d, err := w.sinceThread(t, id)
		if err != nil {
			t.Errorf("commit %q: %v", oid, err)
			continue
		}
		if oid != strings.ToUpper(first) && (len(d.Files) != 0 || d.Note == "") {
			t.Errorf("commit %q: files %+v note %q", oid, d.Files, d.Note)
		}
	}
}
