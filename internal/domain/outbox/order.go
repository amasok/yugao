package outbox

import (
	"cmp"
	"strings"
	"time"
)

// The order a change's approved operations are sent in, and what each waits for
// (openspec/changes/archive/2026-12-26-send-all design-approve.md 4.1). The order inside an approval is its
// operations' (Seq); this file adds the order among the approvals of a change, and lets the
// replies of an approval to respond, and the approvals, go on without each other. What an
// operation waits for follows from the kinds, the thread and the seq: the store has no column
// for it (internal/store has the same rule in SQL: opWaits in readonly_approval.go).

// inOrder reports whether the operations of approvals of kind a go by this order. The others
// (a merge and the deletions after it, the pull requests of a stack) go as they always did:
// by seq in their approval, the approvals by when they were made.
func inOrder(a ApprovalKind) bool {
	switch a {
	case ApprovalPublish, "", ApprovalRespond, ApprovalReview, ApprovalEdit, ApprovalArtifact:
		return true
	}
	return false
}

// orderOf is where kind k goes among the operations of a change (design-approve.md 4.1).
func orderOf(k Kind) int {
	switch k {
	case KindPush:
		return 1
	case KindCreatePR:
		return 2
	case KindUpdatePR:
		return 3
	case KindResolve:
		return 5
	case KindRequest:
		return 6
	case KindPutArtifact:
		return 7
	}
	return 4 // the replies, the comment, the pending review and the review
}

// answers reports whether k says something in a thread (or the conversation): what a resolve
// of the same thread and a review request wait for in an approval to respond.
func answers(k Kind) bool { return k == KindReply || k == KindComment || k == KindReviewBody }

// InOrder is inOrder.
func InOrder(a ApprovalKind) bool { return inOrder(a) }

// WaitsFor reports whether o is sent only after x is done (both of one change). Every wait
// inside an approval is for a lower seq, and one across approvals is for a push, which waits
// for nothing: no two wait for each other, whatever the rows say.
func WaitsFor(o, x Op) bool { return waitsFor(&o, &x) }

func waitsFor(o, x *Op) bool {
	ordered := inOrder(o.ApprovalKind)
	switch {
	case o.ID == x.ID, ordered && o.Kind == KindPush:
		return false
	case o.ApprovalID != x.ApprovalID:
		// The push of the same y: the approvals it made have one time.
		return ordered && inOrder(x.ApprovalKind) && x.Kind == KindPush && o.ChangeID == x.ChangeID && o.ApprovedAt.Equal(x.ApprovedAt)
	case x.Seq >= o.Seq:
		return false
	case o.ApprovalKind != ApprovalRespond, x.Kind == KindPush:
		return true
	}
	switch o.Kind {
	case KindReply, KindReviewBody:
		return x.Kind == KindPendingReview
	case KindResolve:
		return answers(x.Kind) && x.Target == o.Target
	case KindRequest:
		return answers(x.Kind)
	}
	return false
}

// Blocked is a pending operation that cannot go: By, which it waits for, is held, failed or
// thrown away (or is Blocked itself). It is to be held.
type Blocked struct{ Op, By Op }

// NextOf is the operation to send now among ops, the operations of one change (those done and
// discarded too, for what waits for them), or nil. skip are the ids of those tried already in
// this send: neither one of them nor one that waits for one is chosen, so that none is tried
// over and over. blocked are the pending ones what they wait for will never let go
// (approvals in the order only: the others are left pending behind a failed one).
func NextOf(ops []Op, skip map[string]bool) (next *Op, blocked []Blocked) {
	approval := map[string][]*Op{}
	var pushes []*Op
	for i := range ops {
		o := &ops[i]
		approval[o.ApprovalID] = append(approval[o.ApprovalID], o)
		if o.Kind == KindPush {
			pushes = append(pushes, o)
		}
	}
	// by has, of each pending operation looked at, what blocks it (nil: nothing does).
	by := map[string]*Op{}
	var look func(o *Op) (blockedBy *Op, waits bool)
	look = func(o *Op) (blockedBy *Op, waits bool) {
		ordered := inOrder(o.ApprovalKind)
		see := func(x *Op) {
			if blockedBy != nil || !waitsFor(o, x) {
				return
			}
			if !ordered {
				// The deletion of a layer's branch held or failed does not keep the other
				// layers' from being sent: nothing of them waits for it (openspec/changes/
				// archive/2026-12-25-stacked-prs design-github.md 3.5).
				stuck := x.Kind == KindDeleteBranch && (x.State == Held || x.State == Failed)
				waits = waits || !x.State.Finished() && !stuck
				return
			}
			switch x.State {
			case Done:
				return
			case Held, Failed, Discarded:
				blockedBy = x
			case Pending:
				b, seen := by[x.ID]
				if !seen {
					b, _ = look(x)
				}
				if b != nil {
					blockedBy = x
				}
			}
			waits = true
		}
		// The push first: it is what the one held is told of.
		for _, x := range pushes {
			see(x)
		}
		for _, x := range approval[o.ApprovalID] {
			see(x)
		}
		by[o.ID] = blockedBy
		return blockedBy, waits
	}
	var best, other *Op // the first of the order, and of the approvals that go as they did
	for i := range ops {
		o := &ops[i]
		if o.State != Pending {
			continue
		}
		b, waits := look(o)
		switch {
		case b != nil:
			blocked = append(blocked, Blocked{Op: *o, By: *b})
		case waits || skip[o.ID]:
		case !inOrder(o.ApprovalKind):
			if other == nil || cmp.Or(byApproval(o, other), cmp.Compare(o.Seq, other.Seq)) < 0 {
				other = o
			}
		case best == nil || cmp.Or(cmp.Compare(orderOf(o.Kind), orderOf(best.Kind)), byApproval(o, best), cmp.Compare(o.Seq, best.Seq)) < 0:
			best = o
		}
	}
	if best == nil || other != nil && byApproval(other, best) < 0 {
		return other, blocked
	}
	return best, blocked
}

// byApproval compares the approvals of a and b by when they were made.
func byApproval(a, b *Op) int {
	return cmp.Or(a.CreatedAt.Compare(b.CreatedAt), strings.Compare(a.ApprovalID, b.ApprovalID))
}

// NeedsPush reports whether o is a push or the making of a pull request, or waits for a push
// among ops (done or not): what a git remote not reached leaves waiting.
func NeedsPush(o Op, ops []Op) bool {
	if o.Kind == KindPush || o.Kind == KindCreatePR {
		return true
	}
	for i := range ops {
		if ops[i].Kind == KindPush && waitsFor(&o, &ops[i]) {
			return true
		}
	}
	return false
}

// Release puts back to pending the held operations of ops (one change's) that wait for one
// pending now: they were held behind it (Blocked) and never sent, and it is sent again
// (Op.Retry). It changes ops, and gives those changed. What each sends is checked again
// before its send, as always.
func Release(ops []Op, now time.Time) []Op {
	var out []Op
	for again := true; again; {
		again = false
		for i := range ops {
			o := &ops[i]
			if o.State != Held || !inOrder(o.ApprovalKind) {
				continue
			}
			behind, stuck := false, false
			for j := range ops {
				if x := &ops[j]; waitsFor(o, x) {
					behind = behind || x.State == Pending
					stuck = stuck || x.State == Failed || x.State == Discarded || x.State == Held
				}
			}
			if behind && !stuck {
				o.State, o.Result.Message = Pending, ""
				o.touch(now)
				out = append(out, *o)
				again = true
			}
		}
	}
	return out
}
