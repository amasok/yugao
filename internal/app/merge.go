package app

import (
	"context"
	"strings"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// Merging a published change's pull request (openspec/changes/archive/2026-12-04-review-response design.md
// 5.5, 6.6, spec pr-publish): the confirmation screen (PrepareMerge) opens only when what
// the sync it runs read says the pull request may be merged, and keeps what GitHub gave in
// memory; the user's approval (ApproveMerge) is checked against the store and git in one
// transaction; and the merge (sendMerge, from Send) reads the pull request again before
// its fingerprint, and goes with the approved head as expectedHeadOid.

// MergeRemote is what merging asks of GitHub besides Remote (ghsync.Sender).
type MergeRemote interface {
	PullRequestState(ctx context.Context, o outbox.Op) outbox.PRState
	Merge(ctx context.Context, o outbox.Op) outbox.Report
}

// MergeBlockedError is the merge screen refused: what is not as it must be, in words.
// Reasons are the reasons written in i18n.Default() as it was made; Localize writes them in
// the language asked.
type MergeBlockedError struct {
	Reasons []string
	why     []error // the reasons, as errors of pairs
}

// mergeBlocked is the MergeBlockedError of why.
func mergeBlocked(why []error) *MergeBlockedError {
	e := &MergeBlockedError{why: why}
	for _, w := range why {
		e.Reasons = append(e.Reasons, i18n.Message(i18n.Default(), w))
	}
	return e
}

func (e *MergeBlockedError) Error() string { return e.Localize(i18n.Default()) }

// Localize writes the error in l.
func (e *MergeBlockedError) Localize(l i18n.Lang) string {
	rs := e.Reasons
	if len(e.why) > 0 {
		rs = make([]string, len(e.why))
		for i, w := range e.why {
			rs[i] = i18n.Message(l, w)
		}
	}
	return tMergeBlocked.F(l, strings.Join(rs, tReasonsJoin.In(l)))
}

// Why the merge screen does not open (design.md 5.5): compared as values.
var (
	whyDraft          = i18n.Errorf(tWhyDraft)
	whyAgentTurn      = i18n.Errorf(tWhyAgentTurn)
	whyUnpushed       = i18n.Errorf(tWhyUnpushed)
	whyGitHubAhead    = i18n.Errorf(tWhyGitHubAhead)
	whyHeadsDiffer    = i18n.Errorf(tWhyHeadsDiffer)
	whyNoHead         = i18n.Errorf(tWhyNoHead)
	whyUnfinished     = i18n.Errorf(tWhyUnfinished)
	whyChanges        = i18n.Errorf(tWhyChanges)
	whyBlocked        = i18n.Errorf(tWhyBlocked)
	whyBehind         = i18n.Errorf(tWhyBehind)
	whyDirty          = i18n.Errorf(tWhyDirty)
	whyUnknown        = i18n.Errorf(tWhyUnknown)
	whyNotMergeable   = i18n.Errorf(tWhyNotMergeable)
	whyChecks         = i18n.Errorf(tWhyChecks)
	whyReviewRequired = i18n.Errorf(tWhyReviewReq)
	whyNoMethod       = i18n.Errorf(tWhyNoMethod)
	whyBaseMoved      = i18n.Errorf(tWhyBaseMoved)
)

// mergeOps tells whether a change's operations let a merge be approved: blocked while one
// is being sent or is to be sent, or one not finished is of another approval; again when
// the unfinished ones are an earlier merge's, held or failed (the approval discards them).
func mergeOps(s opsState) (again, blocked bool) {
	if s.blocking {
		return false, true
	}
	for _, o := range s.all {
		if !o.State.Unfinished() {
			continue
		}
		if o.ApprovalKind != outbox.ApprovalMerge {
			return false, true
		}
		again = true
	}
	return again, false
}

// canMergeChange is nil when the change is published (and not closed).
func canMergeChange(c review.Change) error {
	if err := c.CheckOp(actor.OpApproveMerge); err != nil {
		return err
	}
	switch c.State {
	case review.StateOpen:
		return ErrNotPublished
	case review.StateClosed:
		return review.ErrChangeClosed
	}
	return nil
}

// headWhy is why the local head and GitHub's are not the same (nil when they are).
func (p approvalLocal) headWhy(ctx context.Context, local, gh string) (error, error) {
	switch {
	case gh == "":
		return whyNoHead, nil
	case gh == local:
		return nil, nil
	}
	have, err := p.git.HasCommit(ctx, gh)
	if err != nil {
		return nil, err
	}
	if have {
		if ok, err := p.git.IsAncestor(ctx, gh, local); err != nil || ok {
			return whyUnpushed, err
		}
		if ok, err := p.git.IsAncestor(ctx, local, gh); err != nil || ok {
			return whyGitHubAhead, err
		}
		return whyHeadsDiffer, nil
	}
	return whyGitHubAhead, nil
}

// mergeJudge is what GitHub's merge state says (design.md 5.5): why the screen does not
// open, or a warning it opens with.
func mergeJudge(snap review.PRSnapshot) (why []error, warn string) {
	l := i18n.Default()
	switch snap.MergeState {
	case "CLEAN", "HAS_HOOKS":
		return nil, ""
	case "UNSTABLE":
		// GitHub says UNSTABLE while a check that is not required is still running, too.
		failed, running := snap.Checks.Failed(), snap.Checks.Running()
		switch {
		case len(failed) > 0:
			return nil, tChecksFailedOf.F(l, joined(failed))
		case len(running) > 0:
			return nil, tChecksRunningOf.F(l, joined(running))
		case snap.Checks.State == "PENDING" || snap.Checks.State == "EXPECTED":
			return nil, tChecksRunning.In(l)
		}
		return nil, tChecksFailed.In(l)
	case "BLOCKED":
		return []error{whyBlocked}, ""
	case "BEHIND":
		return []error{whyBehind}, ""
	case "DIRTY":
		return []error{whyDirty}, ""
	case "DRAFT":
		return []error{whyDraft}, ""
	case "UNKNOWN":
		return []error{whyUnknown}, ""
	}
	// Not given (or not one GitHub documents): only a mergeable pull request whose checks
	// passed (or that has none) and that needs no review.
	if snap.Mergeable != "MERGEABLE" {
		why = append(why, whyNotMergeable)
	}
	if snap.Checks.State != "" && snap.Checks.State != "SUCCESS" {
		why = append(why, whyChecks)
	}
	if snap.ReviewDecision == "REVIEW_REQUIRED" {
		why = append(why, whyReviewRequired)
	}
	return why, ""
}

// mergeMethods are the methods the repository allows, in GitHub's order, and the one
// chosen at first: squash, or the first allowed.
func mergeMethods(allowed []string) ([]string, string) {
	var out []string
	for _, m := range []string{outbox.MethodMerge, outbox.MethodSquash, outbox.MethodRebase} {
		for _, a := range allowed {
			if a == m {
				out = append(out, m)
				break
			}
		}
	}
	if len(out) == 0 {
		return nil, ""
	}
	for _, m := range out {
		if m == outbox.MethodSquash {
			return out, m
		}
	}
	return out, out[0]
}

// PrepareMerge is the confirmation screen to merge (design.md 5.5): it syncs the pull
// request, and opens only when everything is as it must be; else it returns a
// *MergeBlockedError with what is not (or why nothing could be read).
func (p *Publish) PrepareMerge(ctx context.Context, by actor.Actor, changeRef string) (readmodel.MergePreview, error) {
	var out readmodel.MergePreview
	if err := actor.Check(by, actor.OpApproveMerge); err != nil {
		return out, err
	}
	if p.sync == nil {
		return out, i18n.Errorf(tNoMergeSender)
	}
	id, err := p.changeID(ctx, changeRef)
	if err != nil {
		return out, err
	}
	c, m, _, err := p.local().load(ctx, id)
	if err != nil {
		return out, err
	}
	if err := canMergeChange(c); err != nil {
		return out, err
	}
	if !linkVerified(p.linker, c, m) {
		return out, review.ErrLinkUnverified
	}
	if _, err := p.refresh(ctx, by, id); err != nil {
		return out, err
	}
	_, read, err := p.sync.ReadForSend(ctx, by, id)
	if err != nil {
		return out, err
	}
	c, m, s, err := p.local().load(ctx, id)
	if err != nil {
		return out, err
	}
	if err := canMergeChange(c); err != nil {
		return out, err
	}
	link := review.LinkOf(c, m)
	snap := read.Snapshot
	if !linkVerified(p.linker, c, m) || snap.NodeID != link.NodeID || snap.Number != link.Number {
		return out, review.ErrLinkUnverified
	}
	if snap.State != review.PROpen {
		return out, ErrPRNotOpen
	}
	if out, err = p.local().localMerge(ctx, c, m, s, snap); err != nil {
		return out, err
	}
	viewer, err := p.remote.Viewer(ctx)
	if err != nil {
		return readmodel.MergePreview{}, err
	}
	out.Viewer, out.ViewerID = termsafe.String(viewer.Login), viewer.ID
	return out, nil
}

// localMerge is the local stage of the screen to merge change c (PrepareMerge), from the
// pull request as read (snap): a *MergeBlockedError with what is not as it must be, or the
// screen but the viewer.
func (p approvalLocal) localMerge(ctx context.Context, c review.Change, m review.RepoMeta, s opsState,
	snap review.PRSnapshot) (readmodel.MergePreview, error) {
	var out readmodel.MergePreview
	if err := canMergeChange(c); err != nil {
		return out, err
	}
	link := review.LinkOf(c, m)
	var why []error
	if snap.IsDraft {
		why = append(why, whyDraft)
	}
	if c.Turn != review.TurnUser {
		why = append(why, whyAgentTurn)
	}
	local, err := p.git.BranchOID(ctx, c.HeadBranch)
	if err != nil {
		return out, err
	}
	w, err := p.headWhy(ctx, local, snap.HeadOID)
	if err != nil {
		return out, err
	}
	again, blocked := mergeOps(s)
	if w == whyGitHubAhead && again {
		// F refuses while the held or failed merge is there: x first (#24).
		if g := s.stuckGuide(); g != nil {
			w = i18n.Errorf(tGitHubAheadStuck, g)
		}
	}
	if w != nil {
		why = append(why, w)
	}
	if snap.BaseBranch != c.BaseBranch {
		why = append(why, whyBaseMoved)
	}
	if blocked {
		why = append(why, whyUnfinished)
	}
	if snap.ReviewDecision == "CHANGES_REQUESTED" {
		why = append(why, whyChanges)
	}
	judged, warn := mergeJudge(snap)
	for _, j := range judged {
		if j != whyDraft || !snap.IsDraft {
			why = append(why, j)
		}
	}
	methods, method := mergeMethods(snap.MergeMethods)
	if len(methods) == 0 {
		why = append(why, whyNoMethod)
	}
	if len(why) > 0 {
		return out, mergeBlocked(why)
	}
	out = readmodel.MergePreview{ChangeID: c.ID, Repo: termsafe.String(m.Repo()), Owner: m.Owner, Name: m.Name,
		Number: link.Number, PRNodeID: link.NodeID,
		Head: c.HeadBranch, HeadOID: local, Base: c.BaseBranch, BaseRepo: m.Owner + "/" + m.Name,
		Approvers: []string{}, ReviewDecision: snap.ReviewDecision, ChecksState: snap.Checks.State,
		MergeState: termsafe.String(snap.MergeState), Mergeable: termsafe.String(snap.Mergeable),
		Methods: methods, Method: method, Warnings: []string{}, Notes: []string{}, Reapprove: again}
	for _, r := range snap.Reviewers {
		if r.State == "APPROVED" {
			out.Approvers = append(out.Approvers, termsafe.String(r.Login))
		}
	}
	for _, name := range snap.Checks.Failed() {
		out.FailedChecks = append(out.FailedChecks, termsafe.String(name))
	}
	if warn != "" {
		out.Warnings = append(out.Warnings, termsafe.String(warn))
	}
	if again {
		out.Warnings = append(out.Warnings, tMergeAgainWarn.In(i18n.Default()))
	}
	n, err := p.openLocalThreads(ctx, c.ID)
	if err != nil {
		return out, err
	}
	if n > 0 {
		out.Notes = append(out.Notes, tOpenLocalThreads.N(i18n.Default(), n, n))
	}
	out.Notes = append(out.Notes, tNoteBranchKept.In(i18n.Default()))
	return out, nil
}

// openLocalThreads counts the change's local threads not resolved.
func (p approvalLocal) openLocalThreads(ctx context.Context, id string) (int, error) {
	n := 0
	err := p.store.View(ctx, func(tx ReadTx) error {
		ths, err := tx.Threads(id)
		if err != nil {
			return err
		}
		for _, th := range ths {
			if !th.IsGitHub() && th.State != review.ThreadResolved {
				n++
			}
		}
		return nil
	})
	return n, err
}

// ApproveMerge records the user's approval to merge what the screen shows (pv, with the
// method chosen): GitHub's values the screen read when it opened are compared with the
// store and git as they are now — the link's signature, the branches, the head — and
// ErrChanged is returned when one differs. An earlier merge held or failed is discarded.
// Only the TUI's user approves (archtest).
func (p *Publish) ApproveMerge(ctx context.Context, by actor.Actor, pv readmodel.MergePreview) ([]outbox.Op, error) {
	if err := actor.Check(by, actor.OpApproveMerge); err != nil {
		return nil, err
	}
	if err := refuseWebApprove(by); err != nil {
		return nil, err
	}
	pl, err := p.planMerge(ctx, pv)
	if err != nil {
		return nil, err
	}
	return p.queue(ctx, by, pl, nil)
}

// mergePlan is an approval to merge, checked before its transaction.
type mergePlan struct {
	p          *Publish
	pv         readmodel.MergePreview
	id         string
	apID, opID string
	now        time.Time
}

func (pl *mergePlan) at() time.Time { return pl.now }

// planMerge checks pv before the transaction and makes the new operation's ids.
func (p *Publish) planMerge(ctx context.Context, pv readmodel.MergePreview) (*mergePlan, error) {
	if !outbox.ValidMethod(pv.Method) || !pv.Allows(pv.Method) {
		return nil, outbox.ErrBadMethod
	}
	id, err := p.changeID(ctx, pv.ChangeID)
	if err != nil {
		return nil, err
	}
	if pv.ViewerID == "" || pv.PRNodeID == "" {
		return nil, ErrChanged
	}
	apID, err := p.newID(outbox.PrefixApproval)
	if err != nil {
		return nil, err
	}
	opID, err := p.newID(outbox.PrefixOp)
	if err != nil {
		return nil, err
	}
	return &mergePlan{p: p, pv: pv, id: id, apID: apID, opID: opID, now: p.now()}, nil
}

// build compares the screen's values with the change and git as they are now and makes
// the merge's operation, writing nothing.
func (pl *mergePlan) build(ctx context.Context, tx ReadTx, by actor.Actor) ([]outbox.Op, opsState, error) {
	p, pv := pl.p, pl.pv
	c, err := tx.Change(pl.id)
	if err != nil {
		return nil, opsState{}, err
	}
	if err := canMergeChange(c); err != nil {
		return nil, opsState{}, err
	}
	if c.Turn != review.TurnUser {
		return nil, opsState{}, i18n.Errorf(tWhyAgentTurn)
	}
	m, _, err := tx.RepoMeta()
	if err != nil {
		return nil, opsState{}, err
	}
	s, err := readOps(tx, pl.id)
	if err != nil {
		return nil, opsState{}, err
	}
	if _, blocked := mergeOps(s); blocked {
		return nil, opsState{}, i18n.Errorf(tWhyUnfinished)
	}
	link := review.LinkOf(c, m)
	if !linkVerified(p.linker, c, m) || !strings.EqualFold(link.Owner, pv.Owner) || !strings.EqualFold(link.Name, pv.Name) ||
		link.Number != pv.Number || link.NodeID != pv.PRNodeID || c.HeadBranch != pv.Head || c.BaseBranch != pv.Base ||
		!strings.EqualFold(m.Owner+"/"+m.Name, pv.BaseRepo) {
		return nil, opsState{}, ErrChanged
	}
	// git is read inside the transaction (local and quick).
	local, err := p.git.BranchOID(ctx, c.HeadBranch)
	if err != nil || local != pv.HeadOID {
		return nil, opsState{}, ErrChanged
	}
	ops, err := outbox.NewMergeApproval(outbox.MergeApproval{ChangeID: c.ID, ApprovalID: pl.apID, ID: pl.opID, By: by, At: pl.now,
		Viewer: outbox.Viewer{ID: pv.ViewerID, Login: pv.Viewer},
		Merge: outbox.MergePayload{Owner: m.Owner, Name: m.Name, Number: link.Number, PRNodeID: link.NodeID,
			Branch: c.HeadBranch, HeadOID: local, BaseBranch: c.BaseBranch, BaseRepo: m.Owner + "/" + m.Name, Method: pv.Method}})
	return ops, s, err
}

// sendMerge sends o, the merge of an approval to merge (design.md 6.6). sendOne has
// checked its signature and that it was not revoked.
func (p *Publish) sendMerge(ctx context.Context, o outbox.Op, c review.Change, m review.RepoMeta,
	res *readmodel.SendResult) (bool, string, error) {
	ap := o.Merge
	if ap == nil {
		return p.finish(ctx, o, outbox.Report{Outcome: outbox.Refused, Message: tNoMergePayload.In(i18n.Default())}, res)
	}
	// 1. The pull request read again, before the fingerprint: a branch GitHub deleted with
	// the merge must not hold a merge that was made.
	st := p.remote.PullRequestState(ctx, o)
	if st.Failed != nil {
		return p.finish(ctx, o, *st.Failed, res)
	}
	if r, decided := outbox.MergeCheck(*ap, st); decided {
		return p.finish(ctx, o, r, res)
	}
	// 2. The whole approval (6.2): the link, the branches and the local head.
	if !linkVerified(p.linker, c, m) {
		return p.finish(ctx, o, outbox.Report{Outcome: outbox.Moved, Message: tLinkChanged.In(i18n.Default())}, res)
	}
	link := review.LinkOf(c, m)
	cur := *ap
	cur.Owner, cur.Name, cur.Number, cur.PRNodeID = link.Owner, link.Name, link.Number, link.NodeID
	cur.Branch, cur.BaseBranch, cur.BaseRepo = c.HeadBranch, c.BaseBranch, m.Owner+"/"+m.Name
	local, err := p.git.BranchOID(ctx, c.HeadBranch)
	if err != nil {
		return p.finish(ctx, o, outbox.Report{Outcome: outbox.Moved, Message: changedAfterErr(err)}, res)
	}
	cur.HeadOID = local
	if outbox.MergeDigest(cur, o.Viewer.ID) != o.Digest || outbox.MergeDigest(*ap, o.Viewer.ID) != o.Digest {
		return p.finish(ctx, o, outbox.Report{Outcome: outbox.Moved,
			Message: changedAfter(joined(outbox.MergeChanges(*ap, cur)))}, res)
	}
	viewer, err := p.remote.Viewer(ctx)
	switch {
	case err != nil:
		return p.finish(ctx, o, outbox.Report{Outcome: outbox.NotSent, Message: termsafe.String(err.Error())}, res)
	case viewer.ID != o.Viewer.ID:
		return p.finish(ctx, o, outbox.Report{Outcome: outbox.Moved,
			Message: viewerChanged(o.Viewer.Login, viewer.Login)}, res)
	}
	// 3. The merge, with the approved head as expectedHeadOid.
	if handled, done, msg, err := p.begin(ctx, &o, true, res); handled {
		return done, msg, err
	}
	return p.finish(ctx, o, p.remote.Merge(ctx, o), res)
}

// recordMerged records a merge done (design.md 6.6 の 3), in the transaction that records
// it: the pull request's copy says merged, and the change is closed (one closed already
// stays as it is).
func recordMerged(tx Tx, changeID string, now time.Time) error {
	snap, ok, err := tx.PRSnapshot(changeID)
	if err != nil {
		return err
	}
	if ok {
		snap.State = review.PRMerged
		if err := tx.PutPRSnapshot(snap); err != nil {
			return err
		}
	}
	c, err := tx.Change(changeID)
	if err != nil {
		return ignoreNotFound(err)
	}
	if c.State == review.StateClosed {
		return nil
	}
	if c.CloseMerged(now) {
		return tx.UpdateChange(c)
	}
	return nil
}
