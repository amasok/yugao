package workspace

import (
	"bytes"
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/amasok/yugao/internal/termsafe"
)

// The worktrees of a registered repository, only read (openspec/changes/cross-planned
// design.md 2 章): those right under its worktrees' place whose gitfile, record
// (.git/worktrees/<id>) and HEAD all check out, found with Lstat and the reading of small
// files only. No git runs, nothing is made or written, no link is followed. A worktree
// is only where a branch's name is read: no store is ever opened from it.

// The bounds of looking for worktrees (design.md 2・6 章).
const (
	MaxWorktrees     = 50   // worktrees looked at in one repository
	worktreesRead    = 100  // entries read of the worktrees' place
	maxGitfile       = 1024 // a worktree's .git
	maxSmallRef      = 256  // a record's commondir and HEAD
	maxRecordGitdir  = 4096 // a record's gitdir (a path)
	maxBranchBytes   = 255
	worktreesTimeout = time.Second
)

// worktreesBudget is how long one repository is looked at (a variable for the tests).
var worktreesBudget = worktreesTimeout

// Worktree is a worktree of a registered repository: its folder relative to the
// repository (with slashes) and the branch its HEAD names.
type Worktree struct {
	Dir    string
	Branch string
}

// Worktrees are what was found under a repository's worktrees' place.
type Worktrees struct {
	List []Worktree // in the order of their folders' names
	// Excluded are the folders that did not check out; NoBranch those whose HEAD names
	// no branch (detached); More those beyond MaxWorktrees or the time.
	Excluded, NoBranch, More int
}

// Worktrees looks for the worktrees of the registered repository name under dir, its
// worktrees' place relative to it (ValidWorktrees), for at most a second. The repository
// is checked as CheckRepo checks it (its errors are given as they are). No place there is
// no worktree, and no error.
func (f *Folder) Worktrees(name, dir string) (Worktrees, error) {
	var out Worktrees
	if !ValidWorktrees(dir) {
		return out, &RepoError{"PR 予定の場所が使えません"}
	}
	if err := f.CheckRepo(name); err != nil {
		return out, err
	}
	repo := f.RepoDir(name)
	g, err := filepath.EvalSymlinks(filepath.Join(repo, ".git"))
	if err != nil {
		return out, err
	}
	gfi, err := os.Stat(g)
	if err != nil {
		return out, err
	}
	place := repo
	for _, p := range strings.Split(dir, "/") {
		place = filepath.Join(place, p)
		fi, err := os.Lstat(place)
		if errors.Is(err, fs.ErrNotExist) {
			return out, nil
		}
		if err != nil {
			return out, err
		}
		if fi.Mode()&fs.ModeSymlink != 0 || !fi.IsDir() || !ownedByMe(fi) {
			return out, nil // not a place of the user's: no worktree is looked for there
		}
	}
	names, err := readNames(place)
	if err != nil {
		return out, err
	}
	deadline := time.Now().Add(worktreesBudget)
	for _, n := range names {
		if len(out.List)+out.Excluded+out.NoBranch >= MaxWorktrees || time.Now().After(deadline) {
			out.More++
			continue
		}
		switch branch, err := worktreeBranch(g, gfi, filepath.Join(place, n), n); {
		case errors.Is(err, errNoBranch):
			out.NoBranch++
		case err != nil:
			out.Excluded++
		default:
			out.List = append(out.List, Worktree{Dir: path.Join(dir, n), Branch: branch})
		}
	}
	return out, nil
}

