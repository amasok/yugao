package wire

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// Attacks on replying to and resolving the viewer's threads on another person's pull request
// (review-others stage 4, design-review.md 4 章).

func (w *threadsFixture) writesOf(op string) []fakegithub.Write {
	var out []fakegithub.Write
	for _, x := range w.pulls.Writes() {
		if x.Op == op {
			out = append(out, x)
		}
	}
	return out
}

// approvedRespond drafts and picks a reply to the viewer's thread, chooses to resolve it,
// and approves the screen (the kind comment, nothing else written).
func (w *threadsFixture) approvedRespond(t *testing.T, mode string) readmodel.ReviewPreview {
	t.Helper()
	mine := w.thread(t, "PRRT_mine")
	if _, err := w.s.Review.DraftReply(ctx, user, mine.ID, "確認しました"); err != nil {
		t.Fatalf("draft: %v", err)
	}
	if _, err := w.s.Review.PickReply(ctx, user, mine.ID, true); err != nil {
		t.Fatalf("pick: %v", err)
	}
	if _, err := w.s.Review.SetResolveOnSend(ctx, user, mine.ID, true); err != nil {
		t.Fatalf("resolve: %v", err)
	}
	pv := w.prepareReview(t, w.id)
	if mode != "" {
		pv.SendMode = mode
	}
	if _, err := w.s.Publish.ApproveReview(ctx, user, pv); err != nil {
		t.Fatalf("approve: %v", err)
	}
	return pv
}

// Resolve choices written straight into the store for every thread (a sandbox can) do not
// make the screen offer, or the send resolve, a thread the viewer did not start.
func TestAttackThreadsResolveOnSendForgedInStore(t *testing.T) {
	t.Parallel()
	w := newThreadsFixture(t)
	if _, err := w.rawDB(t).Exec(`UPDATE threads SET resolve_on_send = 1`); err != nil {
		t.Fatal(err)
	}
	pv := w.prepareReview(t, w.id)
	for _, it := range pv.Resolves {
		if it.NodeID == "PRRT_alice" && (it.CanSend || it.Selected || it.Mine) {
			t.Errorf("alice's thread offered: %+v", it)
		}
	}
	for i := range pv.Resolves {
		pv.Resolves[i].Selected = true // as a process that writes the screen's values could
	}
	_, _ = w.s.Publish.ApproveReview(ctx, user, pv)
	w.send(t)
	for _, x := range w.writesOf("ResolveThread") {
		if x.Target == "PRRT_alice" {
			t.Fatalf("alice's thread was resolved: %+v", x)
		}
	}
}

// A resolve whose thread and node id do not go together (alice's thread with the viewer's
// node, or the reverse) is refused when approving.
func TestAttackThreadsCrossedNodeIDs(t *testing.T) {
	t.Parallel()
	w := newThreadsFixture(t)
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
			if _, err := w.s.Publish.ApproveReview(ctx, user, pv); err == nil {
				t.Error("approved")
			}
			w.send(t)
			if n := len(w.writesOf("ResolveThread")); n != 0 {
				t.Errorf("%d resolves reached GitHub", n)
			}
		})
	}
}

// A reply to alice's thread with the resolve flag forged on its item: the reply may go, the
// resolve never.
func TestAttackThreadsResolveFlagOnAlicesReply(t *testing.T) {
	t.Parallel()
	w := newThreadsFixture(t)
	alice := w.thread(t, "PRRT_alice")
	if _, err := w.s.Review.DraftReply(ctx, user, alice.ID, "ありがとう"); err != nil {
		t.Fatal(err)
	}
	if _, err := w.s.Review.PickReply(ctx, user, alice.ID, true); err != nil {
		t.Fatal(err)
	}
	pv := w.prepareReview(t, w.id)
	if len(pv.Replies) != 1 || pv.Replies[0].Mine || pv.Replies[0].CanResolve {
		t.Fatalf("replies = %+v", pv.Replies)
	}
	pv.Replies[0].Resolve, pv.Replies[0].CanResolve, pv.Replies[0].Mine = true, true, true
	_, _ = w.s.Publish.ApproveReview(ctx, user, pv)
	w.send(t)
	if n := len(w.writesOf("ResolveThread")); n != 0 {
		t.Fatalf("alice's thread was resolved (%d)", n)
	}
}

