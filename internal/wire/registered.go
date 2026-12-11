package wire

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/gitrepo"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/workspace"
)

// registeredRepo is the GitHub owner/name the user registered, in the host's
// registration (repos.toml, or folders.toml while repos.toml does not exist; neither can
// be written by a sandbox), for the repository whose common directory is common (#50).
// The MCP server starts other people's pull requests of that repository only: the store's
// repo_meta and .git/config can be written from a sandbox. It is read again at every
// start, so a registration made or taken away while the server runs counts at once.
type registeredRepo struct {
	common string // the repository's common directory (its real path)
	top    string // the work tree the server runs in (git's toplevel)
	// reg is the global registration (repos.toml) read at every use.
	reg *workspace.Registry
	// env is what git runs with (checkOwnTree).
	env env.Env
}

// RegisteredRepo is "" when the repository is not one registered with an owner/name:
// the work tree is not the registered repository's own (or a linked worktree of it), its
// common directory does not match any single registered path's common directory (by
// os.SameFile, after workspace.FindRepo), two entries share that common directory, or the
// matched entry has no valid GitHub owner/name.
func (r registeredRepo) RegisteredRepo(ctx context.Context) (string, error) {
	_, entry, ok := r.registration(ctx)
	if !ok || entry.GitHub == "" || !workspace.ValidRepoGitHub(entry.GitHub) {
		return "", nil
	}
	return entry.GitHub, nil
}

// registration returns the loaded entries and the single entry whose path's common
// directory (checked with workspace.FindRepo, supporting normal and bare forms) is the
// same file (os.SameFile) as r.common, after checking r.ownTree. It returns false when
// r.ownTree fails, the registration is refused, no entry matches, or two entries share the
// same common directory. It never runs ghq or reads GHQ_ROOT / PATH.
func (r registeredRepo) registration(ctx context.Context) (workspace.Entries, workspace.Entry, bool) {
	if r.common == "" || r.reg == nil || !r.ownTree(ctx) {
		return workspace.Entries{}, workspace.Entry{}, false
	}
	cfi, err := os.Stat(r.common)
	if err != nil {
		return workspace.Entries{}, workspace.Entry{}, false
	}
	es, err := r.reg.Load()
	if err != nil || es.Refused != "" {
		return workspace.Entries{}, workspace.Entry{}, false
	}
	var matched workspace.Entry
	hits := 0
	for _, e := range es.Repos {
		if e.Path == "" {
			continue
		}
		f, ferr := workspace.FindRepo(e.Path)
		if ferr != nil {
			continue
		}
		ffi, serr := os.Stat(f.Common)
		if serr != nil {
			continue
		}
		if os.SameFile(cfi, ffi) {
			if e.Duplicate {
				return workspace.Entries{}, workspace.Entry{}, false
			}
			matched = e
			hits++
			if hits > 1 {
				return workspace.Entries{}, workspace.Entry{}, false
			}
		}
	}
	if hits != 1 || matched.Duplicate {
		return workspace.Entries{}, workspace.Entry{}, false
	}
	return es, matched, true
}

// ownTree reports whether the work tree the server runs in is the repository's whose
// common directory is common (checkOwnTree). A .git a sandbox made a link or a gitfile to
// another repository's .git is not: that repository's registration is not this work
// tree's.
func (r registeredRepo) ownTree(ctx context.Context) bool {
	return checkOwnTree(ctx, r.env, r.top, r.top, r.common) == nil
}

// ErrForeignGitDir is a work tree whose .git is not the repository's git found from it
// (#54): its store, another repository's records, is not opened.
var ErrForeignGitDir = i18n.Errorf(tForeignGitDir)

