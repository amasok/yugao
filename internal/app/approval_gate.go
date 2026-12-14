package app

import (
	"slices"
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
// openspec/changes/archive/2026-12-15-pr-edit design.md 4.5).
func againOf(s opsState, kind outbox.ApprovalKind) bool {
	edit := kind == outbox.ApprovalEdit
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

// mergeListGate is mergeGate with the operations the list can tell apart: one blocking, or
// a rewrite unfinished, keeps the screen to merge closed as the local stage does
// (mergeOps). The others' kinds are not told apart in the list's counts, so a merge held
// again is not judged here.
func mergeListGate(c review.Change, s opsState, pr prSeen) error {
	if err := mergeGate(c, pr); err != nil {
		return err
	}
	if s.blocking || slices.ContainsFunc(s.all, func(o outbox.Op) bool {
		return o.ApprovalKind == outbox.ApprovalEdit && o.State.Unfinished()
	}) {
		return mergeBlocked([]error{whyUnfinished})
	}
	return nil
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

// editSeen is a change's proposal of rewriting its pull request as the gates look at it
// (openspec/changes/archive/2026-12-15-pr-edit design-ui.md 3・4 章): whether there is one, whether a field it
// changes moved on the store's copy since (design.md 4.2 の 1), and whether it changes a
// body whose copy was cut (4.2 の 3).
type editSeen struct {
	has                   bool
	staleTitle, staleBody bool
	bodyCut               bool
}

// editSeenOf is proposal e (nil: none) on the copy snap (ok false before the first sync):
// a field changed on a copy whose text was not read counts as moved.
func editSeenOf(e *review.PREdit, snap review.PRSnapshot, ok bool) editSeen {
	if e == nil {
		return editSeen{}
	}
	read := ok && snap.TextRead
	title, body := e.Stale(snap)
	return editSeen{has: true, staleTitle: title || e.Title != nil && !read, staleBody: body || e.Body != nil && !read,
		bodyCut: e.Body != nil && snap.BodyCut}
}

// editShown reports whether the screen of a rewrite is listed: there is a proposal, or a
// rewrite is held or failed (approval show and the list, design-ui.md 3 章).
func editShown(es editSeen, s opsState) bool {
	again, _, _ := editOps(s)
	return es.has || again
}

// editStoreGate is the store's stage of the screen of a rewrite (design.md 4.2 の 1・3〜6 on
// the store's copy): every reason it does not open, as PrepareEdit gives them.
func editStoreGate(c review.Change, s opsState, pr prSeen, es editSeen) error {
	if err := c.CheckEditable(); err != nil {
		return err
	}
	if err := prOpen(pr); err != nil {
		return err
	}
	var why []error
	if es.staleTitle {
		why = append(why, whyEditMovedTitle)
	}
	if es.staleBody {
		why = append(why, whyEditMovedBody)
	}
	if es.bodyCut {
		why = append(why, whyEditTooLong)
	}
	_, others, sending := editOps(s)
	if others {
		why = append(why, whyEditOthers)
	}
	if sending {
		why = append(why, review.ErrEditSending)
	}
	if len(why) > 0 {
		return editBlocked(why)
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
// chooses them, each judged on the store alone; es is the change's proposal of rewriting
// its pull request.
func gatesOf(c review.Change, s opsState, pr prSeen, es editSeen) []gate {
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
	out := []gate{
		{kind: readmodel.ScreenRespond, err: respondGate(c, s, again, pr), asOf: asOf},
		{kind: readmodel.ScreenMerge, err: mergeListGate(c, s, pr), asOf: asOf},
	}
	if editShown(es, s) {
		out = append(out, gate{kind: readmodel.ScreenEdit, err: editStoreGate(c, s, pr, es), asOf: asOf})
	}
	return out
}
