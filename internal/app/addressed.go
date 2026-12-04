package app

import (
	"context"
	"errors"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
)

var (
	errNothingAddressed = errors.New("commits か body のどちらかが要ります")
	// The fix commits are linked with the second stage (tasks 2.3); until then the agent
	// says what it did in the body.
	errCommitsNotYet = errors.New("修正コミットの結び付けはまだできません。直したことを body に書いてください")
)

// MarkAddressed says a thread is dealt with (the agent's): the thread becomes addressed,
// and body, when given, is added as the agent's comment. An agent may not mark a thread it
// cannot read (one with only the user's drafts).
func (r *Review) MarkAddressed(ctx context.Context, by actor.Actor, threadRef string, commits []string, body string) (review.Thread, error) {
	if err := actor.Check(by, actor.OpMarkAddressed); err != nil {
		return review.Thread{}, err
	}
	if len(commits) > 0 {
		return review.Thread{}, inputErr("commits", errCommitsNotYet)
	}
	if body == "" {
		return review.Thread{}, inputErr("body", errNothingAddressed)
	}
	if err := review.ValidateCommentBody(body); err != nil {
		return review.Thread{}, inputErr("body", err)
	}
	cmID, err := r.newID(review.PrefixComment)
	if err != nil {
		return review.Thread{}, err
	}
	var th review.Thread
	err = r.store.Update(ctx, func(tx Tx) error {
		var c review.Change
		var err error
		if th, c, err = loadThread(tx, threadRef); err != nil {
			return err
		}
		comments, err := tx.Comments(th.ID)
		if err != nil {
			return err
		}
		if !anyVisible(comments, by) {
			return inputErr("thread", ErrThreadNotFound)
		}
		if err := c.CheckWritable(); err != nil {
			return err
		}
		if len(comments) >= review.MaxCommentsPerThread {
			return review.ErrTooManyComments
		}
		now := r.now()
		if err := th.MarkAddressed(now); err != nil {
			return err
		}
		cm, err := review.NewComment(cmID, th.ID, by, body, c.Round, now)
		if err != nil {
			return inputErr("body", err)
		}
		if err := tx.UpdateThread(th); err != nil {
			return err
		}
		return tx.InsertComment(cm)
	})
	return th, err
}
