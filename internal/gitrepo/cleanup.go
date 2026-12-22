package gitrepo

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/safefile"
)

// Removing the worktree and the branch of a merged change (#258,
// openspec/changes/archive/2026-12-23-pr-followup design-merge.md 3.2・3.4). An agent may have written
// anything in the repository and the worktree, and there may be work of the user's in it,
// so anything not certain keeps it:
//
//   - The place is a linked worktree of this repository (checkWorktree: no link, the
//     user's, its .git and git's record naming each other), and it is looked at again right
//     before git removes it.
//   - git runs with no hook (core.hooksPath is an empty folder of yugao's), with ffFixed,
//     and not at all when the repository's own settings name a command. The gits that look
//     at the files run on a git directory of yugao's, with the settings that were checked
//     (shadow.go, ADR 0118): what is written to the repository's after that is not read.
//   - The removal is git worktree remove --force, once: without it git would run git status
//     itself, with the repository's settings as they are by then. Given once, it still
//     refuses a locked worktree. The changes and untracked files git would have looked for
//     are looked for by yugao right before (look), whatever the settings say.
//   - A branch goes by update-ref -d with the commit it was checked at.
//
// What is left: a file written between that last look and git's removal goes with the
// worktree (docs/github.md).

// removeFixed are the settings given besides ffFixed to the gits that look at a worktree:
// the user's own must not hide a change or an untracked file. The repository's credential
// helpers need not be emptied: they are not among the settings those gits have (shadow.go).
var removeFixed = []string{"-c", "status.showUntrackedFiles=all", "-c", "core.ignoreStat=false", "-c", "diff.ignoreSubmodules=none"}

// removeTimeout bounds git worktree remove, which deletes every file (review.CleanupLease
// is longer: no other process takes the step meanwhile).
const removeTimeout = 90 * time.Second

// removablePlace is the git directory of path when path is a linked worktree of this
// repository.
func (r *Repo) removablePlace(path string) (string, bool) {
	wt, err := r.checkWorktree(path)
	if err != nil || wt.Main {
		return "", false
	}
	return wt.GitDir, true
}

// CheckRemovable looks at worktree path before it is removed (3.2; the screen asks it when
// it opens, and RemoveWorktree right before removing). branch is the branch it must be on
// and head the commit merged, which has its commits ("": they stay on the branch, and are
// not looked at: @f's worktree). keep are branches a worktree on which is never removed
// (the base). The first that does not pass is the Reason; the ignored files are counted
// when the rest passed, and are the caller's to judge.
func (r *Repo) CheckRemovable(ctx context.Context, path, branch, head string, keep ...string) (review.WorktreeCheck, error) {
	f, done, err := r.newFFRun()
	if err != nil {
		return review.WorktreeCheck{}, err
	}
	defer done()
	c, _, err := r.checkRemovable(ctx, f, path, branch, head, keep)
	return c, err
}

