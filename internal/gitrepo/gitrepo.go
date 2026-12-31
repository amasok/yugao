// Package gitrepo reads git repositories by running the git command. It is the adapter for
// git: the entry points do not run git themselves (archtest).
//
// git is run without a shell, with its arguments as an array, with at most 30 seconds and
// a limit on its output for each call, and without the environment variables that would
// make it read another repository (GIT_DIR, GIT_WORK_TREE, …, ADR 0106). What the
// repository's own settings could make it run (an external diff, a text conversion, a file
// system monitor) is turned off on the command line.
//
// Where the rules are (each file's first comment says the rest):
//   - environ.go: the environment of every git, in one place; gitCmd alone makes a git. A
//     git that reads has GIT_NO_LAZY_FETCH=1 and GIT_ALLOW_PROTOCOL=none, so that a partial
//     clone's missing objects are not fetched (ErrNotFetched).
//   - objcheck.go: what is shown or approved is hashed again and compared with its id.
//   - shadow.go: a git that touches the work tree or the refs runs on a copy of the checked
//     settings (ADR 0118); owntree.go: whether a work tree is the repository's own.
//   - fastforward.go, pullfetch.go: a fetch goes through a temporary bare repository
//     outside this one, with none of its hooks or settings (ADR 0110).
package gitrepo

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/i18n"

	"github.com/amasok/yugao/internal/termsafe"
)

const (
	// callTimeout is the longest one git call may take.
	callTimeout = 30 * time.Second
	// maxOutput is the most output read from one git call (the diff has its own limit).
	maxOutput = 4 << 20
	// maxDiffOutput is the most output of a diff (#53: with maxDiffLines, what one diff may
	// hold in memory once parsed).
	maxDiffOutput = 16 << 20
	// maxDiffLines is the most lines of a diff ParseDiff reads: every line becomes an
	// anchor.Line, so a diff of many short lines costs far more than its bytes.
	maxDiffLines = 200_000
	// maxErrRunes is how much of git's error output goes into an error.
	maxErrRunes = 200
)

// ErrTooLarge is what a call whose output passes its limit returns.
var ErrTooLarge = i18n.Errorf(tTooLarge)

// safetyArgs come before every git command: settings of the repository that would run a
// command or change the output's form are overridden.
var safetyArgs = []string{"-c", "core.fsmonitor=false", "-c", "core.quotepath=off", "-c", "color.ui=false",
	"-c", "log.showSignature=false"}

// limitedBuffer keeps at most max bytes and records that more came.
type limitedBuffer struct {
	buf  bytes.Buffer
	max  int
	over bool
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	if b.over {
		return 0, ErrTooLarge
	}
	if b.buf.Len()+len(p) > b.max {
		b.over = true
		return 0, ErrTooLarge
	}
	return b.buf.Write(p)
}

// run runs git with args (after safetyArgs) in dir ("" for the current directory),
// reading at most limit bytes of output. Its error output, terminal-safe and cut short,
// goes into the error.
func run(ctx context.Context, e env.Env, dir string, limit int, args ...string) ([]byte, error) {
	return runWith(ctx, e, dir, limit, nil, args...)
}

// runCExtra is what runC adds to Environ(e, Read): git's messages in English.
var runCExtra = []string{"LC_ALL=C", "LANGUAGE="}

// runC is run with git's messages in English (LC_ALL=C), for a caller that tells its
// failures apart by their text (Locate).
func runC(ctx context.Context, e env.Env, dir string, limit int, args ...string) ([]byte, error) {
	return runWith(ctx, e, dir, limit, runCExtra, args...)
}

// runWith runs git found in e's PATH in Environ(e, Read, extra...).
func runWith(ctx context.Context, e env.Env, dir string, limit int, extra []string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	stdout, stderr, err := exec1(ctx, e, dir, limit, Read, extra, args)
	if errors.Is(err, ErrTooLarge) {
		return nil, ErrTooLarge
	}
	if err != nil {
		cmd, name := clip(termsafe.String(strings.Join(args, " "))), firstOf(subcommand(args), "command")
		if ctx.Err() == context.DeadlineExceeded {
			return nil, &quietError{i18n.Errorf(tTimedOut, cmd, callTimeout), "git " + name + ": timed out"}
		}
		msg := strings.TrimSpace(stderr)
		ge := &Error{Args: cmd, Exit: exitCode(err), name: name}
		// git said why (a missing object, for one): in a partial clone, what it did not
		// fetch may be why.
		ge.NotFetched = msg != "" && partialClone(ctx, e, dir, extra, args)
		if msg == "" {
			msg = err.Error()
		}
		ge.Msg = clip(termsafe.String(msg))
		return nil, ge
	}
	return stdout, nil
}

// exec1 runs git once (after safetyArgs) in dir in Environ(e, p, extra...), reading at
// most limit bytes of output (more is ErrTooLarge) and 64 KiB of its error output. git is
// the one in e's PATH (never one in a relative element of it, env.LookPath); not finding
// it is an error that wraps exec.ErrNotFound, as exec's own.
func exec1(ctx context.Context, e env.Env, dir string, limit int, p Policy, extra []string, args []string) ([]byte, string, error) {
	full := append(append([]string{}, safetyArgs...), args...)
	c, err := gitCmd(ctx, e, p, extra, full...)
	if err != nil {
		return nil, "", err
	}
	c.Dir = dir
	c.WaitDelay = 5 * time.Second // a child that keeps the output open does not outlast the timeout
	stdout := &limitedBuffer{max: limit}
	stderr := &limitedBuffer{max: 64 << 10}
	c.Stdout, c.Stderr = stdout, stderr
	err = c.Run()
	if stdout.over {
		return nil, "", ErrTooLarge
	}
	return stdout.buf.Bytes(), stderr.buf.String(), err
}

