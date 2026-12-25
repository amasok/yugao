// Package usercmd runs the user's own command of [open] command with a pull request's name
// (#395, openspec/changes/archive/2026-12-25-open-command design.md 4・5 章): the name's form, its place in
// the arguments, and the run itself.
//
// The command is run without a shell and without a terminal, in a session of its own, in
// the user's home folder, with the environment it is given (only PWD is changed: nothing
// of yugao's is added). Nothing is read from it but the start of its standard error. It is
// never stopped: after the wait given, Run stops waiting and the command goes on.
package usercmd

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/settings"
	"github.com/amasok/yugao/internal/termsafe"
)

// Target is the pull request a command is handed.
type Target struct {
	Owner, Name string // the registration's GitHub owner and name
	Number      int
}

// TargetOf is the pull request number of the repository scope (owner/name; anything else
// is a Target that is not Valid).
func TargetOf(scope string, number int) Target {
	owner, name, _ := strings.Cut(scope, "/")
	return Target{Owner: owner, Name: name, Number: number}
}

// Valid reports whether t may be handed to a command: its owner/name a registration's
// scope (readmodel.ValidScope) that begins with a letter or a digit, its number a pull
// request's (1 to review.MaxPRNumber). Its String is then one word that does not begin
// with "-" and has no space, quote, $, ;, line break or control character.
func (t Target) Valid() bool {
	if t.Owner == "" || strings.Contains(t.Name, "/") || !alnum(t.Owner[0]) {
		return false
	}
	return readmodel.ValidScope(t.Owner+"/"+t.Name) && review.ValidPRNumber(t.Number)
}

func alnum(c byte) bool {
	return c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

// String is owner/name#number, the number in decimal.
func (t Target) String() string {
	return t.Owner + "/" + t.Name + "#" + strconv.Itoa(t.Number)
}

// Why Expand refuses.
var (
	ErrTarget  = errors.New("usercmd: the pull request's owner/name or number is not of the form")
	ErrCommand = errors.New("usercmd: the command is not of the form")
)

// Expand is the command argv (an [open] command, checked again: settings.CheckOpenCommand)
// with its marks replaced by t: as many arguments as argv has, the program left as it is.
// ErrTarget when t is not Valid, ErrCommand when argv is not of the form.
func Expand(argv []string, t Target) ([]string, error) {
	if len(argv) == 0 {
		return nil, ErrCommand
	}
	if problem, _ := settings.CheckOpenCommand(argv); problem != settings.OpenOK {
		return nil, ErrCommand
	}
	if !t.Valid() {
		return nil, ErrTarget
	}
	return settings.ExpandOpenCommand(argv, t.String()), nil
}

// Kind is how a run ended.
type Kind int

const (
	Done       Kind = iota // ended with 0
	Failed                 // ended with Code, not 0
	Signaled               // ended by a signal
	NotFound               // no such program (in PATH, or at its path)
	NotStarted             // it could not be started (Err says why)
	Waiting                // not ended after the wait: left running, no longer waited for
	NoHome                 // the home folder is not an absolute path: nothing was run
)

// Result is how a run ended.
type Result struct {
	Kind Kind
	Code int // the exit code (Failed)
	// Stderr is the first line that is not blank of what the command wrote to its standard
	// error (Failed; of its first MaxStderr bytes), without colors and control characters,
	// at most StderrShown characters.
	Stderr termsafe.Text
	// Err is why it could not be started (NotStarted). It may hold a path of this computer.
	Err termsafe.Text
}

// The bounds of what is read of a command's standard error.
const (
	MaxStderr   = 4 << 10 // bytes kept; the rest is read and dropped
	StderrShown = 200     // characters of its first line
)

// Wait is how long the TUI waits for a command.
const Wait = 60 * time.Second

// Run runs argv (a program and its arguments, as Expand made them) in the folder home with
// e's variables, PWD made home, and waits for it at most wait. See the package's comment
// for how. The program is looked up in e's PATH (env.Command: one found through a relative
// element of PATH is not run).
func Run(e env.Env, argv []string, home string, wait time.Duration) Result {
	t := time.NewTimer(wait)
	defer t.Stop()
	return run(e, argv, home, t.C)
}

// run is Run, waiting till giveUp.
func run(e env.Env, argv []string, home string, giveUp <-chan time.Time) Result {
	if len(argv) == 0 {
		return Result{Kind: NotFound}
	}
	if !filepath.IsAbs(home) {
		return Result{Kind: NoHome}
	}
	if fi, err := os.Stat(home); err != nil || !fi.IsDir() {
		return Result{Kind: NoHome} // (not "no such program", which a failed chdir would read as)
	}
	// Not the caller's context: the command is not stopped when a screen closes.
	cmd, err := env.Command(context.Background(), e, argv[0], argv[1:]...)
	if err != nil {
		return notStarted(err)
	}
	cmd.Dir = home
	cmd.Env = withPWD(cmd.Env, home)
	detach(cmd)
	// Stdin and Stdout stay nil: the null device. The standard error is a pipe of yugao's
	// own, not exec's (whose Wait would wait for everyone holding it, a browser the
	// command started among them).
	r, w, err := os.Pipe()
	if err != nil {
		return notStarted(err)
	}
	cmd.Stderr = w
	if err := cmd.Start(); err != nil {
		r.Close()
		w.Close()
		return notStarted(err)
	}
	w.Close()
	tail := follow(r)
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		return ended(err, tail)
	case <-giveUp:
		// Left running: the goroutines go on reading its standard error and reap it.
		return Result{Kind: Waiting}
	}
}

