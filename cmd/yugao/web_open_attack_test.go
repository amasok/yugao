//go:build unix

package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/cli"
	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/webui"
)

// Attacks on `yugao web open` (openspec/changes/archive/2026-12-15-web-anywhere design-open.md 1・4 章): the
// exit codes, one line on stderr, nothing on stdout, no token anywhere but the URL asked.

func oneLine(s string) bool { return strings.Count(s, "\n") == 1 && strings.HasSuffix(s, "\n") }

// Past 10 requests a minute the web says busy: exit 1 (it may pass), nothing on stdout.
func TestWebOpenAttackBusyIsExit1(t *testing.T) {
	openEnv(t)
	serveInProcess(t)
	for i := range 10 {
		if _, _, err := runOpen(noSpawn(t), "/", true); err != nil {
			t.Fatalf("%d: %v", i, err)
		}
	}
	out, errOut, err := runOpen(noSpawn(t), "/", true)
	if cli.ExitCode(err) != 1 || out != "" || !oneLine(errOut) || !strings.HasPrefix(errOut, "busy: ") {
		t.Errorf("%d %q %q", cli.ExitCode(err), out, errOut)
	}
}

// The browser cannot be opened by the web's process: no_browser, exit 1, and the URL with
// its token is on no output of web open (only the web's process had it).
func TestWebOpenAttackNoBrowserIsExit1AndNoToken(t *testing.T) {
	openEnv(t)
	var got []string
	openLoopback = func(_ env.Env, u string) error { got = append(got, u); return errors.New("no display") }
	serveInProcess(t)
	out, errOut, err := runOpen(noSpawn(t), "/", false)
	if cli.ExitCode(err) != 1 || out != "" || !oneLine(errOut) || !strings.HasPrefix(errOut, "no_browser: ") {
		t.Fatalf("%d %q %q", cli.ExitCode(err), out, errOut)
	}
	if len(got) != 1 {
		t.Fatalf("opened %q", got)
	}
	tok := got[0][strings.Index(got[0], "t=")+2:]
	if strings.Contains(out+errOut, tok) || strings.Contains(errOut, "http") {
		t.Errorf("the URL or token leaked: %q", errOut)
	}
}

// A socket folder that does not check is a refusal (exit 2), and no web is started.
func TestWebOpenAttackUnsafeFolderIsExit2(t *testing.T) {
	openEnv(t)
	d := filepath.Join(os.Getenv("XDG_RUNTIME_DIR"), "yugao")
	if err := os.Mkdir(d, 0o755); err != nil {
		t.Fatal(err)
	}
	out, errOut, err := runOpen(noSpawn(t), "/", true)
	if cli.ExitCode(err) != 2 || out != "" || !oneLine(errOut) || !strings.HasPrefix(errOut, webui.CodeUnsafeSocket+": ") {
		t.Errorf("%d %q %q", cli.ExitCode(err), out, errOut)
	}
}

// Whatever the started web says, web open says one clean line, exit 2.
func TestWebOpenAttackStartedLineIsCleaned(t *testing.T) {
	openEnv(t)
	long := strings.Repeat("w", 5000)
	for _, line := range []string{"bad\x1b[31m code: wo\x1b]0;x\x07rds", "a\rb: c\x00d", "x: " + long, long + ": y"} {
		o := webOpener{spawn: func(context.Context, env.Env) (string, error) { return line, nil }, wait: time.Second}
		out, errOut, err := runOpen(o, "/", true)
		if cli.ExitCode(err) != 2 || out != "" || !oneLine(errOut) || strings.ContainsAny(errOut, "\x1b\x00\x07\r") {
			t.Errorf("%.30q: %d %q %q", line, cli.ExitCode(err), out, errOut)
		}
		if len(errOut) > 5000 {
			t.Errorf("%.30q: %d bytes on stderr", line, len(errOut))
		}
	}
}

// A web that says it started but never listens: exit 1 after the wait, not hanging.
func TestWebOpenAttackStartedButSilent(t *testing.T) {
	openEnv(t)
	o := webOpener{spawn: func(context.Context, env.Env) (string, error) { return "ok", nil }, wait: 400 * time.Millisecond}
	start := time.Now()
	out, errOut, err := runOpen(o, "/", true)
	if cli.ExitCode(err) != 1 || out != "" || !oneLine(errOut) || !strings.HasPrefix(errOut, "cannot_start: ") {
		t.Errorf("%d %q %q", cli.ExitCode(err), out, errOut)
	}
	if time.Since(start) > 5*time.Second {
		t.Errorf("waited %v", time.Since(start))
	}
}

// Arguments that are not a screen, through the command: exit 2, one line, no stdout.
func TestWebOpenAttackBadArguments(t *testing.T) {
	newWebEnv(t)
	const ch = "chg_01HZZZZZZZZZZZZZZZZZZZZZZZ"
	for _, arg := range []string{
		"acme/api:" + ch + "\n", " acme/api:" + ch, "acme/api:" + ch + ":x", "acme/api:" + ch + "/",
		"/c/acme%2Fapi/" + ch + "/", "/c/%2F/" + ch, "/c/acme%2Fapi%2Fx/" + ch, "/c/acme%2fapi/" + ch,
		"//c/acme%2Fapi/" + ch, "/api/screens", "/c/acme%2Fapi/" + ch + "#x", "acme/api:" + ch + "\x00",
		"acme/api:" + strings.Repeat("c", 5000), strings.Repeat("a", 5000) + ":" + ch, ":" + ch, "acme/api:",
	} {
		out, errOut, err := runWebCmd("open", "--print-url", arg)
		if cli.ExitCode(err) != 2 || out != "" || !oneLine(errOut) || !strings.HasPrefix(errOut, "bad_path: ") {
			t.Errorf("%.40q: %d %q %.80q", arg, cli.ExitCode(err), out, errOut)
		}
	}
}
