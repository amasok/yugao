package wire

import (
	"context"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/gitrepo"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/repopath"
	"github.com/amasok/yugao/internal/workspace"
)

// The status, only read (openspec/changes/archive/2026-12-05-status-jsondesign.md 2・3・6 章): the stores are
// opened as the cross-repo view's rows are (store.OpenReadOnly), never made, migrated or
// mended. No GitHub client, no approval key, and no git but Locate's rev-parse.

// OpenStatus is the status of where dir is, decided as the TUI decides its screen
// (Locate): the repository dir is in, or the registered repositories of the folder.
//
// With WithStatusReviews, the status has the reader of the reviews (status_reviews.go):
// that is the only GitHub client and the only file written. Other options but the tests'
// are not used.
func OpenStatus(ctx context.Context, dir string, opts ...Option) (*app.Status, error) {
	o := newOptions(opts)
	place, err := Locate(ctx, dir, opts...)
	if err != nil {
		return nil, err
	}
	if place.Cross {
		registry, err := o.registry()
		if err != nil {
			return nil, err
		}
		book := workspace.NewBook(registry, nil)
		clock := app.SystemClock{}
		st := app.NewStatus(readmodel.StatusFolder, registryAdapter{book: book}, registryPeeker{book: book, clock: clock}, clock)
		if o.reviews {
			st.WithReviews(registryReviews(o, book))
		}
		if o.planned {
			st.WithPlanned(registryPlanned(book))
		}
		st.WithWatchers(watchReaderOf(o), nil).WithAutoRequest(autoRequestMode(o)) // the watchers: only when asked
		return st, nil
	}
	// Place keeps no common directory: git is asked again, as Open asks it.
	loc, err := gitrepo.Locate(ctx, o.env, place.Folder)
	if err != nil {
		return nil, err
	}
	if loc.Bare {
		return nil, gitrepo.ErrBare
	}
	// As Open (#54): the store of another repository a rewritten .git names is not read.
	if err := checkOwnTree(ctx, o.env, place.Folder, loc.Top, loc.Common); err != nil {
		return nil, err
	}
	registry, err := o.registry()
	if err != nil {
		return nil, err
	}
	st := RepoStatus(loc.Common, registeredScope(registeredRepo{common: loc.Common, top: loc.Top, reg: registry, env: o.env}))
	if o.reviews {
		rr, err := repoReviews(o, loc.Common, loc.Top)
		if err != nil {
			return nil, err
		}
		st.WithReviews(rr)
	}
	if o.planned {
		st.WithPlanned(repoPlanned(o, registry, loc.Common, loc.Top))
	}
	st.WithWatchers(watchReaderOf(o), storeScopeOf(loc.Common)).WithAutoRequest(autoRequestMode(o)) // the watchers: only when asked
	return st, nil
}

// RepoStatus is the status of the one repository whose common directory is common: the
// MCP server's get_status, which reads no registration but what scope reads
// (design.md 6a 章). scope is the row's owner/name (readmodel.CrossRepo.Scope, "" for
// none; nil: none is read), openspec/changes/archive/2026-12-15-mcp-repos design-mcp.md 2.2.
func RepoStatus(common repopath.Common, scope func(context.Context) string) *app.Status {
	clock := app.SystemClock{}
	one := oneRepo{name: repoName(common.String()), common: common, clock: clock, scope: scope}
	return app.NewStatus(readmodel.StatusRepo, one, one, clock)
}

// oneRepo is one repository as the status's registration and reader.
type oneRepo struct {
	name   string
	common repopath.Common
	clock  app.Clock // the row's ReadAt
	scope  func(context.Context) string
	// fixed makes the reasons of a store not read words of a fixed set (listReason): the
	// MCP server's rows of another repository (mcp_repos.go) hold no path.
	fixed bool
}

func (o oneRepo) Load(context.Context) (app.Registration, error) {
	return app.Registration{Repos: []app.RegisteredRepo{{Name: o.name}}}, nil
}

func (o oneRepo) Peek(ctx context.Context, _ string) (readmodel.CrossRepo, error) {
	out := readmodel.CrossRepo{Name: o.name, ReadAt: o.clock.Now()}
	if o.scope != nil {
		out.Scope = o.scope(ctx)
	}
	r, err := peekStore(ctx, out, o.common)
	if o.fixed {
		r = fixedReason(ctx, r)
	}
	return r, err
}

var (
	_ app.StatusRepos = oneRepo{}
	_ app.Peeker      = oneRepo{}
	_ app.StatusRepos = registryAdapter{}
)
