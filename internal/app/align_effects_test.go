package app

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// What the screen align_base said aligning does here is what the approval does (Issue
// #400): the commit the diff starts from and the approvals thrown away are the screen's
// values, compared with those read again; one that differs is refused as changed, and
// nothing is written.

// pendingOps counts the operations of the change that still wait.
func (f *alignFix) pendingOps(t *testing.T) int {
	t.Helper()
	return f.countRows(t, `SELECT count(*) FROM outbox WHERE state = 'pending'`)
}

// parentOfHead is the commit before the head of the change's branch, above its merge-base.
func (f *alignFix) parentOfHead(t *testing.T) string {
	t.Helper()
	var parent string
	if err := (testStore{f.st}).View(context.Background(), func(tx ReadTx) error {
		c, err := tx.Change(review.ChangeID(f.id))
		if err != nil {
			return err
		}
		log, err := f.git.Log(context.Background(), c.BaseOID, c.HeadOID)
		if err != nil || len(log) < 2 {
			t.Fatalf("%d commits, %v", len(log), err)
		}
		for _, cm := range log {
			if cm.OID != c.HeadOID {
				parent = cm.OID
				break
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return parent
}

// The screen holds what it said: the diff's first commit once aligned, and the ids of the
// approvals thrown away, one for each kind shown.
func TestAlignBaseScreenHoldsItsEffects(t *testing.T) {
	t.Parallel()
	f := alignable(t)
	pv := f.prepare(t)
	if pv.BaseOID != f.git.oid("release") || len(pv.DroppedIDs) != 0 || len(pv.Dropped) != 0 {
		t.Fatalf("screen = %+v", pv)
	}
	f.approveRespondOnMain(t)
	pv = f.prepare(t)
	want := f.query1(t, `SELECT DISTINCT approval_id FROM outbox WHERE state = 'pending'`)
	if !slices.Equal(pv.DroppedIDs, []string{want}) || len(pv.Dropped) != 1 {
		t.Fatalf("dropped = %v (%v), want %s", pv.DroppedIDs, pv.Dropped, want)
	}
}

// An approval made after the screen opened is not thrown away unseen: the screen said
// nothing is thrown away.
func TestAlignBaseRefusesAnApprovalMadeSince(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := alignable(t)
	pv := f.prepare(t)
	if len(pv.Dropped) != 0 {
		t.Fatalf("screen = %+v", pv)
	}
	f.approveRespondOnMain(t)
	was, waits := f.stored(t), f.pendingOps(t)
	if _, err := f.wired(t).publish.ApproveAlignBase(ctx, pubUser, pv); !errors.Is(err, ErrChanged) {
		t.Fatalf("approve align = %v, want changed", err)
	}
	if got := f.stored(t); got != was {
		t.Errorf("wrote %q, was %q", got, was)
	}
	if got := f.pendingOps(t); got != waits {
		t.Errorf("%d operations wait, were %d: %s", got, waits, f.rows(t))
	}
	// The screen opened again names it, and is approved.
	pv = f.prepare(t)
	if !slices.Equal(pv.Dropped, []string{readmodel.ScreenRespond}) {
		t.Fatalf("screen = %+v", pv)
	}
	if _, err := f.publish.ApproveAlignBase(ctx, pubUser, pv); err != nil {
		t.Fatalf("approve align: %v", err)
	}
	f.allDiscardedForBaseAligned(t)
}

// The approvals named are others now (the same kinds, other ids), or gone: refused.
func TestAlignBaseRefusesOtherApprovalsThanShown(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := alignable(t)
	f.approveRespondOnMain(t)
	pv := f.prepare(t)
	if len(pv.DroppedIDs) != 1 {
		t.Fatalf("screen = %+v", pv)
	}
	was, waits := f.stored(t), f.pendingOps(t)
	other := pv
	other.DroppedIDs = []string{"ap_other"}
	none := pv
	none.DroppedIDs = nil
	twice := pv
	twice.DroppedIDs = []string{pv.DroppedIDs[0], pv.DroppedIDs[0]}
	for name, p := range map[string]readmodel.AlignBasePreview{"another id": other, "none": none, "one more": twice} {
		if _, err := f.wired(t).publish.ApproveAlignBase(ctx, pubUser, p); !errors.Is(err, ErrChanged) {
			t.Errorf("%s: %v, want changed", name, err)
		}
		if got := f.stored(t); got != was {
			t.Errorf("%s: wrote %q, was %q", name, got, was)
		}
		if got := f.pendingOps(t); got != waits {
			t.Errorf("%s: %d operations wait, were %d", name, got, waits)
		}
	}
	if _, err := f.wired(t).publish.ApproveAlignBase(ctx, pubUser, pv); err != nil {
		t.Fatalf("the screen as it was: %v", err)
	}
}

// The new base's branch moved since the screen, its name the same: the diff would start
// from another commit than the one the screen's sizes were of.
func TestAlignBaseRefusesAnotherDiffStart(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := alignable(t)
	pv := f.prepare(t)
	parent := f.parentOfHead(t)
	if pv.BaseOID == "" || pv.BaseOID == parent {
		t.Fatalf("screen = %+v", pv)
	}
	was := f.stored(t)
	f.git.setBranch("release", parent)
	if _, err := f.wired(t).publish.ApproveAlignBase(ctx, pubUser, pv); !errors.Is(err, ErrChanged) {
		t.Fatalf("approve align = %v, want changed", err)
	}
	// A screen of one's own pull request always says where the diff starts: one handed
	// back without it is not taken as a screen that did not know.
	blank := pv
	blank.BaseOID = ""
	if _, err := f.wired(t).publish.ApproveAlignBase(ctx, pubUser, blank); !errors.Is(err, ErrChanged) {
		t.Fatalf("approve align without the diff's start = %v, want changed", err)
	}
	if got := f.stored(t); got != was {
		t.Errorf("wrote %q, was %q", got, was)
	}
	pv = f.prepare(t)
	if pv.BaseOID != parent {
		t.Fatalf("screen = %+v, want the diff from %s", pv, parent)
	}
	if _, err := f.publish.ApproveAlignBase(ctx, pubUser, pv); err != nil {
		t.Fatalf("approve align: %v", err)
	}
}

// The same in the approval's own transaction: an approval made after the approval read
// the store is not thrown away.
func TestAlignBaseRefusesAnApprovalMadeLate(t *testing.T) {
	t.Parallel()
	f := alignable(t)
	pv := f.prepare(t)
	f.wired(t)
	f.clock.tick = 0
	st := &trialStore{Store: testStore{f.st}, change: review.ChangeID(f.id), late: true}
	f.sync.store = st
	try := func(rows movedRows) error {
		st.moved = rows
		return f.sync.approveAlign(context.Background(), pubUser, pv, pv.Fingerprint, f.signer.Revoke, nil)
	}
	if err := try(movedRows{}); !errors.Is(err, errTrial) {
		t.Fatalf("the screen itself is refused: %v", err)
	}
	late := movedRows{op: &outbox.Op{ID: "op_other", ApprovalID: "ap_other", ApprovalKind: outbox.ApprovalRespond, State: outbox.Pending}}
	if err := try(late); !errors.Is(err, ErrChanged) {
		t.Errorf("an approval made late: %v, want changed", err)
	}
}

// The browser's way goes through the same comparison: the challenge is not made of a
// screen whose approvals are not the store's, and a proof of the screen approves nothing
// once an approval was made since.
func TestAlignBaseInTheBrowserRefusesChangedEffects(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	t.Run("an approval made since", func(t *testing.T) {
		t.Parallel()
		f := alignable(t)
		pv, err := f.publish.PrepareAlignBase(ctx, actor.UserWeb, f.id)
		if err != nil {
			t.Fatalf("prepare align: %v", err)
		}
		item, err := f.publish.ApprovalDigests(ctx, actor.UserWeb, pv)
		if err != nil {
			t.Fatalf("digests: %v", err)
		}
		key := newSoftKey(t)
		f.approveRespondOnMain(t)
		f.wired(t)
		was, waits := f.stored(t), f.pendingOps(t)
		if _, err := f.publish.ApprovalDigests(ctx, actor.UserWeb, pv); !errors.Is(err, ErrChanged) {
			t.Errorf("a challenge of the screen now: %v, want changed", err)
		}
		if _, err := f.publish.ApproveVerified(ctx, actor.UserWeb, pv, key.proof(t, item)); !errors.Is(err, ErrChanged) {
			t.Fatalf("approve in the browser = %v, want changed", err)
		}
		if got := f.stored(t); got != was || !strings.HasPrefix(got, "main ") {
			t.Errorf("wrote %q, was %q", got, was)
		}
		if got := f.pendingOps(t); got != waits {
			t.Errorf("%d operations wait, were %d", got, waits)
		}
		if n := f.countRows(t, `SELECT count(*) FROM web_approvals`); n != 0 {
			t.Errorf("%d web approvals", n)
		}
	})
	t.Run("another diff start", func(t *testing.T) {
		t.Parallel()
		f := alignable(t)
		pv, err := f.publish.PrepareAlignBase(ctx, actor.UserWeb, f.id)
		if err != nil {
			t.Fatalf("prepare align: %v", err)
		}
		item, err := f.publish.ApprovalDigests(ctx, actor.UserWeb, pv)
		if err != nil {
			t.Fatalf("digests: %v", err)
		}
		key := newSoftKey(t)
		was := f.stored(t)
		f.git.setBranch("release", f.parentOfHead(t))
		if _, err := f.publish.ApproveVerified(ctx, actor.UserWeb, pv, key.proof(t, item)); !errors.Is(err, ErrChanged) {
			t.Fatalf("approve in the browser = %v, want changed", err)
		}
		if got := f.stored(t); got != was {
			t.Errorf("wrote %q, was %q", got, was)
		}
		if n := f.countRows(t, `SELECT count(*) FROM web_approvals`); n != 0 {
			t.Errorf("%d web approvals", n)
		}
	})
}
