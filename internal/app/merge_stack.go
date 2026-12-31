package app

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// Merging the pull requests of a GitHub stack at once (openspec/changes/archive/2026-12-25-stacked-prs
// design-github.md 3 章): from the bottom up to the one chosen, approved once and asked of
// GitHub once. GitHub merges in its own time: the operation waits (outbox.Waiting) until the
// pull requests say what became of it, and the send lock is held only for each look.

// The texts of the merge of a stack.
var (
	tStackLowerOthers = i18n.New("merge できません: 下の #%d は %s の PR です。GitHub で merge します (o で開く)",
		"cannot merge: #%d below is %s's pull request. Merge it on GitHub (o opens it)")
	tStackLowerNotMine = i18n.New("merge できません: 下にほかの人の PR があります", "cannot merge: a pull request below is another person's")
	tStackLowerNotHere = i18n.New("merge できません: 下の #%d を先に yugao で開きます", "cannot merge: open #%d below in yugao first")
	tStackUnreadable   = i18n.New("merge できません: GitHub の stack の並びを全部は読めませんでした", "cannot merge: could not read all of the stack on GitHub")
	tStackBottomWhy    = i18n.New("いちばん下の #%d: %s", "#%d at the bottom: %s")
	tStackAlone        = i18n.New("GitHub の stack の merge は、まとめての承認には入れられません。その画面で承認します (TUI は M)",
		"the merge of a GitHub stack cannot be approved in a group; approve it on its own screen (M in the TUI)")
	tStackWhyOthers  = i18n.New("%s の PR です", "%s's pull request")
	tStackWhyNotHere = i18n.New("yugao に取り込んでいません", "not taken into yugao")
	tStackWhyBelow   = i18n.New("下の段がそろっていません", "a layer below is not ready")
	tStackWhyNotOn   = i18n.New("下の #%d の今の先頭の上に載っていません。先に積み直してください (TUI の b)", "not on the head of #%d below; stack it again first (b in the TUI)")
	tStackWhyTooMany = i18n.New("一度に merge するのは %d 枚までです", "at most %d are merged at once")
	tStackUnread     = i18n.New("24 時間、merge の結果を GitHub で読めませんでした。GitHub で確かめて、捨ててください (%s)", "GitHub has not said for 24 hours what became of the merge; look on GitHub, then discard it (%s)")
	tStackQueued     = i18n.New("GitHub の merge queue に入っています", "in GitHub's merge queue")
)

// ErrStackAlone is the merge of a stack asked for in a group: how many layers go in is
// chosen on its own screen.
var ErrStackAlone = i18n.Errorf(tStackAlone)

// errStackLowerOthers is a stack with another person's pull request under the one to merge
// (stackLowerOthers says whose).
var errStackLowerOthers = i18n.Errorf(tStackLowerNotMine)

// stackLowerOthers is errStackLowerOthers of pull request number, author's.
func stackLowerOthers(number int, author string) error {
	return &keyedError{errStackLowerOthers, i18n.Errorf(tStackLowerOthers, number, termsafe.TextOf(author))}
}

// StackReader is what the screen to merge reads of a stack.
type StackReader interface {
	// StackPulls reads the pull requests of ids, and the stack that of is in.
	StackPulls(ctx context.Context, ids []string, of string) (outbox.StackState, error)
}

// StackRemote is what the merge of a stack asks of GitHub, one call each.
type StackRemote interface {
	StackState(ctx context.Context, v outbox.Verified) outbox.StackState
	AskMerge(ctx context.Context, v outbox.Verified) outbox.AskedMerge
	AskedMerge(ctx context.Context, v outbox.Verified) outbox.AskedMerge
}

// The screen (PrepareMerge).

