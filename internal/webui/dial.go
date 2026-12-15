//go:build unix

package webui

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"time"

	"github.com/amasok/yugao/internal/browser"
	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/i18n"
)

// The opener's side of the socket (openspec/changes/archive/2026-12-15-web-anywhere design-open.md 2.2・2.3):
// `yugao web open` and the MCP server. The folders of SocketDirs are tried in order, each
// folder and socket checked as the server checks them, and the server's uid checked once
// connected (a folder made again by someone else).

// socketAnswerWait is how long the opener waits for the answer: opening a section runs git.
const socketAnswerWait = 60 * time.Second

// RequestURL asks the running cross-repo web for the URL of path (/ or a screen's
// /c/<scope>/<change>, escaped), with a one-time token. A refusal is a *SocketError
// (CodeNotRunning when no web answers).
func RequestURL(ctx context.Context, e env.Env, path string) (string, error) {
	a, err := request(ctx, e, SocketOpURL, path)
	if err != nil {
		return "", err
	}
	u, perr := url.Parse(a.URL)
	if !browser.IsLoopbackURL(a.URL) || perr != nil || u.EscapedPath() != path {
		return "", socketError(i18n.Default(), CodeBadAnswer)
	}
	return a.URL, nil
}

// RequestOpen asks the running cross-repo web to open path in the user's browser: the
// web's process opens it, the caller never gets the URL or its token.
func RequestOpen(ctx context.Context, e env.Env, path string) error {
	a, err := request(ctx, e, SocketOpOpen, path)
	if err != nil {
		return err
	}
	if !a.Opened || a.URL != "" {
		return socketError(i18n.Default(), CodeBadAnswer)
	}
	return nil
}

// request asks op of path on the first socket that answers.
func request(ctx context.Context, e env.Env, op, path string) (socketAnswer, error) {
	l := i18n.Default()
	unsafe, short := false, false
	for _, d := range SocketDirs(e) {
		if !socketPathOK(filepath.Join(d, SocketFile)) {
			continue
		}
		short = true
		if err := CheckSocketDir(d); err != nil {
			if !errors.Is(err, fs.ErrNotExist) {
				unsafe = true
			}
			continue
		}
		p := filepath.Join(d, SocketFile)
		fi, err := os.Lstat(p)
		if err != nil {
			continue
		}
		if !ownSocket(fi) {
			unsafe = true
			continue
		}
		dialer := net.Dialer{Timeout: 2 * time.Second}
		c, err := dialer.DialContext(ctx, "unix", p)
		if err != nil {
			continue
		}
		conn := c.(*net.UnixConn)
		if uid, err := peerUID(conn); err != nil || uid != os.Getuid() {
			_ = conn.Close()
			unsafe = true
			continue
		}
		return exchange(ctx, conn, socketRequest{V: 1, Op: op, Path: path, Home: HomeMark(e)})
	}
	if unsafe {
		return socketAnswer{}, socketError(l, CodeUnsafeSocket)
	}
	if !short {
		// No folder can hold a socket: a web could never answer (design-open.md 2.1).
		return socketAnswer{}, socketError(l, CodeSocketTooLong)
	}
	return socketAnswer{}, socketError(l, CodeNotRunning)
}

// exchange sends the one line of the request and reads the one line of the answer.
func exchange(ctx context.Context, conn *net.UnixConn, req socketRequest) (socketAnswer, error) {
	defer conn.Close()
	l := i18n.Default()
	deadline := time.Now().Add(socketAnswerWait)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	_ = conn.SetDeadline(deadline)
	stop := context.AfterFunc(ctx, func() { _ = conn.SetDeadline(time.Unix(1, 0)) })
	defer stop()
	b, err := json.Marshal(req)
	if err != nil || len(b) >= maxSocketRequest {
		return socketAnswer{}, socketError(l, CodeBadPath)
	}
	if _, err := conn.Write(append(b, '\n')); err != nil {
		return socketAnswer{}, socketError(l, CodeNotRunning)
	}
	line, err := bufio.NewReaderSize(io.LimitReader(conn, maxSocketAnswer+1), maxSocketAnswer+1).ReadSlice('\n')
	if err != nil {
		if ctx.Err() != nil {
			return socketAnswer{}, ctx.Err()
		}
		return socketAnswer{}, socketError(l, CodeBadAnswer)
	}
	var a socketAnswer
	dec := json.NewDecoder(bytes.NewReader(line))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&a); err != nil || a.V != 1 {
		return socketAnswer{}, socketError(l, CodeBadAnswer)
	}
	if a.Error == CodeOtherHome {
		// The opener's own words: how to stop the web of other folders.
		return socketAnswer{}, socketError(l, CodeOtherHome)
	}
	if a.Error != "" {
		return socketAnswer{}, answerError(a.Error, a.Message)
	}
	return a, nil
}

// SocketsSupported reports whether this system has the socket (not Windows).
const SocketsSupported = true
