package app

import (
	"context"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
	"github.com/amasok/yugao/internal/textfit"
)

// Everything the user sends approved by one y (#419, openspec/changes/archive/2026-12-26-send-all
// design-approve.md 2 章): the screens of one or more changes, with the user's choices, in
// one transaction (approvalCore.queueAll), all or none. Each is approved as its own kind is
// alone (its plan, fingerprint and signature are the same); what ApproveAll adds is that
// nothing of an agent's goes out that the user has not seen (send_seen.go). It looks at the
// operations made, never at what the screens say was seen.

var (
	// ErrStillSending is an approval of a change with an operation on its way to GitHub: one
	// waiting, being sent, or being looked for there.
	ErrStillSending = i18n.Errorf(tStillSending)
	// ErrNotSeen is an approval of what the user has not seen as it is now (NotSeenError says
	// which).
	ErrNotSeen = i18n.Errorf(tNotSeen)
	// ErrLabelSplit is an approval of some, not all, of a group's items asked for together.
	ErrLabelSplit = i18n.Errorf(tLabelSplit)
)

// SendSelection is what ApproveAll approves: the screens with the user's choices put on
// them, at most one of a kind for each change (of an artifact: for each name), and the group
// they are shown as, if any.
type SendSelection struct {
	Screens []readmodel.Screen
	// TakenOut are the screens to respond of changes of Screens, nothing of which is approved:
	// the drafts the user took out of them become local memos with the approval
	// (readmodel.SendList.TakenOut).
	TakenOut []readmodel.RespondPreview
	GroupID  string // "": none
	GroupRev int
}

// NotSeen is a thing to send the user has not seen: Digest is of what would have been sent
// (review.SeenDigest).
type NotSeen struct {
	Change review.ChangeID
	Item   review.SendItemName
	Digest string
}

// NotSeenError is ErrNotSeen with every thing not seen.
type NotSeenError struct{ Items []NotSeen }

func (e *NotSeenError) text() error { return i18n.ErrorfN(tNotSeenN, len(e.Items), len(e.Items)) }

func (e *NotSeenError) Error() string               { return e.text().Error() }
func (e *NotSeenError) Unwrap() error               { return ErrNotSeen }
func (e *NotSeenError) Localize(l i18n.Lang) string { return i18n.Message(l, e.text()) }

// WithSeenVerifier lets ApproveAll check the records of what the user saw (without it,
// ApproveAll is refused).
func (p *Publish) WithSeenVerifier(v SeenVerifier) *Publish {
	mustHave("WithSeenVerifier", "the verifier of what was seen", v)
	p.seen = v
	return p
}

// PrepareTogether is the screen of change's kind to approve with others by ApproveAll: the
// one Prepare* makes, but held back only by what it takes the place of (opsState.together).
// An artifact's is PrepareArtifact's.
func (p *Publish) PrepareTogether(ctx context.Context, by actor.Actor, change, kind string) (readmodel.Screen, error) {
	if err := actor.Check(by, actor.OpApproveAll); err != nil {
		return nil, err
	}
	switch kind {
	case readmodel.ScreenRespond:
		pv, err := p.prepareRespond(ctx, by, change, opening{together: true})
		if err != nil {
			return nil, err
		}
		pv.UnpickBlocked()
		return pv, nil
	case readmodel.ScreenEdit:
		return screenOr(p.prepareEdit(ctx, by, change, opening{together: true}))
	case readmodel.ScreenLink:
		if p.sync == nil {
			return nil, ErrLinkNoReader
		}
		return screenOr(p.sync.PrepareLink(ctx, by, change))
	case readmodel.ScreenPublish, readmodel.ScreenReview:
	default:
		return nil, i18n.Errorf(tBadScreenQ, kind)
	}
	id, err := p.changeID(ctx, change)
	if err != nil {
		return nil, err
	}
	_, _, s, err := p.local().load(ctx, id)
	if err != nil {
		return nil, err
	}
	_, again, err := opening{together: true}.on(s, outbox.ApprovalKind(kind))
	if err != nil {
		return nil, err
	}
	if kind == readmodel.ScreenPublish {
		return screenOr(p.Prepare(ctx, by, change, again))
	}
	return screenOr(p.PrepareReview(ctx, by, change, again))
}

