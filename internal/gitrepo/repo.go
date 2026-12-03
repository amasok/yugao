package gitrepo

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/termsafe"
)

var (
	// ErrBare is why a bare repository (one with worktrees attached too) is refused.
	ErrBare = errors.New("作業ツリーのあるリポジトリで使ってください (bare のリポジトリは扱いません)")
	// ErrNotRepo is why a directory outside a git repository is refused.
	ErrNotRepo = errors.New("git のリポジトリの中で実行してください")
	// ErrBadBranch is why a branch name that is not safe to use is refused.
	ErrBadBranch = errors.New("このブランチの名前は使えません")
	// ErrDetached is why there is no current branch.
	ErrDetached = errors.New("今のブランチがありません (detached HEAD)。ブランチを指定してください")
	// ErrOldGit is why a git older than 2.31 is refused.
	ErrOldGit = errors.New("git 2.31 以上が要ります")
)

// Repo is a repository with a working tree, found from the directory yugao started in.
// Everything but the current branch is read through its common directory (--git-dir), so
// that every worktree of the repository reads the same refs.
type Repo struct {
	dir    string // the directory yugao started in
	common string // the common directory, absolute, without symbolic links
}

// Open finds the repository dir is in: its common directory (git rev-parse
// --path-format=absolute --git-common-dir, its real path). A bare repository is refused.
func Open(ctx context.Context, dir string) (*Repo, error) {
	out, err := git(ctx, dir, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil {
		var ge *Error
		if errors.As(err, &ge) && strings.Contains(ge.Msg, "path-format") {
			return nil, ErrOldGit
		}
		return nil, fmt.Errorf("%w (%v)", ErrNotRepo, err)
	}
	common := strings.TrimSpace(out)
	if !filepath.IsAbs(common) {
		return nil, ErrOldGit
	}
	if common, err = filepath.EvalSymlinks(common); err != nil {
		return nil, err
	}
	r := &Repo{dir: dir, common: common}
	bare, err := r.git(ctx, "rev-parse", "--is-bare-repository")
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(bare) == "true" {
		return nil, ErrBare
	}
	return r, nil
}

// CommonDir is the repository's common directory (the store lives under it).
func (r *Repo) CommonDir() string { return r.common }

// git runs git on the common directory.
func (r *Repo) git(ctx context.Context, args ...string) (string, error) {
	out, err := run(ctx, r.common, maxOutput, append([]string{"--git-dir=" + r.common}, args...)...)
	return string(out), err
}

// CurrentBranch is the branch checked out where yugao started (in a worktree, that
// worktree's branch): HEAD read in that directory, not through the common directory.
func (r *Repo) CurrentBranch(ctx context.Context) (string, error) {
	out, err := git(ctx, r.dir, "symbolic-ref", "-q", "HEAD")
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
// not change it (so showing it never shows another name).
func (r *Repo) CheckBranch(ctx context.Context, name string) error {
	if name == "" || strings.HasPrefix(name, "-") || !termsafe.Safe(name) || strings.ContainsAny(name, " \t\n") {
		return ErrBadBranch
	}
	out, err := r.git(ctx, "check-ref-format", "--branch", name)
	if err != nil || strings.TrimSpace(out) != name {
		return ErrBadBranch
	}
	return nil
}

// BranchOID is the commit refs/heads/<name> points at. name must have passed CheckBranch.
// The name must be the branch's own spelling: on a file system that ignores case,
// refs/heads/FEAT/X would read refs/heads/feat/x, and the same branch could get a second
// live review under another spelling.
func (r *Repo) BranchOID(ctx context.Context, name string) (string, error) {
	missing := fmt.Errorf("ブランチ %s がありません", name)
	ref := "refs/heads/" + name
	oid, err := r.revParse(ctx, ref)
	if err != nil {
		return "", missing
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
		return "", fmt.Errorf("git rev-parse の答えが oid ではありません")
	}
	return oid, nil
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

// DefaultBranch is the branch refs/remotes/<remote>/HEAD points at, or "main".
func (r *Repo) DefaultBranch(ctx context.Context, remote string) string {
	if remote == "" || !remoteRE.MatchString(remote) {
		return "main"
	}
	prefix := "refs/remotes/" + remote + "/"
	out, err := r.git(ctx, "symbolic-ref", "-q", prefix+"HEAD")
	if err != nil {
		return "main"
	}
	name, ok := strings.CutPrefix(strings.TrimSpace(out), prefix)
	if !ok || r.CheckBranch(ctx, name) != nil {
		return "main"
	}
	return name
}

// MergeBase is the merge-base of the base branch and headOID. The base is read from the
// remote-tracking ref refs/remotes/<remote>/<base> (the base the pull request will have),
// or from refs/heads/<base> when there is none. base must have passed CheckBranch.
func (r *Repo) MergeBase(ctx context.Context, remote, base, headOID string) (string, error) {
	if !review.ValidOID(headOID) {
		return "", fmt.Errorf("head の oid が正しくありません")
	}
	var baseOID string
	var err error
	if remote != "" && remoteRE.MatchString(remote) {
		baseOID, err = r.revParse(ctx, "refs/remotes/"+remote+"/"+base)
	}
	if baseOID == "" {
		if baseOID, err = r.revParse(ctx, "refs/heads/"+base); err != nil {
			return "", fmt.Errorf("base のブランチ %s がありません", base)
		}
	}
	out, err := r.git(ctx, "merge-base", "--end-of-options", baseOID, headOID)
	if err != nil {
		return "", fmt.Errorf("base のブランチ %s と head に共通の祖先がありません", base)
	}
	oid := strings.TrimSpace(out)
	if !review.ValidOID(oid) {
		return "", fmt.Errorf("git merge-base の答えが oid ではありません")
	}
	return oid, nil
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
	return ParseGitHubURL(strings.TrimSpace(out))
}

var (
	ownerRE = regexp.MustCompile(`^[A-Za-z0-9](?:[A-Za-z0-9-]{0,38})$`)
	nameRE  = regexp.MustCompile(`^[A-Za-z0-9._-]{1,100}$`)
)

// ParseGitHubURL reads owner and name from a github.com remote URL
// (https://github.com/o/n.git, git@github.com:o/n.git, ssh://git@github.com/o/n.git), or
// "", "" for anything else.
func ParseGitHubURL(s string) (owner, name string) {
	var path string
	if rest, ok := strings.CutPrefix(s, "git@github.com:"); ok {
		path = rest
	} else {
		u, err := url.Parse(s)
		if err != nil || !strings.EqualFold(u.Hostname(), "github.com") {
			return "", ""
		}
		switch u.Scheme {
		case "https", "http", "ssh", "git":
		default:
			return "", ""
		}
		path = strings.TrimPrefix(u.Path, "/")
	}
	path = strings.TrimSuffix(strings.TrimSuffix(path, "/"), ".git")
	o, n, ok := strings.Cut(path, "/")
	if !ok || !ownerRE.MatchString(o) || !nameRE.MatchString(n) || n == "." || n == ".." {
		return "", ""
	}
	return o, n
}

// Commits are the commits of base..head, oldest first.
func (r *Repo) Commits(ctx context.Context, base, head string) ([]review.Commit, error) {
	if !review.ValidOID(base) || !review.ValidOID(head) {
		return nil, fmt.Errorf("oid が正しくありません")
	}
	out, err := r.git(ctx, "log", "--no-color", "--reverse", "--format=%H%x00%s%x00", "--end-of-options", base+".."+head)
	if err != nil {
		return nil, err
	}
	var cs []review.Commit
	fields := strings.Split(out, "\x00")
	for i := 0; i+1 < len(fields); i += 2 {
		oid := strings.TrimSpace(fields[i])
		if !review.ValidOID(oid) {
			continue
		}
		cs = append(cs, review.Commit{OID: oid, Subject: termsafe.String(fields[i+1])})
	}
	return cs, nil
}
