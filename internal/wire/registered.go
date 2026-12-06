package wire

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"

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
func (r registeredRepo) RegisteredRepo(context.Context) (string, error) {
	if filepath.Base(r.common) != ".git" || !r.ownTree() {
		return "", nil
	}
	dir := filepath.Dir(r.common)
	name := filepath.Base(dir)
	if !workspace.ValidName(name) {
		return "", nil
	}
	f, err := workspace.New(xdg.ConfigDir(), filepath.Dir(dir))
	if err != nil {
		return "", nil
	}
	reg, err := f.Load()
	if err != nil || reg.Refused != "" {
		return "", nil
	}
	for _, repo := range reg.Repos {
		if repo.Name != name {
			continue
		}
		if repo.GitHub == "" || !workspace.ValidGitHub(repo.GitHub) {
			return "", nil
		}
		if err := f.CheckRepo(name); err != nil {
			return "", nil
		}
		return repo.GitHub, nil
	}
	return "", nil
}

// ownTree reports whether the work tree the server runs in is the repository's whose
// common directory is common: its .git is common itself (a folder, not a link), or a
// gitfile of a linked worktree of it whose record (<common>/worktrees/<n>/gitdir) names
// that .git back. A .git a sandbox made a link or a gitfile to another repository's .git
// is not: that repository's registration is not this work tree's.
func (r registeredRepo) ownTree() bool {
	top, err := filepath.EvalSymlinks(r.top)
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
		return dotgit == r.common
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
	if err != nil || filepath.Dir(gitdir) != filepath.Join(r.common, "worktrees") {
		return false
	}
	back, err := readSmall(filepath.Join(gitdir, "gitdir"))
	if err != nil {
		return false
	}
	named, err := filepath.EvalSymlinks(strings.TrimSpace(string(back)))
	return err == nil && named == dotgit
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
