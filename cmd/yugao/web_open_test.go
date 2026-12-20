//go:build unix

package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/spf13/cobra"

	"github.com/amasok/yugao/internal/cli"
	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/webui"
	"github.com/amasok/yugao/internal/xdg"
)

// `yugao web open` (openspec/changes/archive/2026-12-15-web-anywhere design-open.md 1・4 章). The tests start
// no process: the web is `yugao web --serve` run in this process, and web open's start of
// a web is swapped.

// openEnv is a folder outside any repository, web approval enabled, a passkey registered,
// and $XDG_RUNTIME_DIR a short folder of the test's own (a socket's path is short).
func openEnv(t *testing.T) *webEnv {
	t.Helper()
	e := newWebEnv(t)
	webStarted = func(*webui.Server) {}
	e.config(t, "[web_approval]\nenabled = true\n")
	e.passkey(t, true)
	t.Chdir(t.TempDir())
	rt, err := os.MkdirTemp("/tmp", "yo")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(rt) })
	t.Setenv("XDG_RUNTIME_DIR", rt)
	openLoopback = func(env.Env, string) error { t.Error("a browser was opened"); return nil }
	t.Cleanup(func() { openLoopback = func(env.Env, string) error { return nil } })
	return e
}

// serveInProcess runs `yugao web --serve` here until the test ends, and returns its server
// once its socket listens.
func serveInProcess(t *testing.T) *webui.Server {
	t.Helper()
	started := make(chan *webui.Server, 1)
	webStarted = func(s *webui.Server) { started <- s }
	done := make(chan error, 1)
	go func() {
		_, errOut, err := runWebCmd("--serve")
		if err != nil {
			err = errors.New(err.Error() + ": " + errOut)
		}
		done <- err
	}()
	select {
	case s := <-started:
		webStarted = func(*webui.Server) {}
		t.Cleanup(func() {
			s.Close()
			if err := <-done; err != nil {
				t.Errorf("serve: %v", err)
			}
		})
		return s
	case err := <-done:
		t.Fatalf("serve ended: %v", err)
	case <-time.After(30 * time.Second):
		t.Fatal("serve did not start")
	}
	return nil
}

// runOpen runs web open with the opener o.
func runOpen(o webOpener, path string, printURL bool) (stdout, stderr string, err error) {
	var out, errOut bytes.Buffer
	cmd := &cobra.Command{}
	cmd.SetOut(&out)
	cmd.SetErr(&errOut)
	err = o.run(context.Background(), cmd, env.OS(), path, printURL)
	return out.String(), errOut.String(), err
}

// noSpawn fails the test when a web is started.
func noSpawn(t *testing.T) webOpener {
	return webOpener{spawn: func(context.Context, env.Env) (string, error) {
		t.Error("a web was started")
		return "", errors.New("started")
	}, wait: time.Second}
}

// useURL gets u once with a new browser: its status.
func useURL(t *testing.T, u string) int {
	t.Helper()
	jar, _ := cookiejar.New(nil)
	hc := &http.Client{Jar: jar, Timeout: time.Minute}
	resp, err := hc.Get(u)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	return resp.StatusCode
}

// The web running is used (none started): --print-url prints only its URL, of its port,
// with a token used once; without it the web's process opens the browser.
func TestWebOpenUsesTheRunningWeb(t *testing.T) {
	openEnv(t)
	srv := serveInProcess(t)
	out, errOut, err := runOpen(noSpawn(t), "/", true)
	if err != nil || errOut != "" || strings.Count(out, "\n") != 1 {
		t.Fatalf("print-url: %v %q %q", err, out, errOut)
	}
	u := strings.TrimSpace(out)
	pu, _ := url.Parse(u)
	if pu.Port() != strconv.Itoa(srv.Port()) || !strings.HasPrefix(pu.RawQuery, "t=") {
		t.Fatalf("url %s", u)
	}
	if code := useURL(t, u); code != http.StatusOK {
		t.Errorf("first use = %d", code)
	}
	if code := useURL(t, u); code != http.StatusForbidden {
		t.Errorf("second use = %d", code)
	}
	var opened []string
	openLoopback = func(_ env.Env, u string) error { opened = append(opened, u); return nil }
	out, errOut, err = runOpen(noSpawn(t), "/", false)
	if err != nil || out != "" || strings.Contains(errOut, "?t=") || len(opened) != 1 ||
		!strings.HasPrefix(opened[0], srv.Origin()+"/?t=") {
		t.Fatalf("open: %v %q %q %q", err, out, errOut, opened)
	}
}

