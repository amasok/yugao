package wire

import (
	"context"
	"errors"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/gitrepo"
	"github.com/amasok/yugao/internal/i18n"
)

// The start of a review from the viewer's own pull request, in a registered repository
// that has no store yet (openspec/changes/archive/2026-12-10-cross-organize design-read.md 8 章 の 2): git
// asked whether the review may be started on the pull request's base, before any store is
// made. A repository with a store is gone into as any is (CrossOptions.Enter).

// OpenMine checks head and base (the pull request's) of the registered repository key
// with git and opens the repository's services with its store made. Nothing is made when
// a check fails.
func (c *CrossServices) OpenMine(ctx context.Context, key string, number int, head, base string, opts ...Option) (*Services, error) {
	rdir, common, err := c.Repo(key)
	if err != nil {
		return nil, err
	}
	repo, err := gitrepo.Open(ctx, c.env, rdir)
	if err != nil {
		return nil, err
	}
	if repo.CommonDir().String() != common.String() {
		return nil, ErrOtherCommonDir
	}
	if err := mineCheck(ctx, repo, number, head, base); err != nil {
		return nil, err
	}
	return Open(ctx, rdir, append([]Option{WithEnv(c.env), WithCommonDir(common), WithCreateNew()}, opts...)...)
}

// mineCheck asks git whether the review of pull request number (head into base) may be
// started in repo.
func mineCheck(ctx context.Context, repo *gitrepo.Repo, number int, head, base string) error {
	if err := repo.CheckBranch(ctx, head); err == nil {
		_, err := repo.BranchOID(ctx, head)
		var gone *review.NoBranchError
		if errors.As(err, &gone) {
			return &app.MineStartError{Reason: app.MineNoBranch, Number: number, Head: head}
		}
		if err != nil {
			return err // a git that failed does not say the branch is not here
		}
	}
	return app.CheckStart(ctx, repo, head, base, false)
}

// MineError is why the review of a pull request of the registered repository key was not
// started, in words to show.
func (c *CrossServices) MineError(key string, err error) string {
	var me *app.MineStartError
	if errors.As(err, &me) {
		return me.Localize(i18n.Default())
	}
	return c.PlannedError(key, err)
}
