package app

import (
	"cmp"
	"context"
	"slices"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// What a head may be stacked on (openspec/changes/archive/2026-12-25-stacked-prs design-local.md 2 章): the
// branches whose head is a commit of the head's own range (past the default branch), that
// are the head of a live change or of an open pull request, or are checked out in a
// worktree. Only read: git is asked for refs and commits, GitHub for nothing.

// maxBaseTries is how many branches the merge base is asked of at most: a worktree a
// branch, all on one line of commits, is no real stack.
const maxBaseTries = 4 * review.MaxBaseCandidates

// baseAsk is what readBases reads for.
type baseAsk struct {
	remote, head, headOID string
	// entries are the repository's layers (stackEntries, with GitHub's lists where they
	// were read).
	entries []readmodel.StackEntry
	// current is the change's base now ("" before it is started).
	current string
	// sizes: the diffs' lines are read too (the TUI's screens).
	sizes bool
}

// readBases reads what a.head may be stacked on. An error is only of what the trunk needs:
// a candidate git cannot tell of is left out.
func readBases(ctx context.Context, git Git, a baseAsk) (readmodel.BaseChoices, error) {
	out := readmodel.BaseChoices{Head: termsafe.VisibleText(a.head), HeadOID: a.headOID}
	trunk := git.DefaultBranch(ctx, a.remote)
	from, err := git.MergeBase(ctx, a.remote, trunk, a.headOID)
	if err != nil {
		return out, err
	}
	commits, err := git.Log(ctx, from, a.headOID)
	if err != nil {
		return out, err
	}
	r := rangeOf(commits)
	out.Title = termsafe.TextOf(r.at[a.headOID].Subject)

	known := map[string]readmodel.StackEntry{}
	for _, e := range a.entries {
		if e.Node.Head == "" || e.Node.Fork || e.PRState == review.PRMerged || e.PRState == review.PRClosed {
			continue
		}
		if _, ok := known[e.Node.Head]; !ok {
			known[e.Node.Head] = e
		}
	}
	tips, err := git.Tips(ctx, a.remote, a.headOID)
	if err != nil {
		return out, err
	}
	type found struct {
		name string
		over int // the head's commits over it
		oid  string
		// unpushed: the remote's branch is not in the range, only the local one is.
		unpushed bool
	}
	inWorktree, inHistory := map[string]bool{}, map[string]bool{}
	for _, t := range tips {
		inHistory[t.Name] = true
		if t.Worktree {
			inWorktree[t.Name] = true
		}
	}
	best := map[string]found{}
	for _, t := range tips {
		if _, ok := r.at[t.OID]; !ok || t.OID == a.headOID || t.Name == a.head || t.Name == trunk {
			continue
		}
		// (The base now is one whatever it is: the change is on it.)
		if _, ok := known[t.Name]; !ok && !inWorktree[t.Name] && t.Name != a.current {
			continue
		}
		if b, ok := best[t.Name]; !ok || r.over(t.OID) < b.over {
			best[t.Name] = found{name: t.Name, over: r.over(t.OID), oid: t.OID}
		}
	}
	nearest := func(x, y found) int {
		_, kx := known[x.name]
		_, ky := known[y.name]
		return cmp.Or(cmp.Compare(x.over, y.over), cmp.Compare(btoi(ky), btoi(kx)), cmp.Compare(x.name, y.name))
	}
	// firstOf are the n nearest of fs, the base now among them.
	firstOf := func(fs []found, n int) []found {
		slices.SortFunc(fs, nearest)
		if i := slices.IndexFunc(fs, func(f found) bool { return f.name == a.current }); i >= n {
			fs[n-1] = fs[i]
		}
		return fs[:min(len(fs), n)]
	}
	fs := make([]found, 0, len(best))
	for _, f := range best {
		fs = append(fs, f)
	}
	fs = firstOf(fs, maxBaseTries)
	// Where a change put on the branch would start from is MergeBase's to say (it reads
	// the remote's branch before the local one). When the remote's is out of the range (the
	// branch was rebased here and not pushed yet), it is told as the local one has it.
	kept := fs[:0]
	for _, f := range fs {
		if git.CheckBranch(ctx, f.name) != nil {
			continue
		}
		oid, err := git.MergeBase(ctx, a.remote, f.name, a.headOID)
		if err != nil || oid == a.headOID {
			continue
		}
		if _, ok := r.at[oid]; ok {
			f.oid, f.over = oid, r.over(oid)
		} else {
			f.unpushed = true
		}
		kept = append(kept, f)
	}
	fs = firstOf(kept, review.MaxBaseCandidates)

	list := make([]readmodel.BaseCandidate, 0, len(fs)+2)
	starts := make([]string, 0, len(fs)+2) // where the diff on each begins
	for _, f := range fs {
		c := readmodel.BaseCandidate{Branch: termsafe.VisibleText(f.name), Commits: f.over,
			Title: termsafe.TextOf(r.at[f.oid].Subject), Under: termsafe.VisibleText(trunk), Current: f.name == a.current, Unpushed: f.unpushed}
		for _, g := range fs {
			if g.oid != f.oid && r.reach(f.oid)[g.oid] {
				c.Under = termsafe.VisibleText(g.name)
				break
			}
		}
		if e, ok := known[f.name]; ok {
			c.Title, c.ChangeID, c.Number = termsafe.TextOf(e.Title), termsafe.Visible(e.Node.ChangeID), max(e.Node.Number, 0)
			c.Under = termsafe.VisibleText(e.Node.Base)
		}
		list, starts = append(list, c), append(starts, f.oid)
	}
	if a.current != "" && a.current != trunk && !slices.ContainsFunc(list, func(c readmodel.BaseCandidate) bool { return c.Current }) {
		c := readmodel.BaseCandidate{Branch: termsafe.VisibleText(a.current), Current: true, Far: true, InHistory: inHistory[a.current],
			Under: termsafe.VisibleText(trunk)}
		if e, ok := known[a.current]; ok {
			c.Title, c.ChangeID, c.Number = termsafe.TextOf(e.Title), termsafe.Visible(e.Node.ChangeID), max(e.Node.Number, 0)
			c.Under = termsafe.VisibleText(e.Node.Base)
		}
		start := ""
		if git.CheckBranch(ctx, a.current) == nil {
			if oid, err := git.MergeBase(ctx, a.remote, a.current, a.headOID); err == nil {
				if cs, err := git.Commits(ctx, oid, a.headOID); err == nil {
					start, c.Commits = oid, len(cs)
				}
			}
		}
		list, starts = append(list, c), append(starts, start)
	}
	list = append(list, readmodel.BaseCandidate{Branch: termsafe.VisibleText(trunk), Commits: len(commits), Trunk: true,
		Current: a.current == trunk})
	starts = append(starts, from)
	if a.sizes {
		for i, oid := range starts {
			if oid == "" {
				continue
			}
			if files, err := git.Diff(ctx, oid, a.headOID); err == nil {
				list[i].Added, list[i].Removed = diffSize(files)
				list[i].Sized = true
			}
		}
	}
	out.List = list
	return out, nil
}

func btoi(b bool) int {
	if b {
		return 1
	}
	return 0
}

// commitRange is a range of commits as Log gave it.
type commitRange struct {
	at      map[string]review.LogCommit
	reached map[string]map[string]bool
}

func rangeOf(cs []review.LogCommit) *commitRange {
	r := &commitRange{at: make(map[string]review.LogCommit, len(cs)), reached: map[string]map[string]bool{}}
	for _, c := range cs {
		r.at[c.OID] = c
	}
	return r
}

// reach are oid and the commits of the range it comes from.
func (r *commitRange) reach(oid string) map[string]bool {
	if seen, ok := r.reached[oid]; ok {
		return seen
	}
	seen := map[string]bool{}
	next := []string{oid}
	for len(next) > 0 {
		o := next[len(next)-1]
		next = next[:len(next)-1]
		c, ok := r.at[o]
		if !ok || seen[o] {
			continue
		}
		seen[o] = true
		next = append(next, c.Parents...)
	}
	r.reached[oid] = seen
	return seen
}

// over is how many commits of the range oid does not have.
func (r *commitRange) over(oid string) int { return len(r.at) - len(r.reach(oid)) }

// PlannedBases are what the planned branch head may be stacked on, before any change of it
// is there: entries are the repository's layers as the cross-repo view has them. It asks
// git only; no store is opened.
func PlannedBases(ctx context.Context, git Git, head string, entries []readmodel.StackEntry) (readmodel.BaseChoices, error) {
	if err := git.CheckBranch(ctx, head); err != nil {
		return readmodel.BaseChoices{}, inputErr("head", err)
	}
	oid, err := git.BranchOID(ctx, head)
	if err != nil {
		return readmodel.BaseChoices{}, inputErr("head", err)
	}
	remote, err := git.DefaultRemote(ctx)
	if err != nil {
		return readmodel.BaseChoices{}, err
	}
	return readBases(ctx, git, baseAsk{remote: remote, head: head, headOID: oid, entries: entries, sizes: true})
}

// BaseChoices are what the change may be stacked on, for one of one's own before its pull
// request (ErrBasePublished and the like otherwise): the user's screen with sizes, the
// agents' base_candidates without.
func (q *Query) BaseChoices(ctx context.Context, _ actor.Actor, changeRef string, sizes bool) (readmodel.BaseChoices, error) {
	id, err := q.changeID(ctx, changeRef)
	if err != nil {
		return readmodel.BaseChoices{}, err
	}
	var c review.Change
	var entries []readmodel.StackEntry
	if err := q.store.View(ctx, func(tx ReadTx) error {
		if c, err = tx.Change(id); err != nil {
			return err
		}
		if err := c.CheckBaseSettable(); err != nil {
			return err
		}
		entries, err = stackEntries(tx, q.now(), nil)
		return err
	}); err != nil {
		return readmodel.BaseChoices{}, err
	}
	remote, err := remoteOf(ctx, q.store, q.git)
	if err != nil {
		return readmodel.BaseChoices{}, err
	}
	oid, err := q.git.BranchOID(ctx, c.HeadBranch)
	if err != nil {
		return readmodel.BaseChoices{}, err
	}
	return readBases(ctx, q.git, baseAsk{remote: remote, head: c.HeadBranch, headOID: oid, entries: entries, current: c.BaseBranch, sizes: sizes})
}