// ended is the result of a command that ended with Wait's err.
func ended(err error, tail *stderrTail) Result {
	if err == nil {
		return Result{Kind: Done}
	}
	var ee *exec.ExitError
	if !errors.As(err, &ee) {
		return notStarted(err)
	}
	if code := ee.ExitCode(); code >= 0 {
		return Result{Kind: Failed, Code: code, Stderr: firstLine(tail.read())}
	}
	return Result{Kind: Signaled}
}

func notStarted(err error) Result {
	if errors.Is(err, exec.ErrNotFound) || errors.Is(err, fs.ErrNotExist) {
		return Result{Kind: NotFound}
	}
	return Result{Kind: NotStarted, Err: termsafe.TextOf(termsafe.Clip(err.Error(), StderrShown))}
}

// withPWD is the environment environ with PWD made dir.
func withPWD(environ []string, dir string) []string {
	out := make([]string, 0, len(environ)+1)
	for _, kv := range environ {
		if !strings.HasPrefix(kv, "PWD=") {
			out = append(out, kv)
		}
	}
	return append(out, "PWD="+dir)
}

// firstLine is the first line of b that is not blank once it is made safe to show (no
// escape sequences, no control characters), cut to StderrShown characters. Of a line
// written over with carriage returns (a progress), what was written last is taken.
func firstLine(b []byte) termsafe.Text {
	s := stripEscapes(strings.ToValidUTF8(string(b), "\uFFFD"))
	for _, line := range strings.Split(s, "\n") {
		parts := strings.Split(line, "\r")
		for i := len(parts) - 1; i >= 0; i-- {
			if t := termsafe.Clip(parts[i], StderrShown); t != "" {
				return termsafe.TextOf(t)
			}
		}
	}
	return ""
}

// stripEscapes is s without the terminal's escape sequences (colors, the cursor's moves,
// a title): termsafe drops the escape character alone, which would leave "[31m" behind.
func stripEscapes(s string) string {
	if !strings.ContainsRune(s, 0x1b) {
		return s
	}
	var b strings.Builder
	// i is always the next byte to look at. A sequence ends at its line's end at the
	// latest: a line break is never taken as a part of one.
	for i := 0; i < len(s); {
		if s[i] != 0x1b {
			b.WriteByte(s[i])
			i++
			continue
		}
		i++ // the escape character
		if i >= len(s) {
			break
		}
		switch c := s[i]; {
		case c == '\n' || c == '\r' || c == 0x1b:
			// (left for the next turn)
		case c == '[': // CSI: parameters, then a final byte
			i++
			for i < len(s) && s[i] != '\n' && (s[i] < 0x40 || s[i] > 0x7e) {
				i++
			}
			if i < len(s) && s[i] != '\n' {
				i++
			}
		case c == ']' || c == 'P' || c == 'X' || c == '^' || c == '_': // a string, till BEL or ESC \
			i++
			for i < len(s) && s[i] != 0x07 && s[i] != '\n' && s[i] != 0x1b {
				i++
			}
			switch {
			case i >= len(s):
			case s[i] == 0x07:
				i++
			case s[i] == 0x1b && i+1 < len(s) && s[i+1] == '\\':
				i += 2
			}
		case c >= 0x20 && c <= 0x2f: // intermediate bytes, then a final one ("ESC ( B")
			for i < len(s) && s[i] >= 0x20 && s[i] <= 0x2f {
				i++
			}
			if i < len(s) && s[i] >= 0x30 && s[i] <= 0x7e {
				i++
			}
		default: // two bytes
			i++
		}
	}
	return b.String()
}

// keep adds p to buf, MaxStderr bytes at most.
func keep(buf, p []byte) []byte {
	if room := MaxStderr - len(buf); room > 0 {
		buf = append(buf, p[:min(len(p), room)]...)
	}
	return buf
}
