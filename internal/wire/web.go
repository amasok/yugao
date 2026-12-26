package wire

import (
	"cmp"
	"context"
	"crypto/rand"
	"errors"
	"path/filepath"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/approvalkey"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/store"
	"github.com/amasok/yugao/internal/webauthn"
)

// `yugao web` (openspec/changes/archive/2026-12-07-web-approval design.md 1 章): the TUI's services of the
// repository it started in, with the passkeys' file for the browser's approvals, under
// web.lock (one Web server a repository; the TUI may run alongside, the sends one at a time
// under send.lock).

var _ app.WebCredentials = (*approvalkey.WebCredentials)(nil)

// WebServices are what `yugao web` runs on: the services, the passkeys' file (read again
// at each check) and the prover of the passkey's checks.
type WebServices struct {
	*Services
	Credentials app.WebCredentials
	Prover      *app.WebProver
	unlock      func()
}

// Close lets go of web.lock and closes the store.
func (w *WebServices) Close() error {
	w.unlock()
	return w.Services.Close()
}

// OpenWeb opens the repository dir is in for `yugao web`: ErrWebCross outside a
// repository (the caller opens the cross-repo web, OpenCrossWeb), refused when another
// `yugao web` (the cross-repo one included) holds it, when the approval key does not pass
// its checks, and when no passkey is registered (or their file cannot be trusted).
func OpenWeb(ctx context.Context, dir string, opts ...Option) (*WebServices, error) {
	place, err := Locate(ctx, dir, opts...)
	if err != nil {
		return nil, err
	}
	if place.Cross {
		return nil, ErrWebCross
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
	if errors.Is(err, store.ErrWebLocked) {
		return fail(ErrWebRunning)
	}
	if err != nil {
		return fail(err)
	}
	failLocked := func(err error) (*WebServices, error) {
		unlock()
		return fail(err)
	}
	if err := s.approvalKey.Check(); err != nil {
		if errors.Is(err, approvalkey.ErrNoKey) {
			return failLocked(i18n.Errorf(tNoKeyYet, err))
		}
		return failLocked(i18n.Errorf(tKeyUnusable, err))
	}
	creds := approvalkey.NewWebCredentials(s.approvalKey)
	list, err := creds.Load()
	if err != nil {
		return failLocked(err)
	}
	if len(list) == 0 {
		return failLocked(app.ErrNoWebCredentials)
	}
	return &WebServices{Services: s, Credentials: creds, Prover: app.NewWebProver(creds, rand.Reader), unlock: unlock}, nil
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
// key is checked as anywhere else (a link, its owner, 0600), and at every call that it is
// outside the repositories the view has then (crossCredentials).
func (c *CrossServices) WebCredentials() app.WebCredentials { return crossCredentials{c} }

// errCrossKeysPlace is the settings' folder (the approval key, the passkeys' file) not known
// to be outside the repositories of the cross-repo view.
var errCrossKeysPlace = i18n.Errorf(tCrossKeysPlace)

// crossCredentials is the passkeys' file of the cross-repo view, not used while the
// settings' folder is inside a repository an agent may write: a registered one (read again
// at every call: the user registers while the view is open), or the one the TUI started in.
// A registration that may not be used names no repositories to compare with, and refuses too.
type crossCredentials struct{ c *CrossServices }

func (w crossCredentials) file() (*approvalkey.WebCredentials, error) {
	es, err := w.c.book.Load()
	if err != nil {
		return nil, err
	}
	if why := cmp.Or(es.Refused, es.Unmovable.Unusable); why != "" {
		return nil, i18n.Errorf(tCrossKeysWhy, errCrossKeysPlace, why)
	}
	in := []string{w.c.configDir}
	if es.Unmovable.Inside || insideRepos(in, es.Repos) ||
		w.c.here != nil && insideAny(in, []string{w.c.here.path, w.c.here.common}) ||
		w.c.started != nil && insideAny(in, []string{w.c.started.Path}) {
		return nil, errCrossKeysPlace
	}
	return approvalkey.NewWebCredentials(approvalkey.NewOutsideRepo(filepath.Join(w.c.configDir, approvalkey.FileName))), nil
}

func (w crossCredentials) Load() ([]webauthn.Credential, error) {
	f, err := w.file()
	if err != nil {
		return nil, err
	}
	return f.Load()
}

func (w crossCredentials) Add(c webauthn.Credential) error {
	f, err := w.file()
	if err != nil {
		return err
	}
	return f.Add(c)
}

func (w crossCredentials) Remove(id []byte) error {
	f, err := w.file()
	if err != nil {
		return err
	}
	return f.Remove(id)
}

func (w crossCredentials) RaiseSignCount(id []byte, count uint32) error {
	f, err := w.file()
	if err != nil {
		return err
	}
	return f.RaiseSignCount(id, count)
}
