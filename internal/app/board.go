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
	it.ChangeSummary = v.summary(viewer) // (Stack is Overview's alone: Board does not read it)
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
	} else if c.Round > 0 {
		r, ok, err := tx.LastClosedRound(c.ID)
		if err != nil {
			return it, err
		}
		it.Returned = ok && r.Number == c.Round && r.Returned()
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
// the subjects). It reads the store and, of one's own pull request only, git: the fix
// commits of its rounds (kept once read) and, when the heads differ, how. What git does not
// read is left out.
func (q *Query) Overview(ctx context.Context, viewer actor.Actor, changeRef string) (readmodel.Overview, error) {
	id, err := q.changeID(ctx, changeRef)
	if err != nil {
		return readmodel.Overview{}, err
	}
	var out readmodel.Overview
	var withGit func() // what is read from git, outside the transaction
	err = q.store.View(ctx, func(tx ReadTx) error {
		c, err := tx.Change(id)
		if err != nil {
			return err
		}
		v, err := loadView(tx, c)
		if err != nil {
			return err
		}
		if err := q.putStack(tx, v); err != nil {
			return err
		}
		if out.BoardItem, err = q.boardItem(tx, v, viewer); err != nil {
			return err
		}
		out.Body = termsafe.TextOf(c.Body)
		if !c.IsTheirs() {
			t, _, err := bodyText(tx, c)
			if err != nil {
				return err
			}
			out.TextTitle, out.TextBody, out.TextBase = termsafe.TextOf(t.Title), termsafe.TextOf(t.Body), review.TextsDigest(t)
			if out.StackAsk, err = proposedStack(tx, c); err != nil {
				return err
			}
		}
		r, ok, err := tx.LastClosedRound(c.ID)
		if err != nil {
			return err
		}
		if ok && r.ClosedBy == review.ClosedByRequest && !r.Returned() {
			out.LastRoundMessage = termsafe.TextOf(r.Message)
			out.LastRound = r.Number
		}
		out.Threads = []readmodel.Thread{}
		for _, th := range v.visible(viewer) {
			t := v.thread(th, viewer)
			// The fix commits come without their subjects, which are in git: the TUI
			// has the change's commits to read them from.
			t.SetFixes(v.links[th.ID], nil)
			out.Threads = append(out.Threads, t)
		}
		if viewer.IsUser() {
			for _, th := range v.threads {
				if v.sentLine(th) {
					out.SentLines = append(out.SentLines, v.thread(th, viewer))
				}
			}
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
		if out.PR != nil {
			// The artifacts' counts (#387): the overview's line of them.
			if out.PR.Artifacts, err = q.prArtifacts(tx, c.ID, viewer); err != nil {
				return err
			}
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
		if err := overviewTalk(tx, v, marks, &out); err != nil {
			return err
		}
		s, err := readOps(tx, c.ID)
		if err != nil {
			return err
		}
		out.Outbox, out.OutboxFingerprint, out.OutboxByWeb = latestOps(s)
		if viewer.IsUser() {
			n, err := sendCount(tx, v, s, !q.noArtifacts)
			if err != nil {
				return err
			}
			out.ToSend = n.SendCount
			told, err := withdrawnTold(tx, c, s.all)
			if err != nil {
				return err
			}
			out.Withdrawn = len(told)
			out.Suggested = suggestedToSend(v.replies, v.drafts)
			if out.Followed, err = readAutoFollows(tx, c.ID); err != nil {
				return err
			}
		}
		if c.IsTheirs() || c.PRNumber == 0 {
			return nil
		}
		sends := sendingsOf(s.all)
		if len(sends) > 0 {
			last := sends[len(sends)-1]
			out.LastSent = &readmodel.Sending{Ops: readmodel.FromOps(last.ops), At: last.at}
		}
		out.SentOID = sentHead(s.all, c.ID)
		rounds, err := readRounds(tx, v, s.all)
		if err != nil {
			return err
		}
		m, _, err := tx.RepoMeta()
		if err != nil {
			return err
		}
		snap, read, err := tx.PRSnapshot(c.ID)
		if err != nil {
			return err
		}
		withGit = func() {
			out.Rounds = q.withRoundFixes(ctx, rounds, v.links)
			if read {
				out.Merge = q.mergeState(ctx, c, m, snap, s)
			}
		}
		return nil
	})
	if err == nil && withGit != nil {
		withGit()
	}
	return out, err
}

// overviewTalk puts in out where the agents' words not read are, and since when the user
// waits an agent on one's own change before its pull request, by the rules of the
// dashboard's local changes (openspec/changes/local-canvas design-dash.md 2.4, design-review.md
// 1.2・2.3).
func overviewTalk(tx ReadTx, v *changeView, marks review.ConversationMarks, out *readmodel.Overview) error {
	c := v.change
	if marks.Unread > 0 {
		by, err := tx.UnreadByThread(c.ID)
		if err != nil {
			return err
		}
		unread := map[string]int{}
		for id, n := range by {
			unread[string(id)] = n
		}
		for i := range out.Threads {
			out.Threads[i].Unread = unread[out.Threads[i].ID]
		}
		if marks.UnreadThread == "" && !marks.UnreadLost {
			out.UnreadAt = readmodel.DashPlaceOf(review.ThreadPlace{Kind: review.PlaceWhole})
		}
		for _, th := range v.threads {
			if th.ID == marks.UnreadThread {
				out.UnreadAt = readmodel.DashPlaceOf(placeOf(th))
			}
		}
	}
	if c.IsTheirs() || c.State != review.StateOpen || c.PRNumber > 0 {
		return nil
	}
	var n review.DashCount
	for _, th := range v.threads {
		if talk := v.talks[th.ID]; talk.Local && !th.IsGitHub() {
			if at := review.TalkWaitingSince(th, v.comments[th.ID], talk); at.After(n.WaitingAt) {
				n.WaitingAt, n.WaitingThread = at, th.ID
			}
		}
	}
	reqs, err := tx.Requests(c.ID)
	if err != nil {
		return err
	}
	for _, r := range reqs {
		if (r.State == review.RequestQueued || r.State == review.RequestTaken) && r.CreatedAt.After(n.OpenRequestAt) {
			n.OpenRequestAt = r.CreatedAt
		}
	}
	if w := review.LocalAwaiting(n, marks); !w.Since.IsZero() {
		out.LocalAwaiting = &w.Since
	}
	return nil
}

// placeOf is where th is now, or where it was made when it was not placed again.
func placeOf(th review.Thread) review.ThreadPlace {
	switch {
	case th.Current != nil && th.Current.Path != "":
		return review.ThreadPlace{Kind: review.PlaceLine, Path: th.Current.Path, Line: int64(th.Current.Line)}
	case th.Anchor != nil:
		return review.ThreadPlace{Kind: review.PlaceLine, Path: th.Anchor.Path, Line: int64(th.Anchor.Line)}
	}
	return review.ThreadPlace{Kind: review.PlaceWhole}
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
