package wire

import (
	"context"

	"github.com/amasok/yugao/internal/gitrepo"
)

// The TUI's registration screen and the fetch from the cross-repo view
// (openspec/changes/archive/2026-12-14-ghq-anywhere design-tui.md 1・2 章, design-github.md 3 章).

// Repos is `yugao repos`'s use cases for the cross-repo view's registration screen: an
// owner's repositories read with the view's searcher (kept in memory for a minute, the
// view's pause after GitHub's rate limit shared, not counted as an agent's reading), the
// registration written under its lock, and ghq get built for the user's terminal.
func (c *CrossServices) Repos(ctx context.Context, opts ...Option) (*ReposServices, error) {
	r, err := OpenRepos(ctx, append([]Option{WithEnv(c.env)}, opts...)...)
	if err != nil {
		return nil, err
	}
	r.search = c.Search
	return r, nil
}

// OpenNew opens the registered repository key, which has no store, with its store made
// (design-tui.md 2 章 の「データなし」): git asked first whether it opens the repository
// the view read, the store made only when there is none at all (WithCreateNew).
func (c *CrossServices) OpenNew(ctx context.Context, key string, opts ...Option) (*Services, error) {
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
	return Open(ctx, rdir, append([]Option{WithEnv(c.env), WithCommonDir(common), WithCreateNew()}, opts...)...)
}
