package wire

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/approvalkey"
	"github.com/amasok/yugao/internal/store"
	"github.com/amasok/yugao/internal/xdg"
)

// `yugao web` (openspec/changes/archive/2026-12-07-web-approval design.md 1 章): the TUI's services of the
// repository it started in, with the passkeys' file for the browser's approvals, under
// web.lock (one Web server a repository; the TUI may run alongside, the sends one at a time
// under send.lock).

var _ app.WebCredentials = (*approvalkey.WebCredentials)(nil)

// ErrWebOutside is `yugao web` run outside a repository.
var ErrWebOutside = errors.New("リポジトリの中で動かしてください (yugao web は起動したリポジトリの承認だけを出します)")

// ErrWebRunning is another `yugao web` running on the repository.
var ErrWebRunning = store.ErrWebLocked

// WebServices are what `yugao web` runs on: the services (Publish with the passkeys) and the
// passkeys' file (read again at each check).
type WebServices struct {
	*Services
	Credentials app.WebCredentials
	unlock      func()
}

// Close lets go of web.lock and closes the store.
func (w *WebServices) Close() error {
	w.unlock()
	return w.Services.Close()
}

// OpenWeb opens the repository dir is in for `yugao web`: refused outside a repository,
// when another `yugao web` runs on it, when the approval key does not pass its checks, and
// when no passkey is registered (or their file cannot be trusted).
func OpenWeb(ctx context.Context, dir string, opts ...Option) (*WebServices, error) {
	place, err := Locate(ctx, dir)
	if err != nil {
		return nil, err
	}
	if place.Cross {
		return nil, ErrWebOutside
	}
	s, err := Open(ctx, place.Folder, opts...)
	if err != nil {
		return nil, err
	}
	fail := func(err error) (*WebServices, error) {
		s.Close()
		return nil, err
	}
	unlock, err := s.store.LockWeb(ctx)
	if err != nil {
		return fail(err)
	}
	failLocked := func(err error) (*WebServices, error) {
		unlock()
		return fail(err)
	}
	if err := s.approvalKey.Check(); err != nil {
		if errors.Is(err, approvalkey.ErrNoKey) {
			return failLocked(fmt.Errorf("%w。TUI で一度承認すると作られます", err))
		}
		return failLocked(fmt.Errorf("承認の鍵を使えません: %w", err))
	}
	creds := approvalkey.NewWebCredentials(s.approvalKey)
	list, err := creds.Load()
	if err != nil {
		return failLocked(err)
	}
	if len(list) == 0 {
		return failLocked(app.ErrNoWebCredentials)
	}
	s.Publish.WithWebCredentials(creds)
	return &WebServices{Services: s, Credentials: creds, unlock: unlock}, nil
}

// VersionChanged reports whether the store's version is no longer this build's: another
// yugao migrated it while `yugao web` ran (design.md 1 章: the server then stops). A
// failed read is no change (the next look reads again).
func (w *WebServices) VersionChanged(ctx context.Context) bool {
	v, err := w.store.SchemaVersion(ctx)
	return err == nil && v != store.Version()
}

// WebCredentials are the passkeys' file the TUI's key screen (W) lists, adds to and
// removes from (design.md 3.1), next to the approval key (nil for the MCP server).
func (s *Services) WebCredentials() app.WebCredentials {
	if s.approvalKey == nil {
		return nil
	}
	return approvalkey.NewWebCredentials(s.approvalKey)
}

// WebCredentials are the passkeys' file for the cross-repo view's key screen. The approval
// key is checked as anywhere else (a link, its owner, 0600); there is no repository the
// view stands in to keep it out of.
func (c *CrossServices) WebCredentials() app.WebCredentials {
	return approvalkey.NewWebCredentials(approvalkey.New(filepath.Join(xdg.ConfigDir(), approvalkey.FileName)))
}
