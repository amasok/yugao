//go:build unix

package webui

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/testsupport/await"
)

// Attacks on the socket (openspec/changes/archive/2026-12-15-web-anywhere design-open.md 2 章).

// rawAsk sends b to the socket at p and returns the answer line ("" when it closed
// without one) and how long it took.
func rawAsk(t *testing.T, p string, b []byte) (string, time.Duration) {
	t.Helper()
	conn, err := net.Dial("unix", p)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	start := time.Now()
	_ = conn.SetDeadline(time.Now().Add(10 * time.Second))
	_, _ = conn.Write(b)
	line, _ := bufio.NewReader(conn).ReadString('\n')
	return line, time.Since(start)
}

func answerOf(t *testing.T, line string) socketAnswer {
	t.Helper()
	var a socketAnswer
	if err := json.Unmarshal([]byte(line), &a); err != nil {
		t.Fatalf("answer %q: %v", line, err)
	}
	return a
}

func tokenCount(c *crossFixture) int {
	c.srv.gate.tokenMu.Lock()
	defer c.srv.gate.tokenMu.Unlock()
	return len(c.srv.gate.order)
}

// A request's line is at most 1 KiB, newline included.
func TestSocketAttackRequestSizeBoundary(t *testing.T) {
	t.Parallel()
	se := newSockEnv(t)
	c := newCross(t, se.mark)
	ss := serveSockets(t, c, se.dirs[:1])
	p := ss.Paths()[0]
	base := se.raw(`{"v":1,"op":"url","path":"/"}`)
	pad := func(total int) []byte { return []byte(base + strings.Repeat(" ", total-len(base)-1) + "\n") }
	line, _ := rawAsk(t, p, pad(maxSocketRequest))
	if a := answerOf(t, line); a.Error != "" || a.URL == "" {
		t.Errorf("1024 bytes: %q", line)
	}
	line, _ = rawAsk(t, p, pad(maxSocketRequest+1))
	if a := answerOf(t, line); a.Error != CodeBadRequest || a.URL != "" {
		t.Errorf("1025 bytes: %q", line)
	}
	// No newline, past the limit: refused at once, not after the 2 seconds.
	line, d := rawAsk(t, p, []byte(strings.Repeat("a", 3000)))
	if a := answerOf(t, line); a.Error != CodeBadRequest || d > time.Second {
		t.Errorf("3000 bytes without a newline: %q after %v", line, d)
	}
}

// A request that never finishes its line is answered or closed within the wait, and makes
// no token.
func TestSocketAttackStalledRequest(t *testing.T) {
	t.Parallel()
	se := newSockEnv(t)
	c := newCross(t, se.mark)
	ss := serveSockets(t, c, se.dirs[:1])
	line, d := rawAsk(t, ss.Paths()[0], []byte(`{"v":1,"op":"url"`))
	if d > 5*time.Second {
		t.Errorf("waited %v", d)
	}
	if line != "" && answerOf(t, line).Error != CodeBadRequest {
		t.Errorf("answer %q", line)
	}
	if tokenCount(c) != 0 {
		t.Error("a token was made")
	}
}

// Requests of a form that is not the one: an error, no token, nothing opened.
func TestSocketAttackBadFormsMakeNothing(t *testing.T) {
	t.Parallel()
	se := newSockEnv(t)
	o := &opened{}
	c := newCross(t, se.mark, func(opt *Options) { opt.OpenURL = o.open })
	ss := serveSockets(t, c, se.dirs[:1])
	for _, req := range []string{
		``, `{}`, `null`, `[]`, `"url"`, `{"v":1}`, `{"v":0,"op":"url","path":"/"}`, `{"v":"1","op":"url","path":"/"}`,
		`{"v":1.5,"op":"url","path":"/"}`, `{"v":1,"op":"URL","path":"/"}`, `{"v":1,"op":"url ","path":"/"}`,
		`{"v":1,"op":"url","path":1}`, `{"v":1,"op":["url"],"path":"/"}`, `{"v":1,"op":"url","path":"/","path":"/x"}x`,
		`{"v":1,"op":"url","path":"/api/screens"}`, `{"v":1,"op":"open","path":"/c/acme/api/` + crossChange + `"}`,
		`{"v":1,"op":"open","path":"/\u0000"}`, `{"v":1,"op":"open","path":"/\n"}`,
		`{"v":1,"op":"open","path":"http://localhost:1/"}`, `{"v":1,"op":"approve","path":"/"}`,
	} {
		line, _ := rawAsk(t, ss.Paths()[0], []byte(se.raw(req)+"\n"))
		if line == "" {
			continue
		}
		if a := answerOf(t, line); a.Error == "" || a.Error == CodeOldOpener || a.Error == CodeOtherHome || a.URL != "" || a.Opened {
			t.Errorf("%q: answered %q", req, line)
		}
	}
	if tokenCount(c) != 0 || len(o.list()) != 0 {
		t.Errorf("tokens %d, opened %q", tokenCount(c), o.list())
	}
}

