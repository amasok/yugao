package app

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// The user's setting [review] approve_proposal (#303, openspec/changes/archive/2026-12-23-approve-proposal
// design.md 2・3 章) on the ports' fakes: when an agent's APPROVE is the first choice, and
// that one the user did not pick is sent only as it was shown.

// approveSetting is the setting as the tests turn it, and how often it was read.
type approveSetting struct {
	on      bool
	refused string
	reads   int
}

func (a *approveSetting) read() (bool, string) {
	a.reads++
	return a.on, a.refused
}

// proposedApprove is drafted with the setting on and an agent's APPROVE put.
func proposedApprove(t *testing.T) (*theirsFix, string, *approveSetting) {
	t.Helper()
	w, id, _ := drafted(t)
	set := &approveSetting{on: true}
	w.publish.WithApproveProposal(set.read)
	w.propose(t, id, ProposeReviewInput{Event: review.EventApprove, Reason: "直っている"})
	return w, id, set
}

func (w *theirsFix) nothingSent(t *testing.T) {
	t.Helper()
	w.send(t)
	if ws := w.hub.reviewWrites(); len(ws) != 0 {
		t.Errorf("GitHub got %+v", ws)
	}
}

func TestApproveProposalIsTheFirstChoice(t *testing.T) {
	t.Parallel()
	w, id, _ := proposedApprove(t)
	pv := w.prepareReview(t, id)
	if pv.Event != readmodel.ReviewApprove || !pv.FromProposal || pv.ApproveProposalRefused != "" {
		t.Fatalf("event %q, from proposal %v, refused %q", pv.Event, pv.FromProposal, pv.ApproveProposalRefused)
	}
	if ws := w.hub.reviewWrites(); len(ws) != 0 {
		t.Fatalf("sent before the approval: %+v", ws)
	}
	if _, err := w.publish.ApproveReview(context.Background(), pubUser, pv); err != nil {
		t.Fatal(err)
	}
	w.send(t)
	if ws := w.hub.reviewWrites(); len(ws) != 1 || ws[0].event != "APPROVE" {
		t.Errorf("writes = %+v", ws)
	}
}

// Off, or refused: Comment, with why only when there is a reason; and the setting is read
// only when an APPROVE could be used.
func TestApproveProposalOff(t *testing.T) {
	t.Parallel()
	w, id, set := proposedApprove(t)
	set.on = false
	if pv := w.prepareReview(t, id); pv.Event != readmodel.ReviewComment || pv.FromProposal || pv.ApproveProposalRefused != "" {
		t.Errorf("off: %q %v %q", pv.Event, pv.FromProposal, pv.ApproveProposalRefused)
	}
	set.refused = "わけ"
	pv := w.prepareReview(t, id)
	if pv.Event != readmodel.ReviewComment || pv.FromProposal || pv.ApproveProposalRefused != "わけ" {
		t.Errorf("refused: %q %v %q", pv.Event, pv.FromProposal, pv.ApproveProposalRefused)
	}
	if b, err := json.Marshal(pv); err != nil || strings.Contains(string(b), "わけ") {
		t.Errorf("why is in the JSON (%v): %s", err, b)
	}
	set.reads = 0
	for _, e := range []string{review.EventComment, review.EventRequestChanges} {
		w.propose(t, id, ProposeReviewInput{Event: e})
		if pv := w.prepareReview(t, id); pv.Event != e || pv.FromProposal || pv.ApproveProposalRefused != "" {
			t.Errorf("%s: %q %v %q", e, pv.Event, pv.FromProposal, pv.ApproveProposalRefused)
		}
	}
	if set.reads != 0 {
		t.Errorf("the setting was read %d times without an APPROVE", set.reads)
	}
}

// A proposal of an earlier head, and one a review was approved after, are not used.
func TestApproveProposalNotUsed(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	t.Run("old head", func(t *testing.T) {
		w, id, set := proposedApprove(t)
		w.push(addedFile("b.go", 1))
		if _, err := w.sync.SyncPR(ctx, pubUser, id, SyncOptions{}); err != nil {
			t.Fatal(err)
		}
		set.reads = 0
		if pv := w.prepareReview(t, id); pv.Event != readmodel.ReviewComment || pv.FromProposal || set.reads != 0 {
			t.Errorf("%q %v, %d reads", pv.Event, pv.FromProposal, set.reads)
		}
	})
	t.Run("sent after", func(t *testing.T) {
		w, id, _ := proposedApprove(t)
		if _, err := w.publish.ApproveReview(ctx, pubUser, w.prepareReview(t, id)); err != nil {
			t.Fatal(err)
		}
		w.send(t)
		if pv := w.prepareReview(t, id); pv.Event != readmodel.ReviewComment || pv.FromProposal {
			t.Errorf("%q %v", pv.Event, pv.FromProposal)
		}
	})
}

