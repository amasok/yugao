// Package wire builds the use cases on the adapters: the repository yugao started in
// (gitrepo), its store under the git common directory (store, ADR 0106) and the clock. The
// entry points get the use cases from here and never import the adapters (ADR 0003).
package wire

import (
	"context"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/gitrepo"
	"github.com/amasok/yugao/internal/store"
)

// Services are the use cases of one repository, on its open store.
type Services struct {
	Review *app.Review
	Query  *app.Query
	store  *store.Store
}

// Close closes the store.
func (s *Services) Close() error { return s.store.Close() }

// Open finds the repository dir is in, opens its store (checking where it lives first)
// and builds the use cases on them.
func Open(ctx context.Context, dir string) (*Services, error) {
	repo, err := gitrepo.Open(ctx, dir)
	if err != nil {
		return nil, err
	}
	st, err := store.OpenInRepo(ctx, repo.CommonDir())
	if err != nil {
		return nil, err
	}
	rv, q := app.New(storeAdapter{st}, repo, app.SystemClock{})
	return &Services{Review: rv, Query: q, store: st}, nil
}

// storeAdapter makes *store.Store an app.Store: the store's transactions are *store.Tx,
// which has app.Tx's methods.
type storeAdapter struct{ s *store.Store }

var (
	_ app.Tx            = (*store.Tx)(nil)
	_ app.Git           = (*gitrepo.Repo)(nil)
	_ app.DataVersioner = storeAdapter{}
)

func (a storeAdapter) Update(ctx context.Context, fn func(app.Tx) error) error {
	return a.s.Update(ctx, func(t *store.Tx) error { return fn(t) })
}

// DataVersion lets app.Query.Wait look only when someone wrote (app.DataVersioner).
func (a storeAdapter) DataVersion(ctx context.Context) (int64, error) { return a.s.DataVersion(ctx) }

func (a storeAdapter) View(ctx context.Context, fn func(app.Tx) error) error {
	return a.s.View(ctx, func(t *store.Tx) error { return fn(t) })
}
