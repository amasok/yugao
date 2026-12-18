//go:build linux || darwin

package localsock

import (
	"os"
	"os/exec"
	"testing"
	"time"
)

const peerChildVar = "YUGAO_LOCALSOCK_PEER_CHILD"

// The child dials the socket it is told and waits there until its stdin closes.
func TestPeerAttackChildProcess(t *testing.T) {
	p := os.Getenv(peerChildVar)
	if p == "" {
		t.Skip("run by TestPeerAttackPIDIsThePeers")
	}
	c, err := Dial(t.Context(), dirOf(p), p, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	_, _ = os.Stdin.Read(make([]byte, 1))
}

func dirOf(p string) string {
	for i := len(p) - 1; i >= 0; i-- {
		if p[i] == '/' {
			return p[:i]
		}
	}
	return "."
}

// The pid of the peer is the other process's, not this one's.
func TestPeerAttackPIDIsThePeers(t *testing.T) {
	ln, p := listen(t, shortDir(t))
	cmd := exec.Command(os.Args[0], "-test.run=^TestPeerAttackChildProcess$", "-test.count=1")
	cmd.Env = append(os.Environ(), peerChildVar+"="+p)
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = in.Close(); _ = cmd.Wait() }()
	_ = ln.SetDeadline(time.Now().Add(10 * time.Second))
	s, err := ln.AcceptUnix()
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	pid, err := PeerPID(s)
	if err != nil || pid != cmd.Process.Pid || pid == os.Getpid() {
		t.Errorf("pid %d %v, want the child's %d (this is %d)", pid, err, cmd.Process.Pid, os.Getpid())
	}
	if uid, err := PeerUID(s); err != nil || uid != os.Getuid() {
		t.Errorf("uid %d %v", uid, err)
	}
}
