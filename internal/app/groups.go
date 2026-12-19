package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// Groups are an agent's groups of approvals with the reason it asks for them (#213,
// openspec/changes/archive/2026-12-19-approval-groups design-store.md 3 章, design-approve.md 1 章・3 章): an
// agent makes one (Create), bound to each screen's contents' digest; the user excludes and
// restores its items (Exclude, Restore), discards it (Discard), and reads its screen
// (Screen). Making one reads the store and git without the network, never GitHub: no
// Prepare* runs for an agent.
type Groups struct {
	deps
	git   GroupGit
	scope func(context.Context) string
}

// NewGroups is the groups of store, reading git's branches and the time of clock.
func NewGroups(store Store, git Git, clock Clock) *Groups {
	d := newDeps(store, git, clock)
	return &Groups{deps: d, git: git}
}

// WithWebScope tells the groups made the owner/name their screens are opened at in the
// cross-repo web (readmodel.WebPath; scope returns "" when the repository has none to
// show: not registered, registered twice, or of a bare form). Without it, no item has a
// web_path.
func (g *Groups) WithWebScope(scope func(context.Context) string) *Groups {
	g.scope = scope
	return g
}

// WithGroups lets the review's agents make groups of approvals with gs (GroupApprovals).
func (r *Review) WithGroups(gs *Groups) *Review {
	r.groups = gs
	return r
}

// errNoGroups is a review wired without groups.
var errNoGroups = errors.New("app: no groups of approvals")

// GroupApprovals is an agent's group of approvals made (Groups.Create): the agents' side
// of the groups (AgentReview). Excluding, restoring, discarding and approving are the
// user's, on Groups and Publish.
func (r *Review) GroupApprovals(ctx context.Context, by actor.Actor, in GroupInput) (readmodel.GroupCreated, error) {
	if err := actor.Check(by, actor.OpGroupApprovals); err != nil {
		return readmodel.GroupCreated{}, err
	}
	if r.groups == nil {
		return readmodel.GroupCreated{}, errNoGroups
	}
	return r.groups.Create(ctx, by, in)
}

// GroupInput is what an agent gives to make a group (design-store.md 3.1): 1 to
// review.MaxGroupItems items and a reason ("" for none). Lane is the group's lane (#221;
// "" for none), set when it is made and never changed: the items' changes keep theirs.
type GroupInput struct {
	Items  []review.GroupItemIn
	Reason string
	Lane   review.Lane
}

// groupField is the name of item i's field (from 0, as the agent's JSON counts).
func groupField(i int, field string) string { return fmt.Sprintf("items[%d].%s", i, field) }

// approvedMark is what tells that a change was approved since: its latest approval's id
// and its link proposal's.
func approvedMark(tx ReadTx, id review.ChangeID) (string, error) {
	s, err := readOps(tx, id)
	if err != nil {
		return "", err
	}
	mark := ""
	if len(s.latest) > 0 {
		mark = s.latest[0].ApprovalID
	}
	p, ok, err := tx.LinkProposal(id)
	if err != nil {
		return "", err
	}
	if ok {
		mark += "|" + p.ApprovalID
	}
	return mark, nil
}

