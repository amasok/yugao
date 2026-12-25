package app

import (
	"context"
	"errors"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/anchor"
	"github.com/amasok/yugao/internal/domain/review"
)

// What the Chrome extension's host reads besides the reads every screen has
// (openspec/changes/archive/2026-12-24-chrome-ask design-bridge.md 2 章).

// RawDiff is a change's whole diff (its merge-base to its head) as git gave it: the paths and
// lines have not passed termsafe. It is to compare with what a page of GitHub's shows
// (design-page.md 2.3); whoever shows a part of it (the host's files and lines, for the
// extension's panel) passes that part through termsafe first.
type RawDiff struct {
	BaseOID, HeadOID string
	Files            []anchor.File
}

// RawDiff reads the diff of the change changeRef names.
func (q *Query) RawDiff(ctx context.Context, changeRef string) (RawDiff, error) {
	id, err := q.changeID(ctx, changeRef)
	if err != nil {
		return RawDiff{}, err
	}
	var c review.Change
	if err := q.store.View(ctx, func(tx ReadTx) (err error) {
		c, err = tx.Change(id)
		return err
	}); err != nil {
		return RawDiff{}, err
	}
	files, err := q.git.Diff(ctx, c.BaseOID, c.HeadOID)
	if err != nil {
		return RawDiff{}, err
	}
	return RawDiff{BaseOID: c.BaseOID, HeadOID: c.HeadOID, Files: files}, nil
}

// MarkedSaying is what was written with a sending's mark: the message and, when it was said
// on a thread that is still there, the thread's original place (nil on the whole change).
type MarkedSaying struct {
	Message string
	Thread  review.ThreadID
	Anchor  *anchor.Anchor
}

// SaidWithMark is what `by` wrote on the change changeRef names with mark before
// (send_mark.go), false when nothing was: whoever lost the answer of a sending asks it. What
// another writer, or another change, has with the mark is not told.
func (q *Query) SaidWithMark(ctx context.Context, by actor.Actor, changeRef, mark string) (MarkedSaying, bool, error) {
	msgID, err := markedMessageID(mark)
	if err != nil {
		return MarkedSaying{}, false, err
	}
	id, err := q.changeID(ctx, changeRef)
	if err != nil {
		return MarkedSaying{}, false, err
	}
	var out MarkedSaying
	found := false
	err = q.store.View(ctx, func(tx ReadTx) error {
		m, err := tx.Message(msgID)
		if errors.Is(err, review.ErrNoMessage) {
			return nil
		}
		if err != nil {
			return err
		}
		if m.Author != by || m.ChangeID != id || m.Kind != review.MessageSay {
			return nil
		}
		out, found = MarkedSaying{Message: m.ID, Thread: m.ThreadID}, true
		if m.ThreadID == "" {
			return nil
		}
		th, err := tx.Thread(m.ThreadID)
		if errors.Is(err, review.ErrNotFound) {
			return nil
		}
		out.Anchor = th.Anchor
		return err
	})
	return out, found, err
}
