package app

import (
	"context"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// Stacking layers again on a lower layer that changed (openspec/changes/archive/2026-12-25-stacked-prs
// design-tui.md 7 章): what the screen (b) and `yugao review restack` show. Nothing is
// written here, to the store, to git or to GitHub: yugao runs no rebase and no push
// (ADR 0102). The commands it shows are for the user, or an agent the user asks, to run.
//
// The commands are made only of a remote's name of alignRemoteRE's form, branches' names
// that passed review.ValidRef and git's CheckBranch, and object ids that passed
// review.ValidOID, each quoted as one word of a POSIX shell (shQuote). No title and no
// comment is in them (design.md 6.1).

// restackLayer is a layer to stack again as the store has it.
type restackLayer struct {
	change review.Change
	github string // its pull request's head on GitHub as last synced ("" none)
}

// Restack is what is to be stacked again seen from the change changeRef names, and the
// commands that do it (one viewer may read). Its Reason is "" when nothing is.
func (q *Query) Restack(ctx context.Context, _ actor.Actor, changeRef string) (readmodel.Restack, error) {
	var out readmodel.Restack
	id, err := q.changeID(ctx, changeRef)
	if err != nil {
		return out, err
	}
	var (
		c      review.Change
		meta   review.RepoMeta
		layers []restackLayer
		lower  *review.Change
	)
	err = q.store.View(ctx, func(tx ReadTx) error {
		var err error
		if c, err = tx.Change(id); err != nil {
			return err
		}
		if meta, _, err = tx.RepoMeta(); err != nil || c.State == review.StateClosed {
			return err
		}
		v, err := loadView(tx, c)
		if err != nil {
			return err
		}
		entries, err := stackEntries(tx, q.now(), map[review.ChangeID]int{c.ID: v.awaitingOf()})
		if err != nil {
			return err
		}
		s := readmodel.StacksOf(entries)[string(id)]
		out.Stack = s
		if s == nil || s.Restack == nil {
			return nil
		}
		changeAt := func(pos int) (*review.Change, error) {
			for _, l := range s.Layers {
				if l.Position != pos || l.ChangeID == "" {
					continue
				}
				lid, err := review.ParseChangeID(l.ChangeID)
				if err != nil {
					return nil, nil // (not a change of this store)
				}
				lc, err := tx.Change(lid)
				if err != nil {
					return nil, err
				}
				return &lc, nil
			}
			return nil, nil
		}
		for _, rl := range s.Restack.Layers {
			lc, err := changeAt(rl.Position)
			if err != nil {
				return err
			}
			if lc == nil || lc.State == review.StateClosed || lc.IsTheirs() {
				break // (the layers over it would sit on one not stacked again)
			}
			l := restackLayer{change: *lc}
			if lc.PRNumber > 0 {
				snap, ok, err := tx.PRSnapshot(lc.ID)
				if err != nil {
					return err
				}
				if ok && snap.State == review.PROpen && review.ValidOID(snap.HeadOID) {
					l.github = snap.HeadOID
				}
			}
			layers = append(layers, l)
		}
		if len(layers) > 0 {
			lower, err = changeAt(s.Restack.Layers[0].Position - 1)
		}
		return err
	})
	if err != nil {
		return out, err
	}
	out.ChangeID, out.Repo, out.Number = string(c.ID), termsafe.PathText(meta.Repo()).Clip(256), c.PRNumber
	out.Head, out.Base = termsafe.PathText(c.HeadBranch).Clip(256), termsafe.PathText(c.BaseBranch).Clip(256)
	s := out.Stack
	if s == nil || s.Restack == nil || len(layers) == 0 {
		return out, nil
	}
	plan := s.Restack.Layers[:len(layers)]
	out.Reason, out.GitHub = s.Restack.Reason, s.GitHub
	first := layers[0].change
	if lower != nil && review.ValidOID(lower.HeadOID) {
		lo := &readmodel.RestackLower{Position: plan[0].Position - 1, Number: lower.PRNumber,
			Head: termsafe.PathText(lower.HeadBranch).Clip(256), To: lower.HeadOID}
		if review.ValidOID(first.UnderOID) {
			lo.From = first.UnderOID
		}
		out.Lower = lo
		q.restackSince(ctx, &out, lo, plan, layers)
	}
	q.restackCommands(ctx, &out, plan, layers, lower)
	return out, nil
}

// restackSince fills out with what came into the lower layer lo since the layer over it
// last sat on it: the commits (when commits were added), and the files both those and the
// layers to stack again change. What git cannot tell is left out: the screen is shown
// without it.
func (q *Query) restackSince(ctx context.Context, out *readmodel.Restack, lo *readmodel.RestackLower, plan []readmodel.RestackLayer, layers []restackLayer) {
	if lo.From == "" || lo.From == lo.To {
		return
	}
	if has, err := q.git.HasCommit(ctx, lo.From); err != nil || !has {
		return
	}
	if out.Reason == review.StaleLowerAdded {
		if cs, err := q.git.Commits(ctx, lo.From, lo.To); err == nil {
			if n := len(cs) - readmodel.MaxRestackCommits; n > 0 {
				// The newest are kept: the last is the lower layer's head now.
				out.MoreCommits, cs = n, cs[n:]
			}
			out.Commits = readmodel.FromCommits(cs)
		}
	}
	files, err := q.git.Diff(ctx, lo.From, lo.To)
	if err != nil {
		return
	}
	var order []string
	in := map[string][]int{}
	for _, f := range files {
		for _, p := range []string{f.Path, f.OldPath} {
			if _, ok := in[p]; p != "" && !ok {
				in[p] = nil
				order = append(order, p)
			}
		}
	}
	if len(order) == 0 {
		return
	}
	for i, l := range layers {
		from := plan[i].UnderOID
		if !review.ValidOID(from) {
			from = l.change.BaseOID
		}
		if !review.ValidOID(from) || !review.ValidOID(l.change.HeadOID) {
			continue
		}
		own, err := q.git.Diff(ctx, from, l.change.HeadOID)
		if err != nil {
			continue
		}
		seen := map[string]bool{}
		for _, f := range own {
			for _, p := range []string{f.Path, f.OldPath} {
				if _, ok := in[p]; ok && !seen[p] {
					seen[p] = true
					in[p] = append(in[p], plan[i].Position)
				}
			}
		}
	}
	for _, p := range order {
		if len(in[p]) == 0 || len(out.Conflicts) >= readmodel.MaxRestackConflicts {
			continue
		}
		out.Conflicts = append(out.Conflicts, readmodel.RestackConflict{Path: termsafe.PathText(p), Layers: in[p]})
	}
}

// restackCommands fills out's steps and, when every name and object id passed its check,
// the commands: a fetch when the lowest layer goes on the remote's branch, each layer's
// rebase from the lowest up, and the push of those with a pull request, which expects
// GitHub's head as last synced (ADR 0102 の 4: nobody else's push after the sync is
// overwritten; one before it is told as GitHubAhead, with no command). All or none: a
// stack rebased half way is not offered.
func (q *Query) restackCommands(ctx context.Context, out *readmodel.Restack, plan []readmodel.RestackLayer, layers []restackLayer, lower *review.Change) {
	for i, l := range layers {
		out.Steps = append(out.Steps, readmodel.RestackStep{RestackLayer: plan[i], GitHubOID: l.github})
	}
	branch := func(name string) bool { return review.ValidRef(name) && q.git.CheckBranch(ctx, name) == nil }
	remote, err := q.remote(ctx)
	hasRemote := err == nil && alignRemoteRE.MatchString(remote)
	if hasRemote {
		out.Remote = remote
	}
	// A layer whose head on GitHub is not in its branch's history here (someone pushed to
	// it, and it was synced but not pulled in) would lose those commits: the rebase runs on
	// the branch here, and the push's lease expects just that head. No command then, for
	// any layer: the commits are pulled in first (ADR 0102 の 7).
	for i, l := range layers {
		if l.github == "" {
			continue
		}
		if !q.hasHead(ctx, l.change.HeadBranch, l.github) {
			out.GitHubAhead = append(out.GitHubAhead, plan[i].Position)
		}
	}
	if len(out.GitHubAhead) > 0 {
		return
	}
	var cmds, rebases []string
	for i, l := range layers {
		c := l.change
		if !branch(c.HeadBranch) || !branch(c.BaseBranch) {
			return
		}
		onto := c.BaseBranch
		switch {
		case i > 0:
			// On the layer under it, rebased by the step before.
			if c.BaseBranch != layers[i-1].change.HeadBranch {
				return
			}
		case lower != nil && !lower.IsTheirs() && lower.HeadBranch == c.BaseBranch && q.branchAt(ctx, c.BaseBranch, lower.HeadOID):
			// The lower layer's branch here is at the head the store has.
		default:
			// The trunk, or a lower layer whose branch is not here or is old: the remote's.
			if !hasRemote {
				return
			}
			onto = remote + "/" + c.BaseBranch
			out.Fetch = true
		}
		cmd := "git rebase " + shQuote(onto) + " " + shQuote(c.HeadBranch)
		if under := plan[i].UnderOID; review.ValidOID(under) {
			cmd = "git rebase --onto " + shQuote(onto) + " " + shQuote(under) + " " + shQuote(c.HeadBranch)
		}
		out.Steps[i].Onto = termsafe.PathText(onto).Clip(512)
		rebases = append(rebases, cmd)
	}
	if out.Fetch {
		cmds = append(cmds, "git fetch "+shQuote(remote))
	}
	for i, cmd := range rebases {
		out.Steps[i].Command = cmd
	}
	cmds = append(cmds, rebases...)
	if hasRemote {
		var leases, names string
		for _, l := range layers {
			if l.github == "" {
				continue
			}
			// The whole names of the refs: a branch named +x or tag is not read as a forced
			// refspec or a tag.
			ref := "refs/heads/" + l.change.HeadBranch
			leases += " " + shQuote("--force-with-lease="+ref+":"+l.github)
			names += " " + shQuote(ref+":"+ref)
		}
		if names != "" {
			// (Not one of Commands: the user pushes, once the rebased layers are looked at.)
			out.Push = "git push" + leases + " " + shQuote(remote) + names
		}
	}
	out.Commands = cmds
}

// hasHead reports whether the branch name here has the commit oid in its history. What
// git cannot tell is no.
func (q *Query) hasHead(ctx context.Context, name, oid string) bool {
	if !review.ValidRef(name) || q.git.CheckBranch(ctx, name) != nil {
		return true // (no command is made of such a name: said as that, not as GitHub ahead)
	}
	at, err := q.git.BranchOID(ctx, name)
	if err != nil {
		return false
	}
	if at == oid {
		return true
	}
	if has, err := q.git.HasCommit(ctx, oid); err != nil || !has {
		return false
	}
	in, err := q.git.IsAncestor(ctx, oid, at)
	return err == nil && in
}

// branchAt reports whether the branch name here points at oid.
func (q *Query) branchAt(ctx context.Context, name, oid string) bool {
	at, err := q.git.BranchOID(ctx, name)
	return err == nil && at == oid
}