// Stacking on the pending review sends no kind: the proposal is not compared.
func TestApproveProposalPendingIsNotCompared(t *testing.T) {
	t.Parallel()
	w, id, set := proposedApprove(t)
	pv := w.prepareReview(t, id)
	pv.SendMode = readmodel.SendPending
	pv.Lines[0].Selected = true
	w.propose(t, id, ProposeReviewInput{Event: review.EventApprove, Reason: "別のわけ"})
	set.on = false
	if _, err := w.publish.ApproveReview(context.Background(), pubUser, pv); err != nil {
		t.Errorf("pending: %v", err)
	}
}

// After a send failed, a proposal put since is Used, but approving again starts from
// Comment, and a screen that says otherwise is refused.
func TestApproveProposalNotWhenApprovingAgain(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w, id, set := proposedApprove(t)
	if _, err := w.publish.ApproveReview(ctx, pubUser, w.prepareReview(t, id)); err != nil {
		t.Fatal(err)
	}
	if err := w.exec(t, `UPDATE outbox SET state = 'failed' WHERE change_id = ?`, id); err != nil {
		t.Fatal(err)
	}
	w.clock.add(time.Minute)
	w.propose(t, id, ProposeReviewInput{Event: review.EventApprove, Reason: "もう一度"})
	set.reads = 0
	pv, err := w.publish.PrepareReview(ctx, pubUser, id, true)
	if err != nil {
		t.Fatal(err)
	}
	if !pv.Proposal.Used() || pv.Event != readmodel.ReviewComment || pv.FromProposal || set.reads != 0 {
		t.Fatalf("again: used %v, %q %v, %d reads", pv.Proposal.Used(), pv.Event, pv.FromProposal, set.reads)
	}
	pv.Event, pv.FromProposal = readmodel.ReviewApprove, true
	if _, err := w.publish.ApproveReview(ctx, pubUser, pv); !errors.Is(err, ErrChanged) {
		t.Errorf("as proposed, again: %v", err)
	}
	pv.FromProposal = false // v
	if _, err := w.publish.ApproveReview(ctx, pubUser, pv); err != nil {
		t.Errorf("picked, again: %v", err)
	}
}

// changedSince are what a sandbox (or the user, for the setting) can do between the screen
// and the approval.
var changedSince = map[string]func(t *testing.T, w *theirsFix, id string, set *approveSetting){
	"reason": func(t *testing.T, w *theirsFix, id string, _ *approveSetting) {
		if err := w.exec(t, `UPDATE review_proposals SET reason = 'すり替え' WHERE change_id = ?`, id); err != nil {
			t.Fatal(err)
		}
	},
	"writer": func(t *testing.T, w *theirsFix, id string, _ *approveSetting) {
		if err := w.exec(t, `UPDATE review_proposals SET proposed_by = 'agent:mcp:other' WHERE change_id = ?`, id); err != nil {
			t.Fatal(err)
		}
	},
	"kind": func(t *testing.T, w *theirsFix, id string, _ *approveSetting) {
		w.propose(t, id, ProposeReviewInput{Event: review.EventRequestChanges, Reason: "直っている"})
	},
	"way": func(t *testing.T, w *theirsFix, id string, _ *approveSetting) {
		if err := w.exec(t, `UPDATE review_proposals SET send_mode = 'submit' WHERE change_id = ?`, id); err != nil {
			t.Fatal(err)
		}
	},
	"put again": func(t *testing.T, w *theirsFix, id string, _ *approveSetting) {
		w.clock.add(time.Second)
		w.propose(t, id, ProposeReviewInput{Event: review.EventApprove, Reason: "直っている"})
	},
	"taken away": func(t *testing.T, w *theirsFix, id string, _ *approveSetting) {
		if err := w.exec(t, `DELETE FROM review_proposals WHERE change_id = ?`, id); err != nil {
			t.Fatal(err)
		}
	},
	"setting off": func(_ *testing.T, _ *theirsFix, _ string, set *approveSetting) { set.on = false },
}

