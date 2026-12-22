package gitrepo

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/safefile"
)

// What runs on push (design.md 7.5 の 3): with Docker Sandboxes the agent can write
// .git/config and .git/hooks, and the push runs on the host. The confirmation screen
// shows these, and their digest is in the approval's fingerprint.

// pushHooks are the hooks a push (and the upstream yugao sets after it) runs here.
var pushHooks = []string{"pre-push", "reference-transaction"}

// pushConfig matches the settings that run commands, or change where git sends, on push.
// remote.<name>.* is added for the push's remote. The settings of a remote named like a URL
// (with "/" or ":") are in too: git applies remote.<URL>.* to a push to that URL, and the
// push refuses them (checkRemoteAliases). hook.<name>.* are the hooks set in the
// configuration (newer git runs hook.<name>.command on its event, pre-push among them).
const pushConfig = `^(core\.(sshcommand|askpass|hookspath|gitproxy)|credential\..*|url\..*\.(pushinsteadof|insteadof)|http\..*|push\..*|gpg\..*|ssh\..*|protocol\..*|include\..*|includeif\..*|hook\..*|remote\..*[/:].*`

// maxHookBytes is how much of a hook is hashed; a longer one is refused.
const maxHookBytes = 16 << 20

// PushRuns is what runs, or changes where git sends, when yugao pushes from here to
// remote: the hooks and the git settings, with where they are set.
func (r *Repo) PushRuns(ctx context.Context, remote string) ([]outbox.PushRun, error) {
	if remote != "" && !validRef(remote) {
		return nil, fmt.Errorf("%w: the remote", ErrInvalid)
	}
	top, err := TopLevel(ctx, r.env, r.dir)
	if err != nil {
		return nil, err
	}
	repoDirs := []string{top, r.common}
	runs := []outbox.PushRun{}
	hooks, err := r.pushHooks(ctx, repoDirs)
	if err != nil {
		return nil, err
	}
	runs = append(runs, hooks...)
	pattern := pushConfig
	if remote != "" {
		// The remote's name is a subsection: git keeps its case and matches it as is
		// (remote.Origin.* is not remote.origin.*), so it is not lowered (#159). git
		// lowers only the pattern before its first dot and after its last, which leaves
		// the name alone.
		pattern += `|remote\.` + regexp.QuoteMeta(remote) + `\..*`
	}
	pattern += `)$`
	out, err := run(ctx, r.env, r.dir, maxOutput, "config", "--show-scope", "--show-origin", "-z", "--get-regexp", pattern)
	var ge *Error
	if errors.As(err, &ge) && ge.Exit == 1 {
		return runs, nil // no setting matched
	}
	if err != nil {
		return nil, err
	}
	cfg, err := parseConfigZ(string(out), top, repoDirs)
	if err != nil {
		return nil, err
	}
	return append(runs, cfg...), nil
}

// pushHooks are the hooks that would run, in the hooks folder git uses here
// (core.hooksPath included).
func (r *Repo) pushHooks(ctx context.Context, repoDirs []string) ([]outbox.PushRun, error) {
	out, err := run(ctx, r.env, r.dir, maxOutput, "rev-parse", "--path-format=absolute", "--git-path", "hooks")
	if err != nil {
		return nil, err
	}
	dir := strings.TrimRight(string(out), "\r\n")
	var runs []outbox.PushRun
	for _, name := range pushHooks {
		p := filepath.Join(dir, name)
		fi, err := os.Stat(p) // git runs a hook through a link too
		if err != nil || fi.IsDir() || fi.Mode().Perm()&0o111 == 0 {
			continue
		}
		if !fi.Mode().IsRegular() {
			// A FIFO would keep the reading waiting (in the approval's transaction), and
			// a device is no hook to show.
			return nil, i18n.Errorf(tHookNotRegular, p)
		}
		sum, n, err := hashFile(p)
		if err != nil {
			return nil, i18n.Errorf(tHookUnreadable, p, err)
		}
		shown := short(p, repoDirs[0])
		if t, err := filepath.EvalSymlinks(p); err == nil && t != p {
			shown += " → " + short(t, repoDirs[0])
		}
		runs = append(runs, outbox.PushRun{Kind: outbox.RunHook, Name: shown,
			Value: fmt.Sprintf("sha256:%s, %d バイト", sum, n), InRepo: inAny(p, repoDirs)})
	}
	return runs, nil
}

func hashFile(p string) (string, int64, error) {
	// Not waiting to open: the file may have become a FIFO since it was looked at.
	f, err := os.OpenFile(p, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	if fi, err := f.Stat(); err != nil {
		return "", 0, err
	} else if !fi.Mode().IsRegular() {
		return "", 0, i18n.Errorf(tNotRegular)
	}
	h := sha256.New()
	n, err := io.Copy(h, io.LimitReader(f, maxHookBytes+1))
	if err != nil {
		return "", 0, err
	}
	if n > maxHookBytes {
		return "", 0, i18n.Errorf(tLargerThan, maxHookBytes)
	}
	return hex.EncodeToString(h.Sum(nil)), n, nil
}

// parseConfigZ reads git config --show-scope --show-origin -z --get-regexp: for each
// setting, "scope NUL origin NUL key [LF value] NUL". The settings yugao itself gives on
// the command line (scope command) are left out.
func parseConfigZ(s, top string, repoDirs []string) ([]outbox.PushRun, error) {
	f := strings.Split(s, "\x00")
	if n := len(f); n > 0 && f[n-1] == "" {
		f = f[:n-1]
	}
	if len(f)%3 != 0 {
		return nil, i18n.Errorf(tConfigOutput)
	}
	var runs []outbox.PushRun
	for i := 0; i < len(f); i += 3 {
		scope, origin, kv := f[i], f[i+1], f[i+2]
		if scope == "command" {
			continue
		}
		key, value, _ := strings.Cut(kv, "\n")
		in := scope == "local" || scope == "worktree"
		if file, ok := strings.CutPrefix(origin, "file:"); ok {
			if !filepath.IsAbs(file) {
				file = filepath.Join(top, file)
			}
			in = in || inAny(file, repoDirs)
			origin = short(file, top)
		}
		runs = append(runs, outbox.PushRun{Kind: outbox.RunConfig, Name: key, Value: value, Scope: scope, Origin: origin, InRepo: in})
	}
	return runs, nil
}

// short is p relative to the work tree's top when it is inside it (.git/hooks/pre-push),
// else p.
func short(p, top string) string {
	for _, t := range []string{top, realPathOf(top)} {
		for _, pp := range []string{p, realPathOf(p)} {
			if rel, err := filepath.Rel(t, pp); err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel) {
				return rel
			}
		}
	}
	return p
}

func realPathOf(p string) string {
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	return p
}

// inAny reports whether p is in one of dirs (their real paths too), by name or as a file: a
// name of other case, where the file system has one file for both, is the same.
func inAny(p string, dirs []string) bool {
	ps := []string{p}
	if r, err := filepath.EvalSymlinks(p); err == nil {
		ps = append(ps, r)
	}
	if r, err := filepath.EvalSymlinks(filepath.Dir(p)); err == nil {
		ps = append(ps, filepath.Join(r, filepath.Base(p)))
	}
	for _, d := range dirs {
		if fi, err := os.Stat(d); err == nil && safefile.Under(p, fi) {
			return true
		}
		ds := []string{d}
		if r, err := filepath.EvalSymlinks(d); err == nil {
			ds = append(ds, r)
		}
		for _, dd := range ds {
			for _, pp := range ps {
				if rel, err := filepath.Rel(dd, pp); err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
					return true
				}
			}
		}
	}
	return false
}