// What GitHub says at send time, not the store's and not the screen's, decides.
func TestAttackThreadsGitHubChangedAfterApproval(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name         string
		change       func(t *testing.T, w *threadsFixture)
		replies, res int
	}{
		{"thread removed", func(t *testing.T, w *threadsFixture) {
			w.pulls.EditReview(2, func(r *fakegithub.ReviewData) { r.Threads = r.Threads[1:] })
		}, 0, 0},
		{"thread's node id changed", func(t *testing.T, w *threadsFixture) {
			w.pulls.EditReview(2, func(r *fakegithub.ReviewData) { r.Threads[0].ID = "PRRT_other" })
		}, 0, 0},
		{"starter changed", func(t *testing.T, w *threadsFixture) {
			w.pulls.EditReview(2, func(r *fakegithub.ReviewData) { r.Threads[0].Comments[0].Author = "alice" })
		}, -1, 0},
		{"first comment became a deleted account", func(t *testing.T, w *threadsFixture) {
			w.pulls.EditReview(2, func(r *fakegithub.ReviewData) { r.Threads[0].Comments[0].Author = "" })
		}, -1, 0},
		{"viewer changed", func(t *testing.T, w *threadsFixture) { w.pulls.SetViewer("U_eve", "eve") }, 0, 0},
		{"reply draft edited in the store", func(t *testing.T, w *threadsFixture) {
			if _, err := w.rawDB(t).Exec(`UPDATE gh_replies SET body = '別の本文'`); err != nil {
				t.Fatal(err)
			}
		}, 0, 0},
		{"thread cannot be replied to now", func(t *testing.T, w *threadsFixture) {
			w.pulls.EditReview(2, func(r *fakegithub.ReviewData) { r.Threads[0].CannotReply = true })
		}, 0, -1},
		{"pull request closed", func(t *testing.T, w *threadsFixture) { w.pulls.SetState(2, "CLOSED") }, 0, -1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := newThreadsFixture(t)
			w.approvedRespond(t, "")
			tc.change(t, w)
			w.send(t)
			if n := len(w.writesOf("AddThreadReply")); tc.replies >= 0 && n != tc.replies {
				t.Errorf("replies = %d, want %d", n, tc.replies)
			}
			if n := len(w.writesOf("ResolveThread")); tc.res >= 0 && n != tc.res {
				t.Errorf("resolves = %d, want %d", n, tc.res)
			}
			if len(w.pulls.ReviewWrites()) != 0 {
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
			w := newThreadsFixture(t)
			mine := w.thread(t, "PRRT_mine")
			if _, err := w.s.Review.DraftReply(ctx, user, mine.ID, "確認しました"); err != nil {
				t.Fatal(err)
			}
			if _, err := w.s.Review.PickReply(ctx, user, mine.ID, true); err != nil {
				t.Fatal(err)
			}
			if _, err := w.s.Review.SetResolveOnSend(ctx, user, mine.ID, true); err != nil {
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
			_, _ = w.s.Publish.ApproveReview(ctx, user, pv)
			for i := 0; i < 3; i++ {
				w.send(t)
			}
			if n := len(w.writesOf("AddThreadReply")); n > 1 {
				t.Errorf("replies = %d", n)
			}
			if n := len(w.writesOf("ResolveThread")); n > 1 {
				t.Errorf("resolves = %d", n)
			}
		})
	}
}

// The approved thread's node id now belongs to another pull request on GitHub: nothing goes.
func TestAttackThreadsNodeOfAnotherPullRequest(t *testing.T) {
	t.Parallel()
	w := newThreadsFixture(t)
	w.approvedRespond(t, "")
	var moved fakegithub.Thread
	w.pulls.EditReview(2, func(r *fakegithub.ReviewData) {
		moved = r.Threads[0]
		r.Threads = r.Threads[1:]
	})
	w.pulls.Add(fakegithub.PR{Number: 3, Head: "other", Base: "main", Title: "Other", AuthorID: "U_x", AuthorLogin: "x"})
	w.pulls.EditReview(3, func(r *fakegithub.ReviewData) { r.Threads = append(r.Threads, moved) })
	w.send(t)
	if n := len(w.pulls.Writes()); n != 0 {
		t.Fatalf("writes = %+v", w.pulls.Writes())
	}
}