// The rate counts every well-formed request, refused or not, and a minute is exactly 60 s.
func TestSocketAttackRateCountsRefusalsAndEdge(t *testing.T) {
	t.Parallel()
	se := newSockEnv(t)
	c := newCross(t, se.mark)
	serveSockets(t, c, se.dirs[1:])
	bad := "/c/acme/api/" + crossChange
	for i := range socketCallsPerMinute {
		if _, err := RequestURL(context.Background(), se.stEnv, bad); ErrorCode(err) != CodeBadPath {
			t.Fatalf("%d: %v", i, err)
		}
	}
	if _, err := RequestURL(context.Background(), se.stEnv, "/"); ErrorCode(err) != CodeBusy {
		t.Fatalf("the 11th (after 10 refusals): %v", err)
	}
	c.now.add(59 * time.Second)
	if _, err := RequestURL(context.Background(), se.stEnv, "/"); ErrorCode(err) != CodeBusy {
		t.Fatalf("at 59 s: %v", err)
	}
	c.now.add(time.Second)
	if _, err := RequestURL(context.Background(), se.stEnv, "/"); err != nil {
		t.Fatalf("at 60 s: %v", err)
	}
}

// At most 4 connections are served at once: the 5th is closed with no answer, and the
// server serves again once they are gone.
func TestSocketAttackConnectionLimit(t *testing.T) {
	t.Parallel()
	se := newSockEnv(t)
	c := newCross(t, se.mark)
	ss := serveSockets(t, c, se.dirs[1:])
	var idle []net.Conn
	for range maxSocketConns {
		conn, err := net.Dial("unix", ss.Paths()[0])
		if err != nil {
			t.Fatal(err)
		}
		idle = append(idle, conn)
	}
	// Connections are accepted, and take their places, in the order they were made.
	line, d := rawAsk(t, ss.Paths()[0], []byte(se.raw(`{"v":1,"op":"url","path":"/"}`)+"\n"))
	if line != "" || d > time.Second {
		t.Errorf("the 5th got %q after %v", line, d)
	}
	for _, conn := range idle {
		conn.Close()
	}
	var err error
	if !await.Poll(func() bool {
		_, err = RequestURL(context.Background(), se.stEnv, "/")
		return err == nil
	}) {
		t.Fatalf("not served after the others closed: %v", err)
	}
}

// A link in place of the socket is not used by the opener and not replaced (or followed)
// by the server.
func TestSocketAttackSymlinkedSocket(t *testing.T) {
	t.Parallel()
	se := newSockEnv(t)
	c := newCross(t, se.mark)
	ss := serveSockets(t, c, se.dirs[:1])
	link := filepath.Join(se.dirs[1], SocketFile)
	if err := os.Symlink(ss.Paths()[0], link); err != nil {
		t.Fatal(err)
	}
	if _, err := RequestURL(context.Background(), se.stEnv, "/"); ErrorCode(err) != CodeUnsafeSocket {
		t.Errorf("opener through a link: %v", err)
	}
	if _, err := ServeSockets(context.Background(), se.dirs[1:], c.srv); err == nil {
		t.Error("served over a link")
	}
	if fi, err := os.Lstat(link); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Errorf("the link was removed: %v", err)
	}
	if _, err := RequestURL(context.Background(), se.rtEnv, "/"); err != nil {
		t.Errorf("the real socket stopped answering: %v", err)
	}
}

