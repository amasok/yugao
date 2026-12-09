package app

import (
	"context"

	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/webauthn"
)

// WebRegistrar starts the TUI's registration of a passkey (openspec/changes/archive/2026-12-07-web-approval
// design.md 3.1): a Web server on this computer's loopback only, with the guards of
// `yugao web` and the registration's API only, that takes one key. The TUI saves the key
// (WebCredentials.Add) only when the user says y, and only when nothing broke in.
type WebRegistrar interface {
	// Register starts the server; registered are the keys the browser must not register
	// again. It stops when ctx is done or the registration is closed.
	Register(ctx context.Context, registered []webauthn.Credential) (WebRegistration, error)
}

// WebRegistration is one registration's server.
type WebRegistration interface {
	// URL is what the browser opens (with its one-time token).
	URL() string
	// Received waits for the key: checked (create, then a get with the new key), or why
	// none came (ErrWebRegistrationInterrupted, ErrWebRegistrationTimeout, the check's
	// error, ctx's).
	Received(ctx context.Context) (webauthn.Credential, error)
	// Interrupted is closed once the guards refused a request (the token's second use, a
	// request without the cookie, a CSRF token or an Origin that does not match) or a
	// second registration came: the key received must not be saved.
	Interrupted() <-chan struct{}
	// Close stops the server and waits for it: no request comes after it.
	Close()
}

var (
	// ErrWebRegistrationInterrupted is a registration called off by a request that broke
	// in (design.md 3.1 の 4).
	ErrWebRegistrationInterrupted = i18n.Errorf(tRegistrationInterrupt)
	// ErrWebRegistrationTimeout is a registration that did not come in time.
	ErrWebRegistrationTimeout = i18n.Errorf(tRegistrationTimeout)
)
