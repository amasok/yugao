package app

import (
	"context"
	"errors"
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

// MergeRemote is what merging asks of GitHub: a part of RemoteSender (ghsync.Sender).
type MergeRemote interface {
	PullRequestState(ctx context.Context, v outbox.Verified) outbox.PRState
	Merge(ctx context.Context, v outbox.Verified) outbox.Report
	// DeleteBranch deletes GitHub's branch of a merge: it reads the pull request and the
	// branch again first, and deletes only one merged at the approved head that nothing
	// keeps (outbox.DeleteBranchCheck).
	DeleteBranch(ctx context.Context, v outbox.Verified) outbox.Report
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
	return tMergeBlocked.F(l, strings.Join(e.Each(l), tReasonsJoin.In(l)))
}

// Each are the reasons in l, one by one.
func (e *MergeBlockedError) Each(l i18n.Lang) []string {
	if len(e.why) == 0 {
		return e.Reasons
	}
	rs := make([]string, len(e.why))
	for i, w := range e.why {
		rs[i] = i18n.Message(l, w)
	}
	return rs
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
// An operation that puts an artifact, held or failed, is not among them (not in s.all): it
// stops no merge and no merge discards it (openspec/changes/archive/2026-12-25-pr-artifacts design-write.md 4 章).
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
func headWhy(ctx context.Context, git Git, local, gh string) (error, error) {
	switch {
	case gh == "":
		return whyNoHead, nil
	case gh == local:
		return nil, nil
	}
	have, err := git.HasCommit(ctx, gh)
	if err != nil {
		return nil, err
	}
	if have {
		if ok, err := git.IsAncestor(ctx, gh, local); err != nil || ok {
			return whyUnpushed, err
		}
		if ok, err := git.IsAncestor(ctx, local, gh); err != nil || ok {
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
	if err := actor.Check(by, actor.OpPrepare); err != nil {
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
	if review.BaseDiffers(c.BaseBranch, snap.BaseBranch) { // GitHub changed the base (#367)
		return out, review.ErrBaseMoved
	}
	if c.Stack.Valid() {
		if pv, in, err := p.prepareStack(ctx, by, c, snap); err != nil || in {
			return pv, err
		}
	}
	if err := p.mergeBaseGuard(ctx, c, m); err != nil {
		return out, err
	}
	if out, err = p.local().localMerge(ctx, c, m, s, snap); err != nil {
		return out, err
	}
	if out.BaseFollowed, err = baseFollowed(ctx, p.store, c.ID, c.BaseBranch); err != nil {
		return readmodel.MergePreview{}, err
	}
	viewer, err := p.remote.Viewer(ctx)
	if err != nil {
		return readmodel.MergePreview{}, err
	}
	out.Viewer, out.ViewerID = termsafe.TextOf(viewer.Login), viewer.ID
	return out, nil
}

// Why the merge's guard refuses (openspec/changes/archive/2026-12-25-stacked-prs design-local.md 2 章):
// errors.Is finds them under the words.
var (
	// ErrMergeLowerOpen: the base is the head branch of a pull request that is open (the
	// layer under this one is merged first).
	ErrMergeLowerOpen = errors.New("merge: the base is the branch of an open pull request")
	// ErrMergeBaseMerged: the base is the head branch of a merged pull request and has not
	// moved since: the pull request's base is changed on GitHub first.
	ErrMergeBaseMerged = errors.New("merge: the base is the branch of a merged pull request")
)

// mergeBaseGuard refuses the merge of change c into a branch that is itself a pull
// request's head, asked of GitHub once (read only): an open one is the layer under c,
// merged first; with none open, a merged one whose branch is still where it was merged
// means c's base was not changed after the layer under it went in, and merging would put
// c into a branch already merged. A base that is the repository's default branch is not
// asked of: no layer sits under it. A long-lived branch that moved on after its own pull
// request was merged (a release from an integration branch) is let through; one that has
// an open pull request from it is refused as a lower layer is (it cannot be told apart
// on GitHub): the words say it can be merged on GitHub.
func (p *Publish) mergeBaseGuard(ctx context.Context, c review.Change, m review.RepoMeta) error {
	if c.BaseBranch == p.git.DefaultBranch(ctx, m.Remote) {
		return nil
	}
	got, err := p.remote.HeadPulls(ctx, m.Owner, m.Name, c.BaseBranch)
	if err != nil {
		return err
	}
	base := termsafe.Visible(c.BaseBranch)
	var merged *review.HeadPull
	for i, pr := range got.Pulls {
		if pr.Number == c.PRNumber {
			continue
		}
		if !pr.Merged {
			return &keyedError{ErrMergeLowerOpen, i18n.Errorf(tMergeLowerOpen, pr.Number, base, pr.Number)}
		}
		if merged == nil {
			merged = &got.Pulls[i] // (the newest)
		}
	}
	if merged != nil && review.ValidOID(merged.HeadOID) && merged.HeadOID == got.BranchOID {
		return &keyedError{ErrMergeBaseMerged, i18n.Errorf(tMergeBaseMerged, base, merged.Number)}
	}
	return nil
}

// mergeHeadWhy is headWhy as the merge says it, with s the change's operations.
func mergeHeadWhy(ctx context.Context, git Git, s opsState, local, gh string) (error, error) {
	w, err := headWhy(ctx, git, local, gh)
	if err != nil {
		return nil, err
	}
	if again, _ := mergeOps(s); w == whyGitHubAhead && again {
		// F refuses while the held or failed merge is there: x first (#24).
		if g := s.stuckGuide(); g != nil {
			w = i18n.Errorf(tGitHubAheadStuck, g)
		}
	}
	return w, nil
}

// mergeReady is what keeps the pull request snap of change c from being merged (none: the
// screen to merge opens), and a warning it opens with: the rules of M, which the overview
// shows too (openspec/changes/archive/2026-12-23-pr-followup design-respond.md 4.1). s are the change's
// operations, and head is why the local head and GitHub's are not the same (mergeHeadWhy,
// nil when they are).
func mergeReady(snap review.PRSnapshot, c review.Change, s opsState, head error) (why []error, warn string) {
	if snap.IsDraft {
		why = append(why, whyDraft)
	}
	if c.Turn != review.TurnUser {
		why = append(why, whyAgentTurn)
	}
	if head != nil {
		why = append(why, head)
	}
	if snap.BaseBranch != c.BaseBranch {
		why = append(why, whyBaseMoved)
	}
	if _, blocked := mergeOps(s); blocked {
		why = append(why, whyStackLeft(s.all, whyUnfinished))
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
	if methods, _ := mergeMethods(snap.MergeMethods); len(methods) == 0 {
		why = append(why, whyNoMethod)
	}
	return why, warn
}

// mergeState is mergeReady of a change as the last sync read its pull request, for the
// overview (nil: nothing to merge, or a link that does not check out): it asks GitHub
// nothing, and M reads it again. git tells the heads apart when they differ; when it does
// not read, they are only said to differ.
func (q *Query) mergeState(ctx context.Context, c review.Change, m review.RepoMeta, snap review.PRSnapshot, s opsState) *readmodel.MergeState {
	if c.IsTheirs() || canMergeChange(c) != nil || snap.State != review.PROpen || !linkVerified(q.verify, c, m) {
		return nil
	}
	head, err := mergeHeadWhy(ctx, q.git, s, c.HeadOID, snap.HeadOID)
	if err != nil {
		head = whyHeadsDiffer
	}
	why, warn := mergeReady(snap, c, s, head)
	out := &readmodel.MergeState{Ready: len(why) == 0, State: termsafe.String(snap.MergeState), Warning: termsafe.TextOf(warn)}
	for _, w := range why {
		out.Why = append(out.Why, termsafe.TextOf(i18n.Message(i18n.Default(), w)))
	}
	return out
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
	local, err := p.git.BranchOID(ctx, c.HeadBranch)
	if err != nil {
		return out, err
	}
	w, err := mergeHeadWhy(ctx, p.git, s, local, snap.HeadOID)
	if err != nil {
		return out, err
	}
	why, warn := mergeReady(snap, c, s, w)
	if len(why) > 0 {
		return out, mergeBlocked(why)
	}
	methods, method := mergeMethods(snap.MergeMethods)
	again, _ := mergeOps(s)
	// The branches and the base's repository are the store's (through termsafe when they were
	// read): a Text of them is the same bytes, and the approval compares them again.
	out = readmodel.MergePreview{ChangeID: string(c.ID), Repo: termsafe.TextOf(m.Repo()), Owner: m.Owner, Name: m.Name,
		Number: link.Number, PRNodeID: link.NodeID,
		Head: termsafe.TextOf(c.HeadBranch), HeadOID: local, Base: termsafe.TextOf(c.BaseBranch),
		BaseRepo:  termsafe.TextOf(m.Owner + "/" + m.Name),
		Approvers: []termsafe.Text{}, ReviewDecision: snap.ReviewDecision, ChecksState: snap.Checks.State,
		MergeState: termsafe.String(snap.MergeState), Mergeable: termsafe.String(snap.Mergeable),
		Methods: methods, Method: method, Warnings: []termsafe.Text{}, Notes: []termsafe.Text{}, Reapprove: again}
	for _, r := range snap.Reviewers {
		if r.State == "APPROVED" {
			out.Approvers = append(out.Approvers, termsafe.TextOf(r.Login))
		}
	}
	for _, name := range snap.Checks.Failed() {
		out.FailedChecks = append(out.FailedChecks, termsafe.TextOf(name))
	}
	if warn != "" {
		out.Warnings = append(out.Warnings, termsafe.TextOf(warn))
	}
	if again {
		out.Warnings = append(out.Warnings, termsafe.TextOf(tMergeAgainWarn.In(i18n.Default())))
	}
	n, open, err := p.localThreads(ctx, c.ID)
	if err != nil {
		return out, err
	}
	switch {
	case open > 0:
		out.Notes = append(out.Notes, termsafe.TextOf(tLocalThreadsOpen.N(i18n.Default(), n, n, open)))
	case n > 0:
		out.Notes = append(out.Notes, termsafe.TextOf(tLocalThreads.N(i18n.Default(), n, n)))
	}
	return out, nil
}

// localThreads counts the change's local threads, and those of them not resolved.
func (p approvalLocal) localThreads(ctx context.Context, id review.ChangeID) (n, open int, err error) {
	err = p.store.View(ctx, func(tx ReadTx) error {
		n, open = 0, 0
		ths, err := tx.Threads(id)
		if err != nil {
			return err
		}
		for _, th := range ths {
			if th.IsGitHub() {
				continue
			}
			n++
			if th.State != review.ThreadResolved {
				open++
			}
		}
		return nil
	})
	return n, open, err
}

// ApproveMerge records the user's approval to merge what the screen shows (pv, with the
// method chosen): GitHub's values the screen read when it opened are compared with the
// store and git as they are now — the link's signature, the branches, the head — and
// ErrChanged is returned when one differs. An earlier merge held or failed is discarded.
// Only the TUI's user approves (archtest).
func (p *Publish) ApproveMerge(ctx context.Context, by actor.Actor, pv readmodel.MergePreview) ([]outbox.Op, error) {
	if err := actor.Check(by, actor.OpApproveInTUI); err != nil {
		return nil, err
	}
	pl, err := p.planMerge(ctx, pv, planIn{now: p.now()})
	if err != nil {
		return nil, err
	}
	return p.core().queue(ctx, by, pl, onOwnScreen(by), nil)
}

// mergePlan is an approval to merge, checked before its transaction.
type mergePlan struct {
	p          *Publish
	pv         readmodel.MergePreview
	id         review.ChangeID
	apID, opID string
	delIDs     []string // one a pull request
	now        time.Time
}

func (pl *mergePlan) at() time.Time { return pl.now }

func (pl *mergePlan) screen() (review.ChangeID, string) { return pl.id, readmodel.ScreenMerge }

// alone: a merge is approved on its own screen (shownAlone).
func (pl *mergePlan) alone() bool { return true }

// approves are the changes merged: of a stack, every layer that goes in.
func (pl *mergePlan) approves() []review.ChangeID {
	s := pl.pv.Stack
	if s == nil {
		return []review.ChangeID{pl.id}
	}
	out := make([]review.ChangeID, 0, s.Merging)
	for _, l := range s.Layers[:s.Merging] { // (their number was checked: stackTop)
		id, err := review.ParseChangeID(l.ChangeID)
		if err != nil {
			return nil // (then it is refused as any other approval of what waits in a group)
		}
		out = append(out, id)
	}
	return out
}

// planMerge checks pv before the transaction and makes the new operation's ids.
func (p *Publish) planMerge(ctx context.Context, pv readmodel.MergePreview, in planIn) (*mergePlan, error) {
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
	if pv.Stack != nil {
		if id, err = stackTop(pv); err != nil {
			return nil, err
		}
	}
	apID, err := p.newID(outbox.PrefixApproval)
	if err != nil {
		return nil, err
	}
	opID, err := p.newID(outbox.PrefixOp)
	if err != nil {
		return nil, err
	}
	delIDs := make([]string, 1)
	if pv.Stack != nil {
		delIDs = make([]string, pv.Stack.Merging)
	}
	for i := range delIDs {
		if delIDs[i], err = p.newID(outbox.PrefixOp); err != nil {
			return nil, err
		}
	}
	return &mergePlan{p: p, pv: pv, id: id, apID: apID, opID: opID, delIDs: delIDs, now: in.now}, nil
}

// build compares the screen's values with the change and git as they are now and makes
// the merge's operation, writing nothing.
func (pl *mergePlan) build(ctx context.Context, tx ReadTx, by actor.Actor) ([]outbox.Op, opsState, error) {
	p, pv := pl.p, pl.pv
	if pv.Stack != nil {
		return pl.buildStack(ctx, tx, by)
	}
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
		return nil, opsState{}, whyStackLeft(s.all, whyUnfinished)
	}
	link := review.LinkOf(c, m)
	if !samePR(p.linker, c, m, shownPR{Owner: pv.Owner, Name: pv.Name, Number: pv.Number, NodeID: pv.PRNodeID}) ||
		c.HeadBranch != pv.Head.String() || c.BaseBranch != pv.Base.String() ||
		!strings.EqualFold(m.Owner+"/"+m.Name, pv.BaseRepo.String()) {
		return nil, opsState{}, ErrChanged
	}
	// git is read inside the transaction (local and quick).
	local, err := p.git.BranchOID(ctx, c.HeadBranch)
	if err != nil || local != pv.HeadOID {
		return nil, opsState{}, ErrChanged
	}
	ops, err := outbox.NewMergeApproval(outbox.MergeApproval{ChangeID: string(c.ID), ApprovalID: pl.apID, ID: pl.opID, DeleteID: pl.delIDs[0], By: by, At: pl.now,
		Viewer: outbox.Viewer{ID: pv.ViewerID, Login: pv.Viewer.String()},
		Merge: outbox.MergePayload{Owner: m.Owner, Name: m.Name, Number: link.Number, PRNodeID: link.NodeID,
			Branch: c.HeadBranch, HeadOID: local, BaseBranch: c.BaseBranch, BaseRepo: m.Owner + "/" + m.Name, Method: pv.Method,
			Cleanup: cleanupOf(pv)}})
	return ops, s, err
}

// sendMerge sends j's operation, the merge of an approval to merge (design.md 6.6),
// verified by sendOne.
func (p *sender) sendMerge(ctx context.Context, j sendJob) (bool, string, error) {
	v, c, m, res := j.v, j.c, j.m, j.res
	o := v.Op()
	ap := o.Merge
	if ap == nil {
		return p.finish(ctx, o, outbox.Report{Outcome: outbox.Refused, Message: tNoMergePayload.In(i18n.Default())}, res)
	}
	if ap.IsStack() {
		return p.sendStack(ctx, j)
	}
	// 1. The pull request read again, before the fingerprint: a branch GitHub deleted with
	// the merge must not hold a merge that was made.
	st := p.remote.PullRequestState(ctx, v)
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
	if stop, done, msg, err := p.checkViewer(ctx, o, res); stop {
		return done, msg, err
	}
	// 3. The merge, with the approved head as expectedHeadOid (mergeWrite).
	return p.sendNow(ctx, j, o)
}

// sendDeleteBranch sends j's operation, the deletion of GitHub's branch after the merge of
// its approval (#258, openspec/changes/archive/2026-12-23-pr-followup design-merge.md 4 章), verified by
// sendOne. The approval's operations go in order, so the merge is done; the Remote asks
// GitHub all the same.
func (p *sender) sendDeleteBranch(ctx context.Context, j sendJob) (bool, string, error) {
	o, c, m, res := j.v.Op(), j.c, j.m, j.res
	ap := o.Merge
	if ap == nil {
		return p.finish(ctx, o, outbox.Report{Outcome: outbox.Refused, Message: tNoMergePayload.In(i18n.Default())}, res)
	}
	if !linkVerified(p.linker, c, m) {
		return p.finish(ctx, o, outbox.Report{Outcome: outbox.Moved, Message: tLinkChanged.In(i18n.Default())}, res)
	}
	link := review.LinkOf(c, m)
	cur := *ap
	cur.Owner, cur.Name, cur.Number, cur.PRNodeID = link.Owner, link.Name, link.Number, link.NodeID
	cur.Branch, cur.BaseBranch, cur.BaseRepo = c.HeadBranch, c.BaseBranch, m.Owner+"/"+m.Name
	if outbox.DeleteBranchDigest(cur, o.Viewer.ID) != o.Digest || outbox.DeleteBranchDigest(*ap, o.Viewer.ID) != o.Digest {
		return p.finish(ctx, o, outbox.Report{Outcome: outbox.Moved,
			Message: changedAfter(joined(outbox.MergeChanges(*ap, cur)))}, res)
	}
	if waits, err := p.waitsForUpper(ctx, j); err != nil || waits {
		res.BranchWaits = res.BranchWaits || waits
		return false, "", err // not stopped: sent once the base moved
	}
	if stop, done, msg, err := p.checkViewer(ctx, o, res); stop {
		return done, msg, err
	}
	if handled, done, msg, err := p.begin(ctx, &o, j.h.first, res); handled {
		return done, msg, err
	}
	r, err := j.h.write(p, ctx, j)
	if err != nil {
		return false, "", err
	}
	if r.Cleanup == review.KeptOtherPR && p.topmostWaits(j) {
		// GitHub has not moved the pull request above yet, one yugao may not have (so that
		// waitsForUpper saw none): it is asked again by a later send, not kept for good.
		res.BranchWaits = true
		r = outbox.Report{Outcome: outbox.NotSent}
	}
	return p.finish(ctx, o, r, res)
}

// upperGrace is how long the deletion of the branch of a stack's topmost layer merged waits
// for GitHub to put the pull request above it on the stack's base.
const upperGrace = 24 * time.Hour

// topmostWaits reports whether j's operation deletes the branch of the topmost layer that
// went in by a stack's merge, no longer than upperGrace ago.
func (p *sender) topmostWaits(j sendJob) bool {
	i := mergeAmong(j.approval)
	if i < 0 || j.approval[i].Merge == nil || !j.approval[i].Merge.IsStack() {
		return false
	}
	merge := j.approval[i]
	return j.v.Op().Merge.Branch == merge.Merge.Branch && p.now().Sub(merge.UpdatedAt) < upperGrace
}

// waitsForUpper reports whether j's operation, the deletion of a layer's branch, is not to
// be sent yet: it is the topmost's that went in, and an open pull request is on it still as
// last read (openspec/changes/archive/2026-12-25-stacked-prs design-github.md 3.5). GitHub moves that one after
// the merge, and deleting its base before would close it. Past upperGrace it is sent once
// all the same: GitHub is asked again there, and a branch still used is kept.
func (p *sender) waitsForUpper(ctx context.Context, j sendJob) (bool, error) {
	if !p.topmostWaits(j) {
		return false, nil
	}
	o := j.v.Op()
	waits := false
	err := p.store.View(ctx, func(tx ReadTx) error {
		waits = false
		all, err := tx.Changes()
		if err != nil {
			return err
		}
		for _, c := range all {
			if c.State == review.StateClosed || c.PRNumber == 0 {
				continue
			}
			snap, ok, err := tx.PRSnapshot(c.ID)
			if err != nil {
				return err
			}
			if ok && snap.State == review.PROpen && snap.BaseBranch == o.Merge.Branch {
				waits = true
				return nil
			}
		}
		return nil
	})
	return waits, err
}

// recordMerged records a merge done (design.md 6.6 の 3), in the transaction that records
// it: the pull request's copy says merged, and the change is closed (one closed already
// stays as it is).
func recordMerged(tx Tx, stored string, now time.Time) error {
	changeID, err := storedChange(stored)
	if err != nil {
		return nil // no such change: nothing to record, as for one gone
	}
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
		if err := tx.UpdateChange(c); err != nil {
			return err
		}
		return mergedEvent(tx, c.ID, true, now)
	}
	return nil
}

// mergedEvent tells that change id was merged and closed (#258): written by whoever closes
// it, so once. byYugao: the merge was yugao's.
func mergedEvent(tx Tx, id review.ChangeID, byYugao bool, now time.Time) error {
	e := review.Event{Kind: review.EventMerged, ChangeID: id, By: review.EventByUser, At: now}
	if byYugao {
		e.Approval = review.EventMergePR
	}
	return tx.AddEvent(e)
}