// Nothing runs: a web is started, then its URL printed.
func TestWebOpenStartsOne(t *testing.T) {
	openEnv(t)
	spawned := 0
	var srv *webui.Server
	o := webOpener{spawn: func(context.Context, env.Env) (string, error) {
		spawned++
		srv = serveInProcess(t)
		return "ok", nil
	}, wait: 10 * time.Second}
	out, _, err := runOpen(o, "/", true)
	if err != nil || spawned != 1 || srv == nil || !strings.HasPrefix(out, srv.Origin()+"/?t=") {
		t.Fatalf("%v spawned %d %q", err, spawned, out)
	}
	// It runs now: the next does not start one.
	if out, _, err := runOpen(noSpawn(t), "/", true); err != nil || !strings.HasPrefix(out, srv.Origin()) {
		t.Errorf("second: %v %q", err, out)
	}
}

// The started web refuses: web open says its line at once (not after 10 seconds), exit 2,
// nothing on stdout.
func TestWebOpenChildRefuses(t *testing.T) {
	openEnv(t)
	o := webOpener{spawn: func(context.Context, env.Env) (string, error) {
		return "no_passkey: 本人確認の鍵がありません", nil
	}, wait: time.Minute}
	start := time.Now()
	out, errOut, err := runOpen(o, "/", true)
	if cli.ExitCode(err) != 2 || out != "" || errOut != "no_passkey: 本人確認の鍵がありません\n" {
		t.Fatalf("%d %q %q", cli.ExitCode(err), out, errOut)
	}
	if time.Since(start) > 5*time.Second {
		t.Errorf("waited %v", time.Since(start))
	}
	// The started one ends before it tells anything: exit 1.
	o.spawn = func(context.Context, env.Env) (string, error) { return "", io.EOF }
	if _, errOut, err := runOpen(o, "/", true); cli.ExitCode(err) != 1 || !strings.HasPrefix(errOut, "cannot_start: ") {
		t.Errorf("EOF: %d %q", cli.ExitCode(err), errOut)
	}
}

// The light checks fail before anything is started: exit 2.
func TestWebOpenLightChecks(t *testing.T) {
	e := openEnv(t)
	e.config(t, "[web_approval]\nenabled = false\n")
	out, errOut, err := runOpen(noSpawn(t), "/", true)
	if cli.ExitCode(err) != 2 || out != "" || !strings.HasPrefix(errOut, "disabled: ") || strings.Count(errOut, "\n") != 1 {
		t.Errorf("disabled: %d %q %q", cli.ExitCode(err), out, errOut)
	}
	e.config(t, "[web_approval]\nenabled = true\n")
	if err := os.Remove(filepath.Join(e.cfg, "yugao", "web-credentials.json")); err != nil {
		t.Fatal(err)
	}
	out, errOut, err = runOpen(noSpawn(t), "/", true)
	if cli.ExitCode(err) != 2 || out != "" || errOut == "" {
		t.Errorf("no passkey: %d %q %q", cli.ExitCode(err), out, errOut)
	}
}

// The arguments: <scope>:<change> or a web_path; anything else is bad_path, exit 2,
// through the command (one line on stderr, nothing on stdout).
func TestWebOpenArguments(t *testing.T) {
	const ch = "chg_01HZZZZZZZZZZZZZZZZZZZZZZZ"
	for arg, want := range map[string]string{
		"":                             "/",
		"acme/api:" + ch:               "/c/acme%2Fapi/" + ch,
		"/c/acme%2Fapi/" + ch:          "/c/acme%2Fapi/" + ch,
		"/c/acme/api/" + ch:            "",
		"acme/api":                     "",
		"acme:" + ch:                   "",
		"acme/api:../x":                "",
		"/c/acme%2Fapi/" + ch + "?t=x": "",
		"http://localhost:1/":          "",
	} {
		got, err := webOpenPath(arg)
		if want == "" && err == nil || want != "" && got != want {
			t.Errorf("%q = %q %v", arg, got, err)
		}
	}
	newWebEnv(t)
	out, errOut, err := runWebCmd("open", "acme/api")
	if cli.ExitCode(err) != 2 || out != "" || !strings.HasPrefix(errOut, "bad_path: ") || strings.Count(errOut, "\n") != 1 {
		t.Errorf("command: %d %q %q", cli.ExitCode(err), out, errOut)
	}
}

