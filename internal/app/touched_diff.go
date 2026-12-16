package app

import (
	"context"
	"strings"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/anchor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// TouchedDiff is the commit that changed thread threadRef's lines (touched_oid,
// openspec/changes/archive/2026-12-17-tui-redesign design-review.md 3.2・5 章), as viewer may read it: that
// commit's diff (from its first parent) of the thread's file, under its name on the thread's
// commit or now. The thread's path is compared, never given to git. A thread with no such
// commit, or one not here (a force push), gives only a note.
func (q *Query) TouchedDiff(ctx context.Context, viewer actor.Actor, threadRef string) (readmodel.TouchedDiff, error) {
	out := readmodel.TouchedDiff{Diff: readmodel.Diff{Range: "touched", Files: []readmodel.DiffFile{}}}
	th, c, err := q.visibleThread(ctx, viewer, threadRef)
	if err != nil {
		return out, err
	}
	out.Diff.External = c.IsTheirs()
	var mark review.ThreadMark
	err = q.store.View(ctx, func(tx ReadTx) error {
		marks, err := tx.ThreadMarks(c.ID)
		mark = marks[th.ID]
		return err
	})
	if err != nil {
		return out, err
	}
	touched := strings.ToLower(mark.TouchedOID)
	if th.Anchor == nil || !review.ValidOID(touched) {
		out.Diff.Note = termsafe.TextOf(tNoteNotTouched.In(i18n.Default()))
		return out, nil
	}
	out.OID = touched
	gone := func() (readmodel.TouchedDiff, error) {
		out.Diff.Note = termsafe.TextOf(tNoteTouchedGone.F(i18n.Default(), review.Short(touched)))
		return out, nil
	}
	for _, o := range []string{touched, c.HeadOID} {
		ok := review.ValidOID(o)
		if ok {
			if ok, err = q.git.HasCommit(ctx, o); err != nil {
				return out, err
			}
		}
		if !ok {
			return gone()
		}
	}
	// The touched commit must be in the head's history. After a force push the thread's
	// commit may not be (the scan goes on from the new head), so the commits are read from
	// it when it is an ancestor of the head, else from the change's merge-base; the commits
	// after it are counted only from the thread's commit.
	if ok, err := q.git.IsAncestor(ctx, touched, c.HeadOID); err != nil || !ok {
		if err != nil {
			return out, err
		}
		return gone()
	}
	from, counted := "", false
	for _, o := range []string{th.Anchor.CommitOID, c.BaseOID} {
		if !review.ValidOID(o) || o == touched {
			continue
		}
		if ok, err := q.git.HasCommit(ctx, o); err != nil {
			return out, err
		} else if !ok {
			continue
		}
		ok, err := q.git.IsAncestor(ctx, o, touched)
		if err != nil {
			return out, err
		}
		if ok {
			from, counted = o, o == th.Anchor.CommitOID
			break
		}
	}
	if from == "" {
		return gone()
	}
	log, err := q.git.Log(ctx, from, c.HeadOID)
	if err != nil {
		return out, err
	}
	var at *review.LogCommit
	for i := range log {
		if log[i].OID == touched {
			at = &log[i]
		}
	}
	if at == nil || len(at.Parents) == 0 {
		return gone()
	}
	if counted {
		out.After = len(log)
	}
	out.Subject = termsafe.TextOf(at.Subject)
	out.Diff.BaseOID, out.Diff.HeadOID, out.Diff.FixCommits = at.Parents[0], touched, []string{touched}
	all, err := q.git.Diff(ctx, at.Parents[0], touched)
	if err != nil {
		return out, err
	}
	paths := map[string]bool{th.Anchor.Path: true}
	if th.Current != nil {
		paths[th.Current.Path] = true
	}
	var kept []anchor.File
	for _, f := range all {
		if paths[f.Path] || (f.OldPath != "" && paths[f.OldPath]) {
			kept = append(kept, f)
		}
	}
	if len(kept) == 0 {
		out.Diff.Note = termsafe.TextOf(tNoteTouchedOther.In(i18n.Default()))
		return out, nil
	}
	out.Diff.Files = readmodel.FromDiff(kept)
	return out, nil
}
