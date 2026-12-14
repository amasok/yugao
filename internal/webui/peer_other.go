//go:build unix && !linux && !darwin

package webui

import (
	"errors"
	"net"
)

// peerUID cannot read the peer's uid on this system: every connection is refused.
func peerUID(*net.UnixConn) (int, error) {
	return -1, errors.New("the peer's uid cannot be read on this system")
}
