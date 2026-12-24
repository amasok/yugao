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
	t := talks[th.ID]
	t.Local = th.IsTalkThread(c)
	if th.Question {
		t = t.WithoutPlan()
	}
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

// agentReaches reports whether viewer reaches thread th, of comments cms (all of the
// thread's) and talk (design-local.md 4 章): one of its comments is viewer's to read (an
// agent: one sent; the user: its drafts too), or it is a local talk thread the user said
// something on (the user: anything said on it). The one rule of every agent's way into a
// thread (reply, mark_addressed, the drafts, the origin's code, the thread's diff) and of
// what a reading shows.
func agentReaches(th review.Thread, cms []review.Comment, talk review.ThreadTalk, viewer actor.Actor) bool {
	if anyVisible(cms, viewer) {
		return true
	}
	if !talk.Local || th.IsGitHub() {
		return false
	}
	return talk.UserSays > 0 || viewer.IsUser() && talk.Says() > 0
}

// reaches is agentReaches for thread th of change c read in tx.
func reaches(tx ReadTx, th review.Thread, c review.Change, cms []review.Comment, viewer actor.Actor) (bool, error) {
	if anyVisible(cms, viewer) {
		return true, nil
	}
	talk, err := threadTalk(tx, th, c)
	if err != nil {
		return false, err
	}
	return agentReaches(th, cms, talk, viewer), nil
}
