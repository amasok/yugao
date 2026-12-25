package app

import (
	"context"
	"errors"
	"time"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// The parts of a merge's cleanup that touch GitHub (#258, openspec/changes/archive/2026-12-23-pr-followup
// design-merge.md 3.6・4 章): the row of GitHub's branch, whose deletion is an operation of
// the outbox (sendDeleteBranch), and the base's fast-forward to the merge, which fetches as
// F does (ADR 0110) and moves the local base only.

// BranchReader reads a pull request's head branch on GitHub (ghsync.Importer; it only
// reads).
type BranchReader interface {
	HeadBranch(ctx context.Context, prID, branch string) (review.GHBranch, error)
}

// baseMoveLimit bounds the base's fast-forward, so that it and its record end within the
// lease of the step (review.CleanupLease).
const baseMoveLimit = 75 * time.Second

var tGHBranchUnread = i18n.New("GitHub のブランチを読めませんでした", "could not read GitHub's branch")

// ghBranchItem is the row of GitHub's branch: it may be chosen only when nothing keeps the
// branch as GitHub says now. based: a layer of the stack is on it now, so that another pull
// request uses it is no reason yet; GitHub is asked again when it is deleted.
func (u *Cleanup) ghBranchItem(ctx context.Context, pv readmodel.MergePreview, based bool) readmodel.CleanupItem {
	head := pv.Head.String()
	it := readmodel.CleanupItem{Step: review.CleanupGHBranch, Branch: head, Shown: termsafe.VisibleText(head)}
	if u.opt.GitHub == nil {
		it.None = true
		return it
	}
	b, err := u.opt.GitHub.HeadBranch(ctx, pv.PRNodeID, head)
	if err != nil {
		it.Why = termsafe.TextOf(tGHBranchUnread.In(i18n.Default()))
		return it
	}
	b.Used = b.Used && !based
	r := b.Kept(pv.BaseRepo.String(), head, pv.Base.String(), pv.HeadOID)
	switch {
	case r != "":
		it.Why = stepWhy(it.Step, r, review.WorktreeCheck{})
	case b.AutoDelete:
		it.Why = stepWhy(it.Step, review.KeptGHAuto, review.WorktreeCheck{})
	case !b.There:
		it.None = true
	default:
		it.Can, it.On = true, u.chosen(it.Step)
	}
	return it
}

// baseItem is the row of the local base's fast-forward, with the way to GitHub it goes.
func (u *Cleanup) baseItem(ctx context.Context, at cleanupAround) readmodel.CleanupItem {
	c, m := at.change, at.meta
	it := readmodel.CleanupItem{Step: review.CleanupBase, Branch: c.BaseBranch}
	oid, err := u.git.BranchOID(ctx, c.BaseBranch)
	if err != nil {
		it.None = true // no such branch here
		return it
	}
	keep := func(r review.CleanupReason) readmodel.CleanupItem {
		it.Why = stepWhy(it.Step, r, review.WorktreeCheck{})
		return it
	}
	wt, err := u.git.BranchWorktree(ctx, c.BaseBranch)
	it.Path = wt.Path
	if err != nil {
		return keep(ffKept(err))
	}
	if wt.CheckedOut && (!outbox.CleanupPathOK(wt.Path) || termsafe.String(wt.Path) != wt.Path) {
		return keep(review.KeptBaseDirty) // the store would change the path
	}
	runs, err := u.git.FastForwardRuns(ctx, wt)
	if err != nil {
		return keep(review.FailedStep)
	}
	url, _ := fetchURL(ctx, u.git, m, PRLink{Owner: m.Owner, Name: m.Name, Number: c.PRNumber})
	it.URL = termsafe.VisibleText(url)
	it.Runs, it.MoreRuns = readmodel.FromFFRuns(runs, u.opt.Home)
	if all, _ := outbox.FFStopped(runs); all != "" || it.MoreRuns > 0 {
		return keep(review.KeptSettings) // what is not shown cannot be approved
	}
	if err := u.git.WorktreeState(ctx, wt, runs); err != nil {
		return keep(ffKept(err))
	}
	it.Base = &outbox.CleanupBase{Branch: c.BaseBranch, OID: oid, Worktree: wt.Path, URL: url, Runs: outbox.PushRunsDigest(runs)}
	// A setting made inside the repository goes into it only when the user puts it in: the
	// approval of a merge is no look at what runs.
	it.Can, it.On = true, u.chosen(it.Step) && !it.ByRepoSettings()
	return it
}

// forwardBase moves the local base to commit, the merge's on GitHub's base: only from where
// it was when the merge was approved, and with the way to GitHub approved.
func (u *Cleanup) forwardBase(ctx context.Context, id review.ChangeID, p outbox.MergePayload, commit string, at cleanupAround) (review.CleanupReason, error) {
	b := p.Cleanup.Base
	oid, err := u.git.BranchOID(ctx, b.Branch)
	if err != nil || !review.ValidOID(commit) {
		return review.KeptBaseMoved, nil
	}
	if oid == commit {
		return "", nil
	}
	if have, err := u.git.HasCommit(ctx, commit); err != nil {
		return "", err
	} else if have {
		if in, err := u.git.IsAncestor(ctx, commit, oid); err != nil {
			return "", err
		} else if in {
			return "", nil // pulled already
		}
	}
	if oid != b.OID {
		return review.KeptBaseMoved, nil
	}
	wt, err := u.git.BranchWorktree(ctx, b.Branch)
	if err != nil {
		return ffEnd(err)
	}
	runs, err := u.git.FastForwardRuns(ctx, wt)
	if err != nil {
		return "", err
	}
	url, allowed := fetchURL(ctx, u.git, at.meta, PRLink{Owner: p.Owner, Name: p.Name, Number: p.Number})
	if wt.Path != b.Worktree || url != b.URL || outbox.PushRunsDigest(runs) != b.Runs {
		return review.KeptBaseMoved, nil
	}
	ctx, cancel := context.WithTimeout(ctx, baseMoveLimit)
	defer cancel()
	return ffEnd(u.git.FastForward(ctx, outbox.FFRequest{ChangeID: string(id), Branch: b.Branch, URL: url, Allowed: allowed,
		RemoteOID: commit, LocalOID: oid, Runs: runs, CheckedOut: wt.CheckedOut, Worktree: wt.Path, Within: true}))
}

// errStepLater is a step that is tried again later, as one stopped.
var errStepLater = errors.New("app: the cleanup's step waits")

// ffEnd is how a fast-forward that ended with err ended the step: kept (the reason),
// later (errStepLater), or failed (another error).
func ffEnd(err error) (review.CleanupReason, error) {
	if err == nil {
		return "", nil
	}
	var s *outbox.FFStop
	if errors.As(err, &s) && s.Reason == outbox.FFRemoteMoved {
		return "", errStepLater // GitHub's branch does not have the merge yet
	}
	if r := ffKept(err); r != review.FailedStep {
		return r, nil
	}
	return "", err
}

// ffKept is why the base is not moved, of the fast-forward's stop err.
func ffKept(err error) review.CleanupReason {
	var s *outbox.FFStop
	if !errors.As(err, &s) {
		return review.FailedStep
	}
	switch s.Reason {
	case outbox.FFDirty, outbox.FFInProgress, outbox.FFPathExists, outbox.FFUnsafeWorktree:
		return review.KeptBaseDirty
	case outbox.FFSettings:
		return review.KeptSettings
	case outbox.FFDiverged:
		return review.KeptBaseNotFF
	case outbox.FFRemoteMoved, outbox.FFLocalMoved, outbox.FFRunsChanged, outbox.FFNotTheRepository:
		return review.KeptBaseMoved
	}
	return review.FailedStep
}

func stepWhy(step review.CleanupStep, r review.CleanupReason, chk review.WorktreeCheck) termsafe.Text {
	return readmodel.StepWhy(i18n.Default(), step, r, chk)
}
