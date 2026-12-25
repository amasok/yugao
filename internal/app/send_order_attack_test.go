package app

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/outbox"
)

// Attacks on the order of a send (send_order_test.go has the fixtures): rows written back,
// the user acting while it sends, and what the events tell.

// Every operation done and written back to pending in the store, one at a time: GitHub gets
// nothing again.
func TestSendDoneWrittenBackIsNotSentAgain(t *testing.T) {
	t.Parallel()
	for _, k := range inOneY {
		t.Run(string(k), func(t *testing.T) {
			t.Parallel()
			f := oneY(t)
			f.send(t)
			if got := f.stateOf(t, inOneY...); got != oneYDone {
				t.Fatalf("ops = %s", got)
			}
			pushes := f.remote.called("Push")
			f.exec(t, `UPDATE outbox SET state = 'pending' WHERE state = 'done' AND approval_kind <> 'publish_pr' AND kind = '`+string(k)+`'`)
			f.clock.add(outbox.ResendAfter)
			f.send(t)
			f.send(t)
			f.once(t)
			for _, w := range strings.Split(oneYWrites, ",") {
				if got := f.hub.wrote(w); got != 1 {
					t.Errorf("%s written %d times", w, got)
				}
			}
			if got := f.remote.called("Push"); got != pushes {
				t.Errorf("pushed %d more times", got-pushes)
			}
		})
	}
}

// The push told done in the store without having run: what goes by the pushed branch (the
// rewrite and the artifact of the same y) does not go.
func TestSendPushForgedDone(t *testing.T) {
	t.Parallel()
	f := oneY(t)
	f.exec(t, `UPDATE outbox SET state = 'done' WHERE kind = 'push_branch' AND state = 'pending'`)
	f.send(t)
	if got := f.stateOf(t, outbox.KindUpdatePR, outbox.KindPutArtifact); got != "held,held" {
		t.Errorf("edit, artifact = %s", got)
	}
	if n := f.hub.wrote("UpdatePullRequest") + f.hub.wrote("PutArtifact"); n != 0 {
		t.Errorf("written %d times, writes %s", n, f.wroteAll())
	}
}

// The user sends the failed reply again while the same send is still going: it is not written
// twice, and nothing behind it goes before it.
func TestSendRetriedWhileSending(t *testing.T) {
	t.Parallel()
	f := oneY(t)
	no := refused("locked")
	f.hub.fail("AddThreadReply", &no)
	retried := false
	f.remote.setOnViewer(func() {
		// Asked for the operations after the reply: by then it has failed.
		if retried || f.stateOf(t, outbox.KindReply) != "failed" {
			return
		}
		retried = true
		f.hub.fail("AddThreadReply", nil)
		if err := f.publish.Retry(context.Background(), pubUser, f.change); err != nil {
			t.Error(err)
		}
	})
	f.send(t)
	f.remote.setOnViewer(nil)
	if !retried {
		t.Fatal("never retried")
	}
	if got := f.stateOf(t, outbox.KindResolve); got == "done" && f.stateOf(t, outbox.KindReply) != "done" {
		t.Errorf("resolved before the reply: %s", f.stateOf(t, inOneY...))
	}
	f.clock.add(outbox.ResendAfter)
	f.send(t)
	if got := f.stateOf(t, inOneY...); got != oneYDone {
		t.Fatalf("ops = %s", got)
	}
	f.once(t)
}

// One push refused or held is told once an approval, however many of it are held behind, and
// sending again with nothing changed tells nothing more.
func TestSendHeldBehindToldOnce(t *testing.T) {
	t.Parallel()
	for name, report := range map[string]outbox.Report{
		"refused": refused("no"),
		"held":    {Outcome: outbox.Moved, Message: "moved"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := oneY(t)
			f.remote.on("Push", func(outbox.Op) (outbox.Report, bool) { return report, true })
			f.send(t)
			count := func() string {
				var out []string
				for _, a := range []string{"respond_pr", "edit_pr", "artifact_pr"} {
					out = append(out, fmt.Sprintf("%s=%d", a, f.countRows(t,
						`SELECT count(*) FROM events WHERE kind = 'approval_failed' AND approval = '`+a+`'`)))
				}
				return strings.Join(out, " ")
			}
			want := "respond_pr=1 edit_pr=1 artifact_pr=1"
			if got := count(); got != want {
				t.Fatalf("events %s", got)
			}
			f.send(t)
			f.send(t)
			if got := count(); got != want {
				t.Errorf("after sending again: %s", got)
			}
		})
	}
}

// Two writes of one send go unanswered: each is written once, what waits for them does not
// go, and the send ends.
func TestSendTwoUnsure(t *testing.T) {
	t.Parallel()
	f := oneY(t)
	f.hub.cutAfter("AddThreadReply", 1)
	f.hub.cutAfter("AddPRComment", 1)
	f.send(t)
	if got := f.stateOf(t, inOneY...); got != "done,done,pending,pending,pending,pending,done" {
		t.Fatalf("ops = %s", got)
	}
	f.clock.add(outbox.ResendAfter)
	f.send(t)
	if got := f.stateOf(t, inOneY...); got != oneYDone {
		t.Fatalf("ops = %s", got)
	}
	f.once(t)
}

// The git remote not reached keeps one change's push waiting, but not the operations of
// another change: they are tried in the same send.
func TestSendRemoteAwayKeepsNoOtherChange(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newSendFix(t)
	f.git.setBranch("feat/y", f.remote.branches["main"])
	f.git.commit("feat/y", "another")
	other, err := f.review.StartReview(ctx, pubAgent, StartInput{Head: "feat/y", Title: "別の変更", Body: "b"})
	if err != nil {
		t.Fatal(err)
	}
	f.approve(t)
	var create outbox.Op
	for _, o := range f.changeOps(t) {
		if o.Kind == outbox.KindCreatePR {
			create = o
		}
	}
	create.ID, create.ApprovalID, create.ChangeID, create.Seq, create.Marker = "op_other", "apv_other", string(other.ID), 1, ""
	f.putIn(t, create)
	f.remote.setBranchErr("main", fmt.Errorf("%w: x", outbox.ErrOffline))
	f.send(t)
	// Whatever becomes of it (it is not a real approval), it was looked at.
	if got := f.query1(t, `SELECT state FROM outbox WHERE id = 'op_other'`); got == "pending" {
		t.Errorf("the other change's operation was not tried")
	}
}
