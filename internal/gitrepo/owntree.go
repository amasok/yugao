package gitrepo

import (
	"context"
	"os"
	"path/filepath"
	"strings"

	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/repopath"
	"github.com/amasok/yugao/internal/safefile"
)

// OwnTree reports whether dir, in the work tree top (git's toplevel) of the repository
// whose common directory is common, is in that repository's own work tree (#50, #54):
//   - dir is top or under it (core.worktree may name a work tree elsewhere);
//   - top's .git is common itself, a folder (not a link, not one with commondir naming
//     another repository's), or
//   - a gitfile of a linked worktree of common, whose record
//     (<common>/worktrees/<n>/gitdir) names that .git back, or
//   - a submodule's gitfile naming common itself, whose config's core.worktree names top.
//
// Anything else is false: a sandbox can write the work tree and its .git, and must not
// make yugao open another repository's store. The files are compared as files
// (os.SameFile), not by their paths' spelling. git (asked for a submodule's
// core.worktree) runs with e.
//
// top's links were resolved when it was made (repopath.ResolveTop), and are not resolved
// again: a folder on its way made a link since then makes the .git's path (dotgit below)
// differ from the one a gitfile's record names, and Stat and Lstat compare the files.
func OwnTree(ctx context.Context, e env.Env, dir string, wt repopath.Top, cd repopath.Common) bool {
	top, common := wt.String(), cd.String()
	if top == "" || common == "" {
		return false
	}
	// dir is top or a folder under it, as files (its real path walked up to the root).
	if tfi, err := os.Stat(top); err != nil || !safefile.Under(dir, tfi) {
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
		wt, err := WorkTreeSetting(ctx, e, gitdir)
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

// smallPolicy is how a gitfile and a worktree's gitdir are read: the user's regular file
// (not a link, nor a FIFO or a link put in its place before the open), at most 4 KiB,
// without NUL. Every refusal is os.ErrInvalid.
var smallPolicy = safefile.Policy{
	Max:   4 << 10,
	Owner: safefile.OwnedByMe,
	NoNUL: true,
	Errors: safefile.Errors{
		Link: os.ErrInvalid, NotRegular: os.ErrInvalid, Swapped: os.ErrInvalid, NotMine: os.ErrInvalid,
		Writable: os.ErrInvalid, TooLarge: os.ErrInvalid, NUL: os.ErrInvalid,
	},
}

// readSmall reads a small regular file (a gitfile, a worktree's gitdir) as smallPolicy
// says.
func readSmall(path string) ([]byte, error) {
	b, _, err := safefile.Read(path, smallPolicy)
	return b, err
}