// Every folder wider than 0700 is refused, by the server and by the opener; a file where
// the folder should be too.
func TestSocketAttackFolderModes(t *testing.T) {
	t.Parallel()
	se := newSockEnv(t)
	c := newCross(t, se.mark)
	for _, m := range []os.FileMode{0o770, 0o750, 0o710, 0o701, 0o704, 0o707, 0o755, 0o777} {
		if err := os.Chmod(se.dirs[0], m); err != nil {
			t.Fatal(err)
		}
		if _, err := ServeSockets(context.Background(), se.dirs[:1], c.srv); err == nil {
			t.Errorf("%v: served", m)
		}
		if _, err := RequestURL(context.Background(), se.rtEnv, "/"); ErrorCode(err) != CodeUnsafeSocket {
			t.Errorf("%v: opener %v", m, err)
		}
		if _, err := os.Lstat(filepath.Join(se.dirs[0], SocketFile)); err == nil {
			t.Errorf("%v: a socket was made", m)
		}
	}
	if err := os.Remove(se.dirs[0]); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(se.dirs[0], nil, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := ServeSockets(context.Background(), se.dirs[:1], c.srv); err == nil {
		t.Error("served in a file")
	}
	if _, err := RequestURL(context.Background(), se.rtEnv, "/"); ErrorCode(err) != CodeUnsafeSocket {
		t.Errorf("a file for the folder: %v", err)
	}
}

// One folder that does not check does not stop the other from serving.
func TestSocketAttackOneBadFolderOneGood(t *testing.T) {
	t.Parallel()
	se := newSockEnv(t)
	c := newCross(t, se.mark)
	if err := os.Chmod(se.dirs[0], 0o755); err != nil {
		t.Fatal(err)
	}
	ss, err := ServeSockets(context.Background(), se.dirs, c.srv)
	if err != nil {
		t.Fatal(err)
	}
	defer ss.Close()
	if len(ss.Paths()) != 1 || ss.Paths()[0] != filepath.Join(se.dirs[1], SocketFile) {
		t.Errorf("paths %q", ss.Paths())
	}
}

// The socket's path: 103 bytes fit, 104 do not.
func TestSocketAttackPathLengthEdge(t *testing.T) {
	t.Parallel()
	se := newSockEnv(t)
	c := newCross(t, se.mark)
	mk := func(total int) string {
		n := total - len(SocketFile) - 1 - len(se.base) - 1
		d := filepath.Join(se.base, strings.Repeat("d", n))
		if err := os.Mkdir(d, 0o700); err != nil {
			t.Fatal(err)
		}
		return d
	}
	d103 := mk(maxSocketPath)
	ss, err := ServeSockets(context.Background(), []string{d103}, c.srv)
	if err != nil {
		t.Fatalf("103 bytes: %v", err)
	}
	ss.Close()
	if _, err := ServeSockets(context.Background(), []string{mk(maxSocketPath + 1)}, c.srv); ErrorCode(err) != CodeSocketTooLong {
		t.Errorf("104 bytes: %v", err)
	}
}

// A socket left that nobody may connect to is not "refused": it is not removed.
func TestSocketAttackStaleButNotRefused(t *testing.T) {
	t.Parallel()
	se := newSockEnv(t)
	p := filepath.Join(se.dirs[0], SocketFile)
	ln, err := net.ListenUnix("unix", &net.UnixAddr{Name: p, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	ln.SetUnlinkOnClose(false)
	ln.Close()
	if err := os.Chmod(p, 0); err != nil { // connecting then fails with EACCES, not ECONNREFUSED
		t.Fatal(err)
	}
	c := newCross(t, se.mark)
	if _, err := ServeSockets(context.Background(), se.dirs[:1], c.srv); err == nil {
		t.Error("served over a socket that did not answer ECONNREFUSED")
	}
	if _, err := os.Lstat(p); err != nil {
		t.Errorf("removed: %v", err)
	}
}

// fakeServer answers the opener with fixed bytes (nil: nothing, until the opener gives up),
// after reading its request's line.
func fakeServer(t *testing.T, dir string, reply []byte) {
	t.Helper()
	p := filepath.Join(dir, SocketFile)
	ln, err := net.Listen("unix", p)
	if err != nil {
		t.Fatal(err)
	}
	_ = os.Chmod(p, 0o600)
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer conn.Close()
				_, _ = bufio.NewReader(conn).ReadString('\n')
				if reply == nil {
					_, _ = io.Copy(io.Discard, conn)
				}
				_, _ = conn.Write(reply)
			}()
		}
	}()
}

