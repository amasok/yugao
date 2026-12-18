//go:build linux

package localsock

import (
	"net"

	"golang.org/x/sys/unix"
)

// peerCred is conn's peer's credentials (SO_PEERCRED).
func peerCred(conn *net.UnixConn) (*unix.Ucred, error) {
	var cred *unix.Ucred
	err := control(conn, func(fd int) error {
		var err error
		cred, err = unix.GetsockoptUcred(fd, unix.SOL_SOCKET, unix.SO_PEERCRED)
		return err
	})
	return cred, err
}

// PeerUID is the uid of conn's peer (SO_PEERCRED).
func PeerUID(conn *net.UnixConn) (int, error) {
	cred, err := peerCred(conn)
	if err != nil {
		return -1, err
	}
	return int(cred.Uid), nil
}

// PeerPID is the pid of conn's peer (SO_PEERCRED).
func PeerPID(conn *net.UnixConn) (int, error) {
	cred, err := peerCred(conn)
	if err != nil {
		return -1, err
	}
	return int(cred.Pid), nil
}
