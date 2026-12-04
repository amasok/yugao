// Package wire builds the use cases on the adapters: the repository yugao started in
// (gitrepo), its store under the git common directory (store, ADR 0106), the sender to
// GitHub (ghsync) and the clock. The entry points get the use cases from here and never
// import the adapters (ADR 0003).
package wire

import (
	"context"
	"errors"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/ghsync"
	"github.com/amasok/yugao/internal/github"
	"github.com/amasok/yugao/internal/gitrepo"
	"github.com/amasok/yugao/internal/store"
)

// Services are the use cases of one repository, on its open store.
type Services struct {
	Review  *app.Review
	Query   *app.Query
	Publish *app.Publish
	store   *store.Store
}

// Close closes the store.
func (s *Services) Close() error { return s.store.Close() }

// Option changes how the services are built.
type Option func(*options)

type options struct {
	client func(ctx context.Context) (*github.Client, error)
}

// WithGitHubClient makes the GitHub client with newClient instead of `gh auth token` and
// api.github.com: for the tests, with a fake GitHub.
func WithGitHubClient(newClient func(ctx context.Context) (*github.Client, error)) Option {
	return func(o *options) { o.client = newClient }
}

// Open finds the repository dir is in, opens its store (checking where it lives first)
// and builds the use cases on them.
func Open(ctx context.Context, dir string, opts ...Option) (*Services, error) {
	var o options
	for _, f := range opts {
		f(&o)
	}
	repo, err := gitrepo.Open(ctx, dir)
	if err != nil {
		return nil, err
	}
	st, err := store.OpenInRepo(ctx, repo.CommonDir())
	if err != nil {
		return nil, err
	}
	var sopts []ghsync.Option
	if o.client != nil {
		sopts = append(sopts, ghsync.WithClient(o.client))
	}
	sa := storeAdapter{st}
	rv, q := app.New(sa, repo, app.SystemClock{})
	pub := app.NewPublish(sa, repo, app.SystemClock{}, ghsync.New(repo, sopts...), sa)
	return &Services{Review: rv, Query: q, Publish: pub, store: st}, nil
}

// storeAdapter makes *store.Store an app.Store: the store's transactions are *store.Tx,
// which has app.Tx's methods.
type storeAdapter struct{ s *store.Store }

var (
	_ app.Tx            = (*store.Tx)(nil)
	_ app.Git           = (*gitrepo.Repo)(nil)
	_ app.PublishGit    = (*gitrepo.Repo)(nil)
	_ app.Remote        = (*ghsync.Sender)(nil)
	_ app.DataVersioner = storeAdapter{}
	_ app.SendLock      = storeAdapter{}
)

func (a storeAdapter) Update(ctx context.Context, fn func(app.Tx) error) error {
	return a.s.Update(ctx, func(t *store.Tx) error { return fn(t) })
}

// DataVersion lets app.Query.Wait look only when someone wrote (app.DataVersioner).
func (a storeAdapter) DataVersion(ctx context.Context) (int64, error) { return a.s.DataVersion(ctx) }

func (a storeAdapter) View(ctx context.Context, fn func(app.Tx) error) error {
	return a.s.View(ctx, func(t *store.Tx) error { return fn(t) })
}

// LockSend takes the store's send lock (app.SendLock).
func (a storeAdapter) LockSend(ctx context.Context) (func(), error) {
	unlock, err := a.s.LockSend(ctx)
	if errors.Is(err, store.ErrSendLocked) {
		return nil, app.ErrSendBusy
	}
	return unlock, err
}
