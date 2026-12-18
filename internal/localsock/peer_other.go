//go:build unix && !linux && !darwin

package localsock

import (
	"errors"
	"net"
)

// errNoPeer is a system whose peer's uid and pid cannot be read: every connection is
// refused.
var errNoPeer = errors.New("the peer's uid cannot be read on this system")

// PeerUID cannot read the peer's uid on this system.
func PeerUID(*net.UnixConn) (int, error) { return -1, errNoPeer }

// PeerPID cannot read the peer's pid on this system.
func PeerPID(*net.UnixConn) (int, error) { return -1, errNoPeer }
