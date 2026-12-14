package wire

import (
	"context"
	"errors"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/gitrepo"
	"github.com/amasok/yugao/internal/i18n"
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
	if err := c.Cross.CheckPlanned(ctx, key, dir, branch); err != nil {
		return nil, err
	}
	// A bare repository's planned branch is started in its worktree dir (design-tui.md 3 章).
	rdir, common, err := c.repoDir(key, dir)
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
	if err := app.CheckStart(ctx, repo, branch, ""); err != nil {
		return nil, err
	}
	mode := WithoutMigrate()
	if create {
		mode = WithCreateNew()
	}
	return Open(ctx, rdir, append([]Option{WithEnv(c.env), WithCommonDir(common), mode}, opts...)...)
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