// checkOwnTree is nil when dir, in the work tree top (git's toplevel) of the repository
// whose common directory is common, is in that repository's own work tree (#50, #54):
//   - dir is top or under it (core.worktree may name a work tree elsewhere);
//   - top's .git is common itself, a folder (not a link, not one with commondir naming
//     another repository's), or
//   - a gitfile of a linked worktree of common, whose record
//     (<common>/worktrees/<n>/gitdir) names that .git back, or
//   - a submodule's gitfile naming common itself, whose config's core.worktree names top.
//
// Anything else is ErrForeignGitDir: a sandbox can write
// the work tree and its .git, and must not make yugao open another repository's store.
// The files are compared as files (os.SameFile), not by their paths' spelling.
// git (asked for a submodule's core.worktree) runs with e.
func checkOwnTree(ctx context.Context, e env.Env, dir, top, common string) error {
	if !ownTreeOf(ctx, e, dir, top, common) {
		return ErrForeignGitDir
	}
	return nil
}

func ownTreeOf(ctx context.Context, e env.Env, dir, top, common string) bool {
	top, err := filepath.EvalSymlinks(top)
	if err != nil {
		return false
	}
	if !under(dir, top) {
		return false
	}
	cfi, err := os.Stat(common)
	if err != nil {
		return false
	}
	dotgit := filepath.Join(top, ".git")
	fi, err := os.Lstat(dotgit)
	if err != nil {
		return false
	}
	switch {
	case fi.IsDir():
		return os.SameFile(fi, cfi)
	case !fi.Mode().IsRegular():
		return false
	}
	b, err := readSmall(dotgit)
	if err != nil {
		return false
	}
	p, ok := strings.CutPrefix(strings.TrimSpace(string(b)), "gitdir: ")
	if !ok || p == "" {
		return false
	}
	if !filepath.IsAbs(p) {
		p = filepath.Join(top, p)
	}
	gitdir, err := filepath.EvalSymlinks(p)
	if err != nil {
		return false
	}
	if gfi, err := os.Stat(gitdir); err == nil && os.SameFile(gfi, cfi) {
		// A submodule: its git directory is the common directory, and its own config
		// names this work tree (core.worktree), which a sandbox in another work tree
		// cannot write. Another repository's .git names no work tree, or its own.
		wt, err := gitrepo.WorkTreeSetting(ctx, e, gitdir)
		if err != nil || wt == "" {
			return false
		}
		wfi, err := os.Stat(wt)
		tfi, terr := os.Stat(top)
		return err == nil && terr == nil && os.SameFile(wfi, tfi)
	}
	if filepath.Base(filepath.Dir(gitdir)) != "worktrees" {
		return false
	}
	wfi, err := os.Stat(filepath.Dir(filepath.Dir(gitdir)))
	if err != nil || !os.SameFile(wfi, cfi) {
		return false
	}
	back, err := readSmall(filepath.Join(gitdir, "gitdir"))
	if err != nil {
		return false
	}
	// git 2.48's worktree.useRelativePaths writes the record relative to its folder.
	bp := strings.TrimSpace(string(back))
	if !filepath.IsAbs(bp) {
		bp = filepath.Join(gitdir, bp)
	}
	// Compared as paths, not only as files: a hard link to another worktree's gitfile
	// is the same file, but not that worktree's .git.
	named, err := filepath.EvalSymlinks(bp)
	if err != nil || named != dotgit {
		return false
	}
	nfi, err := os.Lstat(named)
	return err == nil && os.SameFile(nfi, fi)
}

// under reports whether dir is top or a folder under it, as files: dir and its parents
// are compared with top until the root.
func under(dir, top string) bool {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return false
	}
	d, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return false
	}
	tfi, err := os.Stat(top)
	if err != nil {
		return false
	}
	for {
		if fi, err := os.Stat(d); err == nil && os.SameFile(fi, tfi) {
			return true
		}
		parent := filepath.Dir(d)
		if parent == d {
			return false
		}
		d = parent
	}
}

// readSmall reads a small regular file (a gitfile, a worktree's gitdir), not following a
// link at its last element, at most 4 KiB.
func readSmall(path string) ([]byte, error) {
	fi, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !fi.Mode().IsRegular() {
		return nil, os.ErrInvalid
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, 4<<10+1))
	if err != nil {
		return nil, err
	}
	if len(b) > 4<<10 || bytes.IndexByte(b, 0) >= 0 {
		return nil, os.ErrInvalid
	}
	return b, nil
}