// screenOr is pv, or nil with err (never a screen of zero values).
func screenOr[T readmodel.Screen](pv T, err error) (readmodel.Screen, error) {
	if err != nil {
		return nil, err
	}
	return pv, nil
}

// ApproveAll approves every screen of sel in one transaction: all of them, or none. Only
// the TUI's user approves here. It is refused while anything of the changes is on its way
// (ErrStillSending), when a screen is not what is there now (ErrChanged and each kind's own),
// when something it would send was not seen (*NotSeenError), when a screen waits in a group
// that is not sel's (review.ErrInGroup), and when it takes one item of a group's label
// without the others (ErrLabelSplit). A merge, an alignment of the base and several layers
// at once (two and more) are approved on their own screens only. The operations queued are
// given; the changes link_pr linked are synced after the transaction, and a sync that fails
// is a *LinkedSyncError (the approval stands).
func (p *Publish) ApproveAll(ctx context.Context, by actor.Actor, sel SendSelection) ([]outbox.Op, error) {
	if err := actor.Check(by, actor.OpApproveAll); err != nil {
		return nil, err
	}
	if len(sel.Screens) == 0 {
		return nil, outbox.ErrNothingToSend
	}
	kinds := make([]screenKind, len(sel.Screens))
	for i, pv := range sel.Screens {
		k, err := kindOfScreen(pv)
		if err != nil {
			return nil, err
		}
		op, err := k.opIn(pv, approvedIn{together: true})
		if err != nil {
			return nil, err
		}
		if err := actor.Check(by, op); err != nil {
			return nil, err
		}
		kinds[i] = k
	}
	if p.seen == nil {
		return nil, errNoSeenSigner
	}
	in := planIn{now: p.now(), together: true}
	plans := make([]groupPlan, len(sel.Screens))
	for i, pv := range sel.Screens {
		gp, err := p.planInTUI(ctx, by, pv, in)
		if err != nil {
			return nil, err
		}
		plans[i] = gp
	}
	if err := onePlanEach(plans); err != nil {
		return nil, err
	}
	if err := artifactsAfterPush(plans); err != nil {
		return nil, err
	}

	var gid review.GroupID
	var marks []itemPlan
	ops, err := p.core().queueAll(ctx, by, approveOnce{now: in.now,
		plans: func(tx Tx) ([]groupPlan, error) {
			if err := noneSending(tx, plans); err != nil {
				return nil, err
			}
			if sel.GroupID != "" {
				gr, items, err := groupFor(tx, sel.GroupID, sel.GroupRev)
				if err != nil {
					return nil, err
				}
				gid = gr.ID
				if marks, err = itemPlans(items, plans); err != nil {
					return nil, err
				}
			}
			// What waits in another group is approved as that group's, with its labels.
			for _, gp := range plans {
				if err := inOtherGroup(ctx, tx, p.git, gp.change, gp.kind, gid); err != nil {
					return nil, err
				}
			}
			return plans, nil
		},
		seen: p.recorded(sel.Screens, kinds),
		queued: func(tx Tx, ops [][]outbox.Op) error {
			for i, gp := range plans {
				if id := approvalOf(ops[i]); id != "" {
					// (an item approved before, whose approval is approved again)
					if err := tx.ReapproveGroupItem(gp.change, gp.kind, id); err != nil {
						return err
					}
				}
			}
			for _, pv := range sel.TakenOut {
				if err := settleTakenOut(tx, pv, plans, in.now); err != nil {
					return err
				}
			}
			if len(marks) == 0 {
				return nil
			}
			ns, ids := make([]int, len(marks)), make([]string, len(marks))
			for i, m := range marks {
				ns[i], ids[i] = m.n, approvalOf(ops[m.plan])
			}
			if err := tx.MarkGroupItemsApproved(gid, ns, ids, in.now); err != nil {
				return err
			}
			return tx.BumpGroupRev(gid)
		}})
	if err != nil {
		return nil, err
	}
	return ops, p.syncLinks(ctx, by, plans)
}

