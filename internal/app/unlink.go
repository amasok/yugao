package app

import (
	"context"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// Taking a change off the pull request it was linked to without asking (#419,
// openspec/changes/archive/2026-12-26-send-all design-link.md 5.2): the TUI's u. GitHub is neither read nor
// written.

// LinkedPRScreen is the pull request a change was linked to without asking, as the TUI's B
// shows it.
type LinkedPRScreen struct {
	ChangeID   review.ChangeID
	NodeID     string
	Number     int
	Title      termsafe.Text
	Author     termsafe.Text // "" when not known
	Head, Base termsafe.Text
	HeadOID    string // the head when it was linked
	LinkedAt   time.Time
	ProposedBy termsafe.Text // the agent whose proposal it began from ("" for none)
	// Discards are what taking it off discards: the user says yes to them.
	Discards review.UnlinkCounts
	// Blocked is why it cannot be taken off (nil: it can).
	Blocked *review.UnlinkBlockedError
}

// AutoLinkedPR is the pull request the change changeRef names was linked to without asking
// (an *review.UnlinkBlockedError of UnlinkNotAuto when it was not).
func (s *Sync) AutoLinkedPR(ctx context.Context, by actor.Actor, changeRef string) (LinkedPRScreen, error) {
	if err := actor.Check(by, actor.OpUnlinkPR); err != nil {
		return LinkedPRScreen{}, err
	}
	id, err := s.changeID(ctx, changeRef)
	if err != nil {
		return LinkedPRScreen{}, err
	}
	var out LinkedPRScreen
	err = s.store.View(ctx, func(tx ReadTx) error {
		p, err := readUnlink(tx, id)
		if err != nil {
			return err
		}
		out = LinkedPRScreen{ChangeID: id, NodeID: p.pr.PRNodeID, Number: p.pr.PRNumber, Head: termsafe.VisibleText(p.c.HeadBranch),
			Base: termsafe.VisibleText(p.c.BaseBranch), HeadOID: termsafe.Visible(p.pr.HeadOID), LinkedAt: p.pr.LinkedAt,
			ProposedBy: termsafe.VisibleText(string(p.pr.ProposedBy)), Discards: p.counts, Blocked: p.blocked}
		snap, ok, err := tx.PRSnapshot(id)
		if err != nil {
			return err
		}
		if ok && snap.Number == p.pr.PRNumber {
			out.Title, out.Author = termsafe.TextOf(review.CutLinkTitle(snap.Title)), termsafe.VisibleText(snap.ViewerLogin)
		}
		return nil
	})
	return out, err
}

// UnlinkPR takes the change of scr off its pull request (the user's u on scr, having said
// yes to what it discards): the change is open again, and the pull request is not linked
// without asking to any change until the user links it. ErrChanged when what is discarded,
// or the pull request, is not as scr shows; an *review.UnlinkBlockedError when it cannot be
// taken off.
func (s *Sync) UnlinkPR(ctx context.Context, by actor.Actor, scr LinkedPRScreen) error {
	if err := actor.Check(by, actor.OpUnlinkPR); err != nil {
		return err
	}
	err := s.store.Update(ctx, func(tx Tx) error {
		p, err := readUnlink(tx, scr.ChangeID)
		if err != nil {
			return err
		}
		if p.blocked != nil {
			return p.blocked
		}
		if p.pr.PRNodeID != scr.NodeID || p.pr.PRNumber != scr.Number || p.counts != scr.Discards {
			return ErrChanged
		}
		now := s.now()
		groups := map[review.GroupID][]int{}
		for _, it := range p.items {
			groups[it.GroupID] = append(groups[it.GroupID], it.N)
		}
		for g, ns := range groups {
			if err := tx.SetGroupItemsExcluded(g, ns, by, now, true); err != nil {
				return err
			}
			if err := tx.BumpGroupRev(g); err != nil {
				return err
			}
		}
		return tx.UnlinkPR(p.pr, now)
	})
	if err != nil {
		return err
	}
	s.forgetTries(scr.ChangeID)
	return nil
}

// unlinkPlan is what taking a change off its pull request is made of.
type unlinkPlan struct {
	c       review.Change
	pr      review.AutoLink
	counts  review.UnlinkCounts
	items   []review.GroupItem // the items waiting in groups for the pull request
	blocked *review.UnlinkBlockedError
}

// readUnlink reads the plan of change id.
func readUnlink(tx ReadTx, id review.ChangeID) (unlinkPlan, error) {
	var p unlinkPlan
	var err error
	if p.c, err = tx.Change(id); err != nil {
		return p, err
	}
	notAuto := &review.UnlinkBlockedError{Why: review.UnlinkNotAuto}
	if p.c.IsTheirs() || p.c.State != review.StatePublished || p.c.PRNodeID == "" {
		return p, notAuto
	}
	var ok bool
	if p.pr, ok, err = tx.AutoLink(id, p.c.PRNodeID); err != nil {
		return p, err
	}
	if !ok || p.pr.Undone() || p.pr.PRNumber != p.c.PRNumber {
		return p, notAuto
	}
	sent, unfinished, err := sentAnything(tx, id)
	if err != nil {
		return p, err
	}
	rps, err := tx.RepliesOfChange(id)
	if err != nil {
		return p, err
	}
	for _, r := range rps {
		switch r.State {
		case review.ReplyDraft:
			p.counts.Replies++
		case review.ReplyPosted:
			sent = true
		}
	}
	switch {
	case unfinished:
		p.blocked = &review.UnlinkBlockedError{Why: review.UnlinkUnfinished}
	case sent:
		p.blocked = &review.UnlinkBlockedError{Why: review.UnlinkSent}
	}
	if _, ok, err := tx.PREdit(id); err != nil {
		return p, err
	} else if ok {
		p.counts.Edits = 1
	}
	if p.counts.Artifacts, err = tx.CountArtifactDrafts(id); err != nil {
		return p, err
	}
	names, _, err := tx.ProposedReviewers(id)
	if err != nil {
		return p, err
	}
	p.counts.Reviewers = len(names)
	items, err := tx.LiveGroupItemsFor(id)
	if err != nil {
		return p, err
	}
	for _, it := range items {
		if !it.Excluded() && !it.Approved() && it.Kind != string(outbox.ApprovalPublish) {
			p.items = append(p.items, it)
		}
	}
	p.counts.Group = len(p.items)
	return p, nil
}

// autoLinkedOf is change c's link made without asking, its pull request's title as last
// synced (nil: it was not made so, or was taken off).
func autoLinkedOf(tx ReadTx, c review.Change, title string) (*readmodel.AutoLinked, error) {
	if c.IsTheirs() || c.State != review.StatePublished || c.PRNodeID == "" {
		return nil, nil
	}
	a, ok, err := tx.AutoLink(c.ID, c.PRNodeID)
	if err != nil || !ok || a.Undone() || a.PRNumber != c.PRNumber {
		return nil, err
	}
	sent, _, err := sentAnything(tx, c.ID)
	if err != nil {
		return nil, err
	}
	return &readmodel.AutoLinked{Number: c.PRNumber, Title: termsafe.TextOf(review.CutLinkTitle(title)), Sent: sent}, nil
}

// sentAnything is whether anything of change id was sent to GitHub, or may have been, and
// whether a send is not finished.
func sentAnything(tx ReadTx, id review.ChangeID) (sent, unfinished bool, err error) {
	ops, err := tx.OpsOfChange(id)
	if err != nil {
		return false, false, err
	}
	for _, o := range ops {
		sent = sent || o.State == outbox.Done || o.Tried()
		unfinished = unfinished || !o.State.Finished()
	}
	return sent, unfinished, nil
}
