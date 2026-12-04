package gitrepo

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"unicode"
)

// WorktreeOf is the folder of the work tree that has branch checked out, to tell the
// user where to run git (openspec/changes/review-response design.md 5.2). It is read from
// `git worktree list --porcelain`, and a folder is given only when it points back at this
// repository: its .git is the common directory itself (the main work tree), or a file
// naming <common>/worktrees/<name> whose gitdir file names that .git again. A sandbox may
// write .git/worktrees/*/gitdir; a folder that does not point back is not shown.
func (r *Repo) WorktreeOf(ctx context.Context, branch string) (string, bool, error) {
	if err := r.CheckBranch(ctx, branch); err != nil {
		return "", false, err
	}
	out, err := r.git(ctx, "worktree", "list", "--porcelain")
	if err != nil {
		return "", false, err
	}
	want := "branch refs/heads/" + branch
	var path string
	for _, line := range strings.Split(out, "\n") {
		switch {
		case strings.HasPrefix(line, "worktree "):
			path = strings.TrimPrefix(line, "worktree ")
		case line == want && path != "":
			if r.pointsBack(path) {
				return path, true, nil
			}
			return "", false, nil
		case line == "":
			path = ""
		}
	}
	return "", false, nil
}

// pointsBack reports whether the work tree at path is this repository's (WorktreeOf).
func (r *Repo) pointsBack(path string) bool {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path || strings.IndexFunc(path, unicode.IsControl) >= 0 {
		return false
	}
	common, err := filepath.EvalSymlinks(r.common)
	if err != nil {
		return false
	}
	dotgit := filepath.Join(path, ".git")
	fi, err := os.Lstat(dotgit)
	if err != nil {
		return false
	}
	if fi.IsDir() {
		real, err := filepath.EvalSymlinks(dotgit)
		return err == nil && real == common
	}
	if !fi.Mode().IsRegular() || fi.Size() > 4096 {
		return false
	}
	b, err := os.ReadFile(dotgit)
	if err != nil {
		return false
	}
	gitdir, ok := strings.CutPrefix(strings.TrimSpace(string(b)), "gitdir: ")
	if !ok {
		return false
	}
	if !filepath.IsAbs(gitdir) {
		gitdir = filepath.Join(path, gitdir)
	}
	admin, err := filepath.EvalSymlinks(gitdir)
	if err != nil || filepath.Dir(admin) != filepath.Join(common, "worktrees") {
		return false
	}
	back, err := os.ReadFile(filepath.Join(admin, "gitdir"))
	if err != nil || len(back) > 4096 {
		return false
	}
	named := string(bytes.TrimSpace(back))
	if !filepath.IsAbs(named) {
		named = filepath.Join(admin, named)
	}
	realNamed, err1 := filepath.EvalSymlinks(named)
	realDotgit, err2 := filepath.EvalSymlinks(dotgit)
	return err1 == nil && err2 == nil && realNamed == realDotgit
}