// A web that answers wrongly (it is another process): the opener hands back no URL, and
// the words it does hand back are one clean line.
func TestSocketAttackBadAnswers(t *testing.T) {
	t.Parallel()
	url := func(u string) string { return `{"v":1,"url":"` + u + `"}` + "\n" }
	for _, tc := range []struct{ name, reply string }{
		{"other host", url("http://evil.example:1/?t=a")},
		{"127.0.0.1", url("http://127.0.0.1:1/?t=a")},
		{"https", url("https://localhost:1/?t=a")},
		{"other path", url("http://localhost:1/c/x?t=a")},
		{"more query", url("http://localhost:1/?t=a&b=c")},
		{"fragment", url("http://localhost:1/?t=a#x")},
		{"userinfo", url("http://u@localhost:1/?t=a")},
		{"no url", `{"v":1}` + "\n"},
		{"other version", `{"v":2,"url":"http://localhost:1/?t=a"}` + "\n"},
		{"unknown field", `{"v":1,"url":"http://localhost:1/?t=a","x":1}` + "\n"},
		{"no newline", `{"v":1,"url":"http://localhost:1/?t=a"}`},
		{"too long", strings.Repeat("a", 6000)},
		{"not json", "hello\n"},
		{"bad code", `{"v":1,"error":"BAD CODE","message":"x"}` + "\n"},
		{"empty code with message", `{"v":1,"message":"x"}` + "\n"},
	} {
		se := newSockEnv(t)
		fakeServer(t, se.dirs[0], []byte(tc.reply))
		u, err := RequestURL(context.Background(), se.rtEnv, "/")
		if err == nil || u != "" {
			t.Errorf("%s: URL %q, err %v", tc.name, u, err)
		}
	}
	// open: no URL may come back, and a bare reply is not an opened page.
	for _, reply := range []string{`{"v":1,"opened":true,"url":"http://localhost:1/?t=a"}` + "\n", `{"v":1}` + "\n"} {
		se := newSockEnv(t)
		fakeServer(t, se.dirs[0], []byte(reply))
		if err := RequestOpen(context.Background(), se.rtEnv, "/"); ErrorCode(err) != CodeBadAnswer {
			t.Errorf("open %q: %v", reply, err)
		}
	}
	// A refusal's words: one line, no escape, cut.
	se := newSockEnv(t)
	msg := "a\u001b[31m\nb" + strings.Repeat("x", 500)
	b, _ := json.Marshal(socketAnswer{V: 1, Error: CodeBusy, Message: msg})
	fakeServer(t, se.dirs[0], append(b, '\n'))
	_, err := RequestURL(context.Background(), se.rtEnv, "/")
	var sock *SocketError
	if !errors.As(err, &sock) || sock.Code != CodeBusy || strings.ContainsAny(sock.Message, "\x1b\n") || len(sock.Message) > 400 {
		t.Errorf("refusal %v", err)
	}
}

// A web that does not answer is given up on at the caller's deadline.
func TestSocketAttackSlowAnswer(t *testing.T) {
	t.Parallel()
	se := newSockEnv(t)
	fakeServer(t, se.dirs[0], nil)
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	start := time.Now()
	if _, err := RequestURL(ctx, se.rtEnv, "/"); err == nil {
		t.Fatal("answered")
	}
	if d := time.Since(start); d > 3*time.Second {
		t.Errorf("gave up after %v", d)
	}
}

// The web's log holds no token, whatever happened: a used one, one on another path, an
// expired one, a refused open.
func TestSocketAttackTokensNotInTheLog(t *testing.T) {
	t.Parallel()
	se := newSockEnv(t)
	var log syncBuffer
	o := &opened{err: errors.New("no display")}
	c := newCross(t, se.mark, func(opt *Options) { opt.Log = &log; opt.OpenURL = o.open })
	serveSockets(t, c, se.dirs[1:])
	var toks []string
	for _, p := range []string{"/", tokenTestPath} {
		u, err := RequestURL(context.Background(), se.stEnv, p)
		if err != nil {
			t.Fatal(err)
		}
		toks = append(toks, u[strings.Index(u, "t=")+2:])
	}
	getStatus(t, freshClient(t), c.srv, "/c/acme%2Fweb/"+crossChange+"?t="+toks[1])
	getStatus(t, freshClient(t), c.srv, "/?t="+toks[0]+"&t="+toks[0])
	getStatus(t, freshClient(t), c.srv, tokenTestPath+"?t="+toks[1])
	getStatus(t, freshClient(t), c.srv, tokenTestPath+"?t="+toks[1])
	c.now.add(2 * TokenTTL)
	getStatus(t, freshClient(t), c.srv, "/?t="+toks[0])
	if err := RequestOpen(context.Background(), se.stEnv, tokenTestPath); ErrorCode(err) != CodeNoBrowser {
		t.Fatalf("open: %v", err)
	}
	for _, u := range o.list() {
		toks = append(toks, u[strings.Index(u, "t=")+2:])
	}
	s := log.String()
	for _, tok := range toks {
		if strings.Contains(s, tok) {
			t.Errorf("the log holds a token:\n%s", s)
		}
	}
	if strings.Contains(s, "?t=") || strings.Contains(s, "http://") {
		t.Errorf("the log holds a URL:\n%s", s)
	}
}
