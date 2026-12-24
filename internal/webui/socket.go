//go:build unix

package webui

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net"
	"path/filepath"
	"time"

	"github.com/amasok/yugao/internal/localsock"
)

// The cross-repo `yugao web`'s socket (openspec/changes/archive/2026-12-15-web-anywhere design-open.md 2 章):
// `yugao web open` and the MCP server ask the running web, on this computer, for a
// screen's URL or to open it. The folder is 0700 and the user's own, the socket 0600, and
// every connection's peer must be of the user's own uid: the real guard is the folder and
// the peer (internal/localsock). The codes, the words and the rate are the web's.

// maxSocketConns is how many connections are served at once; more are closed at once.
const maxSocketConns = 4

// Sockets are the sockets a server listens on.
type Sockets struct {
	ss    *localsock.Sockets
	paths []string
}

// Paths are the sockets' paths.
func (ss *Sockets) Paths() []string { return ss.paths }

// Close stops listening and removes the sockets (before the lock is let go).
func (ss *Sockets) Close() { ss.ss.Close() }

// errNoHomeMark: ServeSockets of a server made without Options.HomeMark (a mistake of the
// caller's, not of the user's).
var errNoHomeMark = errors.New("webui: the sockets need Options.HomeMark")

// ServeSockets listens on SocketFile in each of dirs (the folders whose lock the server
// holds) until ctx is done or Close: a folder that does not check, a path too long and a
// socket left that still answers or is not a socket of the user's own are skipped (logged).
// It is an error only when no socket listens, or when s has no HomeMark to check the openers
// with (nothing is listened on then).
func ServeSockets(ctx context.Context, dirs []string, s *Server) (*Sockets, error) {
	if s.opt.HomeMark == "" {
		return nil, errNoHomeMark
	}
	var lns []*localsock.Listener
	var paths []string
	code := CodeNoSocket
	for _, d := range dirs {
		p := filepath.Join(d, SocketFile)
		if !localsock.PathOK(p) {
			s.logf("yugao web: %s", codeMessage(s.opt.Lang, CodeSocketTooLong))
			code = CodeSocketTooLong
			continue
		}
		ln, err := localsock.Listen(d, p)
		if err != nil {
			s.logT(tLogNoSocket, err)
			continue
		}
		lns = append(lns, ln)
		paths = append(paths, p)
	}
	if len(lns) == 0 {
		return nil, socketError(s.opt.Lang, code)
	}
	ss := &Sockets{paths: paths}
	ss.ss = localsock.Serve(ctx, lns, maxSocketConns, func(conn *net.UnixConn) { s.serveConn(ctx, conn) })
	go func() {
		select {
		case <-ctx.Done():
		case <-s.Done():
		}
		ss.Close()
	}()
	return ss, nil
}

// serveConn answers one connection: its peer's uid checked before anything is read, one
// line of at most maxSocketRequest bytes read within socketReadWait, one line answered.
func (s *Server) serveConn(ctx context.Context, conn *net.UnixConn) {
	defer conn.Close()
	line, err := localsock.ReadLine(conn, maxSocketRequest, socketReadWait, s.opt.peerUID)
	if errors.Is(err, localsock.ErrOtherUser) {
		s.logT(tLogOtherUser)
		return
	}
	if err != nil {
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
	if req.Home != s.opt.HomeMark {
		// An opener of other folders (or an older one, without the mark): nothing opened,
		// no token made.
		code := CodeOtherHome
		if req.Home == "" {
			code = CodeOldOpener
		}
		s.logT(tLogOtherHome)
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
