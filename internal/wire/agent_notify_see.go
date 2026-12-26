package wire

import (
	"context"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/gitrepo"
)

// NudgeSee reads what became of an ask of these services' repository, for as long as the TUI
// runs: the store is opened anew each time (OpenPeek: only to read, and only the same
// repository's), so that it is read after its screen is left and its store closed. A store
// that cannot be read is an error, with which nothing is put. opts are WithEnv and the like.
func (s *Services) NudgeSee(opts ...Option) app.NudgeSee {
	top, common := s.top.String(), s.common
	return func(ctx context.Context, ask app.NudgeAsk) (app.NudgeLook, error) {
		p, err := OpenPeek(ctx, top, append(append([]Option{}, opts...), WithCommonDir(common))...)
		if err != nil {
			return app.NudgeLook{}, err
		}
		defer p.Close()
		return p.Query.NudgeLook(ctx, ask)
	}
}

// NudgeWorktree is where branch is checked out in these services' repository, "" when it is
// nowhere or is not known: it only orders the screens to choose from.
func (s *Services) NudgeWorktree(opts ...Option) func(ctx context.Context, branch string) string {
	top, e := s.top.String(), newOptions(opts).env
	return func(ctx context.Context, branch string) string {
		if branch == "" {
			return ""
		}
		repo, err := gitrepo.Open(ctx, e, top)
		if err != nil {
			return ""
		}
		wt, err := repo.BranchWorktree(ctx, branch)
		if err != nil || !wt.CheckedOut {
			return ""
		}
		return wt.Path
	}
}