func TestAttackApproveProposalChangedSinceTheScreen(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for name, change := range changedSince {
		t.Run(name, func(t *testing.T) {
			w, id, set := proposedApprove(t)
			pv := w.prepareReview(t, id)
			if !pv.FromProposal {
				t.Fatal("not from the proposal")
			}
			// The browser's begin: what the challenge is made of. finish makes it again.
			if _, err := w.publish.ApprovalDigests(ctx, pubUser, pv); err != nil {
				t.Fatalf("digests: %v", err)
			}
			change(t, w, id, set)
			if _, err := w.publish.ApprovalDigests(ctx, pubUser, pv); !errors.Is(err, ErrChanged) {
				t.Errorf("digests after: %v", err)
			}
			if _, err := w.publish.ApproveReview(ctx, pubUser, pv); !errors.Is(err, ErrChanged) {
				t.Errorf("approve: %v", err)
			}
			w.nothingSent(t)
			// The same kind picked by the user (v) goes as before.
			picked, err := ApplyWebPicks(pv, WebPicks{Event: readmodel.ReviewApprove})
			if err != nil {
				t.Fatal(err)
			}
			p := picked.(readmodel.ReviewPreview)
			if p.FromProposal || !pv.FromProposal {
				t.Fatalf("after the pick: %v (the screen's own %v)", p.FromProposal, pv.FromProposal)
			}
			if _, err := w.publish.ApproveReview(ctx, pubUser, p); err != nil {
				t.Fatalf("picked: %v", err)
			}
			w.send(t)
			if ws := w.hub.reviewWrites(); len(ws) != 1 || ws[0].event != "APPROVE" {
				t.Errorf("picked: writes = %+v", ws)
			}
		})
	}
}

// Between the two y of a group, the proposal and the group's own row (its digest) are both
// rewritten from a sandbox: none of the group is approved.
func TestAttackApproveProposalGroupRewritten(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	cases := maps.Clone(changedSince)
	const control = "nothing" // approved
	cases[control] = func(*testing.T, *theirsFix, string, *approveSetting) {}
	for name, change := range cases {
		t.Run(name, func(t *testing.T) {
			w, id, _ := drafted(t)
			w.published(t)
			w.syncPR(t)
			w.sendFix.propose(t, pubAgent, ptr("new title"), nil)
			set := &approveSetting{on: true}
			w.publish.WithApproveProposal(set.read)
			w.propose(t, id, ProposeReviewInput{Event: review.EventApprove, Reason: "直っている"})
			out, err := w.review.WithGroups(w.groups()).GroupApprovals(ctx, pubAgent, GroupInput{Items: []review.GroupItemIn{
				{Change: w.change, Kind: readmodel.ScreenEdit}, {Change: id, Kind: readmodel.ScreenReview}}})
			if err != nil {
				t.Fatal(err)
			}
			rpv, epv := w.prepareReview(t, id), w.prepareEdit(t)
			if !rpv.FromProposal {
				t.Fatal("not from the proposal")
			}
			change(t, w, id, set)
			var digest string
			if err := (testStore{w.st}).View(ctx, func(tx ReadTx) error {
				c, err := tx.Change(review.ChangeID(id))
				if err != nil {
					return err
				}
				digest, err = GroupDigest(ctx, tx, w.hgit, c, readmodel.ScreenReview)
				return err
			}); err != nil {
				t.Fatal(err)
			}
			if err := w.exec(t, `UPDATE approval_group_items SET digest = ? WHERE change_id = ?`, digest, id); err != nil {
				t.Fatal(err)
			}
			if name == control {
				if _, err := w.publish.approveGroupPlain(ctx, pubUser, out.GroupID, 0, []readmodel.Screen{epv, rpv}); err != nil {
					t.Errorf("nothing changed: %v", err)
				}
				return
			}
			before := w.dumpDB(t)
			if _, err := w.publish.approveGroupPlain(ctx, pubUser, out.GroupID, 0, []readmodel.Screen{epv, rpv}); !errors.Is(err, ErrChanged) {
				t.Errorf("group: %v", err)
			}
			if after := w.dumpDB(t); after != before {
				t.Error("the refused group left rows")
			}
			w.nothingSent(t)
		})
	}
}

// approval show gives the kind the TUI's screen begins with, and nothing of the setting.
func TestApproveProposalInApprovalShow(t *testing.T) {
	t.Parallel()
	w, id, _ := proposedApprove(t)
	event := func(on func() bool) (string, string) {
		t.Helper()
		show := NewApprovalShow(approvalOpenerFix{w.sendFix}, w.hgit, w.clock, "/home/x", nil).WithApproveProposal(on)
		a, err := show.Show(context.Background(), id)
		if err != nil {
			t.Fatal(err)
		}
		if s := screenOf(a, readmodel.ScreenReview); s != nil {
			for _, x := range s.Sends {
				if x.Op == string(outbox.KindSubmitReview) {
					return x.Event, x.ProposedEvent
				}
			}
		}
		t.Fatalf("no submit_review: %+v", a.Screens)
		return "", ""
	}
	if e, p := event(func() bool { return true }); e != readmodel.ReviewApprove || p != readmodel.ReviewApprove {
		t.Errorf("on: %q, proposed %q", e, p)
	}
	if e, p := event(func() bool { return false }); e != readmodel.ReviewComment || p != readmodel.ReviewApprove {
		t.Errorf("off: %q, proposed %q", e, p)
	}
	if e, _ := event(nil); e != readmodel.ReviewComment {
		t.Errorf("no setting: %q", e)
	}
}
