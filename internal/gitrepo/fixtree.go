package gitrepo

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/amasok/yugao/internal/domain/review"
)

// A fix's worktree (@f, openspec/changes/archive/2026-12-17-tui-redesign design-agent.md 5 章, design.md 7.4).
// The agent writes in the worktree yugao makes, and may write its settings
// (config.worktree) and anything else it reaches, so:
//
//   - git runs in the worktree only to make it and to see whether it has changes not
//     committed, each time after the settings that would run a command (filters, lfs, the
//     hooks of the configuration; global and system included) are read again: with one of
//     them, git is not run. git runs with the settings that were checked, on a git
//     directory of yugao's (shadow.go, ADR 0118).
//   - No hook runs (core.hooksPath is an empty folder of yugao's) and ffFixed is given.
//   - The fix's commits are checked from the common directory's objects only: that they
//     come after the head asked on, how many and how large, the marks (⚠), and that each
//     object hashes to its id (CheckObjects).
//   - Thrown away, the folder is removed only when it is the worktree yugao made (not a
//     link, its .git naming <common>/worktrees/<its name> back), and the prune and the
//     branch's removal run on the common directory, never in the worktree.

const fixAddTimeout = 120 * time.Second

func slicesHas(xs []string, s string) bool {
	for _, x := range xs {
		if x == s {
			return true
		}
	}
	return false
}

// FixTop is the main work tree, under which the fixes' worktrees are made
// (<top>/.worktrees/): review.ErrFixBare for a bare repository, or a common directory not
// named .git.
func (r *Repo) FixTop() (string, error) {
	if r.bare || filepath.Base(r.common) != ".git" {
		return "", review.ErrFixBare
	}
	return filepath.Dir(r.common), nil
}

// FixIgnored reports whether .worktrees/ is ignored in the main work tree (git
// check-ignore; false when it cannot tell).
func (r *Repo) FixIgnored(ctx context.Context) bool {
	top, err := r.FixTop()
	if err != nil {
		return false
	}
	_, err = run(ctx, r.env, top, maxOutput, "check-ignore", "-q", "--no-index", "--", ".worktrees/"+review.FixDirPrefix+"x/")
	return err == nil
}

// checkFixPlace checks that path is a worktree of the repository yugao made: the place is
// as the fast-forward checks one (checkWorktree: absolute, no link, the user's, its .git
// and gitdir naming each other), not the main work tree, and its git directory is
// <common>/worktrees/<path's name>.
func (r *Repo) checkFixPlace(path string) (string, error) {
	wt, err := r.checkWorktree(path)
	if err != nil {
		return "", review.ErrFixPlaceTaken(path)
	}
	if wt.Main || wt.GitDir != filepath.Join(r.common, "worktrees", filepath.Base(path)) {
		return "", review.ErrFixPlaceTaken(path)
	}
	return wt.GitDir, nil
}

