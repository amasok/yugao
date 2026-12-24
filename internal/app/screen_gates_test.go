package app

import (
	"testing"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
)

// What stops the approval of a screen that shows what is there: an operation of the change
// not finished, put since the screen was made, and what only this process remembers.

// opNow is the change with an operation of another approval of kind, in state.
func opNow(name string, kind outbox.ApprovalKind, state outbox.State, want error) movedCase {
	return movedCase{name, movedRows{op: &outbox.Op{ID: "op_other", ApprovalID: "ap_other", ApprovalKind: kind, State: state}}, want}
}

func TestScreenGatesPublish(t *testing.T) {
	t.Parallel()
	f := newPubFix(t)
	f.git.taskFile, f.git.taskErr = outbox.TaskFile{Data: []byte(`{"task":"12345"}`), Where: ".asana.json"}, nil
	pv := f.prepare(t)
	a := tryOn(f, f.publish, f.change, approver(approvePublish))
	a.refuses(t, pv, []movedCase{
		opNow("one held", outbox.ApprovalPublish, outbox.Held, ErrUnfinished),
		opNow("one being sent", outbox.ApprovalPublish, outbox.Sending, ErrUnfinished),
		{"a link proposed", movedRows{newLink: &review.LinkProposal{ChangeID: review.ChangeID(f.change)}}, review.ErrLinkAwaiting},
	})
	again := pv
	again.Reapprove = true
	a.refuses(t, again, []movedCase{
		opNow("again, one being sent", outbox.ApprovalPublish, outbox.Sending, ErrUnfinished),
		opNow("again, one to be sent", outbox.ApprovalPublish, outbox.Pending, ErrUnfinished),
	})
	// A link as good as the one shown, but not the one .asana.json gives.
	other := pv
	other.TaskLink = outbox.TaskURL("67890")
	if !outbox.ValidTaskLink(pv.TaskLink) || !outbox.ValidTaskLink(other.TaskLink) {
		t.Fatalf("not links: %q, %q", pv.TaskLink, other.TaskLink)
	}
	a.refusesNow(t, other, ErrChanged)
}

func TestScreenGatesRespond(t *testing.T) {
	t.Parallel()
	f, pv := respondScreen(t)
	a := tryOn(f.pubFix, f.publish, f.change, approver((*Publish).ApproveRespond))
	a.refuses(t, pv, []movedCase{
		opNow("one held", outbox.ApprovalRespond, outbox.Held, ErrUnfinished),
		opNow("a rewrite held", outbox.ApprovalEdit, outbox.Held, ErrEditUnfinished),
		opNow("a rewrite being sent", outbox.ApprovalEdit, outbox.Sending, ErrUnfinished),
	})
	again := pv
	again.Reapprove = true
	a.refuses(t, again, []movedCase{
		opNow("again, one being sent", outbox.ApprovalRespond, outbox.Sending, ErrUnfinished),
		opNow("again, a rewrite held", outbox.ApprovalEdit, outbox.Held, ErrEditUnfinished),
		opNow("again, a rewrite being sent", outbox.ApprovalEdit, outbox.Sending, ErrUnfinished),
	})
	// Whose a thread to resolve is, is what this process read of GitHub: not what the screen
	// handed back says (Mine), nor the store.
	f.publish.mineMu.Lock()
	delete(f.publish.mine[f.change], pv.Resolves[0].NodeID)
	f.publish.mineMu.Unlock()
	a.refusesNow(t, pv, ErrChanged)
}

func TestScreenGatesMerge(t *testing.T) {
	t.Parallel()
	f := mergeable(t)
	a := tryOn(f.pubFix, f.publish, f.change, approver((*Publish).ApproveMerge))
	a.refuses(t, f.prepareMerge(t), []movedCase{
		opNow("one being sent", outbox.ApprovalMerge, outbox.Sending, nil),
		opNow("another kind's held", outbox.ApprovalRespond, outbox.Held, nil),
	})
}

func TestScreenGatesEdit(t *testing.T) {
	t.Parallel()
	f := editable(t)
	f.propose(t, pubAgent, ptr("new title"), ptr("new body"))
	a := tryOn(f.pubFix, f.publish, f.change, approver((*Publish).ApproveEdit))
	a.refuses(t, f.prepareEdit(t), []movedCase{
		opNow("one to be sent", outbox.ApprovalEdit, outbox.Pending, review.ErrEditSending),
		opNow("another kind's held", outbox.ApprovalRespond, outbox.Held, whyEditOthers),
	})
}

func TestScreenGatesReview(t *testing.T) {
	t.Parallel()
	w, pv := reviewScreen(t)
	a := tryOn(w.pubFix, w.publish, w.id, approver((*Publish).ApproveReview))
	a.refuses(t, pv, []movedCase{opNow("one held", outbox.ApprovalReview, outbox.Held, ErrUnfinished)})
	again := pv
	again.Reapprove = true
	a.refuses(t, again, []movedCase{opNow("again, one being sent", outbox.ApprovalReview, outbox.Sending, ErrUnfinished)})
}