// readNames are the names of at most worktreesRead entries of dir (not a link), sorted,
// those beginning with a dot left out.
func readNames(dir string) ([]string, error) {
	fi, err := os.Lstat(dir)
	if err != nil {
		return nil, err
	}
	d, err := os.OpenFile(dir, os.O_RDONLY|noFollow, 0)
	if err != nil {
		return nil, err
	}
	defer d.Close()
	st, err := d.Stat()
	if err != nil {
		return nil, err
	}
	if !os.SameFile(fi, st) || !st.IsDir() {
		return nil, errSwapped
	}
	entries, err := d.ReadDir(worktreesRead)
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	}
	var names []string
	for _, e := range entries {
		if !strings.HasPrefix(e.Name(), ".") {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	return names, nil
}

// errNoBranch is a worktree whose HEAD names no branch (detached).
var errNoBranch = errors.New("ブランチなし")

// errNotWorktree is a folder that is not a worktree of the repository that checks out.
var errNotWorktree = errors.New("対象外")

// worktreeBranch is the branch of w, named n, a worktree of the repository whose git
// folder is g (gfi), checked as design.md 2 章 says.
func worktreeBranch(g string, gfi fs.FileInfo, w, n string) (string, error) {
	if !ValidName(n) || termsafe.Visible(n) != n {
		return "", errNotWorktree
	}
	wfi, err := os.Lstat(w)
	if err != nil || wfi.Mode()&fs.ModeSymlink != 0 || !wfi.IsDir() || !ownedByMe(wfi) {
		return "", errNotWorktree
	}
	// The worktree's gitfile names a record of g's.
	wroot, err := openRootAt(w, wfi)
	if err != nil {
		return "", errNotWorktree
	}
	gitfile, dotgit, err := readSmallIn(wroot, ".git", maxGitfile)
	wroot.Close()
	if err != nil {
		return "", errNotWorktree
	}
	p, ok := oneLine(gitfile, "gitdir: ")
	if !ok {
		return "", errNotWorktree
	}
	p = filepath.FromSlash(p)
	if !filepath.IsAbs(p) {
		p = filepath.Join(w, p)
	}
	p = filepath.Clean(p)
	id := filepath.Base(p)
	if !ValidName(id) || filepath.Base(filepath.Dir(p)) != "worktrees" || !sameAs(filepath.Dir(filepath.Dir(p)), gfi) {
		return "", errNotWorktree
	}
	// The record, taken from g (not from the path the gitfile spells).
	wts := filepath.Join(g, "worktrees")
	if _, err := privateDir(wts); err != nil {
		return "", errNotWorktree
	}
	a := filepath.Join(wts, id)
	afi, err := privateDir(a)
	if err != nil {
		return "", errNotWorktree
	}
	root, err := openRootAt(a, afi)
	if err != nil {
		return "", errNotWorktree
	}
	defer root.Close()
	// commondir names g back: a record of another repository's .git does not.
	b, _, err := readSmallIn(root, "commondir", maxSmallRef)
	if err != nil {
		return "", errNotWorktree
	}
	c, ok := oneLine(b, "")
	if !ok || !sameAs(resolveIn(a, c), gfi) {
		return "", errNotWorktree
	}
	// gitdir names the worktree's .git back: a record written in .git/worktrees for a
	// folder elsewhere does not give that folder. Its folder is compared too, so that a
	// hard link to another worktree's gitfile is not that worktree.
	b, _, err = readSmallIn(root, "gitdir", maxRecordGitdir)
	if err != nil {
		return "", errNotWorktree
	}
	back, ok := oneLine(b, "")
	if !ok {
		return "", errNotWorktree
	}
	bp := resolveIn(a, back)
	if !sameAsL(bp, dotgit) || !sameAs(filepath.Dir(bp), wfi) {
		return "", errNotWorktree
	}
	b, _, err = readSmallIn(root, "HEAD", maxSmallRef)
	if err != nil {
		return "", errNotWorktree
	}
	head, ok := oneLine(b, "")
	if !ok {
		return "", errNotWorktree
	}
	if objectID.MatchString(head) {
		return "", errNoBranch
	}
	ref, ok := strings.CutPrefix(head, "ref: refs/heads/")
	if !ok || !ValidBranch(ref) {
		return "", errNotWorktree
	}
	return ref, nil
}

var objectID = regexp.MustCompile(`^(?:[0-9a-f]{40}|[0-9a-f]{64})$`)

// resolveIn is p as a path, relative to dir when it is not absolute, cleaned.
func resolveIn(dir, p string) string {
	p = filepath.FromSlash(p)
	if !filepath.IsAbs(p) {
		p = filepath.Join(dir, p)
	}
	return filepath.Clean(p)
}

// sameAs reports whether p (its links followed) is the file fi describes.
func sameAs(p string, fi fs.FileInfo) bool {
	st, err := os.Stat(p)
	return err == nil && os.SameFile(st, fi)
}

// sameAsL reports whether p (its last element not followed) is the file fi describes.
func sameAsL(p string, fi fs.FileInfo) bool {
	st, err := os.Lstat(p)
	return err == nil && os.SameFile(st, fi)
}

// privateDir checks that p is a folder of the user's, not a link, that neither the
// group nor others may write.
func privateDir(p string) (fs.FileInfo, error) {
	fi, err := os.Lstat(p)
	if err != nil {
		return nil, err
	}
	if fi.Mode()&fs.ModeSymlink != 0 || !fi.IsDir() || !ownedByMe(fi) || (checkPerms && fi.Mode().Perm()&0o022 != 0) {
		return nil, errNotWorktree
	}
	return fi, nil
}

// openRootAt opens p, which was looked at as fi, as a root: one put in its place since is
// refused.
func openRootAt(p string, fi fs.FileInfo) (*os.Root, error) {
	root, err := os.OpenRoot(p)
	if err != nil {
		return nil, err
	}
	st, err := root.Stat(".")
	if err != nil || !os.SameFile(st, fi) {
		root.Close()
		return nil, errSwapped
	}
	return root, nil
}

// readSmallIn reads name in root: not a link (nor a FIFO waited on), a regular file of the
// user's, at most max bytes, with no NUL. It gives the file's information too.
func readSmallIn(root *os.Root, name string, max int64) ([]byte, fs.FileInfo, error) {
	fi, err := root.Lstat(name)
	if err != nil {
		return nil, nil, err
	}
	if !fi.Mode().IsRegular() || !ownedByMe(fi) || fi.Size() > max {
		return nil, nil, errNotWorktree
	}
	f, err := root.OpenFile(name, os.O_RDONLY|noFollow, 0)
	if err != nil {
		return nil, nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, nil, err
	}
	if !os.SameFile(fi, st) || !st.Mode().IsRegular() || !ownedByMe(st) || st.Size() > max {
		return nil, nil, errNotWorktree
	}
	b, err := io.ReadAll(io.LimitReader(f, max+1))
	if err != nil {
		return nil, nil, err
	}
	if int64(len(b)) > max || bytes.IndexByte(b, 0) >= 0 {
		return nil, nil, errNotWorktree
	}
	return b, fi, nil
}

// oneLine is b's one line (an ending newline, and a carriage return before it, allowed)
// after prefix, not empty.
func oneLine(b []byte, prefix string) (string, bool) {
	s := string(b)
	s = strings.TrimSuffix(s, "\n")
	s = strings.TrimSuffix(s, "\r")
	if strings.ContainsAny(s, "\r\n") || !utf8.ValidString(s) {
		return "", false
	}
	s, ok := strings.CutPrefix(s, prefix)
	if !ok || s == "" || strings.TrimSpace(s) != s {
		return "", false
	}
	return s, true
}

// ValidBranch reports whether s is a branch's name yugao shows as planned (design.md 6 章):
// UTF-8 of 1 to 255 bytes, unchanged by termsafe.Visible, without spaces, ~^:?*[\ or
// control characters, not beginning with - nor beginning or ending with /, without .., @{
// nor //, not ending with .lock or ., with no element beginning with a dot.
func ValidBranch(s string) bool {
	if s == "" || len(s) > maxBranchBytes || !utf8.ValidString(s) || termsafe.Visible(s) != s {
		return false
	}
	if strings.ContainsFunc(s, func(r rune) bool { return r <= 0x20 || r == 0x7f || strings.ContainsRune(`~^:?*[\`, r) }) ||
		strings.ContainsFunc(s, func(r rune) bool { return r == 0x3000 || r == 0xa0 }) {
		return false
	}
	if strings.HasPrefix(s, "-") || strings.HasPrefix(s, "/") || strings.HasSuffix(s, "/") ||
		strings.Contains(s, "..") || strings.Contains(s, "@{") || strings.Contains(s, "//") ||
		strings.HasSuffix(s, ".lock") || strings.HasSuffix(s, ".") || s == "@" {
		return false
	}
	for _, p := range strings.Split(s, "/") {
		if strings.HasPrefix(p, ".") {
			return false
		}
	}
	return true
}
