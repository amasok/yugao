package app

import (
	"context"
	"errors"
	"strings"

	"github.com/amasok/yugao/internal/domain/review"
)

// TargetOf is the branch a tool names by change or thread, read from st only
// (openspec/changes/archive/2026-12-15-mcp-repos-bare design.md 4.4): the MCP server opens a bare
// repository's worktree of that branch. change is read as every tool reads it (an id or
// its last 6 characters, pr:<number>, a branch's name) but never as "the current branch":
// git is not read. thread is a thread's id (or its last 6 characters), and its change is
// the one read. change is read when both are given; with neither, ErrChangeNotFound.
//
// theirs is a change of another person's pull request (no branch of one's own: head is
// its pull request's branch, not looked at by the caller). A branch's name with no change
// of its own is that branch (head, theirs false): a review not started yet. The store's
// rows are not trusted: head is only compared with the branches of worktrees found.
func TargetOf(ctx context.Context, st ReadStore, change, thread string) (theirs bool, head string, err error) {
	var id review.ChangeID
	switch {
	case change != "":
		id, err = changeIDOf(ctx, st, nil, change)
		if errors.Is(err, ErrChangeNotFound) && !strings.HasPrefix(change, "pr:") &&
			!review.ValidID(review.PrefixChange, change) {
			return false, change, nil
		}
	case thread != "":
		err = st.View(ctx, func(tx ReadTx) error {
			th, err := loadThreadOnly(tx, thread)
			id = th.ChangeID
			return err
		})
	default:
		return false, "", inputErr("change", ErrChangeNotFound)
	}
	if err != nil {
		return false, "", err
	}
	var c review.Change
	err = st.View(ctx, func(tx ReadTx) error {
		var err error
		c, err = tx.Change(id)
		return err
	})
	if errors.Is(err, review.ErrNotFound) {
		return false, "", inputErr("change", ErrChangeNotFound)
	}
	if err != nil {
		return false, "", err
	}
	return c.IsTheirs(), c.HeadBranch, nil
}

// loadThreadOnly is the thread ref names (threadID), its row read.
func loadThreadOnly(tx ReadTx, ref string) (review.Thread, error) {
	id, err := threadID(tx, ref)
	if err != nil {
		return review.Thread{}, err
	}
	th, err := tx.Thread(id)
	if errors.Is(err, review.ErrNotFound) {
		return review.Thread{}, inputErr("thread", ErrThreadNotFound)
	}
	return th, err
}
