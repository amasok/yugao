package wire

import (
	"context"
	"errors"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/gitrepo"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/repopath"
	"github.com/amasok/yugao/internal/store"
	"github.com/amasok/yugao/internal/termsafe"
)

// The start of a planned branch from the cross-repo view (openspec/changes/cross-planned
// design.md 4.2): the worktree looked at again, git asked whether the review may be
// started before any store is opened, then the registered repository opened as the way
// into it opens it (its .git, never the worktree's), its store made only when the user
// was shown there was none (create). The review itself is started by the screen gone into
// (app.Review.StartReview, user:tui).

// OpenPlanned checks the planned branch branch of the worktree dir (relative to the
// registered repository key) again and opens the repository's services to start its
// review in. Nothing is made or written when a check fails.
func (c *CrossServices) OpenPlanned(ctx context.Context, key, dir, branch string, create bool, opts ...Option) (*Services, error) {
	return c.OpenPlannedOn(ctx, key, dir, branch, "", create, opts...)
}

// OpenPlannedOn is OpenPlanned for a review to be started on base ("" the default branch).
func (c *CrossServices) OpenPlannedOn(ctx context.Context, key, dir, branch, base string, create bool, opts ...Option) (*Services, error) {
	repo, rdir, common, err := c.plannedRepo(ctx, key, dir, branch)
	if err != nil {
		return nil, err
	}
	if err := app.CheckStart(ctx, repo, branch, base, create); err != nil {
		return nil, err
	}
	mode := WithoutMigrate()
	if create {
		mode = WithCreateNew()
	}
	return Open(ctx, rdir, append([]Option{WithEnv(c.env), WithCommonDir(common), mode}, opts...)...)
}

// PlannedBases are what the planned branch may be stacked on (openspec/changes/archive/2026-12-25-stacked-prs
// design-local.md 2 章), the worktree looked at again first: git is asked only, and no
// store is opened or made. entries are the repository's layers as the view has them.
func (c *CrossServices) PlannedBases(ctx context.Context, key, dir, branch string, entries []readmodel.StackEntry) (readmodel.BaseChoices, error) {
	repo, _, _, err := c.plannedRepo(ctx, key, dir, branch)
	if err != nil {
		return readmodel.BaseChoices{}, err
	}
	return app.PlannedBases(ctx, repo, branch, entries)
}

// plannedRepo is the git of the registered repository key, its directory and its common
// directory, once the planned branch of its worktree dir was looked at again.
func (c *CrossServices) plannedRepo(ctx context.Context, key, dir, branch string) (*gitrepo.Repo, string, repopath.Common, error) {
	var none repopath.Common
	if err := c.Cross.CheckPlanned(ctx, key, dir, branch); err != nil {
		return nil, "", none, err
	}
	// A bare repository's planned branch is started in its worktree dir (design-tui.md 3 章).
	rdir, common, err := c.repoDir(key, dir)
	if err != nil {
		return nil, "", none, err
	}
	repo, err := gitrepo.Open(ctx, c.env, rdir)
	if err != nil {
		return nil, "", none, err
	}
	if repo.CommonDir().String() != common.String() {
		return nil, "", none, ErrOtherCommonDir
	}
	return repo, rdir, common, nil
}

// PlannedError is why the planned branch of the registered repository key was not
// started, in words to show.
func (c *CrossServices) PlannedError(key string, err error) string {
	l := i18n.Default()
	n := termsafe.Visible(c.displayName(key))
	var ve *store.VersionError
	var ie *app.InputError
	switch {
	case errors.Is(err, app.ErrBranchChanged):
		return tPlannedBranchChanged.F(l, n)
	case errors.Is(err, store.ErrNotNew):
		return tPlannedDataMade.F(l, n)
	case errors.Is(err, store.ErrNoData):
		return tPlannedNoData.F(l, n)
	case errors.As(err, &ve) && ve.Older():
		return tPlannedOlder.F(l, n)
	case errors.As(err, &ie):
		return tPlannedCannot.F(l, n, reasonIn(l, err))
	}
	return c.enterError(l, key, false, err)
}
