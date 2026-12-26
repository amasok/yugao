//go:build unix

package usercmd

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/testsupport/testenv"
)

// The runs here are of small shell scripts the test writes in a folder of its own. Nothing
// waits on a clock: a script waits on a FIFO the test opens, and tells the test through
// another.

// script writes the program name with body in a new folder, and gives the environment
// whose PATH finds it (and sh's own tools), with home as HOME.
func script(t *testing.T, name, body string) (e env.Env, home, dir string) {
	t.Helper()
	dir = t.TempDir()
	// (the real path: macOS's temporary folder is behind a link, and pwd prints the real one)
	dir, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	bin, home := filepath.Join(dir, "bin"), filepath.Join(dir, "home")
	for _, d := range []string{bin, home} {
		if err := os.Mkdir(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := testenv.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\n"+body), 0o700); err != nil {
		t.Fatal(err)
	}
	return env.Map(map[string]string{"PATH": bin + ":/bin:/usr/bin", "HOME": home, "T": dir, "KEPT": "as it is", "PWD": "/elsewhere"}), home, dir
}

func fifo(t *testing.T, dir, name string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := syscall.Mkfifo(p, 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestRunEndsWellAndIsHandedOnlyItsArguments(t *testing.T) {
	t.Parallel()
	e, home, dir := script(t, "tool", `pwd > "$T/cwd"
for a in "$@"; do printf '%s\n' "$a"; done > "$T/args"
env | sort > "$T/env"
cat > "$T/stdin"
echo out
if (: < /dev/tty) 2> /dev/null; then echo yes; else echo no; fi > "$T/tty"
exit 0
`)
	if r := Run(e, []string{"tool", "open", "acme/api#52", "a b"}, home, time.Minute); r != (Result{Kind: Done}) {
		t.Fatalf("result %+v", r)
	}
	read := func(name string) string {
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	if got := read("cwd"); got != home+"\n" {
		t.Errorf("ran in %q, want %q", got, home)
	}
	if got := read("args"); got != "open\nacme/api#52\na b\n" {
		t.Errorf("arguments %q", got)
	}
	if got := read("stdin"); got != "" {
		t.Errorf("standard input %q", got)
	}
	// A session of its own: there is no terminal for it to open and write on.
	if got := read("tty"); got != "no\n" {
		t.Errorf("/dev/tty can be opened: %q", got)
	}
	// The environment is the one given, PWD made the home folder: nothing is added (sh
	// itself sets a few of its own).
	var got []string
	for _, kv := range strings.Split(strings.TrimSpace(read("env")), "\n") {
		if k, _, _ := strings.Cut(kv, "="); !slices.Contains([]string{"_", "SHLVL", "OLDPWD"}, k) {
			got = append(got, kv)
		}
	}
	want := []string{"HOME=" + home, "KEPT=as it is", "PATH=" + filepath.Join(dir, "bin") + ":/bin:/usr/bin", "PWD=" + home, "T=" + dir}
	if !slices.Equal(got, want) {
		t.Errorf("environment\n got %q\nwant %q", got, want)
	}
}

func TestRunFailure(t *testing.T) {
	t.Parallel()
	e, home, _ := script(t, "tool", `printf '\n\033[31merror:\033[0m page is stale\nsecond line\n' >&2
exit 2
`)
	r := Run(e, []string{"tool"}, home, time.Minute)
	if r.Kind != Failed || r.Code != 2 || r.Stderr != "error: page is stale" {
		t.Fatalf("result %+v", r)
	}
	e, home, _ = script(t, "tool", "exit 1\n")
	if r := Run(e, []string{"tool"}, home, time.Minute); r != (Result{Kind: Failed, Code: 1}) {
		t.Fatalf("no standard error: %+v", r)
	}
	e, home, _ = script(t, "tool", "kill -TERM $$\n")
	if r := Run(e, []string{"tool"}, home, time.Minute); r != (Result{Kind: Signaled}) {
		t.Fatalf("a signal: %+v", r)
	}
}

// A megabyte of standard error neither blocks the command nor is kept.
func TestRunMuchStandardError(t *testing.T) {
	t.Parallel()
	e, home, _ := script(t, "tool", `head -c 1048576 /dev/zero | tr '\0' 'x' >&2
echo done > "$T/done"
exit 3
`)
	r := Run(e, []string{"tool"}, home, time.Minute)
	if r.Kind != Failed || r.Code != 3 || len([]rune(r.Stderr.String())) != StderrShown {
		t.Fatalf("result kind %v code %d, %d characters", r.Kind, r.Code, len([]rune(r.Stderr.String())))
	}
}

func TestRunNotStarted(t *testing.T) {
	t.Parallel()
	e, home, dir := script(t, "tool", "exit 0\n")
	if r := Run(e, []string{"no-such-tool"}, home, time.Minute); r.Kind != NotFound {
		t.Errorf("not in PATH: %+v", r)
	}
	if r := Run(e, []string{filepath.Join(dir, "none")}, home, time.Minute); r.Kind != NotFound {
		t.Errorf("no such path: %+v", r)
	}
	for _, h := range []string{"", "home", "./home"} {
		if r := Run(e, []string{"tool"}, h, time.Minute); r.Kind != NoHome {
			t.Errorf("home %q: %+v", h, r)
		}
	}
	if r := Run(e, []string{"tool"}, filepath.Join(dir, "gone"), time.Minute); r.Kind != NoHome {
		t.Errorf("a home that is not there: %+v", r)
	}
	// A program found through a relative element of PATH is not run.
	rel := env.Map(map[string]string{"PATH": "bin", "HOME": home})
	if r := Run(rel, []string{"tool"}, home, time.Minute); r.Kind == Done {
		t.Errorf("a relative PATH: %+v", r)
	}
}

// After the wait the command is not stopped: it goes on, and ends when it is let.
func TestRunStopsWaitingAndLeavesItRunning(t *testing.T) {
	t.Parallel()
	e, home, dir := script(t, "tool", `echo started > "$T/started"
read line < "$T/go"
echo "$line" > "$T/told"
`)
	started, goOn, told := fifo(t, dir, "started"), fifo(t, dir, "go"), fifo(t, dir, "told")
	giveUp := make(chan time.Time)
	res := make(chan Result, 1)
	go func() { res <- run(e, []string{"tool"}, home, giveUp) }()
	if _, err := os.ReadFile(started); err != nil { // (it runs)
		t.Fatal(err)
	}
	giveUp <- time.Time{}
	if r := <-res; r != (Result{Kind: Waiting}) {
		t.Fatalf("result %+v", r)
	}
	if err := os.WriteFile(goOn, []byte("go on\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(told)
	if err != nil || string(b) != "go on\n" {
		t.Fatalf("the command did not go on: %q, %v", b, err)
	}
}

// What the command started may hold its standard error open: the command's end is not
// kept waiting for it, and what it wrote before is read.
func TestRunDoesNotWaitForWhatTheCommandStarted(t *testing.T) {
	t.Parallel()
	e, home, dir := script(t, "tool", `echo "left one behind" >&2
( read line < "$T/go"; echo late >&2; echo over > "$T/over" ) &
exit 4
`)
	goOn, over := fifo(t, dir, "go"), fifo(t, dir, "over")
	r := Run(e, []string{"tool"}, home, time.Minute)
	if r.Kind != Failed || r.Code != 4 || r.Stderr != "left one behind" {
		t.Fatalf("result %+v", r)
	}
	// The one left behind writes to the standard error and ends, unhindered.
	if err := os.WriteFile(goOn, []byte("go on\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(over); err != nil || string(b) != "over\n" {
		t.Fatalf("the one left behind did not end: %q, %v", b, err)
	}
}
