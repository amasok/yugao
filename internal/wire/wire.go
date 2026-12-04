// Package wire builds the use cases on the adapters: the repository yugao started in
// (gitrepo), its store under the git common directory (store, ADR 0106), the sender to
// GitHub (ghsync) and the clock. The entry points get the use cases from here and never
// import the adapters (ADR 0003).
package wire

import (
	"context"
	"errors"
	"os"
	"path/filepath"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/approvalkey"
	"github.com/amasok/yugao/internal/ghsync"
	"github.com/amasok/yugao/internal/github"
	"github.com/amasok/yugao/internal/gitrepo"
	"github.com/amasok/yugao/internal/store"
	"github.com/amasok/yugao/internal/xdg"
)

// Services are the use cases of one repository, on its open store.
type Services struct {
	Review  *app.Review
	Query   *app.Query
	Publish *app.Publish
	// FastForward takes in the commits only GitHub's branch has (design.md 5.7).
	FastForward *app.FastForward
	store       *store.Store
}

// Close closes the store.
func (s *Services) Close() error { return s.store.Close() }

// Option changes how the services are built.
type Option func(*options)

type options struct {
	client func(ctx context.Context) (*github.Client, error)
	links  app.PRLinks
}

// WithPRLinks makes the fast-forward read the changes' PR links from links (the tests).
func WithPRLinks(links app.PRLinks) Option {
	return func(o *options) { o.links = links }
}

// noLinks reads no signed PR link: the fast-forward refuses until the links are signed
// (design.md 2.5).
type noLinks struct{}

func (noLinks) LinkedPR(context.Context, string) (app.PRLink, error) {
	return app.PRLink{}, app.ErrNoPRLink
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
	// The approvals' key lives outside the repository (design.md 7.5): a sandboxed agent
	// can write the work tree and .git, not yugao's config folder.
	top, err := gitrepo.TopLevel(ctx, dir)
	if err != nil {
		st.Close()
		return nil, err
	}
	key := keyAdapter{approvalkey.New(filepath.Join(xdg.ConfigDir(), approvalkey.FileName), top, repo.CommonDir())}
	home, _ := os.UserHomeDir()
	sender := ghsync.New(repo, sopts...)
	pub := app.NewPublish(sa, repo, app.SystemClock{}, sender, sa, key).WithHome(home)
	var links app.PRLinks = noLinks{}
	if o.links != nil {
		links = o.links
	}
	ff := app.NewFastForward(sa, repo, repo, app.SystemClock{}, sender, links, sa, home)
	return &Services{Review: rv, Query: q, Publish: pub, FastForward: ff, store: st}, nil
}

// keyAdapter makes the approval key an app.Signer: no key yet is no valid signature.
type keyAdapter struct{ k *approvalkey.Key }

func (a keyAdapter) Sign(msg []byte) (string, error) { return a.k.Sign(msg) }

func (a keyAdapter) Revoke(id string) error          { return a.k.Revoke(id) }
func (a keyAdapter) Revoked(id string) (bool, error) { return a.k.Revoked(id) }

func (a keyAdapter) Verify(msg []byte, sig string) (bool, error) {
	ok, err := a.k.Verify(msg, sig)
	if errors.Is(err, approvalkey.ErrNoKey) {
		return false, nil
	}
	return ok, err
}

// storeAdapter makes *store.Store an app.Store: the store's transactions are *store.Tx,
// which has app.Tx's methods.
type storeAdapter struct{ s *store.Store }

var (
	_ app.Tx            = (*store.Tx)(nil)
	_ app.Git           = (*gitrepo.Repo)(nil)
	_ app.PublishGit    = (*gitrepo.Repo)(nil)
	_ app.Remote        = (*ghsync.Sender)(nil)
	_ app.FFGit         = (*gitrepo.Repo)(nil)
	_ app.FFRemote      = (*ghsync.Sender)(nil)
	_ app.DataVersioner = storeAdapter{}
	_ app.SendLock      = storeAdapter{}
	_ app.Signer        = keyAdapter{}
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
