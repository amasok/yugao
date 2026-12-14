// Package ghq runs ghq for yugao (openspec/changes/archive/2026-12-14-ghq-anywhere design.md 1.2・5 章,
// design-github.md 5 章): the roots ghq keeps its repositories under (ghq root --all), and
// when there is no ghq the same rule ghq follows. Only internal/wire imports it. It runs
// ghq and git in an empty temporary folder, without the variables that point git at
// another repository or settings, with bounds on time and output.
//
// Roots is used when a repository is registered, by the CLI's `yugao repos add` / `repos
// get` / `repos search` (internal/wire/repos.go) and, later, the TUI's registration
// screen. Get (get.go) makes `ghq get` as a command for the caller to run on the user's
// terminal.
package ghq

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/gitrepo"
	"github.com/amasok/yugao/internal/safefile"
)

// The bounds of running ghq root --all (design.md 7 章).
const (
	maxOutput = 64 << 10
	maxLines  = 16
)

// rootTimeout is how long ghq root --all may run.
const rootTimeout = 5 * time.Second

// Roots are the roots of ghq that may be used (design.md 1.2 の 1): the lines of ghq root
// --all, each an absolute path whose real path is a folder of the user's that neither the
// group nor others may write, given as that real path. When ghq is not there, or none of
// its lines may be used, they are decided as ghq decides them: GHQ_ROOT, else git config
// --global --get-all --path ghq.root, else ~/ghq. The same root is given once. ghq and git
// are found in e's PATH, and GHQ_ROOT and the home folder read from e.
func Roots(ctx context.Context, e env.Env) []string {
	return roots(ctx, e, rootTimeout)
}

// roots is Roots with each command running for at most timeout (shorter in the tests).
func roots(ctx context.Context, e env.Env, timeout time.Duration) []string {
	if out, err := runBounded(ctx, e, timeout, "ghq", "root", "--all"); err == nil {
		if roots := usable(lines(out)); len(roots) > 0 {
			return roots
		}
	}
	return usable(fallback(ctx, e, timeout))
}

// fallback are the roots as ghq decides them when it is not there.
func fallback(ctx context.Context, e env.Env, timeout time.Duration) []string {
	if v := env.Get(e, "GHQ_ROOT"); v != "" {
		return filepath.SplitList(v)
	}
	if out, err := runBounded(ctx, e, timeout, "git", "config", "--global", "--get-all", "--path", "ghq.root"); err == nil {
		if ls := lines(out); len(ls) > 0 {
			return ls
		}
	}
	if home, err := env.Home(e); err == nil && home != "" {
		return []string{filepath.Join(home, "ghq")}
	}
	return nil
}

// errTooLarge is output beyond maxOutput.
var errTooLarge = errors.New("ghq: output too large")

// runIn is the command name (found in e's PATH) with args, to run in a new empty
// temporary folder (done removes it), its environment git's rule of kind p
// (gitrepo.Environ): without the variables that point git at another repository, settings
// or program. It is the one place this package makes a command (archtest).
func runIn(ctx context.Context, e env.Env, p gitrepo.Policy, name string, args ...string) (*exec.Cmd, func(), error) {
	c, err := env.Command(ctx, e, name, args...)
	if err != nil {
		return nil, nil, err
	}
	tmp, err := os.MkdirTemp("", "yugao-ghq-")
	if err != nil {
		return nil, nil, err
	}
	c.Dir = tmp
	c.Env = gitrepo.Environ(e, p)
	return c, func() { os.RemoveAll(tmp) }, nil
}

// runBounded runs the command name with args as runIn makes it, its standard input empty,
// for at most timeout, reading at most maxOutput bytes of its output (ghq's rule,
// gitrepo.Ghq).
func runBounded(ctx context.Context, e env.Env, timeout time.Duration, name string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	c, done, err := runIn(ctx, e, gitrepo.Ghq, name, args...)
	if err != nil {
		return nil, err
	}
	defer done()
	c.Stdin = nil
	c.WaitDelay = time.Second
	out := &limited{max: maxOutput}
	c.Stdout = out
	if err := c.Run(); err != nil {
		return nil, err
	}
	if out.over {
		return nil, errTooLarge
	}
	return out.buf.Bytes(), nil
}

// limited keeps at most max bytes, and says whether more came.
type limited struct {
	buf  bytes.Buffer
	max  int
	over bool
}

func (l *limited) Write(p []byte) (int, error) {
	if l.buf.Len()+len(p) > l.max {
		l.over = true
		l.buf.Write(p[:max(0, l.max-l.buf.Len())])
		return len(p), nil
	}
	return l.buf.Write(p)
}

// lines are the first maxLines lines of b that are not empty (a carriage return before a
// newline left out).
func lines(b []byte) []string {
	var out []string
	for _, l := range strings.Split(string(b), "\n") {
		l = strings.TrimSuffix(l, "\r")
		if l == "" {
			continue
		}
		if len(out) >= maxLines {
			break
		}
		out = append(out, l)
	}
	return out
}

// usable are the roots of ls that may be used, as their real paths, each once.
func usable(ls []string) []string {
	var out []string
	var seen []fs.FileInfo
	for _, l := range ls {
		p, fi, ok := checkRoot(l)
		if !ok {
			continue
		}
		dup := false
		for _, s := range seen {
			dup = dup || os.SameFile(s, fi)
		}
		if dup {
			continue
		}
		seen = append(seen, fi)
		out = append(out, p)
	}
	return out
}

// checkRoot is the real path of l when it may be a root: absolute, of no control
// character, its real path a folder of the user's that neither the group nor others may
// write.
func checkRoot(l string) (string, fs.FileInfo, bool) {
	if !filepath.IsAbs(l) || strings.ContainsFunc(l, func(r rune) bool { return r < 0x20 || r == 0x7f }) {
		return "", nil, false
	}
	p, err := filepath.EvalSymlinks(l)
	if err != nil {
		return "", nil, false
	}
	fi, err := os.Lstat(p)
	if err != nil || !fi.IsDir() || fi.Mode()&fs.ModeSymlink != 0 || !safefile.OwnedByMe(fi) ||
		(checkPerms && fi.Mode().Perm()&0o022 != 0) {
		return "", nil, false
	}
	return p, fi, true
}
