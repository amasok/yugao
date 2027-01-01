package gitrepo

import (
	"context"
	"errors"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/repopath"
	"github.com/amasok/yugao/internal/termsafe"
)

var (
	// ErrBare is why a bare repository is refused outside its worktrees.
	ErrBare = i18n.Errorf(tBare)
	// ErrBareRefused is git's safe.bareRepository refusing the bare repository dir is in
	// (Locate; openspec/changes/archive/2026-12-14-ghq-anywhere design-tui.md 3.1).
	ErrBareRefused = i18n.Errorf(tBareRefused)
	// ErrNotRepo is why a directory outside a git repository is refused.
	ErrNotRepo = i18n.Errorf(tNotRepo)
	// ErrBadBranch is why a branch name that is not safe to use is refused.
	ErrBadBranch = review.ErrBadBranch
	// ErrDetached is why there is no current branch.
	ErrDetached = i18n.Errorf(tDetached)
	// ErrOldGit is why a git older than 2.31 is refused.
	ErrOldGit = i18n.Errorf(tOldGit)
)

// Repo is a repository with a working tree, found from the directory yugao started in.
// Everything but the current branch is read through its common directory (--git-dir), so
// that every worktree of the repository reads the same refs.
type Repo struct {
	dir    string          // the directory yugao started in
	common string          // the common directory, absolute, without symbolic links
	loc    repopath.Common // the same, as the checked path handed to the store
	bare   bool            // the common directory is a bare repository (dir is in a worktree of it)
	env    env.Env
	// checkAdded, when set (a test), stands for checkFixPlace on the worktree
	// AddFixWorktree has just made (#200).
	checkAdded func(r *Repo, path string) (string, error)
	// beforeRemove, when set (a test), runs between the last look at a worktree or a branch
	// and its removal (cleanup.go).
	beforeRemove func()
	// beforeGit, when set (a test), runs before each git of an ffRun, with its arguments.
	beforeGit func(args []string)
	// moveTimeout, when set (a test), is how long a fast-forward's git merge may take.
	moveTimeout time.Duration
	// noLinks (a test): refs makes no links, as on Windows.
	noLinks bool
}

