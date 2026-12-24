//go:build !linux && !darwin

package tuiopen

import (
	"context"

	"github.com/amasok/yugao/internal/readmodel"
)

// Windows and the systems where the peer's uid cannot be read have no socket (design.md
// 2.2): the TUI does not wait, and the caller finds none.

// Supported reports whether this system has the TUI's socket.
const Supported = false

// Server is not made on this system.
type Server struct{}

// Serve refuses: ErrUnsupported.
func Serve(context.Context, string, Self, Desk) (*Server, error) { return nil, ErrUnsupported }

// SetFolder does nothing.
func (*Server) SetFolder(string) {}

// Close does nothing.
func (*Server) Close() {}

// List finds none.
func List(context.Context, string, string) []Running { return nil }

// Statuses asks nobody.
func Statuses(context.Context, []Running) {}

// ByLane finds none: not_running.
func ByLane(context.Context, string, string, string) (Running, error) {
	return Running{}, &Failure{Code: 3, Reason: ReasonNotRunning}
}

// Silent finds none.
func Silent(context.Context, string, string, []Running) []int { return nil }

// QuitLane finds none: not_running.
func QuitLane(_ context.Context, _, lane, _ string) (r Running, out readmodel.TUIQuit, ok bool, err error) {
	return Running{}, readmodel.TUIQuit{V: 1, State: QuitNotRunning, Lane: lane}, false, nil
}

// Quit refuses: ErrUnsupported.
func Quit(context.Context, Running) (readmodel.TUIQuit, error) {
	return readmodel.TUIQuit{}, ErrUnsupported
}

// OpenAt cannot ask: the work tree may be open.
func OpenAt(context.Context, string, string, string) bool { return true }

// Send refuses: ErrUnsupported.
func Send(context.Context, Running, Place, string) (state, why string, err error) {
	return "", "", ErrUnsupported
}