// A refusal of the running web (a repository not registered): exit 2, its code.
func TestWebOpenRefusedByTheWeb(t *testing.T) {
	openEnv(t)
	serveInProcess(t)
	out, errOut, err := runOpen(noSpawn(t), "/c/acme%2Fapi/chg_01HZZZZZZZZZZZZZZZZZZZZZZZ", true)
	if cli.ExitCode(err) != 2 || out != "" || !strings.HasPrefix(errOut, "not_registered: ") {
		t.Errorf("%d %q %q", cli.ExitCode(err), out, errOut)
	}
}

// `yugao web` outside a repository while one runs opens that one (決めること 2 の案 A).
func TestWebAgainOpensTheRunningOne(t *testing.T) {
	openEnv(t)
	srv := serveInProcess(t)
	webStarted = func(*webui.Server) { t.Error("a second web started") }
	out, errOut, err := runWebCmd("--print-url")
	if err != nil || !strings.HasPrefix(out, srv.Origin()+"/?t=") || strings.Count(out, "\n") != 1 {
		t.Errorf("%v %q %q", err, out, errOut)
	}
}

// The token is written to no file of the state folder (web.log) and not on stderr.
func TestWebOpenTokenNowhere(t *testing.T) {
	openEnv(t)
	serveInProcess(t)
	out, errOut, err := runOpen(noSpawn(t), "/", true)
	if err != nil {
		t.Fatal(err)
	}
	tok := out[strings.Index(out, "t=")+2:]
	tok = strings.TrimSpace(tok)
	if strings.Contains(errOut, tok) {
		t.Error("on stderr")
	}
	// A refused request leaves its words in the log, not the token.
	_, _, _ = runOpen(noSpawn(t), "/c/acme%2Fapi/chg_01HZZZZZZZZZZZZZZZZZZZZZZZ", true)
	state := xdg.StateDir(env.OS())
	log, err := os.ReadFile(filepath.Join(state, webLogFile))
	if err != nil || len(log) == 0 {
		t.Fatalf("web.log: %v", err)
	}
	if fi, _ := os.Lstat(filepath.Join(state, webLogFile)); fi.Mode().Perm() != 0o600 {
		t.Errorf("web.log %v", fi.Mode())
	}
	_ = filepath.WalkDir(state, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || d.Type()&os.ModeSocket != 0 {
			return nil
		}
		b, _ := os.ReadFile(p)
		if bytes.Contains(b, []byte(tok)) || bytes.Contains(b, []byte("?t=")) {
			t.Errorf("%s holds the token", p)
		}
		return nil
	})
}

// web.log is not opened through a link, nor when it is not the user's private file; past
// 1 MiB it is begun again.
func TestWebLogOpen(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, webLogFile)
	if err := os.Symlink(filepath.Join(dir, "other"), p); err != nil {
		t.Fatal(err)
	}
	// The refusal is said in both languages (Issue #46).
	pair := func(err error) {
		t.Helper()
		if en, ja := i18n.Message(i18n.En, err), i18n.Message(i18n.Ja, err); i18n.HasJapanese(en) || !i18n.HasJapanese(ja) {
			t.Errorf("not a pair: en %q, ja %q", en, ja)
		}
	}
	if f, err := openWebLog(dir); err == nil {
		f.Close()
		t.Error("opened through a link")
	} else {
		pair(err)
	}
	os.Remove(p)
	if err := os.WriteFile(p, bytes.Repeat([]byte("x"), maxWebLog+1), 0o600); err != nil {
		t.Fatal(err)
	}
	f, err := openWebLog(dir)
	if err != nil {
		t.Fatal(err)
	}
	f.Close()
	if fi, _ := os.Stat(p); fi.Size() != 0 {
		t.Errorf("not begun again: %d", fi.Size())
	}
	if err := os.Chmod(p, 0o644); err != nil {
		t.Fatal(err)
	}
	if f, err := openWebLog(dir); err == nil {
		f.Close()
		t.Error("opened a file others may read")
	} else {
		pair(err)
	}
}

// The start's line is read from the pipe; a web that ends without one is an error.
func TestReadReady(t *testing.T) {
	r, w, _ := os.Pipe()
	_, _ = w.WriteString("ok\n")
	if line, err := readReady(r, time.Second); err != nil || line != "ok" {
		t.Errorf("%q %v", line, err)
	}
	w.Close()
	r.Close()
	r, w, _ = os.Pipe()
	w.Close()
	if _, err := readReady(r, time.Second); err == nil {
		t.Error("EOF read as a line")
	}
	r.Close()
	r, w, _ = os.Pipe()
	defer w.Close()
	defer r.Close()
	if _, err := readReady(r, 100*time.Millisecond); err == nil {
		t.Error("no timeout")
	}
}