// prepareStack is the screen to merge change c with the layers under it of the GitHub stack
// it is in (design-github.md 3.1). false: GitHub has it in no stack now. The layers up to c
// must be the user's own and in yugao, or the screen does not open; each is checked as the
// merge of one is, and only those whose lower ones are all ready can be chosen.
func (p *Publish) prepareStack(ctx context.Context, by actor.Actor, c review.Change, snap review.PRSnapshot) (readmodel.MergePreview, bool, error) {
	var out readmodel.MergePreview
	st, err := p.remote.StackPulls(ctx, []string{snap.NodeID}, snap.NodeID)
	if err != nil {
		return out, false, err
	}
	if st.Number == 0 {
		return out, false, nil
	}
	left := slices.DeleteFunc(slices.Clone(st.Pulls), func(x outbox.StackPull) bool { return x.State != review.PROpen })
	at := slices.IndexFunc(left, func(x outbox.StackPull) bool { return x.NodeID == snap.NodeID })
	if !st.Whole || at < 0 {
		return out, false, i18n.Errorf(tStackUnreadable)
	}
	stack := &readmodel.MergeStack{Number: st.Number}
	base := st.Base
	var found bool
	ready := true
	for i, x := range left {
		l := readmodel.MergeStackLayer{Number: x.Number, PRNodeID: x.NodeID, Title: termsafe.TextOf(x.Title), Author: termsafe.TextOf(x.Author),
			Head: termsafe.TextOf(x.Branch), HeadOID: x.HeadOID}
		id, err := p.layerChange(ctx, x)
		if err != nil {
			return out, false, err
		}
		var why error
		switch {
		case !x.Mine && i <= at:
			return out, false, stackLowerOthers(x.Number, x.Author)
		case id == "" && i <= at:
			return out, false, i18n.Errorf(tStackLowerNotHere, x.Number)
		case !x.Mine:
			why = i18n.Errorf(tStackWhyOthers, termsafe.TextOf(x.Author))
		case id == "":
			why = i18n.Errorf(tStackWhyNotHere)
		case i >= outbox.MaxMergeLayers:
			why = i18n.Errorf(tStackWhyTooMany, outbox.MaxMergeLayers)
		case !ready:
			why = i18n.Errorf(tStackWhyBelow)
		default:
			l.ChangeID = string(id)
			var pv readmodel.MergePreview
			pv, why, err = p.prepareLayer(ctx, by, id, x, base)
			if i > 0 && why == nil && err == nil {
				why, err = p.onBelow(ctx, left[i-1], x)
			}
			switch {
			case err != nil && i <= at:
				return out, false, err
			case err != nil:
				why = err // one above: it is only left
			case why == nil:
				l.Approvers, l.ReviewDecision, l.ChecksState, l.FailedChecks = pv.Approvers, pv.ReviewDecision, pv.ChecksState, pv.FailedChecks
				l.Warnings, l.Reapprove = pv.Warnings, pv.Reapprove
				l.Threads, l.Open, err = p.local().localThreads(ctx, id)
				if err != nil {
					return out, false, err
				}
				if !found {
					out, found = pv, true // the repository's, the base's and the methods are the bottom's
				}
				stack.Max = i + 1
			}
		}
		if why != nil {
			if i == 0 {
				var b *MergeBlockedError
				if errors.As(why, &b) {
					return out, false, i18n.Errorf(tStackBottomWhy, x.Number, b)
				}
				return out, false, why
			}
			ready = false
			l.Why = termsafe.TextOf(i18n.Message(i18n.Default(), why))
		}
		stack.Layers = append(stack.Layers, l)
		base = x.Branch
	}
	stack.Merging = min(at+1, stack.Max)
	out.ChangeID, out.Number, out.PRNodeID = string(c.ID), snap.Number, snap.NodeID
	out.Head, out.HeadOID = termsafe.TextOf(c.HeadBranch), snap.HeadOID
	out.Base = termsafe.TextOf(st.Base)
	out.Warnings, out.Notes, out.Reapprove = []termsafe.Text{}, []termsafe.Text{}, false
	out.Stack = stack
	viewer, err := p.remote.Viewer(ctx)
	if err != nil {
		return readmodel.MergePreview{}, false, err
	}
	out.Viewer, out.ViewerID = termsafe.TextOf(viewer.Login), viewer.ID
	return out, true, nil
}

