//go:build linux || darwin

package tuiopen

import (
	"context"
	"io"
	"net"
	"os"
	"strings"
	"testing"
)

// Whether a TUI has a work tree open (#258): its mark only, never the path; and what
// cannot be told counts as open.
func TestOpenAt(t *testing.T) {
	t.Parallel()
	dir := sockDir(t)
	ctx := context.Background()
	mark := WorktreeMark(testHome, "/work/acme/feat")
	if OpenAt(ctx, dir, testHome, mark) {
		t.Error("no folder: nothing is open")
	}
	d := &fakeDesk{tops: []string{"/work/acme", "/work/acme/feat"}}
	srv := startServer(t, dir, self("prj"), d, defaultTiming)
	startServer(t, dir, self(""), &fakeDesk{}, defaultTiming)
	if !OpenAt(ctx, dir, testHome, mark) {
		t.Error("the TUI has it open")
	}
	got := raw(t, srv.path, `{"v":1,"op":"where","home":"`+testHome+`"}`, true)
	if !strings.Contains(got, mark) || strings.Contains(got, "work") {
		t.Errorf("where = %s", got)
	}
	// It moved: the TUI's own socket says so at once.
	d.mu.Lock()
	d.tops = []string{"/work/acme"}
	d.mu.Unlock()
	if OpenAt(ctx, dir, testHome, mark) {
		t.Error("no TUI has it open now")
	}
	// Another home's TUI refuses the question: it may be open there.
	if !OpenAt(ctx, dir, strings.Repeat("f", 32), mark) {
		t.Error("another home: cannot be told")
	}
	// More trees than are answered.
	d.mu.Lock()
	d.tops = make([]string, maxMarks+1)
	d.mu.Unlock()
	if !OpenAt(ctx, dir, testHome, mark) {
		t.Error("too many trees: cannot be told")
	}
}

// A TUI too old to know the question, one that does not answer, and a socket left by a
// process gone.
func TestOpenAtCannotTell(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	mark := WorktreeMark(testHome, "/work/x")
	serve := func(t *testing.T, answer string) string {
		dir := sockDir(t)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		ln, err := net.Listen("unix", pidSock(dir, 12345))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { ln.Close() })
		go func() {
			for {
				c, err := ln.Accept()
				if err != nil {
					return
				}
				if answer == "" {
					_, _ = io.Copy(io.Discard, c) // until the caller gives up
				} else {
					buf := make([]byte, 1024)
					_, _ = c.Read(buf)
					_, _ = c.Write([]byte(answer + "\n"))
				}
				c.Close()
			}
		}()
		return dir
	}
	for name, answer := range map[string]string{
		"old":     `{"error":"bad request"}`,
		"silent":  "",
		"garbage": `{`,
		"info":    `{"state":"opened"}`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if !OpenAt(ctx, serve(t, answer), testHome, mark) {
				t.Error("cannot be told: may be open")
			}
		})
	}
	t.Run("gone", func(t *testing.T) {
		t.Parallel()
		dir := sockDir(t)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		ln, err := net.ListenUnix("unix", &net.UnixAddr{Name: pidSock(dir, 12345), Net: "unix"})
		if err != nil {
			t.Fatal(err)
		}
		ln.SetUnlinkOnClose(false)
		ln.Close()
		if OpenAt(ctx, dir, testHome, mark) {
			t.Error("nobody is behind the socket")
		}
	})
}
