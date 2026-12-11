package wire

import (
	"context"
	"errors"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/workspace"
)

// The status's planned branches (openspec/changes/cross-planned design.md 5 章): the
// worktrees under the place set in repos.toml (or folders.toml while repos.toml does not
// exist), of the registered repositories only, each found with Lstat and small files
// (workspace, no git), and the registered repository's store opened only to read from its
// common directory (never from a worktree). No GitHub client, no approval key, nothing
// written.

// WithStatusPlanned makes OpenStatus give its status the reader of the planned branches
// (app.Status.ReadWith with Planned).
func WithStatusPlanned() Option {
	return func(o *options) { o.planned = true }
}

// registryPlanned is the reader of the planned branches of the global registration's
// repositories.
func registryPlanned(reg *workspace.Registry, cache *regCache) app.StatusPlannedReader {
	reads := &app.PlannedReads{}
	return app.PlannedReaderFunc(func(ctx context.Context) readmodel.StatusPlanned {
		return reads.Read(ctx, registryAdapter{reg: reg, cache: cache}, registryPeeker{cache: cache})
	})
}

// repoPlanned is the reader of the planned branches of the repository whose common
// directory is common, run in the work tree top (the repository's own or a linked
// worktree of it): matched as the owner/name is (registeredRepo, in o's registration),
// read again at every reading. None when it is not registered. A reading given up on (out
// of time) that still runs is not joined by another (the MCP server reads at every
// get_status).
func repoPlanned(o options, common, top string) app.StatusPlannedReader {
	reads := &app.PlannedReads{}
	name := repoName(common)
	reg := o.registry()
	return app.PlannedReaderFunc(func(ctx context.Context) readmodel.StatusPlanned {
		es, entry, ok := registeredRepo{common: common, top: top, reg: reg, env: o.env}.registration(ctx)
		if !ok {
			return readmodel.PlannedNotRead(app.ErrNoPlannedPlace.Error())
		}
		one := singlePlannedRepo{name: name, common: common, entry: entry, planned: es.Planned, reg: reg}
		return reads.Of(ctx, one, one, name)
	})
}

type singlePlannedRepo struct {
	name    string
	common  string
	entry   workspace.Entry
	planned string
	reg     *workspace.Registry // where the home and settings' folders come from
}

func (s singlePlannedRepo) Load(context.Context) (app.Registration, error) {
	form := app.FormNormal
	if f, err := workspace.FindRepo(s.entry.Path); err == nil && f.Form.Bare() {
		form = app.FormBare
	}
	return app.Registration{
		Worktrees: s.planned,
		Repos: []app.RegisteredRepo{{
			Name:      s.name,
			Form:      form,
			Common:    s.common,
			Worktrees: s.entry.Worktrees,
		}},
	}, nil
}

func (s singlePlannedRepo) Worktrees(_ context.Context, _, dir string) (app.Worktrees, error) {
	w, err := s.reg.RepoWorktrees(s.entry.Path, dir)
	if errors.Is(err, workspace.ErrMissing) {
		return app.Worktrees{}, errMissing
	}
	if err != nil {
		return app.Worktrees{}, reasonError{err}
	}
	out := app.Worktrees{Excluded: w.Excluded, NoBranch: w.NoBranch, More: w.More}
	for _, t := range w.List {
		out.List = append(out.List, app.Worktree{Dir: t.Dir, Branch: t.Branch})
	}
	return out, nil
}

func (s singlePlannedRepo) PeekHeads(ctx context.Context, _ string, heads []string) (readmodel.CrossRepo, map[string]bool, error) {
	return peekStoreHeads(ctx, readmodel.CrossRepo{Name: s.name}, s.common, heads)
}
