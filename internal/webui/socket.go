//go:build unix

package webui

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"sync"
	"syscall"
	"time"
)

// The cross-repo `yugao web`'s socket (openspec/changes/archive/2026-12-15-web-anywhere design-open.md 2 章):
// `yugao web open` and the MCP server ask the running web, on this computer, for a
// screen's URL or to open it. The folder is 0700 and the user's own, the socket 0600, and
// every connection's peer must be of the user's own uid: the real guard is the folder and
// the peer.

// maxSocketConns is how many connections are served at once; more are closed at once.
const maxSocketConns = 4

// Sockets are the sockets a server listens on.
type Sockets struct {
	lns   []*net.UnixListener
	paths []string
	wg    sync.WaitGroup
	once  sync.Once
}

// Paths are the sockets' paths.
func (ss *Sockets) Paths() []string { return ss.paths }

// Close stops listening and removes the sockets (before the lock is let go).
func (ss *Sockets) Close() {
	ss.once.Do(func() {
		for i, ln := range ss.lns {
			_ = ln.Close()
			removeOwnSocket(ss.paths[i])
		}
		ss.wg.Wait()
	})
}

// ServeSockets listens on SocketFile in each of dirs (the folders whose lock the server
// holds) until ctx is done or Close: a folder that does not check, a path too long and a
// socket left that still answers or is not a socket of the user's own are skipped (logged).
// It is an error only when no socket listens.
func ServeSockets(ctx context.Context, dirs []string, s *Server) (*Sockets, error) {
	ss := &Sockets{}
	code := CodeNoSocket
	for _, d := range dirs {
		p := filepath.Join(d, SocketFile)
		if !socketPathOK(p) {
			s.logf("yugao web: %s", codeMessage(s.opt.Lang, CodeSocketTooLong))
			code = CodeSocketTooLong
			continue
		}
		ln, err := listenSocket(d, p)
		if err != nil {
			s.logf("yugao web: ソケットを作れません: %v", err)
			continue
		}
		ss.lns = append(ss.lns, ln)
		ss.paths = append(ss.paths, p)
	}
	if len(ss.lns) == 0 {
		return nil, socketError(s.opt.Lang, code)
	}
	sem := make(chan struct{}, maxSocketConns)
	for _, ln := range ss.lns {
		ss.wg.Add(1)
		go func() {
			defer ss.wg.Done()
			for {
				conn, err := ln.AcceptUnix()
				if err != nil {
					if errors.Is(err, net.ErrClosed) {
						return
					}
					time.Sleep(10 * time.Millisecond)
					continue
				}
				select {
				case sem <- struct{}{}:
				default:
					_ = conn.Close()
					continue
				}
				ss.wg.Add(1)
				go func() {
					defer ss.wg.Done()
					defer func() { <-sem }()
					s.serveConn(ctx, conn)
				}()
			}
		}()
	}
	go func() {
		select {
		case <-ctx.Done():
		case <-s.Done():
		}
		ss.Close()
	}()
	return ss, nil
}

// listenSocket listens on p in the folder d: d checked (not a link, the user's own,
// 0700), a socket left by a web that died removed only when it is the user's own and does
// not answer, the new socket 0600.
func listenSocket(d, p string) (*net.UnixListener, error) {
	if err := CheckSocketDir(d); err != nil {
		return nil, err
	}
	if err := removeStale(p); err != nil {
		return nil, err
	}
	ln, err := net.ListenUnix("unix", &net.UnixAddr{Name: p, Net: "unix"})
	if err != nil {
		return nil, err
	}
	// The umask is the whole process's: it is not changed, the socket is made 0600 at once.
	if err := os.Chmod(p, 0o600); err != nil {
		_ = ln.Close()
		return nil, err
	}
	return ln, nil
}

// errLiveSocket is a socket that still answers, or a file that is not a socket of the
// user's own: it is not removed.
var errLiveSocket = errors.New("a socket that answers, or another file, is in the way")

// staleTries is how many times removeStale knocks when the knock fails for a passing
// reason (the system busy), staleWait the wait before the next knock (times the tries).
const (
	staleTries = 5
	staleWait  = 20 * time.Millisecond
)

// knockSocket connects to the socket p and closes the connection at once: nil is a
// socket that answers.
func knockSocket(p string) error {
	c, err := net.DialTimeout("unix", p, time.Second)
	if err == nil {
		_ = c.Close()
	}
	return err
}

// removeStale removes p when it is a socket of the user's own that refuses a connection
// (a web killed without removing it); nothing there is fine.
func removeStale(p string) error { return removeStaleWith(p, knockSocket) }

