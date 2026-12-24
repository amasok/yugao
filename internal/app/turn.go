package app

import (
	"context"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
)

// The turn coming back by itself once nothing awaits the agent, and the user taking it back
// to go on (#254, openspec/changes/archive/2026-12-24-turn-return design.md 2〜5 章).

var (
	tRoundMoved = i18n.New("確かめている間に、別に渡されました。もう一度確かめてください", "it was handed over again meanwhile; check once more")
	// ErrRoundMoved is a turn taken back on a round that is not the one the user was asked
	// about: another screen handed the change over since. Nothing is written.
	ErrRoundMoved = i18n.Errorf(tRoundMoved)
)

// returnTurn gives change id's turn back to the user when no local thread awaits the agent
// any more (review.Change.ReturnTurn), at the end of by's write in tx: an agent's answer to
// a thread, or the user's settling one. What tx wrote is read again. An agent's writes the
// event a request for review writes; the user's writes none, as TakeBack.
func returnTurn(tx Tx, by actor.Actor, id review.ChangeID, now time.Time) error {
	c, err := tx.Change(id)
	if err != nil {
		return err
	}
	if !c.ReturnsTurn() {
		return nil
	}
	waiting, err := localWaiting(tx, c)
	if err != nil {
		return err
	}
	rd, ok, err := tx.OpenRound(id)
	if err != nil || !ok {
		return err
	}
	if !c.ReturnTurn(&rd, waiting, now) {
		return nil
	}
	if err := tx.UpdateRound(rd); err != nil {
		return err
	}
	if err := tx.UpdateChange(c); err != nil {
		return err
	}
	if !by.IsAgent() {
		return nil
	}
	return approvalQueued(tx, by, "", now, id, turnApproval(c))
}

// localWaiting is how many of change c's local threads await the agent.
func localWaiting(tx ReadTx, c review.Change) (int, error) {
	v, err := loadView(tx, c)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, th := range v.threads {
		if !th.IsGitHub() && review.NeedsAgent(th, v.comments[th.ID], v.side(th.ID)) {
			n++
		}
	}
	return n, nil
}

// returnedRound is the last round of change c to end when it is number and came back by
// itself with no request since (review.Round.Returned), on one's own open change; nil
// otherwise.
func returnedRound(tx ReadTx, c review.Change, number int) (*review.Round, error) {
	if c.State != review.StateOpen || c.IsTheirs() || number <= 0 {
		return nil, nil
	}
	rd, ok, err := tx.LastClosedRound(c.ID)
	if err != nil || !ok || rd.Number != number || !rd.Returned() {
		return nil, err
	}
	return &rd, nil
}

// lateRequest is the round an agent's request for review on change c is the summary of when
// it is not the open one's (design.md 5 章): on the user's turn, the round that came back by
// itself; on the agent's, the one before it while the new one still has a thread awaiting
// the agent (the request was meant for what was handed before). nil: a plain request.
func lateRequest(tx ReadTx, c review.Change) (*review.Round, error) {
	if c.Turn != review.TurnAgent {
		return returnedRound(tx, c, c.Round)
	}
	rd, err := returnedRound(tx, c, c.Round-1)
	if err != nil || rd == nil {
		return nil, err
	}
	if n, err := localWaiting(tx, c); err != nil || n == 0 {
		return nil, err
	}
	return rd, nil
}

// addRequest writes by's late request on round rd of c (lateRequest) and its lane. The
// approval waits again only when the turn is the user's.
func addRequest(tx Tx, by actor.Actor, lane review.Lane, c *review.Change, rd *review.Round, message string, now time.Time) error {
	if err := c.AddRequest(rd, message, now); err != nil {
		return err
	}
	if err := tx.UpdateRound(*rd); err != nil {
		return err
	}
	if err := tx.UpdateChange(*c); err != nil {
		return err
	}
	if c.Turn == review.TurnUser {
		if err := approvalQueued(tx, by, lane, now, c.ID, turnApproval(*c)); err != nil {
			return err
		}
	} else if lane != "" {
		if err := tx.SetChangeLane(c.ID, lane); err != nil {
			return err
		}
	}
	return laneNow(tx, c)
}

// takeBackTx closes the open round of c, on the agent's turn, as taken back. c is the
// caller's to save.
func takeBackTx(tx Tx, c *review.Change, now time.Time) error {
	rd, ok, err := tx.OpenRound(c.ID)
	if err != nil {
		return err
	}
	var rp *review.Round
	if ok {
		rp = &rd
	}
	if err := c.TakeBack(rp, now); err != nil {
		return err
	}
	return tx.UpdateRound(rd)
}

// TakeBackRound is TakeBack of the round the user was asked about, to go on with what needs
// the user's turn. took is false, with nothing written, when that round ended meanwhile (the
// turn is the user's already); another round since is ErrRoundMoved.
func (r *Review) TakeBackRound(ctx context.Context, by actor.Actor, changeRef string, round int) (took bool, err error) {
	if err := actor.Check(by, actor.OpTakeBack); err != nil {
		return false, err
	}
	id, err := r.changeID(ctx, changeRef)
	if err != nil {
		return false, err
	}
	err = r.store.Update(ctx, func(tx Tx) error {
		c, err := tx.Change(id)
		if err != nil {
			return err
		}
		if err := c.CheckWritable(); err != nil {
			return err
		}
		if c.Round != round {
			return ErrRoundMoved
		}
		if c.Turn == review.TurnUser {
			return nil
		}
		if err := takeBackTx(tx, &c, r.now()); err != nil {
			return err
		}
		took = true
		return tx.UpdateChange(c)
	})
	return took && err == nil, err
}

// HandOffAgain takes back the round the user was asked about and hands the change over
// again, in one transaction: with nothing to hand, nothing is changed. The head the user saw
// (ReviewedOID) stays, so that the agent's commits not looked at yet do not leave "since last
// time". When that round ended meanwhile it is a plain HandOff; another round since is
// ErrRoundMoved.
func (r *Review) HandOffAgain(ctx context.Context, by actor.Actor, changeRef string, round int) (review.Round, error) {
	if err := actor.Check(by, actor.OpTakeBack); err != nil {
		return review.Round{}, err
	}
	if err := actor.Check(by, actor.OpHandOff); err != nil {
		return review.Round{}, err
	}
	id, err := r.changeID(ctx, changeRef)
	if err != nil {
		return review.Round{}, err
	}
	var out review.Round
	err = r.store.Update(ctx, func(tx Tx) error {
		c, err := tx.Change(id)
		if err != nil {
			return err
		}
		if err := checkLocal(tx, c); err != nil {
			return err
		}
		if c.Round != round {
			return ErrRoundMoved
		}
		again := c.Turn == review.TurnAgent
		now := r.now()
		if again {
			if err := takeBackTx(tx, &c, now); err != nil {
				return err
			}
		}
		out, err = handOffTx(tx, by, c, again, now)
		return err
	})
	if err != nil {
		return review.Round{}, err
	}
	return out, nil
}
