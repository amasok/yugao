//go:build !unix

package webui

import (
	"context"

	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/i18n"
)

// This system has no socket of the cross-repo web (openspec/changes/archive/2026-12-15-web-anywhere
// design-open.md 2.1: Windows): `yugao web open` and open_in_tui's web: true are refused.

// SocketsSupported reports whether this system has the socket.
const SocketsSupported = false

// Sockets are none here.
type Sockets struct{}

// Paths are none.
func (*Sockets) Paths() []string { return nil }

// Close does nothing.
func (*Sockets) Close() {}

// ServeSockets makes no socket.
func ServeSockets(context.Context, []string, *Server) (*Sockets, error) {
	return nil, socketError(i18n.Default(), CodeUnsupported)
}

// RequestURL is refused.
func RequestURL(context.Context, env.Env, string) (string, error) {
	return "", socketError(i18n.Default(), CodeUnsupported)
}

// RequestOpen is refused.
func RequestOpen(context.Context, env.Env, string) error {
	return socketError(i18n.Default(), CodeUnsupported)
}
