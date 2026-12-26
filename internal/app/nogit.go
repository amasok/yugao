package app

import (
	"context"

	"github.com/amasok/yugao/internal/domain/anchor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
)

// ErrNoGit is what NoGit answers: the cross-repo view runs no git in the repositories it
// syncs (openspec/changes/archive/2026-12-05-cross-repo-view design.md 5.4: a sandbox can write their
// .git/config, which decides what git runs on the host).
var ErrNoGit = i18n.Errorf(tNoGit)

// NoGit is a Git that runs nothing: every function fails with ErrNoGit (Identity and
// DefaultBranch, which cannot fail, give nothing).
type NoGit struct{}

var _ Git = NoGit{}

func (NoGit) CurrentBranch(context.Context) (string, error)            { return "", ErrNoGit }
func (NoGit) CheckBranch(context.Context, string) error                { return ErrNoGit }
func (NoGit) BranchOID(context.Context, string) (string, error)        { return "", ErrNoGit }
func (NoGit) DefaultRemote(context.Context) (string, error)            { return "", ErrNoGit }
func (NoGit) DefaultBranch(context.Context, string) string             { return "" }
func (NoGit) Identity(context.Context, string) (owner, name string)    { return "", "" }
func (NoGit) IsAncestor(context.Context, string, string) (bool, error) { return false, ErrNoGit }
func (NoGit) HasCommit(context.Context, string) (bool, error)          { return false, ErrNoGit }
func (NoGit) ResolveCommit(context.Context, string) (string, error)    { return "", ErrNoGit }

func (NoGit) CheckBase(context.Context, string, string) error { return ErrNoGit }

func (NoGit) MergeBase(context.Context, string, string, string) (string, error) {
	return "", ErrNoGit
}

func (NoGit) Tips(context.Context, string, string) ([]review.BranchTip, error) { return nil, ErrNoGit }

func (NoGit) Diff(context.Context, string, string) ([]anchor.File, error) { return nil, ErrNoGit }

func (NoGit) Commits(context.Context, string, string) ([]review.Commit, error) {
	return nil, ErrNoGit
}

func (NoGit) FileSize(context.Context, string, string) (int64, error) { return 0, ErrNoGit }

func (NoGit) File(context.Context, string, string, int) ([]byte, error) { return nil, ErrNoGit }

func (NoGit) Log(context.Context, string, string) ([]review.LogCommit, error) {
	return nil, ErrNoGit
}

func (NoGit) LastTouched(context.Context, string, string) (map[string]review.Commit, error) {
	return nil, ErrNoGit
}

func (NoGit) Blame(context.Context, string, string, string) ([]string, error) { return nil, ErrNoGit }

func (NoGit) Subjects(context.Context, []string) (map[string]string, error) {
	return nil, ErrNoGit
}

func (NoGit) Tree(context.Context, string, string, int, int) ([]review.TreeEntry, bool, error) {
	return nil, false, ErrNoGit
}

func (NoGit) TrackingOID(context.Context, string, string) (string, bool, error) {
	return "", false, ErrNoGit
}