// Open finds the repository dir is in: its common directory (git rev-parse
// --path-format=absolute --git-common-dir, its real path). A bare repository outside its
// worktrees is refused (ErrBare); a worktree attached to a bare repository opens. Every
// git it runs is found in e's PATH and runs with e's variables (narrowed, Environ).
func Open(ctx context.Context, e env.Env, dir string) (*Repo, error) {
	out, err := git(ctx, e, dir, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil {
		var ge *Error
		if errors.As(err, &ge) && strings.Contains(ge.Msg, "path-format") {
			return nil, ErrOldGit
		}
		return nil, i18n.Errorf(tWithCause, ErrNotRepo, err)
	}
	common := strings.TrimSpace(out)
	if !filepath.IsAbs(common) {
		return nil, ErrOldGit
	}
	loc, err := repopath.ResolveCommon(common)
	if err != nil {
		return nil, err
	}
	r := &Repo{dir: dir, common: loc.String(), loc: loc, env: e}
	bare, err := r.git(ctx, "rev-parse", "--is-bare-repository")
	if err != nil {
		return nil, err
	}
	r.bare = strings.TrimSpace(bare) == "true"
	// A worktree attached to a bare repository opens (openspec/changes/archive/2026-12-14-ghq-anywhere
	// design-bare.md 4.1): what is refused is the bare repository outside its worktrees.
	// A plain repository is left to the callers' checks of its work tree as before
	// (wire's checkOwnTree tells a borrowed .git from a missing work tree).
	if r.bare {
		if inside, err := git(ctx, e, dir, "rev-parse", "--is-inside-work-tree"); err != nil || strings.TrimSpace(inside) != "true" {
			return nil, ErrBare
		}
	}
	return r, nil
}

// Bare reports whether the repository's common directory is a bare repository (the
// worktree yugao opened is attached to it).
func (r *Repo) Bare() bool { return r.bare }

// LocalBase reports whether the base is read from the local branch only because there is
// no remote-tracking ref to read it from: a bare repository whose remote has no fetch
// refspec (git clone --bare writes none), so refs/remotes/<remote>/* are never made
// (design-bare.md 4.4). yugao does not add the refspec. When git fails to say, neither is
// known: a ref a push left behind may be there, so the caller does not go on.
func (r *Repo) LocalBase(ctx context.Context, remote string) (bool, error) {
	if !r.bare || remote == "" || !remoteRE.MatchString(remote) {
		return false, nil
	}
	out, err := r.git(ctx, "config", "--get-all", "--end-of-options", "remote."+remote+".fetch")
	var ge *Error
	if errors.As(err, &ge) && ge.Exit == 1 {
		return true, nil // no such key
	}
	if err != nil {
		return false, err
	}
	return strings.TrimSpace(out) == "", nil
}

// CommonDir is the repository's common directory (the store lives under it), its links
// resolved when Open found it.
func (r *Repo) CommonDir() repopath.Common { return r.loc }

// git runs git on the common directory.
func (r *Repo) git(ctx context.Context, args ...string) (string, error) {
	out, err := run(ctx, r.env, r.common, maxOutput, append([]string{"--git-dir=" + r.common}, args...)...)
	return string(out), err
}

// CurrentBranch is the branch checked out where yugao started (in a worktree, that
// worktree's branch): HEAD read in that directory, not through the common directory.
func (r *Repo) CurrentBranch(ctx context.Context) (string, error) {
	out, err := git(ctx, r.env, r.dir, "symbolic-ref", "-q", "HEAD")
	if err != nil {
		return "", ErrDetached
	}
	ref := strings.TrimSpace(out)
	name, ok := strings.CutPrefix(ref, "refs/heads/")
	if !ok || name == "" {
		return "", ErrDetached
	}
	return name, nil
}

// CheckBranch is nil when name is safe to use as a branch name: git check-ref-format
// --branch accepts it as it is, it does not start with '-', and terminal-safe text would
// not change it (so showing it never shows another name). Else it is ErrBadBranch, or the
// error of a git that did not answer.
func (r *Repo) CheckBranch(ctx context.Context, name string) error {
	if name == "" || strings.HasPrefix(name, "-") || !termsafe.Safe(name) || strings.ContainsAny(name, " \t\n") {
		return ErrBadBranch
	}
	out, err := r.git(ctx, "check-ref-format", "--branch", name)
	if err != nil {
		// 128 is --branch's for a bad name and any git's that failed (settings it cannot
		// read). Without --branch a bad name is 1; HEAD alone is refused by --branch only.
		_, ferr := r.git(ctx, "check-ref-format", "refs/heads/"+name)
		var ge *Error
		if name == "HEAD" || errors.As(ferr, &ge) && ge.Exit == 1 {
			return ErrBadBranch
		}
		return err
	}
	if strings.TrimSpace(out) != name {
		return ErrBadBranch
	}
	return nil
}

// BranchOID is the commit refs/heads/<name> points at. name must have passed CheckBranch.
// The name must be the branch's own spelling: on a file system that ignores case,
// refs/heads/FEAT/X would read refs/heads/feat/x, and the same branch could get a second
// live review under another spelling. A branch that is not here is a *review.NoBranchError;
// a git that failed is its own error.
func (r *Repo) BranchOID(ctx context.Context, name string) (string, error) {
	missing := &review.NoBranchError{Name: name}
	ref := "refs/heads/" + name
	oid, err := r.revParse(ctx, ref)
	if noRef(err) {
		return "", missing
	}
	if err != nil {
		return "", err
	}
	out, err := r.git(ctx, "for-each-ref", "--format=%(refname)", "--", ref)
	if err != nil {
		return "", err
	}
	for _, line := range strings.Split(out, "\n") {
		if line == ref {
			return oid, nil
		}
	}
	return "", missing
}

// revParse is the commit ref points at, or an error when there is none.
func (r *Repo) revParse(ctx context.Context, ref string) (string, error) {
	out, err := r.git(ctx, "rev-parse", "-q", "--verify", "--end-of-options", ref+"^{commit}")
	if err != nil {
		return "", err
	}
	oid := strings.TrimSpace(out)
	if !review.ValidOID(oid) {
		return "", i18n.Errorf(tRevParseOID)
	}
	return oid, nil
}

// noRef reports whether err is revParse's for a ref that is not there (or is broken): git
// rev-parse -q --verify says so with 1, and any other failure with another code or none.
func noRef(err error) bool {
	var ge *Error
	return errors.As(err, &ge) && ge.Exit == 1
}

var remoteRE = regexp.MustCompile(`^[A-Za-z0-9_.][A-Za-z0-9_./-]*$`)

// DefaultRemote is the remote to push to: origin when there is one, else the first one
// git lists, else "" (a repository with no remote).
func (r *Repo) DefaultRemote(ctx context.Context) (string, error) {
	out, err := r.git(ctx, "remote")
	if err != nil {
		return "", err
	}
	var first string
	for _, name := range strings.Split(out, "\n") {
		name = strings.TrimSpace(name)
		if !remoteRE.MatchString(name) || strings.Contains(name, "..") {
			continue
		}
		if name == "origin" {
			return name, nil
		}
		if first == "" {
			first = name
		}
	}
	return first, nil
}

// DefaultBranch is the branch refs/remotes/<remote>/HEAD points at; when there is none
// and the repository is bare, the branch the bare repository's own HEAD points at
// (git clone --bare makes no remote-tracking refs: design-bare.md 4.4); else "main".
func (r *Repo) DefaultBranch(ctx context.Context, remote string) string {
	if remote != "" && remoteRE.MatchString(remote) {
		prefix := "refs/remotes/" + remote + "/"
		if name, ok := r.symbolicBranch(ctx, prefix+"HEAD", prefix); ok {
			return name
		}
	}
	if r.bare {
		// Read through the common directory: the bare repository's HEAD, not the
		// worktree's.
		if name, ok := r.symbolicBranch(ctx, "HEAD", "refs/heads/"); ok {
			return name
		}
	}
	return "main"
}

// symbolicBranch is the branch the symbolic ref ref points at, without prefix, when it
// is one under prefix and a safe branch name.
func (r *Repo) symbolicBranch(ctx context.Context, ref, prefix string) (string, bool) {
	out, err := r.git(ctx, "symbolic-ref", "-q", "--end-of-options", ref)
	if err != nil {
		return "", false
	}
	name, ok := strings.CutPrefix(strings.TrimSpace(out), prefix)
	if !ok || r.CheckBranch(ctx, name) != nil {
		return "", false
	}
	return name, true
}

// MergeBase is the merge-base of the base branch and headOID. The base is read from the
// remote-tracking ref refs/remotes/<remote>/<base> (the base the pull request will have),
// or from refs/heads/<base> when there is none. base must have passed CheckBranch. When
// there is no such branch or no common ancestor it is a *review.NoMergeBaseError; a git that
// failed is its own error.
//
// On a file system that ignores case, the ref origin/topic is read for a base Topic, also
// when there is a local Topic: it is Topic's own when the branch was renamed on GitHub and
// fetched without --prune, and the refs here do not tell that from another branch.
func (r *Repo) MergeBase(ctx context.Context, remote, base, headOID string) (string, error) {
	if !review.ValidOID(headOID) {
		return "", i18n.Errorf(tBadHeadOID)
	}
	var baseOID string
	// A bare repository without remote-tracking refs reads the local branch only, as
	// TrackingOID does (a ref a push left behind is never moved by a fetch).
	local, err := r.LocalBase(ctx, remote)
	if err != nil {
		return "", err
	}
	if remote != "" && remoteRE.MatchString(remote) && !local {
		baseOID, err = r.revParse(ctx, "refs/remotes/"+remote+"/"+base)
		if err != nil && !noRef(err) {
			return "", err // it may be there: the local one is not read for it
		}
	}
	if baseOID == "" {
		baseOID, err = r.revParse(ctx, "refs/heads/"+base)
		if noRef(err) {
			return "", &review.NoMergeBaseError{Why: i18n.Errorf(tNoBaseBranch, base)}
		}
		if err != nil {
			return "", err
		}
	}
	out, err := r.git(ctx, "merge-base", "--end-of-options", baseOID, headOID)
	var ge *Error
	if errors.As(err, &ge) && ge.Exit == 1 { // (any other code is a failure: a commit not read)
		return "", &review.NoMergeBaseError{Why: i18n.Errorf(tNoCommonBase, base)}
	}
	if err != nil {
		return "", err
	}
	oid := strings.TrimSpace(out)
	if !review.ValidOID(oid) {
		return "", i18n.Errorf(tMergeBaseOID)
	}
	return oid, nil
}

// refNames are the refs git lists for args (patterns, after options). No name that passed
// CheckBranch has a character of a pattern; git matches whole parts of a path, so for
// refs/heads/a the refs under refs/heads/a/ are listed too.
func (r *Repo) refNames(ctx context.Context, args ...string) ([]string, error) {
	out, err := r.git(ctx, append([]string{"for-each-ref", "--format=%(refname)"}, args...)...)
	return strings.Split(out, "\n"), err
}

// otherCases are the branches under prefix whose names differ from name only in case, as
// git sorts them. git's --ignore-case knows the ASCII letters alone, so for any other name
// all the branches are listed (none is found among too many to read).
func (r *Repo) otherCases(ctx context.Context, prefix, name string) ([]string, error) {
	args := []string{"--ignore-case", "--", prefix + name}
	if strings.ContainsFunc(name, func(c rune) bool { return c >= utf8.RuneSelf }) {
		args = []string{"--", prefix}
	}
	refs, err := r.refNames(ctx, args...)
	if errors.Is(err, ErrTooLarge) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []string
	for _, ref := range refs {
		if n, ok := strings.CutPrefix(ref, prefix); ok && n != name && strings.EqualFold(n, name) {
			out = append(out, n)
		}
	}
	return out, nil
}

// CheckBase is nil when git lists base, in just this spelling, where MergeBase reads it.
// On a file system that ignores case MergeBase finds a branch under another spelling too:
// a base someone names is checked here before it is recorded, as the layers are joined by
// the names of their branches (#416). When only the case differs, the error names the
// branch there is. base must have passed CheckBranch.
//
// It is not for a base recorded already, nor for one GitHub names: where branches of
// Dir/ and dir/ share a folder of loose refs, git lists both under one spelling, and
// GitHub's is the right one.
func (r *Repo) CheckBase(ctx context.Context, remote, base string) error {
	local, err := r.LocalBase(ctx, remote)
	if err != nil {
		return err
	}
	prefixes := []string{"refs/heads/"}
	if remote != "" && remoteRE.MatchString(remote) && !local {
		prefixes = []string{"refs/remotes/" + remote + "/", "refs/heads/"}
	}
	patterns := []string{"--"}
	for _, p := range prefixes {
		patterns = append(patterns, p+base)
	}
	refs, err := r.refNames(ctx, patterns...)
	if err != nil {
		return err
	}
	for _, p := range prefixes {
		if slices.Contains(refs, p+base) {
			return nil
		}
	}
	for _, p := range prefixes {
		names, err := r.otherCases(ctx, p, base)
		if err != nil {
			return err
		}
		if len(names) == 0 || r.CheckBranch(ctx, names[0]) != nil {
			continue // none, or not a name to show
		}
		if path.Base(names[0]) == path.Base(base) {
			return i18n.Errorf(tBaseFolderCase, base, names[0])
		}
		return i18n.Errorf(tBaseCase, base, names[0])
	}
	return i18n.Errorf(tNoBaseBranch, base)
}

// Identity is the GitHub repository (owner, name) the remote's URL points at, or "", ""
// when it has none or is not GitHub.
func (r *Repo) Identity(ctx context.Context, remote string) (owner, name string) {
	if remote == "" || !remoteRE.MatchString(remote) {
		return "", ""
	}
	out, err := r.git(ctx, "remote", "get-url", "--end-of-options", remote)
	if err != nil {
		return "", ""
	}
	// The same reading as PushURL's, so that the repository recorded when a review starts
	// is one a push may go to.
	o, n, ok := GitHubRepoOf(strings.TrimSpace(out))
	if !ok {
		return "", ""
	}
	return o, n
}

// Commits are the commits of base..head, oldest first.
func (r *Repo) Commits(ctx context.Context, base, head string) ([]review.Commit, error) {
	if !review.ValidOID(base) || !review.ValidOID(head) {
		return nil, i18n.Errorf(tBadOID)
	}
	var s oidSet
	if err := r.revList(ctx, &s, "--reverse", base+".."+head, "--"); err != nil {
		return nil, err
	}
	// Each commit is read and hashed again, and its subject and time taken from the bytes
	// checked (ADR 0100): a copy of it elsewhere in .git cannot show another subject.
	heads, err := r.verifiedSubjects(ctx, s.list)
	if err != nil {
		return nil, r.missing(ctx, err)
	}
	cs := make([]review.Commit, 0, len(s.list))
	for i, oid := range s.list {
		cs = append(cs, review.Commit{OID: oid, Subject: termsafe.String(heads[i].subject), At: heads[i].at})
	}
	return cs, nil
}
