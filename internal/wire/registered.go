package wire

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/amasok/yugao/internal/gitrepo"
	"github.com/amasok/yugao/internal/workspace"
	"github.com/amasok/yugao/internal/xdg"
)

// registeredRepo is the GitHub owner/name the user registered, in the cross-repo view's
// folders.toml (the host's settings, which a sandbox cannot write), for the repository
// whose common directory is common (#50). The MCP server starts other people's pull
// requests of that repository only: the store's repo_meta and .git/config can be written
// from a sandbox. It is read again at every start, so a registration made or taken away
// while the server runs counts at once.
type registeredRepo struct {
	common string // the repository's common directory (its real path)
	top    string // the work tree the server runs in (git's toplevel)
}

// RegisteredRepo is "" when the repository is not one registered with an owner/name:
// the work tree is not the registered repository's own (or a linked worktree of it), its
// common directory is not <folder>/<name>/.git, the folder has no registration (or one
// that may not be used), the name is not in it, or <folder>/<name> is not what the
// cross-repo view would go into (a link, another user's, a .git that is a file or has
// commondir).
func (r registeredRepo) RegisteredRepo(ctx context.Context) (string, error) {
	_, repo, ok := r.registration(ctx)
	if !ok || repo.GitHub == "" || !workspace.ValidGitHub(repo.GitHub) {
		return "", nil
	}
	return repo.GitHub, nil
}

// registration is the folder and the entry under which the repository is registered,
// whatever its owner/name (none too: openspec/changes/cross-planned design.md 5 章), with
// the checks RegisteredRepo makes: the work tree is the repository's own (or a linked
// worktree of it), its common directory is <folder>/<name>/.git, the folder's
// registration may be used and has name, and <folder>/<name> is what the cross-repo view
// would go into. false when any fails.
func (r registeredRepo) registration(ctx context.Context) (*workspace.Folder, workspace.Repo, bool) {
	if filepath.Base(r.common) != ".git" || !r.ownTree(ctx) {
		return nil, workspace.Repo{}, false
	}
	dir := filepath.Dir(r.common)
	name := filepath.Base(dir)
	if !workspace.ValidName(name) {
		return nil, workspace.Repo{}, false
	}
	f, err := workspace.New(xdg.ConfigDir(), filepath.Dir(dir))
	if err != nil {
		return nil, workspace.Repo{}, false
	}
	reg, err := f.Load()
	if err != nil || reg.Refused != "" {
		return nil, workspace.Repo{}, false
	}
	for _, repo := range reg.Repos {
		if repo.Name != name {
			continue
		}
		if err := f.CheckRepo(name); err != nil {
			return nil, workspace.Repo{}, false
		}
		return f, repo, true
	}
	return nil, workspace.Repo{}, false
}

// ownTree reports whether the work tree the server runs in is the repository's whose
// common directory is common (checkOwnTree). A .git a sandbox made a link or a gitfile to
// another repository's .git is not: that repository's registration is not this work
// tree's.
func (r registeredRepo) ownTree(ctx context.Context) bool {
	return checkOwnTree(ctx, r.top, r.top, r.common) == nil
}

// ErrForeignGitDir is a work tree whose .git is not the repository's git found from it
// (#54): its store, another repository's records, is not opened.
var ErrForeignGitDir = errors.New("この作業ツリーの .git が、git の見つけたリポジトリのものと確かめられないため、レビューの記録 (store) を開きません。" +
	".git がシンボリックリンク・ほかのリポジトリを指す gitfile・git の記録が指し返さない worktree のときは開けません。" +
	"リポジトリの作業ツリーか、git worktree add で作った worktree か、submodule で動かしてください")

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
func checkOwnTree(ctx context.Context, dir, top, common string) error {
	if !ownTreeOf(ctx, dir, top, common) {
		return ErrForeignGitDir
	}
	return nil
}

func ownTreeOf(ctx context.Context, dir, top, common string) bool {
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
		wt, err := gitrepo.WorkTreeSetting(ctx, gitdir)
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
