package app

import (
	"context"
	"errors"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// Approving an agent's group of approvals at once (#213, openspec/changes/archive/2026-12-19-approval-groups
// design-approve.md 2 章): the user's screens of the items the group's approval takes, made
// as each alone (Prepare*, with the user's choices), are approved in one transaction
// (approvalCore.queueGroup), all or none. The TUI's y approves with ApproveGroup, the
// browser with ApproveVerifiedGroup after its passkey's check.

// ApproveGroup approves group groupID at rev with previews, the screens of the items the
// group's approval takes (with the screen's values): none more and none less, else nothing
// is approved (ErrGroupChanged). Only the TUI's user approves here (the browser through
// ApproveVerifiedGroup). The operations queued are given, to be sent as each approval's
// are; the changes of link_pr's items are synced after the transaction, and a sync that
// fails is a *LinkedSyncError (the approval stands).
func (p *Publish) ApproveGroup(ctx context.Context, by actor.Actor, groupID string, rev int, previews []readmodel.Screen) ([]outbox.Op, error) {
	// The browser is refused before the group is looked at, whatever it holds; any other
	// writer by groupMay, after the number of its items.
	may := actor.Check(by, actor.OpApproveInTUI)
	if errors.Is(may, actor.ErrWebApproveNeedsProof) {
		return nil, may
	}
	if err := groupMay(by, previews, approvedIn{group: true}); err != nil {
		return nil, err
	}
	if may != nil {
		return nil, may
	}
	in := planIn{now: p.now()}
	plans := make([]groupPlan, len(previews))
	for i, preview := range previews {
		gp, err := p.planInTUI(ctx, by, preview, in)
		if err != nil {
			return nil, err
		}
		plans[i] = gp
	}
	return p.approveGroup(ctx, by, groupID, rev, plans, in.now)
}

// planInTUI checks preview, a screen of any kind but one approved from its own screen only,
// before the transaction it is approved in with others (ApproveGroup, ApproveAll).
func (p *Publish) planInTUI(ctx context.Context, by actor.Actor, preview readmodel.Screen, in planIn) (groupPlan, error) {
	if pv, ok := preview.(readmodel.LinkPreview); ok {
		if err := actor.Check(by, actor.OpApproveLinkInTUI); err != nil {
			return groupPlan{}, err
		}
		if p.sync == nil {
			return groupPlan{}, ErrLinkNoReader
		}
		l, err := p.sync.planLink(ctx, by, pv, pv.Fingerprint)
		if err != nil {
			return groupPlan{}, err
		}
		return groupPlan{change: l.id, kind: readmodel.ScreenLink, linkAp: l}, nil
	}
	plan, err := p.planOf(ctx, preview, in)
	if err != nil {
		return groupPlan{}, err
	}
	id, kind := plan.screen()
	return groupPlan{change: id, kind: kind, plan: plan}, nil
}

// ApproveVerifiedGroup is ApproveGroup in the browser, with proof (design-approve.md
// 2.3): by is user:web, proof proves its challenge, and each item is taken from this
// repository's part of it (once) and approved as ApproveVerified approves one screen (its
// whole fingerprint made again in the transaction is the one the part names, and the
// passkey's result goes in web_approvals), all in the group's one transaction.
func (p *Publish) ApproveVerifiedGroup(ctx context.Context, by actor.Actor, groupID string, rev int, previews []readmodel.Screen,
	proof *WebProof) ([]outbox.Op, error) {
	if err := groupMay(by, previews, approvedIn{group: true, web: true}); err != nil {
		return nil, err
	}
	whole, scope, err := p.webProof(ctx, by, proof)
	if err != nil {
		return nil, err
	}
	in := planIn{now: p.now()}
	plans := make([]groupPlan, len(previews))
	for i, preview := range previews {
		if pv, ok := preview.(readmodel.LinkPreview); ok {
			if p.sync == nil {
				return nil, ErrLinkNoReader
			}
			if _, err := review.ParseChangeID(pv.ChangeID); err != nil {
				return nil, ErrNotInChallenge
			}
			item, rec, err := webTake(proof, whole, scope, pv.ChangeID, readmodel.ScreenLink)
			if err != nil {
				return nil, err
			}
			l, err := p.sync.planLink(ctx, by, pv, item.Fingerprint)
			if err != nil {
				return nil, sinceProof(err)
			}
			plans[i] = groupPlan{change: l.id, kind: readmodel.ScreenLink, linkAp: l,
				record: webLinkRecord(proof, scope, item, rec), web: true}
			continue
		}
		plan, err := p.planOf(ctx, preview, in)
		if err != nil {
			return nil, err
		}
		id, kind := plan.screen()
		item, rec, err := webTake(proof, whole, scope, string(id), kind)
		if err != nil {
			return nil, err
		}
		plans[i] = groupPlan{change: id, kind: kind, plan: plan, check: webCheck(proof, scope, item, rec, plan.at()),
			web: true}
	}
	return p.approveGroup(ctx, by, groupID, rev, plans, in.now)
}

// groupMay checks the writer may approve every screen of previews, in, and that they are 1
// to review.MaxGroupItems (a group's items), before anything is read.
func groupMay(by actor.Actor, previews []readmodel.Screen, in approvedIn) error {
	if len(previews) == 0 {
		return review.ErrGroupNothing
	}
	if len(previews) > review.MaxGroupItems {
		return review.ErrGroupChanged
	}
	for _, preview := range previews {
		op, err := opOf(preview, in)
		if err != nil {
			return err
		}
		if err := actor.Check(by, op); err != nil {
			return err
		}
	}
	return nil
}

// approveGroup is the group's transaction with plans at now, then syncLinks.
func (p *Publish) approveGroup(ctx context.Context, by actor.Actor, groupID string, rev int, plans []groupPlan, now time.Time) ([]outbox.Op, error) {
	ops, err := p.core().queueGroup(ctx, by, groupID, rev, plans, now)
	if err != nil {
		return nil, err
	}
	return ops, p.syncLinks(ctx, by, plans)
}

// syncLinks is what follows plans' transaction: the changes link_pr linked are forgotten by
// the sync and synced (the first sync that fails is the *LinkedSyncError).
func (p *Publish) syncLinks(ctx context.Context, by actor.Actor, plans []groupPlan) error {
	var first error
	for _, gp := range plans {
		if gp.linkAp == nil {
			continue
		}
		gp.linkAp.done()
		if _, err := p.sync.syncLinked(ctx, by, gp.linkAp.id); err != nil && first == nil {
			first = err
			if le := (*LinkedSyncError)(nil); !errors.As(err, &le) {
				first = &LinkedSyncError{Err: err}
			}
		}
	}
	return first
}
