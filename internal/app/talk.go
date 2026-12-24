package app

import (
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
)

// The local threads as talks with the agent (openspec/changes/archive/2026-12-22-review-layout design-local.md
// 3〜6 章): on one's own change (and on the question only threads of another person's pull
// request, openspec/changes/archive/2026-12-24-chrome-ask design.md 3.2), a word the user says on a local thread reaches the agent at
// once, and the thread's state is worked out from who moved last (review.TalkStateOf).

// talkOf is thread th's talk of change c out of talks (by thread), with Local set.
func talkOf(talks map[review.ThreadID]review.ThreadTalk, th review.Thread, c review.Change) review.ThreadTalk {
	t := talks[th.ID].OfKind(th.Kind(c))
	if t.First != nil {
		first := *t.First
		first.OnSideOf(th)
		t.First = &first
	}
	return t
}

// threadTalk reads thread th's talk (of change c), with Local set.
func threadTalk(tx ReadTx, th review.Thread, c review.Change) (review.ThreadTalk, error) {
	talks, err := tx.ThreadTalks(c.ID)
	if err != nil {
		return review.ThreadTalk{}, err
	}
	return talkOf(talks, th, c), nil
}

// reaches is review.Thread.ReachedBy for thread th of change c read in tx: the change's talks
// are read only when the comments do not answer.
func reaches(tx ReadTx, th review.Thread, c review.Change, cms []review.Comment, viewer actor.Actor) (bool, error) {
	v := review.ViewerOf(viewer)
	if th.ReachedBy(v, cms, review.ThreadTalk{}) {
		return true, nil
	}
	talk, err := threadTalk(tx, th, c)
	if err != nil {
		return false, err
	}
	return th.ReachedBy(v, cms, talk), nil
}