// layerChange is the live change of the user's own linked to pull request x, by a link
// that checks out ("": none).
func (p *Publish) layerChange(ctx context.Context, x outbox.StackPull) (review.ChangeID, error) {
	var id review.ChangeID
	err := p.store.View(ctx, func(tx ReadTx) error {
		id = ""
		m, _, err := tx.RepoMeta()
		if err != nil {
			return err
		}
		cs, err := tx.Changes()
		if err != nil {
			return err
		}
		for _, c := range cs {
			if !c.IsTheirs() && c.State == review.StatePublished && c.PRNumber == x.Number && c.PRNodeID == x.NodeID && linkVerified(p.linker, c, m) {
				id = c.ID
				return nil
			}
		}
		return nil
	})
	return id, err
}

// prepareLayer checks change id, the layer x on base, as the screen to merge it alone would
// (PrepareMerge), its pull request read again. why: it cannot go in as it is.
func (p *Publish) prepareLayer(ctx context.Context, by actor.Actor, id review.ChangeID, x outbox.StackPull, base string) (pv readmodel.MergePreview, why, err error) {
	if _, err := p.refresh(ctx, by, id); err != nil {
		return pv, nil, err
	}
	_, read, err := p.sync.ReadForSend(ctx, by, id)
	if err != nil {
		return pv, nil, err
	}
	c, m, s, err := p.local().load(ctx, id)
	if err != nil {
		return pv, nil, err
	}
	if err := canMergeChange(c); err != nil {
		return pv, err, nil
	}
	snap := read.Snapshot
	switch {
	case !samePR(p.linker, c, m, shownPR{Owner: m.Owner, Name: m.Name, Number: snap.Number, NodeID: snap.NodeID}):
		return pv, review.ErrLinkUnverified, nil
	case snap.State != review.PROpen:
		return pv, ErrPRNotOpen, nil
	case review.BaseDiffers(c.BaseBranch, snap.BaseBranch):
		return pv, review.ErrBaseMoved, nil
	case c.BaseBranch != base || c.HeadBranch != x.Branch || snap.HeadOID != x.HeadOID:
		return pv, ErrChanged, nil // GitHub moved between the two readings
	}
	pv, err = p.local().localMerge(ctx, c, m, s, snap)
	var b *MergeBlockedError
	if errors.As(err, &b) {
		return pv, b, nil
	}
	if err == nil {
		pv.BaseFollowed, err = baseFollowed(ctx, p.store, c.ID, c.BaseBranch)
	}
	return pv, nil, err
}

// onBelow is why layer x cannot go in with below, the one right under it: x is not on
// below's head. GitHub says of such a layer that it can be merged (CLEAN), then merges none
// of them ("Stack needs to be rebased"). Both heads are here: prepareLayer compared them with
// the local branches.
func (p *Publish) onBelow(ctx context.Context, below, x outbox.StackPull) (why, err error) {
	on, err := p.git.IsAncestor(ctx, below.HeadOID, x.HeadOID)
	if err != nil || on {
		return nil, err
	}
	return i18n.Errorf(tStackWhyNotOn, below.Number), nil
}

// The approval (mergePlan).

// top is the change the operation goes with: the topmost layer to merge.
func stackTop(pv readmodel.MergePreview) (review.ChangeID, error) {
	s := pv.Stack
	if s == nil || s.Merging < 1 || s.Merging > s.Max || s.Max > len(s.Layers) || s.Merging > outbox.MaxMergeLayers {
		return "", ErrChanged
	}
	id, err := review.ParseChangeID(s.Layers[s.Merging-1].ChangeID)
	if err != nil {
		return "", ErrChanged
	}
	return id, nil
}