// settleTakenOut sets aside the drafts the user took out of pv, nothing of which is approved
// while something else of its change is: ErrChanged when that is not so.
func settleTakenOut(tx Tx, pv readmodel.RespondPreview, plans []groupPlan, now time.Time) error {
	var of review.ChangeID
	for _, gp := range plans {
		if string(gp.change) != pv.ChangeID {
			continue
		}
		if gp.kind == readmodel.ScreenRespond {
			return ErrChanged
		}
		of = gp.change
	}
	if of == "" {
		return ErrChanged
	}
	picks := respondPicks(pv, true)
	for id, in := range picks {
		if in {
			delete(picks, id) // (nothing is put in by a screen not approved)
		}
	}
	return settleDrafts(tx, of, picks, now)
}

// onePlanEach is ErrChanged when a screen is there twice, or when a change is linked to a
// pull request while something else of it is approved: linking makes it another change to
// send for.
func onePlanEach(plans []groupPlan) error {
	type key struct {
		change     review.ChangeID
		kind, name string
	}
	seen := map[key]bool{}
	screens, linked := map[review.ChangeID]int{}, map[review.ChangeID]bool{}
	for _, gp := range plans {
		k := key{change: gp.change, kind: gp.kind}
		if a, ok := gp.plan.(*artifactPlan); ok {
			k.name = a.pv.Name.String()
		}
		if seen[k] {
			return ErrChanged
		}
		seen[k] = true
		screens[gp.change]++
		linked[gp.change] = linked[gp.change] || gp.linkAp != nil
	}
	for id := range linked {
		if linked[id] && screens[id] > 1 {
			return ErrChanged
		}
	}
	return nil
}

// artifactsAfterPush binds the artifacts of a change whose approval pushes to the head it
// pushes. Both screens must have read the same head on GitHub.
func artifactsAfterPush(plans []groupPlan) error {
	pushed := map[review.ChangeID]*respondPlan{}
	for _, gp := range plans {
		if r, ok := gp.plan.(*respondPlan); ok && r.pushes() {
			pushed[gp.change] = r
		}
	}
	for _, gp := range plans {
		a, ok := gp.plan.(*artifactPlan)
		if !ok {
			continue
		}
		r := pushed[gp.change]
		if r == nil {
			continue
		}
		if a.pv.Confirm.CommitOID != r.pv.GitHubOID {
			return ErrChanged
		}
		a.pushed = r.pv.LocalOID
	}
	return nil
}

// noneSending is ErrStillSending when a change of plans has an operation on its way.
func noneSending(tx ReadTx, plans []groupPlan) error {
	for _, gp := range plans {
		s, err := readOps(tx, gp.change)
		if err != nil {
			return err
		}
		if s.blocking || s.counted {
			return ErrStillSending
		}
	}
	return nil
}

// itemPlan is item n of a group, approved by plan (its index).
type itemPlan struct{ n, plan int }

// itemPlans are items' that plans approve: those neither excluded nor approved. Of a label,
// all or none of those are (ErrLabelSplit).
func itemPlans(items []review.GroupItem, plans []groupPlan) ([]itemPlan, error) {
	var out []itemPlan
	taken := map[string]bool{} // by label: whether its first item is approved
	for _, it := range items {
		if it.Excluded() || it.Approved() {
			continue
		}
		at := -1
		for i, gp := range plans {
			if gp.change == it.Change && gp.kind == it.Kind {
				at = i
			}
		}
		if it.Label != "" {
			if first, ok := taken[it.Label]; ok && first != (at >= 0) {
				return nil, i18n.Errorf(tLabelSplitOf, ErrLabelSplit, textfit.OneLine(termsafe.String(it.Label)))
			}
			taken[it.Label] = at >= 0
		}
		if at >= 0 {
			out = append(out, itemPlan{n: it.N, plan: at})
		}
	}
	return out, nil
}

// allSeen is a *NotSeenError with whatever of ops, made of screens, the user has not seen.
func (p *Publish) allSeen(ctx context.Context, tx ReadTx, screens []readmodel.Screen, kinds []screenKind, plans []groupPlan, ops [][]outbox.Op) error {
	m, _, err := tx.RepoMeta()
	if err != nil {
		return err
	}
	var missing []NotSeen
	for i, gp := range plans {
		items, err := kinds[i].seen(ctx, seeing{tx: tx, runs: p.git, change: gp.change, repo: m}, screens[i], ops[i])
		if err != nil {
			return err
		}
		seen, err := sendSeenOf(tx, p.seen, gp.change, items...)
		if err != nil {
			return err
		}
		for _, it := range items {
			if !seen[it.Name()] {
				missing = append(missing, NotSeen{Change: gp.change, Item: it.Name(), Digest: review.SeenDigest(it)})
			}
		}
	}
	if len(missing) > 0 {
		return &NotSeenError{Items: missing}
	}
	return nil
}

