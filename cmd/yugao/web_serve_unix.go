//go:build unix

package main

import (
	"bufio"
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/safefile"
	"github.com/amasok/yugao/internal/xdg"
)

// The started web of `yugao web open` (openspec/changes/archive/2026-12-15-web-anywhere design-open.md 4 章 の
// 2): `yugao web --serve`, in a new session, its standard files /dev/null, its log
// web.log in the state folder, telling its start on fd 3.

const (
	// webLogFile is the started web's log, in the state folder.
	webLogFile = "web.log"
	// maxWebLog is how big web.log grows before it is begun again.
	maxWebLog = 1 << 20
	// readyFD is the started web's pipe of its start's line.
	readyFD = 3
	// readyVar tells the started web that readyFD is the pipe.
	readyVar = "YUGAO_WEB_READY_FD"
)

// startWebProcess starts `<this executable> web --serve` with the caller's environment and
// waits (webStartWait at most) for the line of its start.
func startWebProcess(_ context.Context, e env.Env) (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	return startServe(e, exe, "web", "--serve")
}

// startServe starts exe with args as the started web: a new session, the standard files
// /dev/null, in the state folder, fd 3 the pipe of its start's line (said in readyVar).
func startServe(e env.Env, exe string, args ...string) (string, error) {
	state := xdg.StateDir(e)
	if err := os.MkdirAll(state, 0o700); err != nil {
		return "", err
	}
	r, w, err := os.Pipe()
	if err != nil {
		return "", err
	}
	defer r.Close()
	// Not stopped with the caller: the web outlives web open.
	c, err := env.Command(context.Background(), e, exe, args...)
	if err != nil {
		w.Close()
		return "", err
	}
	c.Env = append(c.Env, readyVar+"=3")
	c.Dir = state
	c.Stdin, c.Stdout, c.Stderr = nil, nil, nil // /dev/null
	c.ExtraFiles = []*os.File{w}                // fd 3
	c.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := c.Start(); err != nil {
		w.Close()
		return "", err
	}
	w.Close()
	_ = c.Process.Release()
	return readReady(r, webStartWait)
}

// readReady reads the one line of the start from r, within wait: io.EOF when the web
// ended without one.
func readReady(r *os.File, wait time.Duration) (string, error) {
	_ = r.SetReadDeadline(time.Now().Add(wait))
	line, err := bufio.NewReaderSize(io.LimitReader(r, 1024), 1024).ReadString('\n')
	if err != nil && line == "" {
		return "", err
	}
	return strings.TrimRight(line, "\n"), nil
}

// readyWriter is the pipe of the start's line, given on fd 3 by web open, which says so in
// readyVar (nil otherwise: `yugao web --serve` run by hand, or fd 3 not a pipe).
func readyWriter(e env.Env) io.WriteCloser {
	if env.Get(e, readyVar) != "3" {
		return nil
	}
	f := os.NewFile(readyFD, "ready")
	if f == nil {
		return nil
	}
	if fi, err := f.Stat(); err != nil || fi.Mode()&fs.ModeNamedPipe == 0 {
		return nil
	}
	return f
}

// openWebLog opens web.log in dir to add to: as privfile opens (no link followed, the
// user's own regular file, 0600), begun again past maxWebLog. Tokens and URLs are never
// written to it.
func openWebLog(dir string) (*os.File, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	p := filepath.Join(dir, webLogFile)
	if fi, err := os.Lstat(p); err == nil {
		if !fi.Mode().IsRegular() || !safefile.OwnedByMe(fi) {
			return nil, errors.New("web.log is not a file of the user's own")
		}
		if fi.Size() > maxWebLog {
			if err := os.Remove(p); err != nil {
				return nil, err
			}
		}
	}
	f, err := os.OpenFile(p, os.O_WRONLY|os.O_CREATE|os.O_APPEND|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0o600)
	if err != nil {
		return nil, err
	}
	fi, err := f.Stat()
	if err != nil || !fi.Mode().IsRegular() || !safefile.OwnedByMe(fi) || fi.Mode().Perm()&0o077 != 0 {
		f.Close()
		return nil, errors.New("web.log is not a private file of the user's own")
	}
	return f, nil
}
