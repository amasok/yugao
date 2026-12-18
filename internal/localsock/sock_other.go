//go:build !unix

package localsock

import (
	"context"
	"net"
	"time"
)

// This system has no sockets (Windows): every function refuses with ErrUnsupported.

// Supported reports whether this system has the sockets.
const Supported = false

// Listen is refused.
func Listen(string, string) (*net.UnixListener, error) { return nil, ErrUnsupported }

// RemoveStale is refused.
func RemoveStale(string) error { return ErrUnsupported }

// RemoveOwn does nothing.
func RemoveOwn(string) {}

// ReadLine is refused.
func ReadLine(*net.UnixConn, int, time.Duration, func(*net.UnixConn) (int, error)) ([]byte, error) {
	return nil, ErrUnsupported
}

// PeerUID is refused.
func PeerUID(*net.UnixConn) (int, error) { return -1, ErrUnsupported }

// PeerPID is refused.
func PeerPID(*net.UnixConn) (int, error) { return -1, ErrUnsupported }

// Sockets are none here.
type Sockets struct{}

// Serve accepts nothing.
func Serve(context.Context, []*net.UnixListener, int, func(*net.UnixConn)) *Sockets {
	return &Sockets{}
}

// Close does nothing.
func (*Sockets) Close() {}

// Dial is refused.
func Dial(context.Context, string, string, time.Duration) (*net.UnixConn, error) {
	return nil, ErrUnsupported
}
