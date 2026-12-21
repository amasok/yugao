package app

import (
	"context"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// boardItem is c as viewer sees it in the TUI's list.
func (q *Query) boardItem(tx ReadTx, v *changeView, viewer actor.Actor) (readmodel.BoardItem, error) {
	c := v.change
	it := readmodel.FromBoard(c, v.repo, v.counts(viewer))
	it.ThreadStates = v.states(viewer)
	for _, th := range v.visible(viewer) {
		cms := v.comments[th.ID]
		it.Drafts += readmodel.CountDrafts(cms, viewer)
		// The GitHub threads are counted apart (GHBoard.NeedsAgent).
		if !th.IsGitHub() && review.NeedsAgent(th, cms, v.side(th.ID)) {
			it.NeedsAgent++
		}
	}
	var err error
	if it.GH, err = q.ghBoard(tx, v); err != nil {
		return it, err
	}
	if c.Turn == review.TurnAgent {
		r, ok, err := tx.OpenRound(c.ID)
		if err != nil {
			return it, err
		}
		if ok {
			it.HandedOffAt = r.HandedOffAt.UTC()
		}
	}
	return it, nil
}

// Board is the repository's changes as the TUI's list shows them, the newest first. It
// reads only the store, so that it can be read again on every other process's write.
func (q *Query) Board(ctx context.Context, viewer actor.Actor) ([]readmodel.BoardItem, error) {
	out := []readmodel.BoardItem{}
	err := q.store.View(ctx, func(tx ReadTx) error {
		cs, err := tx.Changes()
		if err != nil {
			return err
		}
		for _, c := range cs {
			v, err := loadView(tx, c)
			if err != nil {
				return err
			}
			it, err := q.boardItem(tx, v, viewer)
			if err != nil {
				return err
			}
			out = append(out, it)
		}
		return nil
	})
	return out, err
}

// Overview is one change with its description, the agent's last summary and all the
// threads viewer may read, in the order they were made, with their fix commits (without
// the subjects). It reads only the store.
func (q *Query) Overview(ctx context.Context, viewer actor.Actor, changeRef string) (readmodel.Overview, error) {
	id, err := q.changeID(ctx, changeRef)
	if err != nil {
		return readmodel.Overview{}, err
	}
	var out readmodel.Overview
	err = q.store.View(ctx, func(tx ReadTx) error {
		c, err := tx.Change(id)
		if err != nil {
			return err
		}
		v, err := loadView(tx, c)
		if err != nil {
			return err
		}
		if out.BoardItem, err = q.boardItem(tx, v, viewer); err != nil {
			return err
		}
		out.Body = termsafe.TextOf(c.Body)
		r, ok, err := tx.LastClosedRound(c.ID)
		if err != nil {
			return err
		}
		if ok && r.ClosedBy == review.ClosedByRequest {
			out.LastRoundMessage = termsafe.TextOf(r.Message)
			out.LastRound = r.Number
		}
		out.Threads = []readmodel.Thread{}
		for _, th := range v.visible(viewer) {
			t := v.thread(th, viewer)
			// The fix commits come without their subjects, which are in git: the TUI
			// has the change's commits to read them from.
			t.FixCommits = readmodel.FromFixLinks(v.links[th.ID], nil)
			out.Threads = append(out.Threads, t)
		}
		// The pull request's URL is made again from checked parts (design.md 2.3).
		if m, _, err := tx.RepoMeta(); err != nil {
			return err
		} else if c.PRNumber > 0 {
			out.PRURL = termsafe.TextOf(review.CheckPullURL(c.PRURL, m.Owner, m.Name, c.PRNumber))
		}
		if out.PR, err = prState(tx, v); err != nil {
			return err
		}
		if c.IsTheirs() && out.PR != nil {
			// Another person's pull request: its author, title and body (the TUI shows
			// them with the external mark, design-theirs.md 3.1).
			snap, _, err := tx.PRSnapshot(c.ID)
			if err != nil {
				return err
			}
			out.PR.WithTheirs(c, snap, 0)
		}
		if !c.IsTheirs() && c.State == review.StatePublished {
			// One's own: GitHub's title and body as copied, and the proposal of rewriting
			// them (openspec/changes/archive/2026-12-15-pr-edit design-ui.md 1.1・1.2).
			snap, ok, err := tx.PRSnapshot(c.ID)
			if err != nil {
				return err
			}
			if ok && out.PR != nil {
				out.PR.WithMine(snap)
			}
			if out.PREdit, err = editState(tx, c.ID, snap); err != nil {
				return err
			}
		}
		// The conversation's marks (openspec/changes/archive/2026-12-22-agent-watch design-status.md 11.1).
		marks, err := tx.ConversationMarks(c.ID)
		if err != nil {
			return err
		}
		out.Unread, out.AwaitingSince = readmodel.ConvMarksOf(marks)
		out.ReadAt = marks.ReadAt
		out.Outbox, out.OutboxFingerprint, out.OutboxByWeb, err = q.opsOf(tx, c.ID)
		return err
	})
	return out, err
}

// Commits are the commits of a change, from its merge-base to its head.
func (q *Query) Commits(ctx context.Context, changeRef string) ([]readmodel.Commit, error) {
	id, err := q.changeID(ctx, changeRef)
	if err != nil {
		return nil, err
	}
	var c review.Change
	if err := q.store.View(ctx, func(tx ReadTx) error {
		var err error
		c, err = tx.Change(id)
		return err
	}); err != nil {
		return nil, err
	}
	cs, err := q.git.Commits(ctx, c.BaseOID, c.HeadOID)
	if err != nil {
		return nil, err
	}
	return readmodel.FromCommits(cs), nil
}