// buildStack compares the layers the screen showed with the changes and git as they are
// now, and makes the operation of their merge.
func (pl *mergePlan) buildStack(ctx context.Context, tx ReadTx, by actor.Actor) ([]outbox.Op, opsState, error) {
	p, pv := pl.p, pl.pv
	m, _, err := tx.RepoMeta()
	if err != nil {
		return nil, opsState{}, err
	}
	pay := outbox.MergePayload{Owner: m.Owner, Name: m.Name, BaseBranch: pv.Base.String(), BaseRepo: m.Owner + "/" + m.Name, Method: pv.Method,
		Stack: pv.Stack.Number}
	if !strings.EqualFold(pay.BaseRepo, pv.BaseRepo.String()) {
		return nil, opsState{}, ErrChanged
	}
	var all []outbox.Op // of every layer, each once: what the approval throws away
	seen := map[string]bool{}
	base := pv.Base.String()
	if pv.Cleanup != nil && len(pv.Cleanup.Items) > 0 && pv.Cleanup.In != pv.Stack.Merging {
		return nil, opsState{}, ErrChanged // what is cleaned up would not be of the layers that go in
	}
	for i, l := range pv.Stack.Layers[:pv.Stack.Merging] {
		id, err := review.ParseChangeID(l.ChangeID)
		if err != nil {
			return nil, opsState{}, ErrChanged
		}
		c, err := tx.Change(id)
		if err != nil {
			return nil, opsState{}, err
		}
		if err := canMergeChange(c); err != nil {
			return nil, opsState{}, err
		}
		if c.IsTheirs() {
			return nil, opsState{}, ErrChanged
		}
		if c.Turn != review.TurnUser {
			return nil, opsState{}, i18n.Errorf(tWhyAgentTurn)
		}
		if id != pl.id && by != actor.UserTUI { // (queue looks at pl's own, and at all of them in the TUI)
			if err := inGroup(ctx, tx, p.git, id, readmodel.ScreenMerge); err != nil {
				return nil, opsState{}, err
			}
		}
		s, err := readOps(tx, id)
		if err != nil {
			return nil, opsState{}, err
		}
		if _, blocked := mergeOps(s); blocked {
			return nil, opsState{}, whyStackLeft(s.all, whyUnfinished)
		}
		for _, o := range s.all {
			if !seen[o.ID] {
				seen[o.ID] = true
				all = append(all, o)
			}
		}
		if !samePR(p.linker, c, m, shownPR{Owner: pv.Owner, Name: pv.Name, Number: l.Number, NodeID: l.PRNodeID}) ||
			c.HeadBranch != l.Head.String() || c.BaseBranch != base {
			return nil, opsState{}, ErrChanged
		}
		local, err := p.git.BranchOID(ctx, c.HeadBranch)
		if err != nil || local != l.HeadOID {
			return nil, opsState{}, ErrChanged
		}
		link := review.LinkOf(c, m)
		pay.Layers = append(pay.Layers, outbox.MergeLayer{Number: link.Number, PRNodeID: link.NodeID, Branch: c.HeadBranch, HeadOID: local, ChangeID: string(id),
			Cleanup: cleanupOfLayer(pv, i+1)})
		pay.Number, pay.PRNodeID, pay.Branch, pay.HeadOID = link.Number, link.NodeID, c.HeadBranch, local
		base = c.HeadBranch
	}
	ops, err := outbox.NewMergeApproval(outbox.MergeApproval{ChangeID: string(pl.id), ApprovalID: pl.apID, ID: pl.opID, DeleteIDs: pl.delIDs, By: by, At: pl.now,
		Viewer: outbox.Viewer{ID: pv.ViewerID, Login: pv.Viewer.String()}, Merge: pay})
	return ops, opsState{all: all}, err
}

// The sending.

