//go:build linux || darwin

package localsock

import (
	"net"
	"os"
	"testing"
)

// The peer of a connection made in this process is this process, from either end: its
// uid and pid.
func TestPeerUIDAndPID(t *testing.T) {
	ln, p := listen(t, shortDir(t))
	s, c := pair(t, ln, p)
	for name, conn := range map[string]*net.UnixConn{"server": s, "client": c} {
		uid, err := PeerUID(conn)
		if err != nil || uid != os.Getuid() {
			t.Errorf("%s: uid %d %v", name, uid, err)
		}
		pid, err := PeerPID(conn)
		if err != nil || pid != os.Getpid() {
			t.Errorf("%s: pid %d %v (want %d)", name, pid, err, os.Getpid())
		}
	}
}
