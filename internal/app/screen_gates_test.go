package app

import (
	"context"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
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
	now := pv
	now.Owner, now.Name = strings.ToUpper(pv.Owner), strings.ToUpper(pv.Name)
	a.takes(t, "the repository in capitals", pv, now)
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
	pv := f.prepareMerge(t)
	a.refuses(t, pv, []movedCase{
		opNow("one being sent", outbox.ApprovalMerge, outbox.Sending, nil),
		opNow("another kind's held", outbox.ApprovalRespond, outbox.Held, nil),
	})
	now := pv
	now.Owner, now.Name, now.BaseRepo = strings.ToUpper(pv.Owner), strings.ToUpper(pv.Name), termsafe.Text(strings.ToUpper(pv.BaseRepo.String()))
	a.takes(t, "the repository in capitals", pv, now)
}

func TestScreenGatesEdit(t *testing.T) {
	t.Parallel()
	f := editable(t)
	f.propose(t, pubAgent, ptr("new title"), ptr("new body"))
	a := tryOn(f.pubFix, f.publish, f.change, approver((*Publish).ApproveEdit))
	pv := f.prepareEdit(t)
	state := func(s string) movedRows {
		return movedRows{snap: func(snap *review.PRSnapshot) { snap.State = s }}
	}
	a.refuses(t, pv, []movedCase{
		opNow("one to be sent", outbox.ApprovalEdit, outbox.Pending, review.ErrEditSending),
		opNow("another kind's held", outbox.ApprovalRespond, outbox.Held, whyEditOthers),
		{"the pull request closed", state(review.PRClosed), ErrPRNotOpen},
		{"the pull request merged", state(review.PRMerged), ErrPRNotOpen},
	})
	now := pv
	now.Owner, now.Name = strings.ToUpper(pv.Owner), strings.ToUpper(pv.Name)
	a.takes(t, "the repository in capitals", pv, now)
	// A rewrite held does not stop the new one, said to be again or not (what is checked
	// alone: the one held here is in no store to be discarded).
	again := pv
	again.Reapprove = true
	was := a.try(t, pv).fingerprint
	for _, st := range []outbox.State{outbox.Held, outbox.Failed} {
		a.st.moved = opNow("", outbox.ApprovalEdit, st, nil).rows
		for _, pv := range []readmodel.EditPreview{pv, again} {
			if item, err := a.digest(context.Background(), pv); err != nil || item.Fingerprint != was {
				t.Errorf("a rewrite %s, again %v: %q, %v", st, pv.Reapprove, item.Fingerprint, err)
			}
		}
	}
}

func TestScreenGatesReview(t *testing.T) {
	t.Parallel()
	w, pv := reviewScreen(t)
	a := tryOn(w.pubFix, w.publish, w.id, approver((*Publish).ApproveReview))
	a.refuses(t, pv, []movedCase{opNow("one held", outbox.ApprovalReview, outbox.Held, ErrUnfinished)})
	now := pv
	now.Owner, now.Name = strings.ToUpper(pv.Owner), strings.ToUpper(pv.Name)
	a.takes(t, "the repository in capitals", pv, now)
	again := pv
	again.Reapprove = true
	a.refuses(t, again, []movedCase{opNow("again, one being sent", outbox.ApprovalReview, outbox.Sending, ErrUnfinished)})
}