// sendStack sends j's operation, the merge of a stack's layers (design-github.md 3.3),
// verified by sendOne: done already, it is recorded; not what was approved, nothing is
// asked; else GitHub is asked once. One that may have been asked for before (no answer was
// read) is never held for what changed since: GitHub may be at it, so it waits, and the pull
// requests tell what became of it (3.4).
func (p *sender) sendStack(ctx context.Context, j sendJob) (bool, string, error) {
	o, res := j.v.Op(), j.res
	ap := *o.Merge
	differs := func(r outbox.Report) (bool, string, error) {
		if o.Verify && (r.Outcome == outbox.Moved || r.Outcome == outbox.BaseMoved) {
			r = outbox.Report{Outcome: outbox.Asked, Message: r.Message}
		}
		return p.finish(ctx, o, r, res)
	}
	st := p.remote.StackState(ctx, j.v)
	if st.Failed != nil {
		return differs(*st.Failed)
	}
	if r, done := outbox.StackMerged(ap, st); done {
		return p.finish(ctx, o, r, res)
	}
	if !outbox.LayersMatch(o) || outbox.MergeDigest(ap, o.Viewer.ID) != o.Digest {
		return p.finish(ctx, o, outbox.Report{Outcome: outbox.Moved, Message: outbox.ErrBadSignature.Error()}, res)
	}
	cur, why, err := p.stackNow(ctx, o)
	if err != nil {
		return false, "", err
	}
	if why != "" {
		return differs(outbox.Report{Outcome: outbox.Moved, Message: why})
	}
	if outbox.MergeDigest(cur, o.Viewer.ID) != o.Digest {
		return differs(outbox.Report{Outcome: outbox.Moved, Message: changedAfter(joined(outbox.MergeChanges(ap, cur)))})
	}
	if r := p.viewerNow(ctx, o); r != nil {
		return differs(*r)
	}
	if r, moved := outbox.StackCheck(ap, st); moved {
		if r.Outcome == outbox.BaseMoved && o.Tried() {
			r.Outcome = outbox.Moved // it was sent once: not thrown away
		}
		return differs(r)
	}
	return p.sendNow(ctx, j, o)
}

// stackNow is o's payload as the store and git have its layers now. why: a layer is no
// longer what may be merged.
func (p *sender) stackNow(ctx context.Context, o outbox.Op) (cur outbox.MergePayload, why string, err error) {
	l := i18n.Default()
	cur = *o.Merge
	cur.Layers = nil
	var cs []review.Change
	var m review.RepoMeta
	if err := p.store.View(ctx, func(tx ReadTx) error {
		cs = nil
		var err error
		if m, _, err = tx.RepoMeta(); err != nil {
			return err
		}
		for _, x := range o.Merge.Layers {
			id, err := storedChange(x.ChangeID)
			if err != nil {
				return err
			}
			c, err := tx.Change(id)
			if err != nil {
				return err
			}
			cs = append(cs, c)
		}
		return nil
	}); err != nil {
		return cur, "", err
	}
	cur.Owner, cur.Name, cur.BaseRepo = m.Owner, m.Name, m.Owner+"/"+m.Name
	for i, c := range cs {
		if canMergeChange(c) != nil || c.IsTheirs() || !linkVerified(p.linker, c, m) {
			return cur, tLinkChanged.In(l), nil
		}
		if i == 0 {
			cur.BaseBranch = c.BaseBranch
		} else if c.BaseBranch != cs[i-1].HeadBranch {
			return cur, changedAfter(tWhyBaseMoved.In(l)), nil
		}
		local, err := p.git.BranchOID(ctx, c.HeadBranch)
		if err != nil {
			return cur, changedAfterErr(err), nil
		}
		link := review.LinkOf(c, m)
		cur.Layers = append(cur.Layers, outbox.MergeLayer{Number: link.Number, PRNodeID: link.NodeID, Branch: c.HeadBranch, HeadOID: local, ChangeID: string(c.ID),
			Cleanup: o.Merge.Layers[i].Cleanup}) // chosen at the approval; looked at again when it is done
		cur.Number, cur.PRNodeID, cur.Branch, cur.HeadOID = link.Number, link.NodeID, c.HeadBranch, local
	}
	return cur, "", nil
}

// askStack asks GitHub for the merge of v, and says what came of the asking.
func (p *sender) askStack(ctx context.Context, v outbox.Verified) outbox.Report {
	var r StackRemote = p.remote
	a := r.AskMerge(ctx, v)
	switch {
	case a.Failed != nil:
		return *a.Failed
	case a.Status == outbox.AskPending:
		return outbox.Report{Outcome: outbox.Asked, RequestRef: a.Ref}
	case a.Status == outbox.AskQueued:
		return outbox.Report{Outcome: outbox.Asked, Message: tStackQueued.In(i18n.Default())}
	}
	// GitHub says it is over: the pull requests tell.
	st := r.StackState(ctx, v)
	if st.Failed == nil {
		if done, ok := outbox.StackMerged(*v.Op().Merge, st); ok {
			return done
		}
		if a.Status == outbox.AskFailed {
			return outbox.StackEnd(*v.Op().Merge, st, a.Message)
		}
	}
	return outbox.Report{Outcome: outbox.Asked}
}