// checkRemovable is CheckRemovable, with the settings it checked and looked with when the
// worktree passed.
func (r *Repo) checkRemovable(ctx context.Context, f *ffRun, path, branch, head string, keep []string) (review.WorktreeCheck, *settings, error) {
	kept := func(why review.CleanupReason) (review.WorktreeCheck, *settings, error) {
		return review.WorktreeCheck{Reason: why}, nil, nil
	}
	if !validRef(branch) || head != "" && !validOID(head) {
		return review.WorktreeCheck{}, nil, fmt.Errorf("%w: the worktree to remove", ErrInvalid)
	}
	g, ok := r.removablePlace(path)
	if !ok || slices.Contains(keep, branch) {
		return kept(review.KeptOutside)
	}
	s, err := r.readSettings(ctx, g, path)
	if err != nil {
		return review.WorktreeCheck{}, nil, err
	} else if s.repoStop() != "" {
		return kept(review.KeptSettings)
	}
	if _, err := os.Lstat(filepath.Join(g, "locked")); !errors.Is(err, os.ErrNotExist) {
		return kept(review.KeptLocked)
	}
	ref, err := f.local(ctx, g, "symbolic-ref", "-q", "HEAD")
	if err != nil || strings.TrimSpace(ref) != "refs/heads/"+branch {
		return kept(review.KeptUnpushed) // detached, or on another branch
	}
	oid, err := f.local(ctx, g, "rev-parse", "--verify", "-q", "--end-of-options", "HEAD^{commit}")
	oid = strings.TrimSpace(oid)
	if err != nil || !validOID(oid) {
		return kept(review.KeptUnpushed)
	}
	if head != "" {
		if _, err := f.local(ctx, r.common, "merge-base", "--is-ancestor", "--end-of-options", oid, head); err != nil {
			var ge *gitErr
			if errors.As(err, &ge) && (ge.exit == 1 || ge.exit == 128) {
				return kept(review.KeptUnpushed)
			}
			return review.WorktreeCheck{}, nil, err
		}
	}
	// A repository in the worktree's git directory's modules, or a gitlink in its index
	// (look): git worktree remove refuses these too, without --force.
	if _, err := os.Lstat(filepath.Join(g, "modules")); !errors.Is(err, os.ErrNotExist) {
		return kept(review.KeptLocked)
	}
	out := review.WorktreeCheck{OID: oid}
	for _, name := range inProgress {
		if _, err := os.Lstat(filepath.Join(g, name)); !errors.Is(err, os.ErrNotExist) {
			out.Reason = review.KeptDirty
			return out, nil, nil
		}
	}
	// The whole tree is walked here, before the state of the files is read: as long as it
	// takes, what follows it is as fresh.
	if name, err := closedFolder(ctx, path); err != nil {
		return review.WorktreeCheck{}, nil, err
	} else if name != "" {
		out.Reason, out.NoAccess, out.Count, out.Names = review.KeptDirty, true, 1, []string{name}
		return out, nil, nil
	}
	// The place once more, right before git opens it.
	if again, ok := r.removablePlace(path); !ok || again != g {
		return kept(review.KeptOutside)
	}
	if out, err = f.look(ctx, s, path, oid); err != nil {
		return review.WorktreeCheck{}, nil, err
	}
	return out, s, nil
}

// look is what is in worktree path, at commit oid, that its removal would lose: a change,
// an untracked file or a file git was told not to look at (KeptDirty), a submodule
// (KeptLocked), and the ignored files, which are the caller's to judge. The index is read
// anew each time, and git runs with the settings s, which were checked.
func (f *ffRun) look(ctx context.Context, s *settings, path, oid string) (review.WorktreeCheck, error) {
	g, err := f.tree(s, oid)
	if err != nil {
		return review.WorktreeCheck{}, err
	}
	out := review.WorktreeCheck{OID: oid}
	hidden, links, err := f.indexMarks(ctx, g, path)
	if err != nil {
		return review.WorktreeCheck{}, err
	}
	if links {
		return review.WorktreeCheck{Reason: review.KeptLocked}, nil
	}
	// No submodule is in the index git reads here: git status runs no git in one.
	st, err := f.git(ctx, ffLocalTimeout, g, path, true, nil, append(slices.Clone(removeFixed),
		"status", "--porcelain", "-z", "--no-renames", "--untracked-files=all", "--ignore-submodules=none")...)
	if err != nil {
		return review.WorktreeCheck{}, err
	}
	names := hidden
	for _, rec := range strings.Split(st, "\x00") {
		if len(rec) > 3 {
			names = append(names, rec[3:])
		}
	}
	if len(names) > 0 {
		out.Reason, out.Count = review.KeptDirty, len(names)
		out.Names = names[:min(len(names), review.MaxCleanupNames)]
		return out, nil
	}
	if out.Ignored, err = f.ignoredFiles(ctx, g, path); err != nil {
		return review.WorktreeCheck{}, err
	}
	return out, nil
}