// seeing is what the things to have seen are read from: the approval's transaction.
type seeing struct {
	tx     ReadTx
	runs   PushRunsReader
	change review.ChangeID
	repo   review.RepoMeta
}

// seeOps are the things the user must have seen of ops, made in the same transaction of a
// screen: the texts, the commits pushed, and what runs on the push unless all of it is
// usual. What the screen's line says whole (a resolve, a request to review) needs none. An
// operation of a kind not known here is refused.
func seeOps[T readmodel.Screen](ctx context.Context, in seeing, _ T, ops []outbox.Op) ([]review.SendItem, error) {
	var out []review.SendItem
	for _, o := range ops {
		items, err := in.of(ctx, o)
		if err != nil {
			return nil, err
		}
		out = append(out, items...)
	}
	return out, nil
}

// of are seeOps' of one operation.
func (in seeing) of(ctx context.Context, o outbox.Op) ([]review.SendItem, error) {
	switch {
	case o.Kind == outbox.KindPublishStack && o.PublishStack != nil && len(o.PublishStack.Layers) == 1:
		// What publishing it alone asks: that it goes in a stack, the screen's row says whole.
		var out []review.SendItem
		for _, k := range []outbox.Kind{outbox.KindPush, outbox.KindCreatePR} {
			x, ok := o.PublishLayer(0, k)
			if !ok || x.ChangeID != string(in.change) {
				return nil, ErrChanged
			}
			items, err := in.of(ctx, x)
			if err != nil {
				return nil, err
			}
			out = append(out, items...)
		}
		return out, nil
	case o.Kind == outbox.KindPush && o.Push != nil:
		c, err := in.tx.Change(in.change)
		if err != nil {
			return nil, err
		}
		return in.push(ctx, *o.Push, c.BaseOID)
	case o.Kind == outbox.KindPush && o.Respond != nil:
		r := o.Respond
		return in.push(ctx, outbox.PushPayload{PushURL: r.PushURL, Remote: r.Remote, Branch: r.Branch, OID: r.HeadOID, PushRuns: r.PushRuns}, r.GitHubOID)
	case o.Kind == outbox.KindCreatePR && o.Create != nil:
		c := o.Create
		return []review.SendItem{review.SeenPublishItem(c.Owner+"/"+c.Name, c.Base, c.Head, c.Title, c.Body)}, nil
	case o.Kind == outbox.KindUpdatePR && o.Edit != nil:
		e := o.Edit
		var title, body *review.SeenChange
		if e.SetTitle {
			title = &review.SeenChange{Before: e.BeforeTitle, After: e.AfterTitle}
		}
		if e.SetBody {
			body = &review.SeenChange{Before: e.BeforeBody, After: e.AfterBody}
		}
		return []review.SendItem{review.SeenEditItem(e.PRNodeID, title, body)}, nil
	case o.Kind == outbox.KindPutArtifact && o.Artifact != nil:
		a := o.Artifact
		return []review.SendItem{review.SeenArtifactItem(a.PRNodeID, a.ArtifactName, a.AfterBody, a.BeforeNumber, a.BeforeSHA)}, nil
	case o.Kind == outbox.KindResolve, o.Kind == outbox.KindRequest, o.Kind == outbox.KindPendingReview:
		return nil, nil
	case o.Respond != nil:
		switch o.Kind {
		case outbox.KindReply, outbox.KindComment, outbox.KindReviewBody:
			return in.draft(o.Respond.ReplyID, o.Respond.ThreadNodeID, o.Respond.PRNodeID)
		}
	case o.Review != nil:
		r := o.Review
		switch o.Kind {
		case outbox.KindReply, outbox.KindReviewBody:
			return in.draft(r.ReplyID, r.ThreadNodeID, r.PRNodeID)
		case outbox.KindReviewThread:
			if r.Line != nil {
				return in.lines(r.PRNodeID, *r.Line)
			}
		case outbox.KindSubmitReview:
			out, err := in.lines(r.PRNodeID, r.Lines...)
			if err != nil || r.ReplyID == "" {
				return out, err
			}
			body, err := in.draft(r.ReplyID, "", r.PRNodeID)
			return append(out, body...), err
		}
	}
	return nil, i18n.Errorf(tUnknownSeen, string(o.Kind))
}

