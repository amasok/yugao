package app

import (
	"time"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// The stacks of a repository's changes (openspec/changes/archive/2026-12-25-stacked-prs design.md 2・3 章):
// the layers are put together here, from a store's changes, and joined by
// readmodel.StacksOf (with GitHub's lists, readmodel.StackRepos). Nothing here asks
// GitHub, and git is asked only which of two reasons a layer already known to be stacked
// again has.

// stackEntries are the layers the store of tx gives: its changes not closed, and one's
// own closed with their pull request merged within review.MergedShown of now (the
// dashboard keeps them that long). awaiting is, by change, how many of GitHub's threads
// wait for the viewer's answer (for the changes it is known of). The live changes come
// first: of two layers with one head branch the live one is sat on.
func stackEntries(tx ReadTx, now time.Time, awaiting map[review.ChangeID]int) ([]readmodel.StackEntry, error) {
	cs, err := tx.Changes()
	if err != nil {
		return nil, err
	}
	// One's own before the other people's, as CrossStackEntries and underPlan have them.
	var live, theirs, merged []readmodel.StackEntry
	for _, c := range cs {
		closed := c.State == review.StateClosed
		if closed && (c.IsTheirs() || c.PRNumber <= 0 || now.Sub(c.UpdatedAt) > review.MergedShown || c.UpdatedAt.After(now)) {
			continue
		}
		e := readmodel.StackEntry{Title: c.Title, Mine: !c.IsTheirs(),
			HeadOID: c.HeadOID, BaseOID: c.BaseOID, UnderOID: c.UnderOID, UnderRewritten: c.UnderRewritten, Awaiting: awaiting[c.ID],
			Node: review.StackNode{ChangeID: string(c.ID), Number: c.PRNumber, Head: c.HeadBranch, Base: c.BaseBranch,
				Fork: c.HeadRepo != "", Stack: c.Stack, CreatedAt: c.CreatedAt}}
		if c.PRNumber > 0 {
			snap, ok, err := tx.PRSnapshot(c.ID)
			if err != nil {
				return nil, err
			}
			if ok {
				e.PRState, e.Decision, e.CI, e.MergeState = snap.State, snap.ReviewDecision, snap.Checks.State, snap.MergeState
				_, e.BaseMoved = review.RemoteBase(c, snap, true)
				e.ViewerApproved = c.IsTheirs() && viewerApproved(snap)
			}
		}
		if closed {
			if e.PRState != review.PRMerged {
				continue
			}
			merged = append(merged, e)
			continue
		}
		if c.IsTheirs() {
			theirs = append(theirs, e)
			continue
		}
		live = append(live, e)
	}
	return append(append(live, theirs...), merged...), nil
}

// viewerApproved reports whether the viewer's own latest review of the pull request, as
// snap read it, approves it: the reviewer of the viewer's login (as the store read only
// tells it for the cross-repo view).
func viewerApproved(snap review.PRSnapshot) bool {
	if snap.ViewerLogin == "" {
		return false
	}
	for _, r := range snap.Reviewers {
		if r.Login == snap.ViewerLogin && r.State == "APPROVED" {
			return true
		}
	}
	return false
}

// awaitingOf is how many of GitHub's threads of the view's change wait for the viewer's
// answer, as the cross-repo view counts them: of one's own change once it is published.
func (v *changeView) awaitingOf() int {
	if !v.change.IsTheirs() && v.change.State != review.StatePublished {
		return 0
	}
	n := 0
	for _, th := range v.threads {
		if th.IsGitHub() && th.GH.Awaiting && th.Hold != review.HoldHold {
			n++
		}
	}
	return n
}

// CrossStackEntries are the layers the summary sum of a store read only gives at now, as
// stackEntries's: one's own live changes, the other people's open ones, and one's own
// merged within review.MergedShown. Their values are the store's, not trusted:
// readmodel.StacksOf checks them.
func CrossStackEntries(sum review.CrossSummary, now time.Time) []readmodel.StackEntry {
	var out []readmodel.StackEntry
	layer := func(e *readmodel.StackEntry, l review.CrossLayer) {
		e.HeadOID, e.BaseOID, e.UnderOID, e.MergeState = l.HeadOID, l.BaseOID, l.UnderOID, l.MergeState
		e.UnderRewritten = l.UnderRewritten
		e.Node.Stack, e.Node.CreatedAt = l.Stack, l.CreatedAt
	}
	number := func(n int64) int {
		if n < 1 || n > review.MaxPRNumber {
			return 0
		}
		return int(n)
	}
	count := func(n int64) int { return int(min(max(n, 0), readmodel.MaxCount+1)) }
	for _, c := range sum.Changes {
		e := readmodel.StackEntry{Title: c.Title, Mine: true, PRState: c.PRState, Decision: c.ReviewDecision, CI: c.Checks,
			BaseMoved: readmodel.BaseMovedOf(c.State, c.PRState, c.Base, c.PRBase) != nil, Awaiting: count(c.Awaiting),
			Node: review.StackNode{ChangeID: c.ID, Number: number(c.PRNumber), Head: c.Head, Base: c.Base}}
		layer(&e, c.Layer)
		out = append(out, e)
	}
	for _, t := range sum.TheirsOpen {
		e := readmodel.StackEntry{Title: t.Title, PRState: t.PRState, Decision: t.ReviewDecision, CI: t.Checks,
			BaseMoved: readmodel.BaseMovedOf(string(review.StateOpen), t.PRState, t.Base, t.PRBase) != nil, Awaiting: count(t.Awaiting), ViewerApproved: t.ViewerApproved,
			Node: review.StackNode{ChangeID: t.ID, Number: number(t.Number), Head: t.HeadBranch, Base: t.Base, Fork: t.Fork}}
		layer(&e, t.Layer)
		out = append(out, e)
	}
	for _, m := range sum.Merged {
		if now.Sub(m.MergedAt) > review.MergedShown || m.MergedAt.After(now) || number(m.PRNumber) == 0 {
			continue
		}
		e := readmodel.StackEntry{Title: m.Title, Mine: true, PRState: review.PRMerged,
			Node: review.StackNode{ChangeID: m.ID, Number: number(m.PRNumber), Head: m.Head, Base: m.Base}}
		layer(&e, m.Layer)
		out = append(out, e)
	}
	return out
}