// How long the pull requests may not say yet what became of a merge GitHub no longer tells
// of: goneGrace, of a request it had and forgot (24 hours after its last change);
// unknownGrace, of one with no id to ask after (the answer was lost, or it went to the merge
// queue), which GitHub may still be at.
const (
	goneGrace    = time.Minute
	unknownGrace = 10 * time.Minute
)

// unreadGrace is how long GitHub, reached, may give no reading of a merge it was asked for
// before the operation is held, for the user to throw away: as long as GitHub keeps such a
// request. It is never asked for again without a reading: approving it anew reads first.
const unreadGrace = 24 * time.Hour

// look is what one look at a merge GitHub was asked for found.
type look struct {
	r     outbox.Report
	ended bool // with r
	// msg is why it is not known yet, in words ("" while GitHub is at it).
	msg string
	// GitHub was reached and gave no reading (unread), or was not reached (away): what was
	// noted of the readings stays as it is.
	unread, away bool
}

// notRead is the look that failed with r.
func notRead(r outbox.Report) look {
	return look{msg: r.Message, unread: r.Outcome != outbox.NotSent, away: r.Outcome == outbox.NotSent}
}

// unreadSince is since when o cannot be read, after look l.
func (l look) unreadSince(o outbox.Op, now time.Time) time.Time {
	switch {
	case l.away:
		return o.Result.UnreadSince
	case !l.unread:
		return time.Time{}
	case o.Result.UnreadSince.IsZero():
		return now
	}
	return o.Result.UnreadSince
}

