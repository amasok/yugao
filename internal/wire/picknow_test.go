package wire

import (
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/store"
)

// pickNow puts the reply draft of thread id in what to send, or takes it out, as it is now (a
// screen just read), for the tests that are not of the text.
func pickNow(s *Services, by actor.Actor, id string, on bool) error {
	var cur review.GHReply
	if err := s.store.View(ctx, func(tx *store.Tx) (err error) {
		cur, _, err = tx.LiveReply(review.ThreadID(id))
		return err
	}); err != nil {
		return err
	}
	_, err := s.Review.PickSeen(ctx, by, id, cur.Body, cur.Version, on)
	return err
}
