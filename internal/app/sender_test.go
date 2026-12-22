package app

import (
	"context"
	"maps"
	"testing"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
)

// allKinds are every kind of operation outbox knows.
var allKinds = []outbox.Kind{outbox.KindPush, outbox.KindCreatePR, outbox.KindReply, outbox.KindComment, outbox.KindResolve,
	outbox.KindRequest, outbox.KindMerge, outbox.KindPendingReview, outbox.KindReviewBody, outbox.KindSubmitReview,
	outbox.KindReviewThread}

// The table sends exactly the pairs an approval may have (outbox.KindOf, the store's
// CHECK), each with a way through and a write.
func TestSenderTableIsKindOf(t *testing.T) {
	t.Parallel()
	for _, a := range []outbox.ApprovalKind{outbox.ApprovalPublish, outbox.ApprovalRespond, outbox.ApprovalMerge, outbox.ApprovalReview} {
		for _, k := range allKinds {
			h, ok := opHandlers[opKey{a, k}]
			if ok != outbox.KindOf(a, k) {
				t.Errorf("%s/%s: in the table %v, KindOf %v", a, k, ok, outbox.KindOf(a, k))
			}
			if ok && (h.send == nil || h.write == nil) {
				t.Errorf("%s/%s: send or write missing", a, k)
			}
			if h.collate != nil && (h.look == nil || !h.first) {
				t.Errorf("%s/%s: looked for by its marker without a look or its first send", a, k)
			}
			// The ways through that read GitHub first call look unchecked.
			if ok && a == outbox.ApprovalReview && h.look == nil {
				t.Errorf("%s/%s: no look", a, k)
			}
			if h.findMade != (a == outbox.ApprovalPublish && k == outbox.KindCreatePR) {
				t.Errorf("%s/%s: findMade %v", a, k, h.findMade)
			}
		}
	}
	if len(opHandlers) == 0 {
		t.Fatal("no table")
	}
	// GitHub's branch: the store takes the kind, and nothing sends it yet (#258, stage 5).
	if _, ok := opHandlers[opKey{outbox.ApprovalMerge, outbox.KindDeleteBranch}]; ok {
		t.Error("delete_branch is sent: put it in allKinds")
	}
}

// An operation of a kind the table does not have is refused before anything is looked
// for or sent: no write, no look, no viewer asked, and it is not begun.
func TestSenderRefusesWhatTheTableLacks(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		drop func(k opKey) bool
		want i18n.Text
	}{
		"kind":     {func(k opKey) bool { return k == opKey{outbox.ApprovalPublish, outbox.KindPush} }, tUnknownOp},
		"approval": {func(k opKey) bool { return k.approval == outbox.ApprovalPublish }, tUnknownApproval},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newPubFix(t)
			f.approve(t)
			s := f.publish.sender()
			s.handlers = maps.Clone(opHandlers)
			maps.DeleteFunc(s.handlers, func(k opKey, _ opHandler) bool { return tc.drop(k) })
			viewers := f.remote.called("Viewer")
			r, err := s.drain(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			if r.Sent != 0 || f.remote.writes() != 0 || f.remote.called("Find") != 0 || f.remote.called("Viewer") != viewers {
				t.Errorf("send = %+v, writes %d, finds %d, viewers %d -> %d", r, f.remote.writes(), f.remote.called("Find"),
					viewers, f.remote.called("Viewer"))
			}
			if f.remotePushed("feat/x") {
				t.Error("pushed")
			}
			var push outbox.Op
			for _, o := range f.allOps(t) {
				if o.Kind == outbox.KindPush {
					push = o
				}
			}
			want := tc.want.In(i18n.Default())
			if push.State == outbox.Done || push.State == outbox.Pending || push.Result.Message != want || push.Attempts != 0 {
				t.Errorf("push = %s %q attempts %d, want refused with %q, not begun", push.State, push.Result.Message, push.Attempts, want)
			}
		})
	}
}

// allOps are the change's operations as the store has them.
func (f *pubFix) allOps(t *testing.T) []outbox.Op {
	t.Helper()
	var ops []outbox.Op
	err := testStore{f.st}.View(context.Background(), func(tx ReadTx) error {
		s, err := readOps(tx, review.ChangeID(f.change))
		ops = s.all
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return ops
}
