package app

import (
	"time"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// The store's stage of the confirmation screens (openspec/changes/archive/2026-12-14-approval-list design.md
// 4.2): what approval show and the list of approvals both judge before git is read, as
// pure functions of the values read. They return sentinel errors only.

// prSeen is a change's pull request as the last sync wrote it, as far as the gates look
// (the tasks' prState: that name is taken in this package).
type prSeen struct {
	synced   bool // false before the first sync
	state    string
	headOID  string
	syncedAt time.Time
}

// prSeenOf is the gates' view of snapshot snap (ok false before the first sync).
func prSeenOf(snap review.PRSnapshot, ok bool) prSeen {
	if !ok {
		return prSeen{}
	}
	return prSeen{synced: true, state: snap.State, headOID: snap.HeadOID, syncedAt: snap.SyncedAt}
}

// againOf reports whether the screen of approval kind opens to approve again: the latest
// approval it would discard has a held or a failed operation. A rewrite's screen
// (edit_pr) looks at the rewrites only, the others at every other approval: approving one
// never discards a held rewrite (canRespond refuses while one is there,
// openspec/changes/pr-edit design.md 4.5).
func againOf(s opsState, kind outbox.ApprovalKind) bool {
	edit := kind == outbox.ApprovalEdit
	if len(s.all) == 0 {
		// The list of approvals counts the latest approval's states only, without the
		// operations (candidateOps): as it is, until it counts them by kind (tasks c.3).
		for _, o := range s.latest {
			if o.State == outbox.Held || o.State == outbox.Failed {
				return true
			}
		}
		return false
	}
	var latest string
	for _, o := range s.all {
		if (o.ApprovalKind == outbox.ApprovalEdit) == edit {
			latest = o.ApprovalID
		}
	}
	if latest == "" {
		return false
	}
	for _, o := range s.byApprov[latest] {
		if o.State == outbox.Held || o.State == outbox.Failed {
			return true
		}
	}
	return false
}

// prOpen is nil when the pull request was synced and is open.
func prOpen(pr prSeen) error {
	if !pr.synced {
		return errNotRead
	}
	if pr.state != review.PROpen {
		return ErrPRNotOpen
	}
	return nil
}

// respondGate is the store's stage of the screen to respond.
func respondGate(c review.Change, s opsState, again bool, pr prSeen) error {
	if err := canRespond(c, s, again); err != nil {
		return err
	}
	return prOpen(pr)
}

// mergeGate is the store's stage of the screen to merge.
func mergeGate(c review.Change, pr prSeen) error {
	if err := canMergeChange(c); err != nil {
		return err
	}
	return prOpen(pr)
}

// reviewGate is the store's stage of the screen to send the review of another person's
// pull request: its head must still be the one synced.
func reviewGate(c review.Change, s opsState, again bool, pr prSeen) error {
	if err := canReview(c, s, again); err != nil {
		return err
	}
	if err := prOpen(pr); err != nil {
		return err
	}
	if pr.headOID != c.HeadOID {
		return ErrTheirsPushed
	}
	return nil
}

// gate is one screen of a change as the store judges it: err is why it does not open
// (nil when it may), asOf when the pull request it is judged on was synced (zero for
// publish_pr).
type gate struct {
	kind string
	err  error
	asOf time.Time
}

// gatesOf are the screens the TUI may open on change c, as approval show's screens
// chooses them, each judged on the store alone.
func gatesOf(c review.Change, s opsState, pr prSeen) []gate {
	// The screens below are all of approvals other than a rewrite's: the same again.
	again := againOf(s, outbox.ApprovalRespond)
	var asOf time.Time
	if pr.synced {
		asOf = pr.syncedAt
	}
	switch {
	case c.State == review.StateClosed:
		return nil
	case c.IsTheirs():
		return []gate{{kind: readmodel.ScreenReview, err: reviewGate(c, s, again, pr), asOf: asOf}}
	case c.State == review.StateOpen:
		return []gate{{kind: readmodel.ScreenPublish, err: canApprove(c, s, again)}}
	}
	return []gate{
		{kind: readmodel.ScreenRespond, err: respondGate(c, s, again, pr), asOf: asOf},
		{kind: readmodel.ScreenMerge, err: mergeGate(c, pr), asOf: asOf},
	}
}