// closedFolder is the first folder in work tree w (its name in w) that is another user's or
// that the user cannot read or take files out of; "" when none. git passes over what it
// cannot read with a warning (git status is clean), and its removal stops there with the
// rest gone.
func closedFolder(ctx context.Context, w string) (string, error) {
	name := ""
	err := filepath.WalkDir(w, func(p string, d os.DirEntry, err error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err == nil && !d.IsDir() {
			return nil
		}
		if err == nil {
			var fi os.FileInfo
			if fi, err = d.Info(); err == nil && safefile.OwnedByMe(fi) && fi.Mode().Perm()&0o700 == 0o700 {
				return nil
			}
		}
		if errors.Is(err, os.ErrNotExist) && p != w {
			return nil // gone meanwhile
		}
		rel, rerr := filepath.Rel(w, p)
		if rerr != nil {
			return rerr
		}
		name = rel
		return filepath.SkipAll
	})
	return name, err
}

// halfRemoved reports whether git worktree remove, which failed, had begun: the worktree at
// path, clean before as was says, or git's record of it (s.gitDir) is not whole.
func (f *ffRun) halfRemoved(ctx context.Context, s *settings, path string, was review.WorktreeCheck) bool {
	for _, p := range []string{s.gitDir, filepath.Join(path, ".git")} {
		if _, err := os.Lstat(p); err != nil {
			return true
		}
	}
	g, err := f.tree(s, was.OID)
	if err != nil {
		return true
	}
	out, err := f.git(ctx, ffLocalTimeout, g, path, true, nil, append(slices.Clone(removeFixed), "ls-files", "--deleted", "-z")...)
	if err != nil || out != "" {
		return true
	}
	now, err := f.ignoredFiles(ctx, g, path)
	return err != nil || now.Count < was.Ignored.Count
}

// indexMarks reads the index of work tree w: the files git was told not to look at
// (assume-unchanged, or skip-worktree and there all the same), whose changes git status
// does not show, and whether there is a submodule (a gitlink).
func (f *ffRun) indexMarks(ctx context.Context, g, w string) (hidden []string, links bool, err error) {
	out, err := f.big(ctx, g, w, append(slices.Clone(removeFixed), "ls-files", "-v", "-s", "-z")...)
	if err != nil {
		return nil, false, err
	}
	for _, rec := range strings.Split(out, "\x00") {
		meta, name, ok := strings.Cut(rec, "\t")
		if !ok || len(meta) < 8 {
			continue
		}
		tag, mode, _ := strings.Cut(meta, " ")
		if strings.HasPrefix(mode, "160000 ") {
			return nil, true, nil
		}
		switch {
		case tag >= "a" && tag <= "z":
			hidden = append(hidden, name)
		case tag == "S":
			if _, err := os.Lstat(filepath.Join(w, name)); !errors.Is(err, os.ErrNotExist) {
				hidden = append(hidden, name)
			}
		}
	}
	return hidden, false, nil
}

// maxIndexList is the most bytes read of the list of a work tree's index.
const maxIndexList = 64 << 20

// big is f.git on a work tree with maxIndexList bytes of output.
func (f *ffRun) big(ctx context.Context, g, w string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, ffLocalTimeout)
	defer cancel()
	c, err := f.cmd(ctx, g, w, true, args...)
	if err != nil {
		return "", &gitErr{exit: -1, msg: clipMsg(oneLine(err.Error()))}
	}
	out, errOut := &capped{max: maxIndexList}, &capped{max: maxNetStderr}
	c.Stdout, c.Stderr = out, errOut
	if err := c.Run(); err != nil || out.over {
		return "", &gitErr{exit: exitCode(err), msg: clipMsg("git " + subcommand(args) + ": " + oneLine(errOut.buf.String()))}
	}
	return out.buf.String(), nil
}