// lookAsked looks once at each operation that waits for GitHub, and ends those of which the
// pull requests say what became (design-github.md 3.3 の 4・5, 3.4). What cannot be read
// leaves it waiting, to be looked at again. The send lock is held by the caller.
func (p *sender) lookAsked(ctx context.Context, res *readmodel.SendResult) error {
	var ops []outbox.Op
	approvals := map[string][]outbox.Op{}
	if err := p.store.View(ctx, func(tx ReadTx) error {
		var err error
		if ops, err = tx.OpsInState(outbox.Waiting); err != nil {
			return err
		}
		for _, o := range ops {
			if approvals[o.ApprovalID], err = tx.OpsOfApproval(o.ApprovalID); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		return err
	}
	for _, o := range ops {
		v, err := p.core().verify(o, approvals[o.ApprovalID])
		if err == nil {
			if o = v.Op(); o.Merge == nil || !o.Merge.IsStack() || !outbox.LayersMatch(o) || outbox.MergeDigest(*o.Merge, o.Viewer.ID) != o.Digest {
				err = outbox.ErrBadSignature
			}
		}
		var l look
		switch {
		case errors.Is(err, outbox.ErrBadSignature), errors.Is(err, outbox.ErrRevoked):
			l = look{r: outbox.Report{Outcome: outbox.Moved, Message: verifyMessage(err)}, ended: true}
		case err != nil:
			l = look{msg: verifyMessage(err), away: true}
		default:
			l = p.whatCame(ctx, v)
		}
		since := l.unreadSince(o, p.now())
		if !l.ended && l.unread && p.now().Sub(since) >= unreadGrace {
			l = look{r: outbox.Report{Outcome: outbox.Moved, Message: tStackUnread.F(i18n.Default(), l.msg)}, ended: true}
		}
		if l.ended {
			_, why, ferr := p.finish(ctx, o, l.r, res)
			switch {
			case ferr != nil:
				return ferr
			case why == "":
			case errors.Is(err, outbox.ErrBadSignature): // (whose it is cannot be told)
				res.Stopped, res.StoppedElse = why, why
			default:
				res.Stopped = why
				res.Stops = append(res.Stops, readmodel.SendStop{Changes: outbox.ChangesOf(o), Why: why})
			}
			continue
		}
		if err := p.noteWaiting(ctx, o, l.msg, since); err != nil {
			return err
		}
	}
	return nil
}

// whatCame is what became of the merge GitHub was asked for as v.
func (p *sender) whatCame(ctx context.Context, v outbox.Verified) look {
	var gh StackRemote = p.remote
	o := v.Op()
	ap := *o.Merge
	a := outbox.AskedMerge{Status: outbox.AskForgotten}
	if o.RequestRef != "" {
		a = gh.AskedMerge(ctx, v)
	}
	grace := goneGrace
	if o.RequestRef == "" {
		grace = unknownGrace
	}
	queued := tStackQueued.In(i18n.Default())
	if a.Failed == nil {
		switch a.Status {
		case outbox.AskPending:
			return look{}
		case outbox.AskQueued:
			return look{msg: queued}
		}
	}
	st := gh.StackState(ctx, v)
	if st.Failed != nil {
		return notRead(*st.Failed)
	}
	if r, ok := outbox.StackMerged(ap, st); ok {
		return look{r: r, ended: true}
	}
	switch {
	case a.Failed != nil:
		return notRead(*a.Failed)
	case a.Status == outbox.AskFailed:
		return look{r: outbox.StackEnd(ap, st, a.Message), ended: true}
	case a.Status == outbox.AskMerged:
		return look{} // the pull requests do not say so yet
	case outbox.StackQueued(ap, st):
		return look{msg: queued}
	case p.now().Sub(o.UpdatedAt) < grace: // (a look does not move it)
		return look{msg: o.Result.Message}
	}
	return look{r: outbox.StackEnd(ap, st, ""), ended: true}
}

// noteWaiting keeps msg, and since when o cannot be read, with o, which waits still.
func (p *sender) noteWaiting(ctx context.Context, o outbox.Op, msg string, since time.Time) error {
	if o.Result.Message == msg && o.Result.UnreadSince.Equal(since) {
		return nil
	}
	return p.store.Update(ctx, func(tx Tx) error {
		cur, err := tx.Op(o.ID)
		if err != nil || cur.State != outbox.Waiting {
			return err
		}
		cur.Note(msg)
		cur.Result.UnreadSince = since
		return tx.UpdateOp(cur)
	})
}

// recordLayers records the layers GitHub merged of a stack's merge, each as the merge of
// one is, in the transaction that records the operation.
func recordLayers(tx Tx, r outbox.Report, now time.Time) error {
	if r.Stack == nil {
		return nil
	}
	for _, l := range r.Stack.Merged {
		if err := recordMerged(tx, l.ChangeID, now); err != nil {
			return err
		}
	}
	return nil
}

// tellLayers tells of the same layers.
func tellLayers(res *readmodel.SendResult, p outbox.MergePayload, r outbox.Report) {
	if r.Stack == nil {
		return
	}
	for _, l := range r.Stack.Merged {
		res.Merged = append(res.Merged, l.ChangeID)
		res.Made = append(res.Made, readmodel.MergeMade{ChangeID: l.ChangeID, Number: l.Number, Base: termsafe.VisibleText(p.BaseBranch),
			Method: readmodel.MethodWord(p.Method), Commit: l.Commit})
	}
}

// tellWaiting fills what still waits for GitHub: the changes of every layer.
func (p *sender) tellWaiting(ctx context.Context, res *readmodel.SendResult) error {
	return p.store.View(ctx, func(tx ReadTx) error {
		res.Waiting = nil
		ops, err := tx.OpsInState(outbox.Waiting)
		for _, o := range ops {
			res.Waiting = append(res.Waiting, outbox.ChangesOf(o)...)
		}
		return err
	})
}

// How long GitHub's result is waited for: a look after a second, then ever later up to
// every ten, and no more after two minutes (the next send, or the next follow, goes on).
const (
	followFirst = time.Second
	followMost  = 10 * time.Second
	followFor   = 2 * time.Minute
)

// WithPauseForTests replaces the wait between two looks at a merge (and between two tries
// of a send such a look held up), so that no test waits by the clock.
func (p *Publish) WithPauseForTests(f func(ctx context.Context, d time.Duration) error) *Publish {
	p.pause = f
	return p
}

// FollowMerges looks at what GitHub was asked to merge until one of them ended, or followFor
// passed (SendResult.Waiting has what still waits). The send lock is held for each
// look only, so that other changes are sent meanwhile.
func (p *Publish) FollowMerges(ctx context.Context) (readmodel.SendResult, error) {
	var res readmodel.SendResult
	every := followFirst
	for waited := time.Duration(0); waited < followFor; {
		if err := p.pause(ctx, every); err != nil {
			return res, err
		}
		waited += every
		every = min(every*2, followMost)
		if err := p.sender().lookOnce(ctx, &res); err != nil {
			return res, err
		}
		if len(res.Waiting) == 0 || len(res.Merged) > 0 || res.Stopped != "" {
			break
		}
	}
	return res, nil
}

// MergesLeft reports whether a send has to go on with the merge of a stack approved earlier
// (by a process that ended, too): GitHub is at it, or the branch of its topmost layer waits.
// The browser's server asks, so that it sends again; nothing is written.
func (p *Publish) MergesLeft(ctx context.Context) (left bool, err error) {
	err = p.store.View(ctx, func(tx ReadTx) error {
		left = false
		ops, err := tx.OpsInState(outbox.Waiting)
		if err != nil || len(ops) > 0 {
			left = len(ops) > 0
			return err
		}
		if ops, err = tx.OpsInState(outbox.Pending); err != nil {
			return err
		}
		for _, o := range ops {
			if o.Kind != outbox.KindDeleteBranch {
				continue
			}
			all, err := tx.OpsOfApproval(o.ApprovalID)
			if err != nil {
				return err
			}
			if i := mergeAmong(all); i >= 0 && all[i].State == outbox.Done && all[i].Merge != nil && all[i].Merge.IsStack() {
				left = true
				return nil
			}
		}
		return nil
	})
	return left, err
}

// SyncAbove reads again each pull request of the user's own that was last read to be on the
// branch of one merged: GitHub puts it on the stack's base in its own time, and only then
// is that branch deleted (waitsForUpper). It is the browser's (user:web only), after the
// merge of a stack approved there; the TUI syncs what it shows.
func (p *Publish) SyncAbove(ctx context.Context, by actor.Actor) error {
	if by != actor.UserWeb {
		return ErrWebOnly
	}
	if err := actor.Check(by, actor.OpSync); err != nil {
		return err
	}
	if p.sync == nil {
		return ErrLinkNoReader
	}
	var above []review.ChangeID
	err := p.store.View(ctx, func(tx ReadTx) error {
		above = nil
		all, err := tx.Changes()
		if err != nil {
			return err
		}
		merged, on := map[string]bool{}, map[review.ChangeID]string{}
		for _, c := range all {
			if c.IsTheirs() || c.PRNumber == 0 {
				continue
			}
			snap, ok, err := tx.PRSnapshot(c.ID)
			switch {
			case err != nil:
				return err
			case ok && c.State == review.StateClosed && snap.State == review.PRMerged:
				merged[c.HeadBranch] = true
			case ok && c.State == review.StatePublished && snap.State == review.PROpen:
				on[c.ID] = snap.BaseBranch
			}
		}
		for _, c := range all {
			if b, ok := on[c.ID]; ok && merged[b] {
				above = append(above, c.ID)
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	var errs []error
	for _, id := range above {
		_, _, err := p.sync.syncRead(ctx, by, id, syncRun{force: true, expect: anyRepo()})
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

// lookOnce is lookAsked holding the send lock. While another process sends, what waits is
// only read.
func (p *sender) lookOnce(ctx context.Context, res *readmodel.SendResult) error {
	unlock, err := p.lock.LockSend(ctx)
	switch {
	case errors.Is(err, ErrSendBusy):
	case err != nil:
		return err
	default:
		err := p.lookAsked(ctx, res)
		unlock()
		if err != nil {
			return err
		}
	}
	return p.tellWaiting(ctx, res)
}
