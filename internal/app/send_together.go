package app

import (
	"context"
	"errors"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// What an agent asked for together, as the list of what to send shows it (#419,
// openspec/changes/archive/2026-12-26-send-all design-approve.md 5 章): the lists of the group's changes one
// after the other. A part of it can be approved; the rest waits in the group.

// ErrOtherGroup is a row that waits in another group than the one on show.
var ErrOtherGroup = i18n.Errorf(tOtherGroup)

// HeadHasPRError is a change to make a pull request of whose head has one already.
type HeadHasPRError struct{ Number int }

func (e *HeadHasPRError) Error() string               { return e.Localize(i18n.Default()) }
func (e *HeadHasPRError) Localize(l i18n.Lang) string { return tHeadHasPR.F(l, e.Number) }

// SendTogether is SendList of change changeRef and, when it waits in a group, of the group's
// other changes: with group ("": the newest it waits in) that one though the change waits in
// it no more. In the other changes only the rows of the kind asked for are picked at first,
// so that nothing else of them is sent unnoticed. The error is changeRef's; another change's
// is the Why of its list.
func (p *Publish) SendTogether(ctx context.Context, by actor.Actor, changeRef, group string) (readmodel.SendTogether, error) {
	var out readmodel.SendTogether
	if gone, err := p.groupGone(ctx, group); err != nil {
		return out, err
	} else if gone {
		group = "" // (thrown away elsewhere meanwhile: another one the change waits in comes next)
	}
	first, err := p.sendList(ctx, by, changeRef, review.GroupID(group))
	if err != nil {
		return out, err
	}
	out.Lists = []readmodel.SendList{first}
	if group == "" {
		group = first.Group
	}
	if group == "" {
		return out, nil
	}
	gid, err := review.ParseGroupID(group)
	if err != nil {
		return out, inputErr("group", err)
	}
	g, ok, err := p.groupScreen(ctx, gid)
	if err != nil || !ok {
		return out, err // (discarded or gone: the change is on its own)
	}
	var lists []readmodel.SendList
	there := false
	for _, it := range g.Items {
		if it.ChangeID == first.ChangeID {
			lists, there = append(lists, first), true
			continue
		}
		if !shownTogether(review.GroupItemState(it.State)) {
			continue
		}
		l, err := p.otherList(ctx, by, it, gid)
		if err != nil {
			return out, err
		}
		lists = append(lists, l)
	}
	if !there {
		return out, nil
	}
	out.Group, out.Lists = &g, lists
	out.JoinLabels()
	return out, nil
}

// groupGone reports whether group ("": none) is not there, or discarded.
func (p *Publish) groupGone(ctx context.Context, group string) (bool, error) {
	if group == "" {
		return false, nil
	}
	gid, err := review.ParseGroupID(group)
	if err != nil {
		return false, inputErr("group", err)
	}
	gone := false
	err = p.store.View(ctx, func(tx ReadTx) error {
		gr, ok, err := tx.Group(gid)
		gone = !ok || gr.Discarded()
		return err
	})
	return gone, err
}

// shownTogether reports whether the change of an item of state s is listed with the others.
func shownTogether(s review.GroupItemState) bool {
	return s != review.GroupExcluded && s != review.GroupGone
}

// otherList is the list of the group gid's change of item it, which is not the one opened.
func (p *Publish) otherList(ctx context.Context, by actor.Actor, it readmodel.GroupItemView, gid review.GroupID) (readmodel.SendList, error) {
	id, err := review.ParseChangeID(it.ChangeID)
	if err != nil {
		return readmodel.SendList{}, err
	}
	c, m, _, err := p.local().load(ctx, id)
	if err != nil { // (the others are listed all the same)
		return readmodel.SendList{ChangeID: it.ChangeID, Title: termsafe.TextOf(it.ChangeID), Why: err}, ctx.Err()
	}
	bare := readmodel.SendList{ChangeID: it.ChangeID, Repo: termsafe.TextOf(m.Repo()), Number: c.PRNumber, Title: termsafe.TextOf(c.Title),
		Head: termsafe.TextOf(c.HeadLabel()), Base: termsafe.TextOf(c.BaseBranch)}
	closed := func(why error) (readmodel.SendList, error) {
		bare.Why = why
		return bare, ctx.Err()
	}
	// As the opened one is looked at before its list (the TUI's P and S): a second pull
	// request is not made of a head that has one. A link asked for is the user's to put in.
	if p.sync != nil && !c.IsTheirs() && c.State == review.StateOpen && c.PRNumber == 0 && it.Kind != readmodel.ScreenLink {
		if found, err := p.sync.AutoLink(ctx, by, it.ChangeID, false); err == nil && found.Found() {
			return closed(&HeadHasPRError{found.Number})
		}
	}
	l, err := p.sendList(ctx, by, it.ChangeID, gid)
	if err != nil {
		return closed(err)
	}
	for i := range l.Rows {
		if r := &l.Rows[i]; l.Kind(*r) != it.Kind {
			r.Picked, r.Unasked = false, true
		}
	}
	return l, nil
}

// groupScreen is group gid as its screen shows it; false when it is not there or discarded.
func (p *Publish) groupScreen(ctx context.Context, gid review.GroupID) (readmodel.GroupScreen, bool, error) {
	var out readmodel.GroupScreen
	found := false
	err := p.store.View(ctx, func(tx ReadTx) error {
		gr, ok, err := tx.Group(gid)
		if err != nil || !ok || gr.Discarded() {
			return err
		}
		out, found, err = groupScreenOf(ctx, tx, p.git, gr)
		return err
	})
	return out, found, err
}

// groupScreenOf is group gr as its screen shows it, read in tx; false when its row is not of
// a group's form.
func groupScreenOf(ctx context.Context, tx ReadTx, git GroupGit, gr review.Group) (readmodel.GroupScreen, bool, error) {
	items, err := tx.GroupItems(gr.ID)
	if err != nil {
		return readmodel.GroupScreen{}, false, err
	}
	states, err := groupItemStates(ctx, tx, git, items)
	if err != nil {
		return readmodel.GroupScreen{}, false, err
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
	out, ok := readmodel.GroupScreenOf(in)
	return out, ok, nil
}

// group finds the group the change waits in (own, else the newest), that ApproveAll is told
// of, adds the row of the link asked for in it, and says of the rows that wait in another
// group that they do: ApproveAll takes one group.
func (l *listing) group(ctx context.Context) error {
	live, err := l.tx.LiveGroupItemsFor(l.c.ID)
	if err != nil {
		return err
	}
	other := map[string]bool{} // kinds
	for _, it := range live {
		gr, ok, err := l.tx.Group(it.GroupID)
		if err != nil {
			return err
		}
		if !ok || gr.Discarded() {
			continue
		}
		if gr.CreatedBy.IsAgent() && (l.own == "" || l.own == gr.ID) {
			l.own = gr.ID
			l.out.Group, l.out.GroupRev = string(gr.ID), gr.Rev
			if it.Kind == readmodel.ScreenLink {
				l.link(ctx)
			}
			continue
		}
		if groupDigestSame(ctx, l.tx, l.p.git, l.c, it) {
			other[it.Kind] = true
		}
	}
	for i := range l.out.Rows {
		if r := &l.out.Rows[i]; r.Why == nil && other[l.out.Kind(*r)] {
			r.Why, r.Picked = ErrOtherGroup, false
		}
	}
	l.out.JoinPublish()
	l.out.JoinReview()
	return nil
}

// link is the row of the link asked for in the group: the user puts it in.
func (l *listing) link(ctx context.Context) {
	r := readmodel.SendRow{Kind: readmodel.SendRowLink, Key: keyLink, At: -1}
	pv, err := l.linked, l.linkErr
	switch {
	case err != nil:
		r.Why = err
	case pv == nil:
		return
	default:
		r.Name, r.By, r.Agent = pv.Title, pv.ProposedBy, actor.Actor(pv.ProposedBy.String()).IsAgent()
		r.Wrote, l.out.Link = pv.ProposedAt, pv
	}
	if errors.Is(l.out.Why, review.ErrLinkAwaiting) {
		l.out.Why = nil // (the row says so)
	}
	l.out.Rows = append([]readmodel.SendRow{r}, l.out.Rows...)
}

// readLink reads the link asked for in a group for change id, before the list's transaction:
// nil when none is.
func (p *Publish) readLink(ctx context.Context, by actor.Actor, id review.ChangeID) (*readmodel.LinkPreview, error) {
	asked := false
	if err := p.store.View(ctx, func(tx ReadTx) error {
		live, err := tx.LiveGroupItemsFor(id)
		for _, it := range live {
			asked = asked || it.Kind == readmodel.ScreenLink
		}
		return err
	}); err != nil || !asked {
		return nil, err
	}
	if p.sync == nil {
		return nil, ErrLinkNoReader
	}
	pv, err := p.sync.PrepareLink(ctx, by, string(id))
	if errors.Is(err, review.ErrNoLinkProposal) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &pv, nil
}