// removeStaleWith is removeStale with the knock given (a test gives the errors).
// A knock that fails for a passing reason is tried again; any other failure than a refusal
// is taken as live, and the error says why (the log shows it).
func removeStaleWith(p string, knock func(string) error) error {
	fi, err := os.Lstat(p)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("%w: %w", errLiveSocket, err)
	}
	if !ownSocket(fi) {
		return fmt.Errorf("%w: not a socket of the user's own", errLiveSocket)
	}
	for i := 1; ; i++ {
		err = knock(p)
		if err == nil || !passingKnockError(err) || i >= staleTries {
			break
		}
		time.Sleep(time.Duration(i) * staleWait)
	}
	switch {
	case err == nil:
		return fmt.Errorf("%w: it answers", errLiveSocket)
	case errors.Is(err, fs.ErrNotExist):
		return nil // gone while knocking
	case !errors.Is(err, syscall.ECONNREFUSED):
		return fmt.Errorf("%w: %w", errLiveSocket, err)
	}
	// The same socket of the user's own is still there (not one put in its place). By
	// device and inode only: a socket made after the old one was removed may get its inode
	// number again (Linux) and pass; the folder (0700, the user's own) and the web's lock
	// are the guard against that, this is the second look.
	now, err := os.Lstat(p)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil || !ownSocket(now) || !os.SameFile(fi, now) {
		return fmt.Errorf("%w: another file was put in its place", errLiveSocket)
	}
	if err := os.Remove(p); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// passingKnockError is a knock that failed because the system is busy (no buffer, no file
// left, interrupted, try again): it says nothing about the socket.
func passingKnockError(err error) bool {
	for _, e := range []syscall.Errno{syscall.EAGAIN, syscall.EINTR, syscall.ENOBUFS, syscall.ENOMEM, syscall.EMFILE, syscall.ENFILE} {
		if errors.Is(err, e) {
			return true
		}
	}
	return false
}

// removeOwnSocket removes p when it is still a socket of the user's own (the listener's
// close removes it already; this is the second look).
func removeOwnSocket(p string) {
	if fi, err := os.Lstat(p); err == nil && ownSocket(fi) {
		_ = os.Remove(p)
	}
}

// serveConn answers one connection: its peer's uid checked before anything is read, one
// line of at most maxSocketRequest bytes read within socketReadWait, one line answered.
func (s *Server) serveConn(ctx context.Context, conn *net.UnixConn) {
	defer conn.Close()
	readUID := peerUID
	if s.opt.peerUID != nil {
		readUID = s.opt.peerUID
	}
	uid, err := readUID(conn)
	if err != nil || uid != os.Getuid() {
		s.logf("yugao web: ソケットへのほかの利用者のつなぎを断りました")
		return
	}
	_ = conn.SetReadDeadline(time.Now().Add(socketReadWait))
	line, err := bufio.NewReaderSize(io.LimitReader(conn, maxSocketRequest+1), maxSocketRequest+1).ReadSlice('\n')
	if err != nil || len(line) > maxSocketRequest {
		s.answer(conn, socketAnswer{V: 1, Error: CodeBadRequest, Message: codeMessage(s.opt.Lang, CodeBadRequest)})
		return
	}
	var req socketRequest
	dec := json.NewDecoder(bytes.NewReader(line))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil || req.V != 1 {
		s.answer(conn, socketAnswer{V: 1, Error: CodeBadRequest, Message: codeMessage(s.opt.Lang, CodeBadRequest)})
		return
	}
	if s.opt.HomeMark != "" && req.Home != s.opt.HomeMark {
		// An opener of other folders (or an older one, without the mark): nothing opened,
		// no token made.
		code := CodeOtherHome
		if req.Home == "" {
			code = CodeOldOpener
		}
		s.logf("yugao web: ほかの設定フォルダの呼び手を断りました")
		s.answer(conn, socketAnswer{V: 1, Error: code, Message: codeMessage(s.opt.Lang, code)})
		return
	}
	u, err := s.SocketRequest(ctx, req.Op, req.Path)
	var se *SocketError
	switch {
	case errors.As(err, &se):
		s.answer(conn, socketAnswer{V: 1, Error: se.Code, Message: se.Message})
	case err != nil:
		s.answer(conn, socketAnswer{V: 1, Error: CodeUnopened, Message: codeMessage(s.opt.Lang, CodeUnopened)})
	case req.Op == SocketOpURL:
		s.answer(conn, socketAnswer{V: 1, URL: u})
	default:
		s.answer(conn, socketAnswer{V: 1, Opened: true})
	}
}

func (s *Server) answer(conn net.Conn, a socketAnswer) {
	b, err := json.Marshal(a)
	if err != nil {
		return
	}
	_ = conn.SetWriteDeadline(time.Now().Add(socketReadWait))
	_, _ = conn.Write(append(b, '\n'))
}