// push are the commits pushed over from (GitHub's head or, before the pull request, the
// base), and what runs on the push when it is not all usual: read again, and the very ones
// approved.
func (in seeing) push(ctx context.Context, o outbox.PushPayload, from string) ([]review.SendItem, error) {
	out := []review.SendItem{review.SeenPushItem(in.repo.Repo(), o.Branch, from, o.OID)}
	runs, err := in.runs.PushRuns(ctx, o.Remote)
	if err != nil {
		return nil, changedBy(pushRunsWhat, err)
	}
	if outbox.PushRunsDigest(runs) != o.PushRuns {
		return nil, ErrChanged
	}
	if !readmodel.OnlyUsualRuns(runs, o.Remote, o.PushURL) {
		out = append(out, review.SeenPushRunsItem(o.PushRuns))
	}
	return out, nil
}

// draft is the draft replyID as it is written (what yugao adds to it when sent is not part
// of what is seen), with where it goes: the review thread threadNode, or the conversation of
// the pull request prNode.
func (in seeing) draft(replyID, threadNode, prNode string) ([]review.SendItem, error) {
	r, ok, err := in.tx.Reply(replyID)
	if err != nil {
		return nil, err
	}
	if !ok || r.ChangeID != in.change {
		return nil, ErrChanged
	}
	if threadNode != "" {
		return []review.SendItem{review.SeenReplyItem(r.ThreadID, threadNode, r.Body)}, nil
	}
	c, err := in.tx.Change(in.change)
	if err != nil {
		return nil, err
	}
	if c.IsTheirs() {
		return []review.SendItem{review.SeenReviewItem(prNode, r.Body)}, nil
	}
	return []review.SendItem{review.SeenCommentItem(r.ThreadID, prNode, r.Body)}, nil
}

// lines are the line comments ls of a review of the pull request prNode.
func (in seeing) lines(prNode string, ls ...outbox.ReviewLine) ([]review.SendItem, error) {
	var out []review.SendItem
	for _, l := range ls {
		r, ok, err := in.tx.Reply(l.ReplyID)
		if err != nil {
			return nil, err
		}
		if !ok || r.ChangeID != in.change || string(r.ThreadID) != l.ThreadID {
			return nil, ErrChanged
		}
		out = append(out, review.SeenLineItem(r.ThreadID, prNode, l.Path, l.Side, l.StartLine, l.Line, r.Body))
	}
	return out, nil
}

// seeReview are seeOps', and the agent's proposal when the review is submitted as the kind
// it proposes and the user did not pick it. A kind that came from elsewhere (a proposal
// rewritten or taken away since) is ErrChanged, but for a comment, which the screen opens
// with.
func seeReview(ctx context.Context, in seeing, pv readmodel.ReviewPreview, ops []outbox.Op) ([]review.SendItem, error) {
	out, err := seeOps(ctx, in, pv, ops)
	if err != nil || pv.EventPicked {
		return out, err
	}
	for _, o := range ops {
		if o.Kind != outbox.KindSubmitReview {
			continue
		}
		c, err := in.tx.Change(in.change)
		if err != nil {
			return nil, err
		}
		s, err := readOps(in.tx, in.change)
		if err != nil {
			return nil, err
		}
		p, ok, err := in.tx.ReviewProposal(in.change)
		if err != nil {
			return nil, err
		}
		event := o.Review.Event
		if ok {
			if now := proposalView(p, c, s); now.Used() && now.Event == event {
				out = append(out, review.SeenVerdictItem(o.Review.PRNodeID, p))
				continue
			}
		}
		if event != readmodel.ReviewComment || pv.Proposal.Used() && pv.Proposal.Event == event {
			return nil, ErrChanged
		}
	}
	return out, nil
}
