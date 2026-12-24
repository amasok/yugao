package app

import (
	"context"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
)

// PRChange is the change a pull request is read and asked on (ChangeOfPR).
type PRChange struct {
	ID     review.ChangeID
	Theirs bool // another person's pull request
	// ReadOnly: nothing is said on it any more (closed, or its pull request is no longer
	// open): its conversation is only read.
	ReadOnly bool
}

var (
	tManyChangesOfPR = i18n.New("この PR に結ばれた変更が 2 つ以上あります。TUI で開いてください",
		"more than one change is linked to this pull request: open it in the TUI")
	// ErrManyChangesOfPR is a pull request more than one of one's own changes is linked to:
	// none is chosen for the user.
	ErrManyChangesOfPR = i18n.Errorf(tManyChangesOfPR)
)

// ChangeOfPR is the change of pull request number of repo ("owner/name", of no case;
// openspec/changes/archive/2026-12-24-chrome-ask design.md 3.3): one's own open or published one, else the open
// one of another person's pull request, else the newest closed one, only to read.
// ErrChangeNotFound when there is none or the store is of another repository.
func (q *Query) ChangeOfPR(ctx context.Context, repo string, number int) (PRChange, error) {
	if !review.ValidPRNumber(number) {
		return PRChange{}, inputErr("number", review.ErrBadPRNumber)
	}
	var out PRChange
	err := q.store.View(ctx, func(tx ReadTx) error {
		m, ok, err := tx.RepoMeta()
		if err != nil {
			return err
		}
		if !ok || !SameScope(repo, m.Owner+"/"+m.Name) {
			return inputErr("repo", ErrChangeNotFound)
		}
		c, err := changeOfPR(tx, number)
		if err != nil {
			return err
		}
		out = PRChange{ID: c.ID, Theirs: c.IsTheirs()}
		st, err := prStateOf(tx, c)
		if err != nil {
			return err
		}
		out.ReadOnly = c.CheckLocal(st) != nil
		return nil
	})
	return out, err
}

func changeOfPR(tx ReadTx, number int) (review.Change, error) {
	mine, err := tx.LiveChangesOfPR(number)
	if err != nil {
		return review.Change{}, err
	}
	switch len(mine) {
	case 0:
	case 1:
		return mine[0], nil
	default:
		return review.Change{}, inputErr("number", ErrManyChangesOfPR)
	}
	c, ok, err := tx.LiveTheirs(number)
	if err != nil || ok {
		return c, err
	}
	all, err := tx.Changes() // the newest first
	if err != nil {
		return review.Change{}, err
	}
	for _, c := range all {
		if c.PRNumber == number && c.State == review.StateClosed {
			return c, nil
		}
	}
	return review.Change{}, inputErr("number", ErrChangeNotFound)
}