// ignoredFiles are the ignored files of work tree w: every one by its name (git does not
// list what is in a repository of its own: TooMany then, as with more than can be
// approved).
func (f *ffRun) ignoredFiles(ctx context.Context, g, w string) (review.IgnoredFiles, error) {
	var out review.IgnoredFiles
	s, err := f.git(ctx, ffLocalTimeout, g, w, true, nil, append(slices.Clone(removeFixed),
		"ls-files", "--others", "--ignored", "--exclude-standard", "-z")...)
	if err != nil {
		var ge *gitErr
		if errors.As(err, &ge) && strings.Contains(ge.msg, "more than") {
			out.Count, out.TooMany = review.MaxCleanupIgnored+1, true
			return out, nil
		}
		return out, err
	}
	var names []string
	for _, n := range strings.Split(s, "\x00") {
		if n == "" {
			continue
		}
		names = append(names, n)
		if strings.HasSuffix(n, "/") {
			out.TooMany = true
		}
	}
	if len(names) == 0 {
		return out, nil
	}
	slices.Sort(names)
	out.Count = len(names)
	out.TooMany = out.TooMany || out.Count > review.MaxCleanupIgnored
	out.Names = names[:min(len(names), review.MaxCleanupNames)]
	sum := sha256.Sum256([]byte(strings.Join(names, "\x00")))
	out.Digest = hex.EncodeToString(sum[:])
	return out, nil
}

// WorktreeGone reports whether nothing is at path any more. A place that cannot be looked
// at is not gone.
func (r *Repo) WorktreeGone(path string) bool {
	_, err := os.Lstat(path)
	return errors.Is(err, os.ErrNotExist)
}

// RemoveWorktree looks at the worktree again as CheckRemovable, and once more at its files
// right before removing it with git worktree remove --force, only when everything passes
// and its ignored files are none, or as many and of the names approved. --force keeps git
// from running git status there with the repository's settings, and is given once: a locked
// worktree is refused. A Reason is why it stays (nothing was
// removed); on an error, what git left is as it is. A path not there any more is done.
func (r *Repo) RemoveWorktree(ctx context.Context, a review.RemoveAsk) (review.WorktreeCheck, error) {
	if !validRef(a.Branch) || !filepath.IsAbs(a.Path) || filepath.Clean(a.Path) != a.Path {
		return review.WorktreeCheck{}, fmt.Errorf("%w: the worktree to remove", ErrInvalid)
	}
	if _, err := os.Lstat(a.Path); errors.Is(err, os.ErrNotExist) {
		return review.WorktreeCheck{}, nil
	}
	f, done, err := r.newFFRun()
	if err != nil {
		return review.WorktreeCheck{}, err
	}
	defer done()
	c, s, err := r.checkRemovable(ctx, f, a.Path, a.Branch, a.Head, a.Keep)
	if err != nil || c.Reason != "" {
		return c, err
	}
	asApproved := func(c *review.WorktreeCheck) bool {
		if c.Ignored.Count > 0 && (c.Ignored.TooMany || c.Ignored.Count != a.IgnoredCount || c.Ignored.Digest != a.IgnoredDigest) {
			c.Reason = review.KeptIgnored
		}
		return c.Reason == ""
	}
	if !asApproved(&c) {
		return c, nil
	}
	if r.beforeRemove != nil {
		r.beforeRemove()
	}
	if again, ok := r.removablePlace(a.Path); !ok || again != s.gitDir {
		return review.WorktreeCheck{Reason: review.KeptOutside}, nil
	}
	// The files as they are now: git removes them without looking (--force).
	now, err := f.look(ctx, s, a.Path, c.OID)
	if err != nil {
		return c, err
	}
	if !asApproved(&now) {
		return now, nil
	}
	// The place as the last thing before git removes it.
	if again, ok := r.removablePlace(a.Path); !ok || again != s.gitDir {
		return review.WorktreeCheck{Reason: review.KeptOutside}, nil
	}
	if err := ctx.Err(); err != nil {
		return c, err
	}
	// Not stopped once begun: git killed in the middle leaves half a worktree.
	ctx = context.WithoutCancel(ctx)
	if _, err := f.git(ctx, removeTimeout, r.common, "", true, nil, "worktree", "remove", "--force", "--", a.Path); err != nil {
		if again, ok := r.removablePlace(a.Path); (!ok || again == s.gitDir) && f.halfRemoved(ctx, s, a.Path, c) {
			c.Half = true
			return c, err
		}
		// git refused (locked meanwhile, most likely): said so when the check finds it now.
		if now, _, cerr := r.checkRemovable(ctx, f, a.Path, a.Branch, a.Head, a.Keep); cerr == nil && now.Reason != "" {
			return now, nil
		}
		return c, err
	}
	if _, err := os.Lstat(a.Path); !errors.Is(err, os.ErrNotExist) {
		return c, errors.New("git worktree remove left the folder")
	}
	return c, nil
}

