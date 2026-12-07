package app

import (
	"context"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
)

// MarkSeen marks the GitHub comments of thread threadRef seen: the user opened it
// (openspec/changes/archive/2026-12-04-review-response design.md 5.2). It compares no clocks.
func (s *Sync) MarkSeen(ctx context.Context, by actor.Actor, threadRef string) error {
	if err := actor.Check(by, actor.OpMarkSeen); err != nil {
		return err
	}
	return s.store.Update(ctx, func(tx Tx) error {
		th, _, err := loadThread(tx, threadRef)
		if err != nil {
			return err
		}
		cms, err := tx.Comments(th.ID)
		if err != nil {
			return err
		}
		for _, c := range cms {
			if !c.IsGitHub() || c.Seen {
				continue
			}
			c.Seen = true
			if err := tx.UpdateGHComment(c); err != nil {
				return err
			}
		}
		return nil
	})
}

// HeadRelation is how the change's head here stands to its pull request's head on GitHub,
// as the last sync read it (design.md 5.2 の head).
type HeadRelation struct {
	Known     bool   // there was a sync
	GitHubOID string // GitHub's head
	LocalOID  string // refs/heads/<head> here
	// Ahead: commits here GitHub does not have (not pushed). Behind: GitHub has commits that
	// are not here (BehindUnknown: GitHub's head is not here at all, so they are not counted).
	Ahead, Behind int
	BehindUnknown bool
	// Worktree is the folder of the work tree with the branch checked out ("" when none,
	// or it does not point back at this repository).
	Worktree string
}

// WorktreeFinder finds the work tree a branch is checked out in (gitrepo.Repo): a path
// only when the work tree passed the checks (design.md 5.2).
type WorktreeFinder interface {
	BranchWorktree(ctx context.Context, branch string) (outbox.FFWorktree, error)
}

// Same reports whether both heads are the same commit.
func (h HeadRelation) Same() bool { return h.Known && h.GitHubOID == h.LocalOID }

// GitHubOnly reports whether GitHub has commits that are not here (decision 5: no sending
// and no merging until they are brought in).
func (h HeadRelation) GitHubOnly() bool { return h.Known && (h.Behind > 0 || h.BehindUnknown) }

// maxCounted is the most commits HeadRelation counts each way.
const maxCounted = 500

// HeadRelation works out the relation of the change changeRef names: the local head is
// read from refs/heads/<head> (not the change's recorded head), GitHub's from the last
// sync. It runs git.
func (s *Sync) HeadRelation(ctx context.Context, changeRef string) (HeadRelation, error) {
	id, err := s.changeID(ctx, changeRef)
	if err != nil {
		return HeadRelation{}, err
	}
	var c review.Change
	var snap review.PRSnapshot
	var ok bool
	if err := s.store.View(ctx, func(tx ReadTx) error {
		var err error
		if c, err = tx.Change(id); err != nil {
			return err
		}
		snap, ok, err = tx.PRSnapshot(id)
		return err
	}); err != nil {
		return HeadRelation{}, err
	}
	if !ok || !review.ValidOID(snap.HeadOID) {
		return HeadRelation{}, nil
	}
	// Another person's pull request has no branch here: its head is what was fetched.
	local := c.HeadOID
	if !c.IsTheirs() {
		var err error
		if local, err = s.git.BranchOID(ctx, c.HeadBranch); err != nil {
			return HeadRelation{}, err
		}
	}
	h := HeadRelation{Known: true, GitHubOID: snap.HeadOID, LocalOID: local}
	if h.Same() {
		return h, nil
	}
	have, err := s.git.HasCommit(ctx, snap.HeadOID)
	if err != nil {
		return h, err
	}
	// Another person's branch name says nothing of the branches here.
	if wf, ok := s.git.(WorktreeFinder); ok && !c.IsTheirs() {
		if wt, err := wf.BranchWorktree(ctx, c.HeadBranch); err == nil && wt.CheckedOut {
			h.Worktree = wt.Path
		}
	}
	if !have {
		h.BehindUnknown = true
		return h, nil
	}
	count := func(base, head string) (int, error) {
		cs, err := s.git.Commits(ctx, base, head)
		return min(len(cs), maxCounted), err
	}
	// Commits(base, head) is base..head: the commits of head that base has not.
	if h.Ahead, err = count(snap.HeadOID, local); err != nil {
		return h, err
	}
	if h.Behind, err = count(local, snap.HeadOID); err != nil {
		return h, err
	}
	return h, nil
}
