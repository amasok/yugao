//go:build darwin

package localsock

import (
	"net"

	"golang.org/x/sys/unix"
)

// PeerUID is the uid of conn's peer (LOCAL_PEERCRED, as getpeereid reads it).
func PeerUID(conn *net.UnixConn) (int, error) {
	uid := -1
	err := control(conn, func(fd int) error {
		cred, err := unix.GetsockoptXucred(fd, unix.SOL_LOCAL, unix.LOCAL_PEERCRED)
		if err == nil {
			uid = int(cred.Uid)
		}
		return err
	})
	return uid, err
}

// PeerPID is the pid of conn's peer (LOCAL_PEERPID).
func PeerPID(conn *net.UnixConn) (int, error) {
	pid := -1
	err := control(conn, func(fd int) error {
		p, err := unix.GetsockoptInt(fd, unix.SOL_LOCAL, unix.LOCAL_PEERPID)
		if err == nil {
			pid = p
		}
		return err
	})
	return pid, err
}