// BranchMerged is the commit of local branch when head has every commit of it ("" with ok
// true: there is no such branch); ok is false when it has one head has not.
func (r *Repo) BranchMerged(ctx context.Context, branch, head string) (oid string, ok bool, err error) {
	if !validRef(branch) || !validOID(head) {
		return "", false, fmt.Errorf("%w: the branch to remove", ErrInvalid)
	}
	f, done, err := r.newFFRun()
	if err != nil {
		return "", false, err
	}
	defer done()
	// show-ref tells a branch not there (exit 1) from one that cannot be read.
	out, err := f.local(ctx, r.common, "for-each-ref", "--format=%(objectname) %(refname)", "refs/heads/"+branch)
	if err != nil {
		return "", false, err
	}
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		if o, name, _ := strings.Cut(line, " "); name == "refs/heads/"+branch {
			oid = o
		}
	}
	if oid == "" {
		return "", true, nil
	}
	if _, err := f.local(ctx, r.common, "merge-base", "--is-ancestor", "--end-of-options", oid, head); err != nil {
		var ge *gitErr
		if errors.As(err, &ge) && (ge.exit == 1 || ge.exit == 128) {
			return oid, false, nil
		}
		return "", false, err
	}
	return oid, true, nil
}

// DeleteBranchIf removes local branch while it is at oid and no worktree has it checked out
// or is rebasing or bisecting it, by a conditional update-ref: a branch that moved stays
// (KeptMoved), as does one in use (KeptBusy) and the one the repository's own HEAD names
// (KeptBaseBranch). One not there any more is done.
func (r *Repo) DeleteBranchIf(ctx context.Context, branch, oid string) (review.CleanupReason, error) {
	if !validRef(branch) || !validOID(oid) {
		return "", fmt.Errorf("%w: the branch to remove", ErrInvalid)
	}
	f, done, err := r.newFFRun()
	if err != nil {
		return "", err
	}
	defer done()
	// A hook of the settings (hook.<name>.command) is not stopped by core.hooksPath. One
	// written after this look is not among the settings updateRef's git has.
	if s, err := r.readSettings(ctx, r.common, ""); err != nil {
		return "", err
	} else if s.repoStop() != "" {
		return review.KeptSettings, nil
	}
	wt, err := r.BranchWorktree(ctx, branch)
	if err != nil || wt.CheckedOut {
		return review.KeptBusy, nil // in use, or a place not to be trusted
	}
	if ref, err := f.local(ctx, r.common, "symbolic-ref", "-q", "HEAD"); err == nil && strings.TrimSpace(ref) == "refs/heads/"+branch {
		return review.KeptBaseBranch, nil
	}
	if r.beforeRemove != nil {
		r.beforeRemove()
	}
	derr := f.updateRef(ctx, r.common, "--no-deref", "-d", "--", "refs/heads/"+branch, oid)
	if derr == nil {
		return "", nil
	}
	cur, err := r.BranchOID(ctx, branch)
	switch {
	case err != nil:
		if _, ok, merr := r.BranchMerged(ctx, branch, oid); merr == nil && ok {
			return "", nil // gone already
		}
		return "", derr
	case cur != oid:
		return review.KeptMoved, nil
	}
	return "", derr
}