// Create makes an agent's group (design-store.md 3.2): the input's form checked, each
// item's screen judged on the store's stage (it must open: else which item and why, and
// nothing is written), then in one transaction each item's digest made, an item waiting
// in another group with the same contents refused (ErrInGroup), a change approved since
// refused (ErrGroupChanged), the old groups pruned and the live ones bounded
// (ErrGroupFull), and the group written.
func (g *Groups) Create(ctx context.Context, by actor.Actor, in GroupInput) (readmodel.GroupCreated, error) {
	var out readmodel.GroupCreated
	if err := actor.Check(by, actor.OpGroupApprovals); err != nil {
		return out, err
	}
	if err := checkLane(in.Lane); err != nil {
		return out, err
	}
	if len(in.Items) == 0 || len(in.Items) > review.MaxGroupItems {
		return out, inputErr("items", review.ErrGroupTooMany)
	}
	for i, it := range in.Items {
		if !review.ValidGroupKind(it.Kind) {
			return out, inputErr(groupField(i, "kind"), review.ErrBadGroupKind)
		}
		if !review.ValidGroupLabel(it.Label) {
			return out, inputErr(groupField(i, "group"), review.ErrBadGroupLabel)
		}
	}
	reason, err := review.CheckRationale(in.Reason, termsafe.Visible)
	if err != nil {
		return out, inputErr("reason", err)
	}
	ids := make([]review.ChangeID, len(in.Items))
	for i, it := range in.Items {
		id, err := changeIDOf(ctx, g.store, g.deps.git, it.Change)
		if err != nil {
			var ie *InputError
			if errors.As(err, &ie) {
				return out, inputErr(groupField(i, "change"), ie.Err)
			}
			return out, err
		}
		if slices.Contains(ids[:i], id) {
			return out, inputErr(groupField(i, "change"), review.ErrGroupDupChange)
		}
		ids[i] = id
	}
	// The store's stage (approval list's gatesOf): every screen opens.
	marks := make([]string, len(ids))
	if err := g.store.View(ctx, func(tx ReadTx) error {
		m, _, err := tx.RepoMeta()
		if err != nil {
			return err
		}
		for i, id := range ids {
			c, err := tx.Change(id)
			if err != nil {
				return err
			}
			gates, err := storeGates(tx, c, m.Repo())
			if err != nil {
				return err
			}
			why := review.ErrGroupNothing // no screen of the kind
			for _, gt := range gates {
				if gt.kind == in.Items[i].Kind {
					why = gt.err
					break
				}
			}
			if why != nil {
				return inputErr(groupField(i, "kind"), i18n.Errorf(tGroupItemClosed, i+1, in.Items[i].Kind, why))
			}
			if marks[i], err = approvedMark(tx, id); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		return out, err
	}
	var random [16]byte
	if _, err := io.ReadFull(g.rand, random[:]); err != nil {
		return out, err
	}
	gid := review.NewGroupID(random)
	now := g.now()
	items := make([]review.GroupItem, len(ids))
	err = g.store.Update(ctx, func(tx Tx) error {
		for i, id := range ids {
			c, err := tx.Change(id)
			if err != nil {
				return err
			}
			kind := in.Items[i].Kind
			d, err := GroupDigest(ctx, tx, g.git, c, kind)
			if err != nil {
				return err
			}
			live, err := tx.LiveGroupItemsFor(id)
			if err != nil {
				return err
			}
			for _, it := range live {
				if it.Kind != kind || it.Digest != d {
					continue
				}
				if other, ok, err := tx.Group(it.GroupID); err != nil {
					return err
				} else if ok && !other.Discarded() {
					return i18n.Errorf(tGroupItemAt, review.InGroupError(other.ID), i+1)
				}
			}
			if mark, err := approvedMark(tx, id); err != nil {
				return err
			} else if mark != marks[i] {
				return i18n.Errorf(tGroupItemAt, review.ErrGroupApproved, i+1)
			}
			items[i] = review.GroupItem{GroupID: gid, N: i + 1, Change: id, Kind: kind, Digest: d, HeadOID: c.HeadOID,
				Label: in.Items[i].Label}
		}
		if _, err := tx.PruneGroups(now); err != nil {
			return err
		}
		n, err := tx.CountLiveGroups()
		if err != nil {
			return err
		}
		if n >= review.MaxLiveGroups {
			return review.ErrGroupFull
		}
		return tx.InsertGroup(review.Group{ID: gid, Reason: reason, CreatedBy: by, CreatedAt: now, Lane: in.Lane}, items)
	})
	if err != nil {
		return out, err
	}
	out = readmodel.GroupCreated{GroupID: string(gid), Lane: string(in.Lane), Items: []readmodel.GroupCreatedItem{}, ReasonKept: reason != "",
		NextAction: termsafe.TextOf(tGroupNext.In(i18n.Default()))}
	scope := ""
	if g.scope != nil {
		scope = g.scope(ctx)
	}
	for _, it := range items {
		out.Items = append(out.Items, readmodel.GroupCreatedItem{N: it.N, ChangeID: string(it.Change), Kind: it.Kind,
			Group: it.Label, WebPath: readmodel.WebPath(scope, string(it.Change))})
	}
	return out, nil
}

// groupFor is group id (string) read in tx for the user's change of it at rev: refused
// when it is not there, is discarded, or is no longer at rev (ErrGroupChanged).
func groupFor(tx ReadTx, id string, rev int) (review.Group, []review.GroupItem, error) {
	gid, err := review.ParseGroupID(id)
	if err != nil {
		return review.Group{}, nil, inputErr("group", err)
	}
	gr, ok, err := tx.Group(gid)
	if err != nil {
		return gr, nil, err
	}
	if !ok {
		return gr, nil, inputErr("group", ErrGroupNotFound)
	}
	if gr.Discarded() || gr.Rev != rev {
		return gr, nil, review.ErrGroupChanged
	}
	items, err := tx.GroupItems(gid)
	return gr, items, err
}

// Exclude excludes item n of group id and the items of its label (design-approve.md 3 章),
// the group at rev: an approved item is not (ErrGroupApproved). The group's rev goes up.
func (g *Groups) Exclude(ctx context.Context, by actor.Actor, id string, rev, n int) error {
	return g.setExcluded(ctx, by, id, rev, n, true)
}

// Restore puts back item n of group id and the items of its label, the group at rev. An
// item whose contents changed stays changed. The group's rev goes up.
func (g *Groups) Restore(ctx context.Context, by actor.Actor, id string, rev, n int) error {
	return g.setExcluded(ctx, by, id, rev, n, false)
}

func (g *Groups) setExcluded(ctx context.Context, by actor.Actor, id string, rev, n int, on bool) error {
	if err := actor.Check(by, actor.OpExcludeGroupItem); err != nil {
		return err
	}
	now := g.now()
	return g.store.Update(ctx, func(tx Tx) error {
		gr, items, err := groupFor(tx, id, rev)
		if err != nil {
			return err
		}
		i := slices.IndexFunc(items, func(it review.GroupItem) bool { return it.N == n })
		if i < 0 {
			return inputErr("n", i18n.Errorf(tGroupNoItem, n))
		}
		if items[i].Approved() {
			return review.ErrGroupApproved
		}
		// Only the items not as asked already: excluding an excluded item, or restoring one
		// restored, does nothing and leaves the rev.
		var ns []int
		for _, it := range items {
			if it.Approved() || it.Excluded() == on {
				continue
			}
			if it.N == n || items[i].Label != "" && it.Label == items[i].Label {
				ns = append(ns, it.N)
			}
		}
		if len(ns) == 0 {
			return nil
		}
		if !on {
			if err := restorable(tx, gr.ID, items, ns); err != nil {
				return err
			}
		}
		if err := tx.SetGroupItemsExcluded(gr.ID, ns, by, now, on); err != nil {
			return err
		}
		if !on {
			// Restored, the group may be live again: the bound of live groups holds.
			if live, err := tx.CountLiveGroups(); err != nil {
				return err
			} else if live > review.MaxLiveGroups {
				return review.ErrGroupFull
			}
		}
		return tx.BumpGroupRev(gr.ID)
	})
}

// restorable refuses to restore items ns of group id when one of them would wait twice:
// another group not discarded has an item of the same change and kind waiting on the
// same contents (ErrInGroup naming that group, as Create refuses it).
func restorable(tx ReadTx, id review.GroupID, items []review.GroupItem, ns []int) error {
	for _, it := range items {
		if !slices.Contains(ns, it.N) {
			continue
		}
		live, err := tx.LiveGroupItemsFor(it.Change)
		if err != nil {
			return err
		}
		for _, o := range live {
			if o.GroupID == id || o.Kind != it.Kind || o.Digest != it.Digest {
				continue
			}
			if other, ok, err := tx.Group(o.GroupID); err != nil {
				return err
			} else if ok && !other.Discarded() {
				return i18n.Errorf(tGroupItemAt, review.InGroupError(other.ID), it.N)
			}
		}
	}
	return nil
}

// Discard discards group id at rev (design-approve.md 3 章): in one transaction the
// agent's proposals of the items that wait (their contents' digest still the item's) are
// thrown away (edit_pr's rewrite, link_pr's link, review_pr's kind and way of sending);
// the drafts and the other items stay, to be approved alone. The group is marked
// discarded and its rev goes up.
func (g *Groups) Discard(ctx context.Context, by actor.Actor, id string, rev int) error {
	if err := actor.Check(by, actor.OpDiscardGroup); err != nil {
		return err
	}
	now := g.now()
	return g.store.Update(ctx, func(tx Tx) error {
		gr, items, err := groupFor(tx, id, rev)
		if err != nil {
			return err
		}
		states, err := groupItemStates(ctx, tx, g.git, items)
		if err != nil {
			return err
		}
		for i, it := range items {
			if states[i] != review.GroupWaiting {
				continue
			}
			switch it.Kind {
			case readmodel.ScreenEdit:
				err = discardEditTx(tx, by, now, it.Change)
			case readmodel.ScreenLink:
				err = discardLinkProposalTx(tx, by, now, it.Change)
			case readmodel.ScreenReview:
				err = discardReviewProposalTx(tx, it.Change)
			}
			if err != nil {
				return i18n.Errorf(tGroupItemAt, err, it.N)
			}
		}
		if err := tx.DiscardGroup(gr.ID, by, now); err != nil {
			return err
		}
		return tx.BumpGroupRev(gr.ID)
	})
}

// groupItemStates are the states of items judged in tx (design-approve.md 1 章: on the
// store's gates and the contents' digest, read with git).
func groupItemStates(ctx context.Context, tx ReadTx, git GroupGit, items []review.GroupItem) ([]review.GroupItemState, error) {
	m, _, err := tx.RepoMeta()
	if err != nil {
		return nil, err
	}
	same := digestSame(ctx, tx, git)
	others := map[review.ChangeID]otherSeen{}
	out := make([]review.GroupItemState, len(items))
	for i, it := range items {
		if out[i], err = otherItemState(tx, it, m.Repo(), others, same); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// Screen is group id as its screen shows it (design-approve.md 1 章, design-ui.md 1.2):
// every item judged on its contents' digest, the items the approval would take (those
// waiting, but none of a label with an item changed, blocked or gone), and why some are
// left out. It reads only.
func (g *Groups) Screen(ctx context.Context, id string) (readmodel.GroupScreen, error) {
	var out readmodel.GroupScreen
	gid, err := review.ParseGroupID(id)
	if err != nil {
		return out, inputErr("group", err)
	}
	err = g.store.View(ctx, func(tx ReadTx) error {
		gr, ok, err := tx.Group(gid)
		if err != nil {
			return err
		}
		if !ok {
			return inputErr("group", ErrGroupNotFound)
		}
		items, err := tx.GroupItems(gid)
		if err != nil {
			return err
		}
		states, err := groupItemStates(ctx, tx, g.git, items)
		if err != nil {
			return err
		}
		in := readmodel.GroupScreenIn{ID: string(gr.ID), Rev: gr.Rev, CreatedBy: string(gr.CreatedBy),
			CreatedAt: gr.CreatedAt, Reason: gr.Reason, Lane: gr.Lane}
		approvable, held := groupApprovable(items, states)
		if !gr.Discarded() {
			in.Approvable = approvable
		}
		for _, l := range held {
			in.Notes = append(in.Notes, tGroupLabelHeld.F(i18n.Default(), l))
		}
		for i, it := range items {
			in.Items = append(in.Items, groupItemIn(it, states[i]))
		}
		var ok2 bool
		if out, ok2 = readmodel.GroupScreenOf(in); !ok2 {
			return inputErr("group", ErrGroupNotFound)
		}
		return nil
	})
	return out, err
}

// ScreenGroup is the group change changeRef's screen of kind waits in (design-ui.md 1.4:
// the TUI's confirmation screen's band), nil for none: as approval show tells it, the
// screen's own item judged on the store's gates and its contents' digest. It reads only.
func (g *Groups) ScreenGroup(ctx context.Context, changeRef, kind string) (*readmodel.ApprovalScreenGroup, error) {
	if !review.ValidGroupKind(kind) {
		return nil, nil
	}
	id, err := g.changeID(ctx, changeRef)
	if err != nil {
		return nil, err
	}
	var out *readmodel.ApprovalScreenGroup
	err = g.store.View(ctx, func(tx ReadTx) error {
		c, err := tx.Change(id)
		if err != nil {
			return err
		}
		m, _, err := tx.RepoMeta()
		if err != nil {
			return err
		}
		gates, err := storeGates(tx, c, m.Repo())
		if err != nil {
			return err
		}
		in := readmodel.ApprovalScreenIn{Kind: kind}
		for _, gt := range gates {
			if gt.kind == kind && gt.err != nil {
				in.WhyNot = []string{gt.err.Error()}
			}
		}
		screens := []readmodel.ApprovalScreenIn{in}
		if err := screenGroups(ctx, tx, g.git, c, m.Repo(), screens); err != nil {
			return err
		}
		out = screens[0].Group
		return nil
	})
	return out, err
}

// groupApprovable are the numbers of items in states that the group's approval takes
// (design-approve.md 1 章): those waiting, but none of a label that has an item changed,
// blocked or gone; and those labels, in their order.
func groupApprovable(items []review.GroupItem, states []review.GroupItemState) ([]int, []string) {
	var held []string
	for i, it := range items {
		switch states[i] {
		case review.GroupChanged, review.GroupBlocked, review.GroupGone:
			if it.Label != "" && !slices.Contains(held, it.Label) {
				held = append(held, it.Label)
			}
		}
	}
	var out []int
	for i, it := range items {
		if states[i] == review.GroupWaiting && (it.Label == "" || !slices.Contains(held, it.Label)) {
			out = append(out, it.N)
		}
	}
	return out, held
}
