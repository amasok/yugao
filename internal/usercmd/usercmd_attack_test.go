//go:build unix

package usercmd

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/testsupport/testenv"
)

// Attacks on the run of the user's command (#395, design.md 4・5 章).

// Every argument reaches the program as it is: no shell reads it.
func TestAttackRunArgumentsAreNotAShells(t *testing.T) {
	t.Parallel()
	e, home, dir := script(t, "tool", `for a in "$@"; do printf '<%s>\n' "$a"; done > "$T/args"
`)
	hostile := []string{"; touch x", "$(touch x)", "`touch x`", "a   b", "--", "-rf", "*", "~", "$HOME", "a|b>x&", "", `"'\`, "acme/api#52"}
	if r := Run(e, append([]string{"tool"}, hostile...), home, time.Minute); r != (Result{Kind: Done}) {
		t.Fatalf("result %+v", r)
	}
	b, err := os.ReadFile(filepath.Join(dir, "args"))
	if err != nil {
		t.Fatal(err)
	}
	var want strings.Builder
	for _, a := range hostile {
		want.WriteString("<" + a + ">\n")
	}
	if string(b) != want.String() {
		t.Errorf("arguments\n got %q\nwant %q", b, want.String())
	}
	if _, err := os.Lstat(filepath.Join(home, "x")); err == nil {
		t.Error("something of an argument was run")
	}
}

// An owner that does not begin with a letter or a digit is not handed, even one the
// registration's form would take.
func TestAttackTargetOwnerStart(t *testing.T) {
	t.Parallel()
	for _, scope := range []string{"-a/b", "_a/b", ".a/b", "./b", "../b", "~a/b", "@a/b"} {
		if TargetOf(scope, 1).Valid() {
			t.Errorf("%q: valid", scope)
		}
	}
}

// Whatever the standard error holds, the line shown is one line of valid UTF-8 with no
// control or direction character, at most StderrShown characters.
func TestAttackFirstLineIsSafeToShow(t *testing.T) {
	t.Parallel()
	for _, in := range []string{
		"\x1b]8;;http://evil.example\x07link\x1b]8;;\x07",
		"\x1b]52;c;aGVsbG8=\x07after",
		"\x1b]0;never ended",
		"\x1bPq#0;2;0;0;0\x1b\\after",
		"\u009b31mC1 CSI\u009d0;t\u009c",
		"rtl \u202egnp.exe \u2066x\u2069",
		"line\u2028sep\u2029par\u0085nel",
		"back\b\b\bspace\x7f\tand tab\v\f",
		"\x1bé",
		"\x1b€ euro",
		"\x1b日本語",
		"\x1b[31é m日本",
		"\x1b]é\x07日本",
		"\xc0\xaf\xed\xa0\x80\xf4\x90\x80\x80",
		strings.Repeat("\x1b", 5000),
		strings.Repeat("\x1b[", 3000),
		strings.Repeat("é", 4000),
	} {
		got := firstLine([]byte(in)).String()
		if !utf8.ValidString(got) {
			t.Errorf("%.40q: not UTF-8: %q", in, got)
		}
		if strings.ContainsFunc(got, func(r rune) bool {
			return unicode.IsControl(r) || r == '\u2028' || r == '\u2029' || r >= '\u202a' && r <= '\u202e' || r >= '\u2066' && r <= '\u2069'
		}) {
			t.Errorf("%.40q: a control or direction character is left: %q", in, got)
		}
		if n := utf8.RuneCountInString(got); n > StderrShown {
			t.Errorf("%.40q: %d characters", in, n)
		}
	}
}

// An escape at a line's end does not take the line break with it: the first line stays the
// first line.
func TestAttackFirstLineEscapeAtLineEnd(t *testing.T) {
	t.Parallel()
	if got := firstLine([]byte("first\x1b\nsecond")).String(); got != "first" {
		t.Errorf("first line %q, want %q", got, "first")
	}
}

// Sixteen megabytes of standard output go nowhere and do not block the command.
func TestAttackRunMuchStandardOutput(t *testing.T) {
	t.Parallel()
	e, home, _ := script(t, "tool", "head -c 16777216 /dev/zero\nexit 5\n")
	if r := Run(e, []string{"tool"}, home, time.Minute); r != (Result{Kind: Failed, Code: 5}) {
		t.Fatalf("result %+v", r)
	}
}

// No relative element of PATH runs a program, even one that is there from the folder yugao
// is in.
func TestAttackRunRelativePATH(t *testing.T) {
	dir := t.TempDir()
	mark := filepath.Join(dir, "ran")
	if err := os.Mkdir(filepath.Join(dir, "rel"), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"rel/tool", "tool"} {
		if err := os.WriteFile(filepath.Join(dir, p), []byte("#!/bin/sh\n: > '"+mark+"'\n"), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	t.Chdir(dir)
	for _, path := range []string{"rel", "./rel", ".", "", ":", "rel:/nowhere", ":/nowhere"} {
		for _, home := range []string{dir, filepath.Join(dir, "rel")} {
			r := Run(env.Map(map[string]string{"PATH": path, "HOME": home}), []string{"tool"}, home, time.Minute)
			if r.Kind != NotStarted && r.Kind != NotFound {
				t.Errorf("PATH %q: %+v", path, r)
			}
		}
	}
	if _, err := os.Lstat(mark); err == nil {
		t.Error("a program of a relative element of PATH was run")
	}
}

// A program that cannot be executed is not started, and says so without control characters.
func TestAttackRunNotExecutable(t *testing.T) {
	t.Parallel()
	e, home, dir := script(t, "tool", "exit 0\n")
	plain := filepath.Join(dir, "plain")
	if err := os.WriteFile(plain, []byte("#!/bin/sh\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	garbage := filepath.Join(dir, "garbage")
	if err := testenv.WriteFile(garbage, []byte("\x00\x01garbage"), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, prog := range []string{plain, garbage, dir} {
		r := Run(e, []string{prog}, home, time.Minute)
		if r.Kind == Done || r.Kind == Waiting {
			t.Errorf("%s: %+v", filepath.Base(prog), r)
		}
		if strings.ContainsFunc(r.Err.String()+r.Stderr.String(), unicode.IsControl) {
			t.Errorf("%s: control characters: %+v", filepath.Base(prog), r)
		}
	}
}

// A command no longer waited for is not blocked by what it writes afterwards.
func TestAttackRunLeftRunningMayWriteMuch(t *testing.T) {
	t.Parallel()
	e, home, dir := script(t, "tool", `echo started > "$T/started"
read line < "$T/go"
head -c 1048576 /dev/zero >&2
head -c 1048576 /dev/zero
echo over > "$T/over"
`)
	started, goOn, over := fifo(t, dir, "started"), fifo(t, dir, "go"), fifo(t, dir, "over")
	giveUp := make(chan time.Time)
	res := make(chan Result, 1)
	go func() { res <- run(e, []string{"tool"}, home, giveUp) }()
	if _, err := os.ReadFile(started); err != nil {
		t.Fatal(err)
	}
	giveUp <- time.Time{}
	if r := <-res; r != (Result{Kind: Waiting}) {
		t.Fatalf("result %+v", r)
	}
	if err := os.WriteFile(goOn, []byte("go on\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(over); err != nil || string(b) != "over\n" {
		t.Fatalf("the command did not end: %q, %v", b, err)
	}
}

// What the command started may go on writing to its standard error without a pause: the
// command's end is still said.
func TestAttackRunEndsWhileWhatItStartedKeepsWriting(t *testing.T) {
	t.Parallel()
	e, home, dir := script(t, "tool", `echo $$ > "$T/group"
for i in 1 2 3 4 5 6; do cat /dev/zero >&2 & done
exit 4
`)
	res := make(chan Result, 1)
	go func() { res <- Run(e, []string{"tool"}, home, time.Minute) }()
	// The command's session is its own group: the writers are stopped with it.
	stop := func() {
		b, err := os.ReadFile(filepath.Join(dir, "group"))
		if err != nil {
			return
		}
		if pid, err := strconv.Atoi(strings.TrimSpace(string(b))); err == nil && pid > 1 {
			_ = syscall.Kill(-pid, syscall.SIGKILL)
		}
	}
	defer stop()
	// (a bound of the real clock: the failure here is a run that never returns)
	bound := time.NewTimer(20 * time.Second)
	defer bound.Stop()
	select {
	case r := <-res:
		if !slices.Contains([]Kind{Failed}, r.Kind) || r.Code != 4 {
			t.Errorf("result kind %v code %d", r.Kind, r.Code)
		}
	case <-bound.C:
		t.Error("the command ended with 4, but Run has not returned for 20s: it reads the pipe for as long as anyone writes to it")
		stop()
		<-res
	}
}
