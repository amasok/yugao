package app

import (
	"context"
	"errors"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// The state of an item of an agent's group of approvals (#213, openspec/changes/
// approval-groups design-approve.md 1 章), judged on the store: whether its change is
// live, whether the change's head is still the one the group was made on (the contents'
// digest is compared from stage 1b), whether its screen opens as the store tells
// (gatesOf), and the operations of the approval it was approved by.

// groupItemSeen is what an item's state is judged on.
type groupItemSeen struct {
	excluded, approved bool
	linkKind           bool // of kind link_pr: approved, nothing is left to send
	// The operations of the approval it was approved by, counted.
	ops, done, held, failed, discarded int64
	live                               bool // its change is open or published
	headSame                           bool // the change's head is the one the group was made on
	// judged: whether the screens of the change were judged (gates); screen whether one of
	// the item's kind is among them, and why it does not open (nil when it does).
	judged, screen bool
	why            error
}

// groupItemState is the state of an item seen as s.
func groupItemState(s groupItemSeen) review.GroupItemState {
	switch {
	case s.excluded:
		return review.GroupExcluded
	case s.approved && s.linkKind:
		return review.GroupSent
	case s.approved:
		onTheWay := s.ops - s.done - s.held - s.failed - s.discarded
		switch {
		case s.ops == 0:
			return review.GroupGone
		case s.held > 0:
			return review.GroupHeld
		case s.failed > 0:
			return review.GroupFailed
		case onTheWay > 0:
			return review.GroupSending
		case s.discarded > 0:
			return review.GroupGone
		}
		return review.GroupSent
	case !s.live, s.judged && !s.screen:
		return review.GroupGone
	case !s.headSame:
		return review.GroupChanged
	case s.why != nil:
		return review.GroupBlocked
	}
	return review.GroupWaiting
}

// liveChange reports whether a change of state and role may have screens: one's own open
// or published, another person's open.
func liveChange(state, role string) bool {
	switch review.Role(role) {
	case review.RoleMine:
		return state == string(review.StateOpen) || state == string(review.StatePublished)
	case review.RoleTheirs:
		return state == string(review.StateOpen)
	}
	return false
}

// seenGate is gates gs's judgment of a screen of kind (judged false when gs was not read).
func (s *groupItemSeen) seenGate(gs []gate, judged bool, kind string) {
	s.judged = judged
	for _, g := range gs {
		if g.kind == kind {
			s.screen, s.why = true, g.err
			return
		}
	}
}

// countOps counts ops into s.
func (s *groupItemSeen) countOps(ops []outbox.Op) {
	for _, o := range ops {
		s.ops++
		switch o.State {
		case outbox.Done:
			s.done++
		case outbox.Held:
			s.held++
		case outbox.Failed:
			s.failed++
		case outbox.Discarded:
			s.discarded++
		}
	}
}

// storeGates are the screens of change c as the store judges them (approval list's
// gatesOf), read in tx; metaRepo is repo_meta's owner/name ("" before it is known).
func storeGates(tx ReadTx, c review.Change, metaRepo string) ([]gate, error) {
	s, err := readOps(tx, c.ID)
	if err != nil {
		return nil, err
	}
	snap, pr, err := storedPR(tx, c)
	if err != nil {
		return nil, err
	}
	var es editSeen
	if e, ok, err := tx.PREdit(c.ID); err != nil {
		return nil, err
	} else if ok {
		es = editSeenOf(&e, snap, pr.synced)
	}
	p, ok, err := tx.LinkProposal(c.ID)
	if err != nil {
		return nil, err
	}
	return gatesOf(c, s, pr, es, linkSeenOf(c, p, ok, metaRepo)), nil
}

// screenGroups puts in each of screens of change c the group it waits in (design-ui.md
// 4.2): of the groups not discarded, the newest with an item of the screen's kind that is
// neither excluded nor approved. The screen's own item is judged on c and whether the
// screen opens; the other items on the store's gates; each on its contents' digest
// (design-approve.md 1 章, read with git). metaRepo is repo_meta's owner/name.
func screenGroups(ctx context.Context, tx ReadTx, git GroupGit, c review.Change, metaRepo string,
	screens []readmodel.ApprovalScreenIn) error {
	same := digestSame(ctx, tx, git)
	live, err := tx.LiveGroupItemsFor(c.ID)
	if err != nil || len(live) == 0 {
		return err
	}
	others := map[review.ChangeID]otherSeen{}
	for i := range screens {
		in := &screens[i]
		// The newest group of the screen that is one (a row in another writer's name is
		// none, and does not hide an agent's group behind it).
		var mine review.GroupItem
		var g review.Group
		found := false
		for _, it := range live {
			if it.Kind != in.Kind {
				continue
			}
			gr, ok, err := tx.Group(it.GroupID)
			if err != nil {
				return err
			}
			if ok && !gr.Discarded() {
				mine, g, found = it, gr, true
				break
			}
		}
		if !found {
			continue
		}
		items, err := tx.GroupItems(g.ID)
		if err != nil {
			return err
		}
		out := readmodel.ApprovalScreenGroupIn{ID: string(g.ID), Label: mine.Label, CreatedBy: string(g.CreatedBy),
			CreatedAt: g.CreatedAt, Reason: g.Reason, Lane: g.Lane}
		for _, it := range items {
			var st review.GroupItemState
			if it.Change == c.ID && it.Kind == in.Kind {
				s := groupItemSeen{excluded: it.Excluded(), approved: it.Approved(), linkKind: it.Kind == readmodel.ScreenLink,
					live: liveChange(string(c.State), string(c.Role)), headSame: same(c, it),
					judged: true, screen: true}
				if len(in.WhyNot) > 0 {
					s.why = errScreenClosed
				}
				st = groupItemState(s)
				out.State = st
			} else if st, err = otherItemState(tx, it, metaRepo, others, same); err != nil {
				return err
			}
			out.Items = append(out.Items, groupItemIn(it, st))
		}
		in.Group = readmodel.ApprovalScreenGroupOf(out)
	}
	return nil
}

// errScreenClosed stands for why a screen does not open (its words are the screen's).
var errScreenClosed = review.ErrGroupNothing

// otherSeen is another change of a group as read once: the change and its screens' gates
// (found false when it has no row).
type otherSeen struct {
	c     review.Change
	gates []gate
	found bool
}

// sameContents reports whether change c's contents are still those item it was made with.
type sameContents func(c review.Change, it review.GroupItem) bool

// digestSame is sameContents on the contents' digest read in tx and from git.
func digestSame(ctx context.Context, tx ReadTx, git GroupGit) sameContents {
	return func(c review.Change, it review.GroupItem) bool { return groupDigestSame(ctx, tx, git, c, it) }
}

// otherItemState is item it's state judged on the store's gates and same, its change read
// in tx once (others keeps what was read).
func otherItemState(tx ReadTx, it review.GroupItem, metaRepo string, others map[review.ChangeID]otherSeen,
	same sameContents) (review.GroupItemState, error) {
	o, ok := others[it.Change]
	if !ok {
		c, err := tx.Change(it.Change)
		switch {
		case errors.Is(err, review.ErrNotFound):
		case err != nil:
			return "", err
		default:
			o.c, o.found = c, true
			if o.gates, err = storeGates(tx, c, metaRepo); err != nil {
				return "", err
			}
		}
		others[it.Change] = o
	}
	s := groupItemSeen{excluded: it.Excluded(), approved: it.Approved(), linkKind: it.Kind == readmodel.ScreenLink,
		live: o.found && liveChange(string(o.c.State), string(o.c.Role))}
	// The digest is read only when it may tell (an item waiting on a live change).
	if s.live && !s.excluded && !s.approved {
		s.headSame = same(o.c, it)
	}
	s.seenGate(o.gates, o.found, it.Kind)
	if it.Approved() && it.ApprovalID != "" {
		ops, err := tx.OpsOfApproval(it.ApprovalID)
		if err != nil {
			return "", err
		}
		var mine []outbox.Op
		for _, op := range ops {
			if op.ChangeID == string(it.Change) {
				mine = append(mine, op)
			}
		}
		s.countOps(mine)
	}
	return groupItemState(s), nil
}

// groupItemIn is item it of state st as readmodel takes it.
func groupItemIn(it review.GroupItem, st review.GroupItemState) readmodel.GroupItemIn {
	return readmodel.GroupItemIn{N: it.N, ChangeID: string(it.Change), Kind: it.Kind, Label: it.Label, State: st,
		Open: !it.Excluded() && !it.Approved()}
}
