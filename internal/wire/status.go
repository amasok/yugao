package wire

import (
	"context"
	"path/filepath"
	"time"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/gitrepo"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
	"github.com/amasok/yugao/internal/workspace"
	"github.com/amasok/yugao/internal/xdg"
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
	var o options
	for _, f := range opts {
		f(&o)
	}
	place, err := Locate(ctx, dir)
	if err != nil {
		return nil, err
	}
	if place.Cross {
		f, err := workspace.New(xdg.ConfigDir(), place.Folder)
		if err != nil {
			return nil, err
		}
		st := app.NewStatus(readmodel.StatusFolder, folders{f}, peeker{f}, app.SystemClock{})
		if o.reviews {
			st.WithReviews(folderReviews(o, f))
		}
		if o.planned {
			st.WithPlanned(folderPlanned(f))
		}
		return st, nil
	}
	// Place keeps no common directory: git is asked again, as Open asks it.
	loc, err := gitrepo.Locate(ctx, place.Folder)
	if err != nil {
		return nil, err
	}
	if loc.Bare {
		return nil, gitrepo.ErrBare
	}
	// As Open (#54): the store of another repository a rewritten .git names is not read.
	if err := checkOwnTree(ctx, place.Folder, loc.Top, loc.Common); err != nil {
		return nil, err
	}
	st := RepoStatus(loc.Common)
	if o.reviews {
		st.WithReviews(repoReviews(o, loc.Common, loc.Top))
	}
	if o.planned {
		st.WithPlanned(repoPlanned(loc.Common, loc.Top))
	}
	return st, nil
}

// RepoStatus is the status of the one repository whose common directory is common: the
// MCP server's get_status, which reads no registration (design.md 6a 章).
func RepoStatus(common string) *app.Status {
	one := oneRepo{name: termsafe.Visible(filepath.Base(filepath.Dir(common))), common: common}
	return app.NewStatus(readmodel.StatusRepo, one, one, app.SystemClock{})
}

// oneRepo is one repository as the status's registration and reader.
type oneRepo struct{ name, common string }

func (o oneRepo) Load(context.Context) (app.Registration, error) {
	return app.Registration{Repos: []app.RegisteredRepo{{Name: o.name}}}, nil
}

func (o oneRepo) Peek(ctx context.Context, _ string) (readmodel.CrossRepo, error) {
	return peekStore(ctx, readmodel.CrossRepo{Name: o.name, ReadAt: time.Now()}, o.common)
}

var (
	_ app.StatusRepos = oneRepo{}
	_ app.Peeker      = oneRepo{}
	_ app.StatusRepos = folders{}
)