// forgetFix removes git's record of the fix's worktree path (<common>/worktrees/<its
// name>) when path is not there and the record is of path: only that one, never another
// worktree's (git worktree prune would forget every worktree whose folder is away, a
// disk unplugged say). The record is refused (review.ErrFixPlaceTaken) when it is of
// another place.
func (r *Repo) forgetFix(path string) error {
	adm := filepath.Join(r.common, "worktrees", filepath.Base(path))
	if _, err := os.Lstat(adm); errors.Is(err, os.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	if _, err := os.Lstat(path); err == nil {
		return nil // there: checkFixPlace looks at it
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if !plainDir(adm) {
		return review.ErrFixPlaceTaken(path)
	}
	b, err := readSmall(filepath.Join(adm, "gitdir"))
	if err != nil || strings.TrimSpace(string(b)) != filepath.Join(path, ".git") {
		return review.ErrFixPlaceTaken(path)
	}
	return os.RemoveAll(adm)
}

// fixPath checks that path is <top>/.worktrees/yugao-fix-…, <top>/.worktrees a plain
// folder of the user's when it is there.
func (r *Repo) fixPath(path string) error {
	top, err := r.FixTop()
	if err != nil {
		return err
	}
	dir := filepath.Join(top, ".worktrees")
	if filepath.Clean(path) != path || filepath.Dir(path) != dir || !strings.HasPrefix(filepath.Base(path), review.FixDirPrefix) {
		return fmt.Errorf("%w: the fix's place", ErrInvalid)
	}
	if real, err := filepath.EvalSymlinks(top); err != nil || real != top {
		return review.ErrFixPlaceTaken(path)
	}
	if fi, err := os.Lstat(dir); err == nil && !plainDir(dir) {
		_ = fi
		return review.ErrFixPlaceTaken(dir)
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// AddFixWorktree makes the worktree path on a new branch at oid (git worktree add -b),
// with no hook and none of the settings that run a command in a work tree anywhere in
// git's configuration (review.ErrFixSettings). known: the store records path as the
// fix's worktree; then a worktree yugao made there is used again (its branch as it is).
// Anything else at path is refused (review.ErrFixPlaceTaken). A branch already there at
// another commit is refused (review.ErrFixBranchMoved) unless again (asked again).
// branchMade reports whether the branch was made now (it was not there before): only such
// a branch may go with the worktree should the request not be written.
func (r *Repo) AddFixWorktree(ctx context.Context, path, branch, oid string, known, again bool) (branchMade bool, err error) {
	if !validOID(oid) || !validRef(branch) || !review.IsFixBranch(branch) {
		return false, fmt.Errorf("%w: the fix's worktree", ErrInvalid)
	}
	if err := r.fixPath(path); err != nil {
		return false, err
	}
	s, err := r.readSettings(ctx, r.common, "")
	if err != nil {
		return false, err
	} else if key := s.anyStop(); key != "" {
		return false, review.ErrFixSettings(key)
	}
	if _, err := os.Lstat(path); err == nil {
		if !known {
			return false, review.ErrFixPlaceTaken(path)
		}
		_, err := r.checkFixPlace(path)
		return false, err
	} else if !errors.Is(err, os.ErrNotExist) {
		return false, err
	}
	if ok, err := r.HasCommit(ctx, oid); err != nil {
		return false, err
	} else if !ok {
		return false, review.ErrFixNoHead(oid)
	}
	f, done, err := r.newFFRun()
	if err != nil {
		return false, err
	}
	defer done()
	// A stale record of the worktree once there would make git name the new one otherwise:
	// that one record only is forgotten.
	if err := r.forgetFix(path); err != nil {
		return false, err
	}
	if _, err := os.Lstat(filepath.Join(r.common, "worktrees", filepath.Base(path))); err == nil {
		return false, review.ErrFixPlaceTaken(path)
	}
	// git worktree add -b refuses a branch already there: made is true only when git made it.
	// Absolute paths in the worktree's .git and git's record whatever the user's
	// worktree.useRelativePaths (git 2.48), as checkFixPlace and the undo compare them.
	add := []string{"-c", "worktree.useRelativePaths=false", "worktree", "add", "--quiet", "--no-checkout"}
	args, made, at := append(slices.Clip(add), "-b", branch, "--", path, oid), true, oid
	if cur, err := r.BranchOID(ctx, branch); err == nil {
		if cur != oid && !again {
			return false, review.ErrFixBranchMoved(branch)
		}
		args, made, at = append(slices.Clip(add), "--", path, branch), false, cur
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return false, err
	}
	if err := r.fixPath(path); err != nil {
		return false, err
	}
	if err := f.addWorktree(ctx, args); err != nil {
		return false, err
	}
	err = f.checkoutFix(ctx, s, path, at)
	if err == nil {
		check := (*Repo).checkFixPlace
		if r.checkAdded != nil {
			check = r.checkAdded
		}
		_, err = check(r, path)
	}
	if err != nil {
		// Nothing is recorded for a place refused here: what was made now goes (#200),
		// even when ctx is done by now.
		uctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*ffLocalTimeout)
		defer cancel()
		r.undoFixAdd(uctx, f, path, branch, oid, made)
		return false, err
	}
	return made, nil
}

// addWorktree runs git worktree add (args, with --no-checkout) on the git directory made
// for the refs (refs), with the repository's record of its worktrees: git makes the branch,
// the record and the worktree's .git, and no file of the commit.
func (f *ffRun) addWorktree(ctx context.Context, args []string) error {
	common := f.r.common
	// git gives the new worktree a copy of this file: only the repository's own. One that is
	// not a plain file there stops it, before anything is made: without the patterns every
	// file of the commit would be written, which a sparse checkout is there to avoid.
	const sparse = "info/sparse-checkout"
	patterns, _, err := readOwn(common, sparse, maxInfoFile)
	if errors.Is(err, os.ErrNotExist) {
		patterns = nil
	} else if err != nil {
		return fmt.Errorf("the repository's %s is not a plain file in it: %w", "./"+sparse, err)
	}
	// The same for its config.worktree (worktreeText), which git copies itself where refs
	// makes no git directory.
	if _, _, err := readOwn(common, "config.worktree", maxOutput); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("the repository's %s is not a plain file in it: %w", "./config.worktree", err)
	}
	dir, err := f.refs(ctx, common)
	if err != nil {
		return err
	}
	if dir != common {
		trees := filepath.Join(common, "worktrees")
		if err := os.Mkdir(trees, 0o777); err != nil && !errors.Is(err, os.ErrExist) {
			return err
		}
		if !plainDir(trees) {
			return errors.New("the repository's ./worktrees is not a plain folder of the user's")
		}
		if err := os.Symlink(trees, filepath.Join(dir, "worktrees")); err != nil {
			return err
		}
		if patterns != nil {
			if err := os.WriteFile(filepath.Join(dir, filepath.FromSlash(sparse)), patterns, 0o600); err != nil {
				return err
			}
		}
	}
	if _, err = f.git(ctx, fixAddTimeout, dir, "", true, nil, args...); err != nil || dir == common {
		return err
	}
	// An older git (2.42) names the record through the git directory it ran on in the
	// worktree's .git, which goes with it: the repository's own is put there.
	path := args[len(args)-2]
	name := filepath.Join("worktrees", filepath.Base(path))
	if s, err := readPointer(filepath.Join(path, ".git")); err != nil || s != "gitdir: "+filepath.Join(dir, name) {
		return nil // as it is to be, or not git's: checkFixPlace tells
	}
	return putLine(filepath.Join(common, name), filepath.Join(path, ".git"), "gitdir: "+filepath.Join(common, name))
}

// checkoutFix writes the files of commit oid in the worktree path, just made without any,
// as git worktree add does (git reset --hard), with the settings s, which were checked.
func (f *ffRun) checkoutFix(ctx context.Context, s *settings, path, oid string) error {
	g, err := f.r.checkFixPlace(path)
	if err != nil {
		return err
	}
	s = s.forNewWorktree(g)
	// The git that made the worktree did not see the repository's config.worktree (refs), or
	// copied it whole (where refs makes no git directory): this is what it has.
	own, err := f.worktreeText(ctx, s)
	if err != nil {
		return err
	}
	if p := filepath.Join(g, "config.worktree"); own != "" {
		err = putLine(g, p, strings.TrimSuffix(own, "\n"))
	} else if err = os.Remove(p); errors.Is(err, os.ErrNotExist) {
		err = nil
	}
	if err != nil {
		return err
	}
	dir, err := f.tree(s, oid)
	if err != nil {
		return err
	}
	f.useIndex(dir, filepath.Join(g, "index"))
	_, err = f.git(ctx, fixAddTimeout, dir, path, true, nil, "reset", "--hard", "--quiet", "--no-recurse-submodules")
	return err
}

// undoFixAdd throws away what AddFixWorktree made at path when the place is then
// refused: the worktree (git worktree remove --force) only while path is a folder, not a
// link, and git's record of path's name (<common>/worktrees/<name>) is of path; git then
// checks the worktree's .git names that record back, so another folder is never removed.
// The branch goes only when made now and only while still at oid (update-ref -d with the
// old value), and only once its worktree is gone. Anything not certain stays as it is.
func (r *Repo) undoFixAdd(ctx context.Context, f *ffRun, path, branch, oid string, made bool) {
	adm := filepath.Join(r.common, "worktrees", filepath.Base(path))
	if !plainDir(path) || !plainDir(adm) {
		return
	}
	if b, err := readPointer(filepath.Join(adm, "gitdir")); err != nil || filepath.Clean(b) != filepath.Join(path, ".git") {
		return
	}
	if _, err := f.local(ctx, r.common, "worktree", "remove", "--force", "--", path); err != nil {
		return
	}
	if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		return // still there: its branch stays with it
	}
	if !made {
		return
	}
	if cur, err := r.BranchOID(ctx, branch); err != nil || cur != oid {
		return
	}
	_ = f.updateRef(ctx, r.common, "-d", "--", "refs/heads/"+branch, oid)
}

// RemoveFixWorktree throws away the fix's worktree path and, unless keepBranch, its
// branch: the folder is
// removed only when it is the worktree yugao made (checkFixPlace; never following a link),
// then, with no hook and no setting that runs a command in the configuration, git worktree
// prune and the branch's removal run on the common directory. A path not there removes
// the branch only. keepBranch: the branch was there before yugao used it (it stays).
// madeAt, when not "": the commit the branch was made at just now; the branch goes only
// while it is still there (update-ref -d with the old value), one moved meanwhile stays.
func (r *Repo) RemoveFixWorktree(ctx context.Context, path, branch string, keepBranch bool, madeAt string) error {
	if !validRef(branch) || !review.IsFixBranch(branch) {
		return fmt.Errorf("%w: the fix's branch", ErrInvalid)
	}
	if madeAt != "" && !validOID(madeAt) {
		return fmt.Errorf("%w: the fix's branch's commit", ErrInvalid)
	}
	if err := r.fixPath(path); err != nil {
		return err
	}
	if _, err := os.Lstat(path); err == nil {
		if _, err := r.checkFixPlace(path); err != nil {
			return err
		}
		// os.RemoveAll removes a link it meets, never what the link names.
		if err := os.RemoveAll(path); err != nil {
			return err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if s, err := r.readSettings(ctx, r.common, ""); err != nil {
		return err
	} else if key := s.anyStop(); key != "" {
		return review.ErrFixSettings(key)
	}
	if err := r.forgetFix(path); err != nil {
		return err
	}
	if keepBranch {
		return nil // the folder and its record (forgetFix) are gone; the branch stays
	}
	f, done, err := r.newFFRun()
	if err != nil {
		return err
	}
	defer done()
	cur, err := r.BranchOID(ctx, branch)
	if err != nil {
		return nil // gone already
	}
	if madeAt == "" {
		return f.updateRef(ctx, r.common, "-d", "--", "refs/heads/"+branch)
	}
	if cur != madeAt {
		return nil // moved since it was made: not yugao's alone any more, it stays
	}
	return f.updateRef(ctx, r.common, "-d", "--", "refs/heads/"+branch, madeAt)
}

// FixDirty reports whether the fix's worktree path has changes not committed. git runs
// there only after the place and the settings (the worktree's own included) are checked
// again: a setting that runs a command is review.ErrFixSettingsMoved, and git is not run.
// An error does not have git's words (withoutWords): agents see it on the approval.
func (r *Repo) FixDirty(ctx context.Context, path string) (dirty bool, err error) {
	defer func() { err = withoutWords(err) }()
	if err := r.fixPath(path); err != nil {
		return false, err
	}
	g, err := r.checkFixPlace(path)
	if err != nil {
		return false, err
	}
	s, err := r.readSettings(ctx, g, path)
	if err != nil {
		return false, err
	} else if key := s.anyStop(); key != "" {
		// The rest of the key is a name of the file's it is set in: not said here.
		if section, _, _ := strings.Cut(key, "."); !strings.EqualFold(section, "core") {
			key = section + ".*"
		}
		return false, review.ErrFixSettingsMoved(key)
	}
	f, done, err := r.newFFRun()
	if err != nil {
		return false, err
	}
	defer done()
	// The place once more, right before git opens it.
	if again, err := r.checkFixPlace(path); err != nil || again != g {
		return false, review.ErrFixPlaceTaken(path)
	}
	head, err := f.local(ctx, g, "rev-parse", "--verify", "-q", "--end-of-options", "HEAD^{commit}")
	if err != nil {
		return false, err
	}
	dir, err := f.tree(s, strings.TrimSpace(head))
	if err != nil {
		return false, err
	}
	st, err := f.git(ctx, ffLocalTimeout, dir, path, true, nil, "status", "--porcelain=v2", "-z", "--untracked-files=normal", "--ignore-submodules=all")
	if err != nil {
		return false, err
	}
	return st != "", nil
}

// FixState checks the fix's commit (design-agent.md 5.2) from the common directory's
// objects only: commit is where branch is, comes after head, has 1 to review.MaxFixCommits
// commits over it and a diff within the limits, and each new object hashes to its id. It
// gives the commits, the files and the marks. An error does not have git's words
// (withoutWords): it is the answer to the agent, and the request keeps it.
func (r *Repo) FixState(ctx context.Context, head, commit, branch string) (info review.FixInfo, err error) {
	defer func() { err = withoutWords(err) }()
	info = review.FixInfo{Head: head, OID: commit}
	if !validOID(head) || !validOID(commit) || !validRef(branch) {
		return info, fmt.Errorf("%w: the fix's commit", ErrInvalid)
	}
	if tip, err := r.BranchOID(ctx, branch); err != nil || tip != commit {
		return info, review.ErrFixNotBranch(branch)
	}
	f, done, err := r.newFFRun()
	if err != nil {
		return info, err
	}
	defer done()
	if _, err := f.local(ctx, r.common, "cat-file", "-e", "--end-of-options", commit+"^{commit}"); err != nil {
		return info, review.ErrFixNotDescendant
	}
	if _, err := f.local(ctx, r.common, "merge-base", "--is-ancestor", "--end-of-options", head, commit); err != nil {
		return info, review.ErrFixNotDescendant
	}
	n, err := f.local(ctx, r.common, "rev-list", "--count", "--end-of-options", commit, "^"+head, "--")
	if err != nil {
		return info, err
	}
	count, err := strconv.Atoi(strings.TrimSpace(n))
	if err != nil {
		return info, err
	}
	if err := review.CheckFixSize(count, 0, 0); err != nil {
		return info, err
	}
	if err := r.CheckObjects(ctx, head, commit); err != nil {
		return info, err
	}
	log, err := f.local(ctx, r.common, "log", "--reverse", "--no-show-signature", "-z", "--format=%H%x1f%s",
		"--end-of-options", commit, "^"+head, "--")
	if err != nil {
		return info, err
	}
	for _, rec := range strings.Split(log, "\x00") {
		rec = strings.TrimPrefix(rec, "\n")
		if rec == "" {
			continue
		}
		oid, subj, _ := strings.Cut(rec, "\x1f")
		info.Commits = append(info.Commits, review.Commit{OID: oid, Subject: subj})
	}
	diffArgs := []string{"diff", "--no-ext-diff", "--no-textconv", "--no-renames", "--no-color"}
	// Whole oids: the sizes read below are by whole oid.
	raw, err := f.local(ctx, r.common, append(diffArgs, "--raw", "--no-abbrev", "-z", "--end-of-options", head, commit, "--")...)
	if err != nil {
		return info, err
	}
	if info.Files, err = parseFixRaw(raw); err != nil {
		return info, err
	}
	if err := review.CheckFixSize(count, len(info.Files), 0); err != nil {
		return info, err
	}
	num, err := f.local(ctx, r.common, append(diffArgs, "--numstat", "-z", "--end-of-options", head, commit, "--")...)
	if err != nil {
		return info, err
	}
	stats := parseFixNumstat(num)
	full, err := f.local(ctx, r.common, append(diffArgs, "--binary", "--end-of-options", head, commit, "--")...)
	if err != nil {
		var ge *gitErr
		if errors.As(err, &ge) && strings.Contains(ge.msg, "more than") {
			return info, review.CheckFixSize(count, len(info.Files), review.MaxFixDiffBytes+1)
		}
		return info, err
	}
	info.DiffBytes = len(full)
	if err := review.CheckFixSize(count, len(info.Files), info.DiffBytes); err != nil {
		return info, err
	}
	// Binary as Diff finds it too: the common directory's info/attributes and
	// core.attributesFile (which an agent may write) could make a binary file's numstat look
	// like text; Diff reads no attribute at all.
	shown, err := r.Diff(ctx, head, commit)
	if err != nil {
		return info, err
	}
	binary := map[string]bool{}
	for _, x := range shown {
		if x.Binary {
			binary[x.Path] = true
		}
	}
	var blobs []string
	for i := range info.Files {
		x := &info.Files[i]
		if s, ok := stats[x.Path]; ok {
			x.Added, x.Deleted, x.Binary = s.added, s.deleted, s.binary
		}
		x.Binary = x.Binary || binary[x.Path]
		if x.NewMode != "" && x.NewMode != "160000" {
			blobs = append(blobs, x.NewOID)
		}
	}
	if len(blobs) > 0 {
		out, err := f.git(ctx, ffLocalTimeout, r.common, "", true, strings.NewReader(strings.Join(blobs, "\n")+"\n"),
			"cat-file", "--batch-check=%(objectname) %(objectsize)")
		if err != nil {
			return info, err
		}
		sizes := map[string]int64{}
		for _, line := range strings.Split(out, "\n") {
			oid, s, ok := strings.Cut(line, " ")
			if n, err := strconv.ParseInt(s, 10, 64); ok && err == nil {
				sizes[oid] = n
			}
		}
		for i := range info.Files {
			info.Files[i].Size = sizes[info.Files[i].NewOID]
		}
	}
	info.Warns = review.FixWarnings(info.Files)
	return info, nil
}

// parseFixRaw reads git diff --raw -z: ":old new oldoid newoid status NUL path NUL".
func parseFixRaw(s string) ([]review.FixFile, error) {
	f := strings.Split(s, "\x00")
	var out []review.FixFile
	for i := 0; i+1 < len(f); i += 2 {
		head := strings.TrimPrefix(f[i], "\n")
		if head == "" {
			break
		}
		p := strings.Fields(strings.TrimPrefix(head, ":"))
		if len(p) != 5 {
			return nil, errors.New("cannot read the output of git diff --raw")
		}
		x := review.FixFile{Path: f[i+1], Status: p[4][:1], OldMode: p[0], NewMode: p[1], NewOID: p[3]}
		if x.OldMode == "000000" {
			x.OldMode = ""
		}
		if x.NewMode == "000000" {
			x.NewMode = ""
		}
		out = append(out, x)
	}
	return out, nil
}

type fixStat struct {
	added, deleted int
	binary         bool
}

// parseFixNumstat reads git diff --numstat -z --no-renames: "added TAB deleted TAB path NUL".
func parseFixNumstat(s string) map[string]fixStat {
	out := map[string]fixStat{}
	for _, rec := range strings.Split(s, "\x00") {
		rec = strings.TrimPrefix(rec, "\n")
		p := strings.SplitN(rec, "\t", 3)
		if len(p) != 3 {
			continue
		}
		if p[0] == "-" && p[1] == "-" {
			out[p[2]] = fixStat{binary: true}
			continue
		}
		a, _ := strconv.Atoi(p[0])
		d, _ := strconv.Atoi(p[1])
		out[p[2]] = fixStat{added: a, deleted: d}
	}
	return out
}