// partialClone reports whether the repository a failed git call read (its --git-dir, or
// dir) is a partial clone: it has extensions.partialClone, or a remote that is a promisor.
func partialClone(ctx context.Context, e env.Env, dir string, extra []string, args []string) bool {
	var pre []string
	for _, a := range args {
		if !strings.HasPrefix(a, "-") {
			break
		}
		if strings.HasPrefix(a, "--git-dir=") {
			pre = []string{a}
		}
	}
	out, _, err := exec1(ctx, e, dir, maxOutput, Read, extra, append(pre, "config", "-z", "--get-regexp", `^(extensions\.partialclone|remote\..*\.promisor)$`))
	if err != nil {
		return false
	}
	for _, kv := range strings.Split(string(out), "\x00") {
		k, v, _ := strings.Cut(kv, "\n")
		if k == "extensions.partialclone" && v != "" {
			return true
		}
		if strings.HasPrefix(k, "remote.") {
			switch strings.ToLower(v) {
			case "", "true", "yes", "on", "1":
				return true
			}
		}
	}
	return false
}

// ErrNotFetched is why a read failed in a partial clone: git may need what the clone left
// out, and yugao does not fetch it while reading (#49).
var ErrNotFetched = i18n.Errorf(tNotFetched)

// Error is a git command that failed.
type Error struct {
	Args string // the command's arguments, terminal-safe, at most 200 characters
	Msg  string // its error output, terminal-safe, at most 200 characters
	Exit int    // its exit code (-1 when it did not exit)
	// NotFetched: the repository is a partial clone, so git may have failed for what the
	// clone left out (errors.Is(err, ErrNotFetched)).
	NotFetched bool
	name       string // git's command alone; "" when Args is no more than that
}

func (e *Error) Error() string {
	if e.NotFetched {
		return fmt.Sprintf("%s (git %s: %s)", ErrNotFetched, e.Args, e.Msg)
	}
	return fmt.Sprintf("git %s: %s", e.Args, e.Msg)
}

// LogCause is e for a log, which keeps nothing of what git wrote (a path, a branch, a URL):
// git's command and its exit code.
func (e *Error) LogCause() string {
	cause := exitCause(e.name, e.Exit)
	if e.NotFetched {
		cause += " (in a partial clone)"
	}
	return cause
}

// exitCause is how git's command name ended, for a log ("" for a name not known; an exit of
// -1: it did not run to its end).
func exitCause(name string, exit int) string {
	if name != "" {
		name = " " + name
	}
	if exit < 0 {
		return "git" + name + ": did not run to its end"
	}
	return fmt.Sprintf("git%s: exit %d", name, exit)
}

// Unwrap is ErrNotFetched for a failure in a partial clone.
func (e *Error) Unwrap() error {
	if e.NotFetched {
		return ErrNotFetched
	}
	return nil
}

// quietError is an error whose words have what git was given or wrote (a branch, a path, a
// line of a diff): a log has cause instead.
type quietError struct {
	error
	cause string
}

func (e *quietError) Unwrap() error               { return e.error }
func (e *quietError) Localize(l i18n.Lang) string { return i18n.Message(l, e.error) }

// LogCause is e for a log (Error.LogCause).
func (e *quietError) LogCause() string { return e.cause }

func exitCode(err error) int {
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		return ee.ExitCode()
	}
	return -1
}

func clip(s string) string {
	r := []rune(s)
	if len(r) > maxErrRunes {
		return string(r[:maxErrRunes]) + "…"
	}
	return s
}

// git runs git in dir and returns its output as a string.
func git(ctx context.Context, e env.Env, dir string, args ...string) (string, error) {
	out, err := run(ctx, e, dir, maxOutput, args...)
	return string(out), err
}

// TopLevel is the root of the working tree that dir is in.
func TopLevel(ctx context.Context, e env.Env, dir string) (string, error) {
	top, err := git(ctx, e, dir, "rev-parse", "--show-toplevel")
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(top), nil
}

// WorkTreeSetting is core.worktree as the git directory gitDir's own config file sets it
// (no other file, no includes), made absolute against gitDir as git does; "" when it is
// not set. A submodule's git directory (<parent>/.git/modules/<name>) names its work tree
// so.
func WorkTreeSetting(ctx context.Context, e env.Env, gitDir string) (string, error) {
	out, err := git(ctx, e, gitDir, "--git-dir="+gitDir, "config", "--file", filepath.Join(gitDir, "config"), "--get", "core.worktree")
	if err != nil {
		var ge *Error
		if errors.As(err, &ge) && ge.Exit == 1 {
			return "", nil
		}
		return "", err
	}
	v := strings.TrimSpace(out)
	if v == "" {
		return "", nil
	}
	if !filepath.IsAbs(v) {
		v = filepath.Join(gitDir, v)
	}
	return v, nil
}