// The answer of the reply is lost: the next sends find it and neither reply nor resolve is
// sent twice.
func TestAttackThreadsLostReplyAnswer(t *testing.T) {
	t.Parallel()
	w := newThreadsFixture(t)
	w.approvedRespond(t, "")
	w.fake.CutAfter("AddThreadReply", 1)
	for i := 0; i < 3; i++ {
		w.send(t)
	}
	if n := len(w.writesOf("AddThreadReply")); n != 1 {
		t.Errorf("replies = %d", n)
	}
	if n := len(w.writesOf("ResolveThread")); n != 1 {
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
	w := newThreadsFixture(t)
	w.approvedRespond(t, "")
	w.fake.CutAfter("ResolveThread", 1)
	for i := 0; i < 3; i++ {
		w.send(t)
	}
	if n := len(w.writesOf("AddThreadReply")); n != 1 {
		t.Errorf("replies = %d", n)
	}
	if n := len(w.writesOf("ResolveThread")); n != 1 {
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
	w := newThreadsFixture(t)
	w.approvedRespond(t, "")
	w.pulls.EditReview(2, func(r *fakegithub.ReviewData) { r.Threads[0].Resolved = true })
	w.send(t)
	if n := len(w.writesOf("ResolveThread")); n != 0 {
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
	w := newThreadsFixture(t)
	pv := w.approvedRespond(t, "")
	w.send(t)
	w.send(t)
	if _, err := w.s.Publish.ApproveReview(ctx, user, pv); err == nil {
		t.Error("the same screen was approved again")
	}
	w.send(t)
	if r, s := len(w.writesOf("AddThreadReply")), len(w.writesOf("ResolveThread")); r != 1 || s != 1 {
		t.Errorf("replies %d, resolves %d", r, s)
	}
}

// Pending mode: the reply goes onto the pending review, the resolve at once; again and with
// a lost answer, not twice.
func TestAttackThreadsPendingMode(t *testing.T) {
	t.Parallel()
	for _, cut := range []string{"", "AddPendingReview", "AddThreadReply", "ResolveThread"} {
		t.Run("cut "+cut, func(t *testing.T) {
			w := newThreadsFixture(t)
			w.approvedRespond(t, readmodel.SendPending)
			if cut != "" {
				w.fake.CutAfter(cut, 1)
			}
			for i := 0; i < 4; i++ {
				w.send(t)
			}
			replies := w.writesOf("AddThreadReply")
			if len(replies) != 1 || replies[0].Review == "" {
				t.Errorf("replies = %+v", replies)
			}
			if n := countWrites(w.pubFixture, "AddPendingReview"); n != 1 {
				t.Errorf("pending reviews made = %d", n)
			}
			if n := len(w.writesOf("ResolveThread")); n != 1 {
				t.Errorf("resolves = %d", n)
			}
			if len(w.pulls.ReviewWrites()) != 0 {
				t.Errorf("review writes: %s", reviewWrites(w.pulls.ReviewWrites()))
			}
		})
	}
}

// Only replies stacked on a pending review (nothing submitted, no line) do not make the head
// reviewed, as replies sent without a review do not (design-review.md 3.4).
func TestAttackThreadsPendingRepliesOnlyNotReviewed(t *testing.T) {
	t.Parallel()
	w := newThreadsFixture(t)
	w.approvedRespond(t, readmodel.SendPending)
	w.send(t)
	ov, err := w.s.Query.Overview(ctx, user, w.id)
	if err != nil {
		t.Fatal(err)
	}
	if ov.ReviewedOID == w.head {
		t.Error("replies on a pending review marked the head reviewed")
	}
}

// 返事あり counts only the viewer's threads that someone answered, in the overview and in the
// cross-repo view (the repository's row), and a held thread is left out of the cross count.
func TestAttackThreadsCrossCountsOnlyTheViewersAnswered(t *testing.T) {
	t.Parallel()
	w := newThreadsFixture(t)
	cs := w.openCross(t)
	if err := cs.Cross.Register(ctx, user, []app.RegisteredRepo{{Name: "repo", GitHub: "octo/hello"}}); err != nil {
		t.Fatal(err)
	}
	row := crossRow(t, cs, "hello")
	if row.TheirsAwaiting[2] != 1 || row.Theirs[2] == "" {
		t.Fatalf("row = awaiting %v theirs %v", row.TheirsAwaiting, row.Theirs)
	}
	// The viewer's own thread is answered by the viewer last: not awaiting anymore.
	w.pulls.EditReview(2, func(r *fakegithub.ReviewData) {
		th := &r.Threads[0]
		th.Comments = append(th.Comments, fakegithub.Comment{Author: "me", Association: "OWNER", Body: "了解",
			Commit: w.first, CreatedAt: time.Now().Add(time.Hour)})
	})
	time.Sleep(1100 * time.Millisecond)
	if _, err := w.s.Sync.SyncPR(ctx, user, w.id, app.SyncOptions{Force: true}); err != nil {
		t.Fatal(err)
	}
	if row = crossRow(t, cs, "hello"); len(row.TheirsAwaiting) != 0 {
		t.Errorf("after the viewer's own last word: %v", row.TheirsAwaiting)
	}
	// Held by the user: not counted either way.
	if _, err := w.rawDB(t).Exec(`UPDATE threads SET gh_awaiting = 1, hold = 'hold'`); err != nil {
		t.Fatal(err)
	}
	if row = crossRow(t, cs, "hello"); len(row.TheirsAwaiting) != 0 {
		t.Errorf("held threads counted: %v", row.TheirsAwaiting)
	}
	// Closed: its row is no longer theirs.
	if _, err := w.rawDB(t).Exec(`UPDATE threads SET hold = 'auto'; UPDATE changes SET state = 'closed'`); err != nil {
		t.Fatal(err)
	}
	if row = crossRow(t, cs, "hello"); len(row.TheirsAwaiting) != 0 || len(row.Theirs) != 0 {
		t.Errorf("closed change counted: %v %v", row.TheirsAwaiting, row.Theirs)
	}
}

// A comment with nothing at all is still refused; so is one with only unselected items.
func TestAttackThreadsNothingSelected(t *testing.T) {
	t.Parallel()
	w := newThreadsFixture(t)
	mine := w.thread(t, "PRRT_mine")
	if _, err := w.s.Review.SetResolveOnSend(ctx, user, mine.ID, true); err != nil {
		t.Fatal(err)
	}
	pv := w.prepareReview(t, w.id)
	for i := range pv.Resolves {
		pv.Resolves[i].Selected = false
	}
	if _, err := w.s.Publish.ApproveReview(ctx, user, pv); !errors.Is(err, outbox.ErrReviewEmpty) {
		t.Errorf("approve = %v", err)
	}
	if len(w.pulls.Writes()) != 0 {
		t.Error("something was written")
	}
}

// The agent can neither approve a resolve nor open the screen.
func TestAttackThreadsAgentCannotApprove(t *testing.T) {
	t.Parallel()
	w := newThreadsFixture(t)
	mine := w.thread(t, "PRRT_mine")
	if _, err := w.s.Review.SetResolveOnSend(ctx, agent, mine.ID, true); err == nil {
		t.Error("the agent chose a resolve")
	}
	if _, err := w.s.Review.SetResolveOnSend(ctx, user, mine.ID, true); err != nil {
		t.Fatal(err)
	}
	pv := w.prepareReview(t, w.id)
	if _, err := w.s.Publish.ApproveReview(ctx, agent, pv); err == nil {
		t.Error("the agent approved")
	}
}

// --- the diff since a thread -------------------------------------------------------------

// pathFixture is newThreadsFixture's shape with a thread on file p (made on the first head),
// then a push by the author that changes p and c.go; rename moves p to q in that push.
func pathFixture(t *testing.T, p, q string) (*theirsFixture, string, string) {
	t.Helper()
	w := newTheirs(t)
	put := func(name, text, msg string) {
		full := filepath.Join(w.other, name)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		gitRun(t, w.other, "add", "--", "./"+name)
		gitRun(t, w.other, "commit", "-q", "-m", msg)
	}
	push := func() string {
		gitRun(t, w.other, "push", "-q", "-f", w.bare, "HEAD:refs/pull/2/head")
		return gitRun(t, w.other, "rev-parse", "HEAD")
	}
	put(p, "one\ntwo\n", "Add p")
	first := push()
	w.answer(t, first)
	w.head = first
	c := w.start(t)
	at := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	w.pulls.EditReview(2, func(r *fakegithub.ReviewData) {
		r.Threads = append(r.Threads, fakegithub.Thread{ID: "PRRT_mine", Path: p, Line: 1, OriginalLine: 1, Comments: []fakegithub.Comment{
			{Author: "me", Association: "OWNER", Body: "x", Commit: first, CreatedAt: at},
			{Author: "octocat", Association: "CONTRIBUTOR", Body: "y", Commit: first, CreatedAt: at.Add(time.Hour)},
		}})
	})
	put("c.go", "other\n", "Add c")
	if q != "" {
		gitRun(t, w.other, "mv", "--", "./"+p, "./"+q)
		gitRun(t, w.other, "commit", "-q", "-m", "rename")
		put(q, "one\ntwo\nthree\n", "edit")
	} else {
		put(p, "one\ntwo\nthree\n", "edit")
	}
	w.head = push()
	w.answer(t, w.head)
	time.Sleep(1100 * time.Millisecond)
	if _, err := w.s.Sync.SyncPR(ctx, user, c.ID, app.SyncOptions{Force: true}); err != nil {
		t.Fatalf("sync: %v", err)
	}
	return w, c.ID, first
}

func (w *theirsFixture) sinceThread(t *testing.T, id string) (readmodel.Diff, error) {
	t.Helper()
	ths, err := w.s.Query.Threads(ctx, user, id, app.ThreadFilter{State: "all"})
	if err != nil {
		t.Fatal(err)
	}
	for _, th := range ths {
		if th.GitHub != nil && th.GitHub.Subject != string(review.SubjectConversation) {
			return w.s.Query.DiffRange(ctx, user, app.DiffInput{Change: id, Range: app.RangeThread, Thread: th.ID})
		}
	}
	t.Fatal("no GitHub thread")
	return readmodel.Diff{}, nil
}

// Paths that a pathspec would mangle (a space, a glob, a magic prefix, a leading dash, a
// non-ASCII name, quotes) are compared as strings: the thread's file and only it.
func TestAttackThreadsDiffSpecialPaths(t *testing.T) {
	t.Parallel()
	for i, p := range []string{"sp ace.go", "a*b.go", "-n.go", ":x.go", "日本語.go", "q\"uote.go", "dir/sub dir/x.go", "[a].go"} {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			w, id, first := pathFixture(t, p, "")
			d, err := w.sinceThread(t, id)
			if err != nil {
				t.Fatal(err)
			}
			if d.BaseOID != first || len(d.Files) != 1 || d.Files[0].Path != p {
				t.Fatalf("path %q: diff = base %s files %+v note %q", p, d.BaseOID, d.Files, d.Note)
			}
		})
	}
}

// The file was renamed by the author's push: the thread's old path still finds its diff.
func TestAttackThreadsDiffRenamedFile(t *testing.T) {
	t.Parallel()
	w, id, first := pathFixture(t, "old.go", "new.go")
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
	w, id, first := pathFixture(t, "p.go", "")
	gitRun(t, w.other, "reset", "-q", "--hard", "HEAD~1")
	if err := os.WriteFile(filepath.Join(w.other, "p.go"), []byte("rewritten\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitRun(t, w.other, "commit", "-q", "-am", "rewritten")
	gitRun(t, w.other, "push", "-q", "-f", w.bare, "HEAD:refs/pull/2/head")
	w.head = gitRun(t, w.other, "rev-parse", "HEAD")
	w.answer(t, w.head)
	if _, err := w.s.Sync.SyncPR(ctx, user, id, app.SyncOptions{Force: true}); err != nil {
		t.Fatal(err)
	}
	d, err := w.sinceThread(t, id)
	if err != nil {
		t.Fatal(err)
	}
	if d.HeadOID != w.head || d.BaseOID != first || len(d.Files) != 1 {
		t.Errorf("kept: diff = base %s head %s files %+v note %q", d.BaseOID, d.HeadOID, d.Files, d.Note)
	}
	for _, oid := range []string{strings.Repeat("a", 40), strings.ToUpper(first), "--output=/x", "", "HEAD", "main", strings.Repeat("a", 39)} {
		if _, err := w.rawDB(t).Exec(`UPDATE threads SET commit_oid = ? WHERE origin = 'github'`, oid); err != nil {
			t.Fatal(err)
		}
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
