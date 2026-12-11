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
	"runtime"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/termsafe"
)

// The worktrees of a registered repository, only read (openspec/changes/cross-planned
// design.md 2 章): those right under its worktrees' place whose gitfile, record
// (.git/worktrees/<id>) and HEAD all check out, found with Lstat and the reading of small
// files only. No git runs, nothing is made or written, no link is followed. A worktree
// is only where a branch's name is read: no store is ever opened from it.

// The bounds of looking for worktrees (design.md 2・6 章).
const (
	MaxWorktrees     = 50    // worktrees looked at in one repository
	worktreesRead    = 100   // entries read of the worktrees' place
	worktreesCounted = 10000 // entries of the place counted (those beyond worktreesRead as More)
	maxGitfile       = 1024  // a worktree's .git
	maxSmallRef      = 256   // a record's commondir and HEAD
	maxRecordGitdir  = 4096  // a record's gitdir (a path)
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
	// Head is the branch a bare repository's G/HEAD names ("" for the normal form, or when
	// it cannot be read): its worktree is not a planned PR (Planned).
	Head string
}

// Worktrees looks for the worktrees of the registered repository name under dir, its
// worktrees' place relative to it (ValidWorktrees), for at most a second. The repository
// is checked as CheckRepo checks it (its errors are given as they are). No place there is
// no worktree, and no error.
func (f *Folder) Worktrees(name, dir string) (Worktrees, error) {
	w, err := f.worktrees(name, dir)
	return w, worktreesErr(err)
}

// worktreesErr is err with no path in it: an error of the system (which spells the
// folder's path) is given as a fixed sentence.
func worktreesErr(err error) error {
	var re *RepoError
	switch {
	case err == nil, errors.As(err, &re), errors.Is(err, ErrMissing):
		return err
	case errors.Is(err, fs.ErrPermission):
		return &RepoError{tNoPermission}
	}
	return &RepoError{tDirUnreadable}
}

func (f *Folder) worktrees(name, dir string) (Worktrees, error) {
	if !ValidWorktrees(dir) {
		return Worktrees{}, &RepoError{tWorktreesUnusable}
	}
	if err := f.CheckRepo(name); err != nil {
		return Worktrees{}, err
	}
	// dir is relative (ValidWorktrees), so it is never form 3's absolute place: the home and
	// settings' folders are not needed to check it.
	return findWorktrees(f.RepoDir(name), dir, "", "")
}

// RepoWorktrees looks for the worktrees of the repository at dir (P, of any form, found
// again as FindRepo finds it) under place, for at most a second (design-bare.md 2 章):
//   - the normal form: place relative to P (ValidWorktrees), required;
//   - forms 1 and 2: "" or "." for right under P (the entry's place, when one is set, wins);
//   - form 3: an absolute path (2.1), required.
//
// For the bare forms Head is the branch G/HEAD names (design-bare.md 3 章). No place
// there is no worktree, and no error. Its errors spell no path. home (the user's home
// folder) and configDir (the settings' folder) are refused as form 3's place ("": none).
func RepoWorktrees(dir, place, home, configDir string) (Worktrees, error) {
	w, err := findWorktrees(dir, place, home, configDir)
	return w, worktreesErr(err)
}

// RepoWorktrees is RepoWorktrees with r's home folder and settings' folder.
func (r *Registry) RepoWorktrees(dir, place string) (Worktrees, error) {
	return RepoWorktrees(dir, place, r.home, r.dir)
}

func findWorktrees(dir, rel, home, configDir string) (Worktrees, error) {
	var out Worktrees
	r, err := FindRepo(dir)
	if err != nil {
		return out, err
	}
	var place string
	switch {
	case r.Form == FormNameGit:
		if rel == "" {
			return out, &RepoError{tNoPlace}
		}
		ok, err := absPlace(rel, home, configDir)
		if err != nil || !ok {
			return out, err
		}
		place = rel
	case r.Form.Bare() && (rel == "" || rel == "."):
		place = dir
	case !ValidWorktrees(rel):
		return out, &RepoError{tWorktreesUnusable}
	default:
		place = dir
		for _, p := range strings.Split(rel, "/") {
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
	}
	if resolveHook != nil {
		resolveHook()
	}
	// The real paths are that of the folder above the repository with the names checked
	// with Lstat above joined as they are (#99), as store/existing.go does: resolving the
	// links of the whole path now would follow a .git or a place made a link meanwhile
	// (to /net/<host>/…, say).
	real, err := realBelow(dir)
	if err != nil {
		return out, err
	}
	sub, err := filepath.Rel(dir, r.Common)
	if err != nil {
		return out, err
	}
	g := filepath.Join(real, sub)
	gfi, err := os.Lstat(g)
	if err != nil {
		return out, err
	}
	if gfi.Mode()&fs.ModeSymlink != 0 || !gfi.IsDir() || !ownedByMe(gfi) || (checkPerms && gfi.Mode().Perm()&0o022 != 0) {
		return out, errSwapped
	}
	if r.Form.Bare() {
		out.Head = headBranch(g)
	}
	names, more, err := readNames(place)
	if err != nil {
		return out, err
	}
	out.More = more
	b := wtBase{g: g, gfi: gfi, gits: []string{g, r.Common}, places: []string{place}}
	// Form 3's place is absolute with no link in it (absPlace): it is its real path.
	if r.Form != FormNameGit {
		rp := real
		if place != dir {
			rp = filepath.Join(real, filepath.FromSlash(rel))
		}
		if rp != place {
			b.places = append(b.places, rp)
		}
	}
	// The bare repository itself when it is right under the place (form 2's gitdir).
	skip := ""
	if filepath.Dir(r.Common) == place {
		skip = filepath.Base(r.Common)
	}
	deadline := time.Now().Add(worktreesBudget)
	for _, n := range names {
		if n == skip || strings.EqualFold(n, ".git") {
			continue
		}
		if len(out.List)+out.Excluded+out.NoBranch >= MaxWorktrees || time.Now().After(deadline) {
			out.More++
			continue
		}
		switch branch, err := worktreeBranch(b, filepath.Join(place, n), n); {
		case errors.Is(err, errNoBranch):
			out.NoBranch++
		case err != nil:
			out.Excluded++
		default:
			d := path.Join(rel, n)
			if r.Form == FormNameGit {
				d = filepath.Join(place, n)
			} else if rel == "" {
				d = n
			}
			out.List = append(out.List, Worktree{Dir: d, Branch: branch})
		}
	}
	return out, nil
}

// resolveHook, when set (by the tests), runs after the repository and its worktrees' place
// were checked with Lstat and before their real paths are found.
var resolveHook func()

// realBelow is dir (checked with Lstat, not a link) as a real path: the links of the
// folder above it resolved, its own name joined as it is.
func realBelow(dir string) (string, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	up, err := filepath.EvalSymlinks(filepath.Dir(abs))
	if err != nil {
		return "", err
	}
	return filepath.Join(up, filepath.Base(abs)), nil
}

// absPlace checks form 3's place p (design-bare.md 2.1): absolute, as filepath.Clean
// spells it, of visible characters, not /, the home folder, nor the settings' folder or
// inside it, every element a folder that is not a link, the last one the user's. A place
// not made yet is no place (false, no error); one of the wrong form is a *RepoError.
// home is the user's home folder and configDir the settings' folder ("": none).
func absPlace(p, home, configDir string) (bool, error) {
	if !validAbsPathSyntax(p) || isHome(p, home) || inDir(p, configDir) {
		return false, &RepoError{tWorktreesUnusable}
	}
	var elems []string
	for q := p; filepath.Dir(q) != q; q = filepath.Dir(q) {
		elems = append(elems, q)
	}
	for i := len(elems) - 1; i >= 0; i-- {
		fi, err := os.Lstat(elems[i])
		if errors.Is(err, fs.ErrNotExist) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		if fi.Mode()&fs.ModeSymlink != 0 || !fi.IsDir() {
			return false, &RepoError{tWorktreesUnusable}
		}
		if i == 0 && !ownedByMe(fi) {
			return false, &RepoError{tWorktreesUnusable}
		}
	}
	return true, nil
}

// headBranch is the branch G/HEAD names (at most 256 bytes, "ref: refs/heads/<b>"), ""
// when it cannot be read or names none.
func headBranch(g string) string {
	p := filepath.Join(g, "HEAD")
	fi, err := os.Lstat(p)
	if err != nil || !fi.Mode().IsRegular() || fi.Size() > maxSmallRef {
		return ""
	}
	b, err := readSmall(p, fi, maxSmallRef)
	if err != nil {
		return ""
	}
	s, ok := oneLine(b, "ref: refs/heads/")
	if !ok || !ValidBranch(s) {
		return ""
	}
	return s
}

// Planned are the worktrees that may be planned PRs (design-bare.md 3 章): all but those
// on Head, the branch a bare repository's HEAD names (it stands for the main work tree).
func (w Worktrees) Planned() []Worktree {
	if w.Head == "" {
		return w.List
	}
	var out []Worktree
	for _, x := range w.List {
		if x.Branch != w.Head {
			out = append(out, x)
		}
	}
	return out
}

// readNames are the names of at most worktreesRead entries of dir (not a link), sorted,
// those beginning with a dot left out, and how many more there are (those beyond, not
// beginning with a dot, counted up to worktreesCounted entries read).
func readNames(dir string) ([]string, int, error) {
	fi, err := os.Lstat(dir)
	if err != nil {
		return nil, 0, err
	}
	d, err := os.OpenFile(dir, os.O_RDONLY|noFollow, 0)
	if err != nil {
		return nil, 0, err
	}
	defer d.Close()
	st, err := d.Stat()
	if err != nil {
		return nil, 0, err
	}
	if !os.SameFile(fi, st) || !st.IsDir() {
		return nil, 0, errSwapped
	}
	entries, err := d.ReadDir(worktreesRead)
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, 0, err
	}
	var names []string
	for _, e := range entries {
		if !strings.HasPrefix(e.Name(), ".") {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	more := 0
	for read := len(entries); err == nil && read < worktreesCounted; {
		var rest []fs.DirEntry
		rest, err = d.ReadDir(min(worktreesRead, worktreesCounted-read))
		read += len(rest)
		for _, e := range rest {
			if !strings.HasPrefix(e.Name(), ".") {
				more++
			}
		}
	}
	return names, more, nil
}

// errNoBranch is a worktree whose HEAD names no branch (detached).
var errNoBranch = i18n.Errorf(tNoBranch)

// errNotWorktree is a folder that is not a worktree of the repository that checks out.
var errNotWorktree = i18n.Errorf(tNotWorktree)

// wtBase is what the worktrees of a repository are checked against: its git folder g
// (gfi, its links resolved), the spellings of the git folder (g, and the repository's
// .git as the folder spells it) and of the worktrees' place (as spelt, and its links
// resolved). A path read from a file is looked at (Stat) only when it is spelt as one of
// these: a path elsewhere (a Windows UNC path, autofs's /net/<host>) is never touched, so
// no connection is made to another machine.
type wtBase struct {
	g      string
	gfi    fs.FileInfo
	gits   []string
	places []string
}

// foldPaths is whether paths are compared without case (the file systems of macOS and
// Windows ignore it).
var foldPaths = runtime.GOOS == "darwin" || runtime.GOOS == "windows"

// samePath reports whether a and b are spelt as the same path.
func samePath(a, b string) bool {
	if foldPaths {
		return strings.EqualFold(a, b)
	}
	return a == b
}

// spelt reports whether p is spelt as one of the folders dirs, joined with elems.
func spelt(p string, dirs []string, elems ...string) bool {
	for _, d := range dirs {
		if samePath(p, filepath.Join(append([]string{d}, elems...)...)) {
			return true
		}
	}
	return false
}

// worktreeBranch is the branch of w, named n, a worktree of the repository b, checked as
// design.md 2 章 says.
func worktreeBranch(b wtBase, w, n string) (string, error) {
	g, gfi := b.g, b.gfi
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
	if !ValidName(id) || !spelt(p, b.gits, "worktrees", id) || !sameAs(filepath.Dir(filepath.Dir(p)), gfi) {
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
	bs, _, err := readSmallIn(root, "commondir", maxSmallRef)
	if err != nil {
		return "", errNotWorktree
	}
	c, ok := oneLine(bs, "")
	if !ok {
		return "", errNotWorktree
	}
	if cp := resolveIn(a, c); !spelt(cp, b.gits) || !sameAs(cp, gfi) {
		return "", errNotWorktree
	}
	// gitdir names the worktree's .git back: a record written in .git/worktrees for a
	// folder elsewhere does not give that folder. Its folder is compared too, so that a
	// hard link to another worktree's gitfile is not that worktree.
	bs, _, err = readSmallIn(root, "gitdir", maxRecordGitdir)
	if err != nil {
		return "", errNotWorktree
	}
	back, ok := oneLine(bs, "")
	if !ok {
		return "", errNotWorktree
	}
	bp := resolveIn(a, back)
	if !spelt(bp, b.places, n, ".git") || !sameAsL(bp, dotgit) || !sameAs(filepath.Dir(bp), wfi) {
		return "", errNotWorktree
	}
	bs, _, err = readSmallIn(root, "HEAD", maxSmallRef)
	if err != nil {
		return "", errNotWorktree
	}
	head, ok := oneLine(bs, "")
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

// statPath and lstatPath look at a path read from a file (variables for the tests, which
// watch that no path elsewhere is looked at).
var statPath, lstatPath = os.Stat, os.Lstat

// sameAs reports whether p (its links followed) is the file fi describes.
func sameAs(p string, fi fs.FileInfo) bool {
	st, err := statPath(p)
	return err == nil && os.SameFile(st, fi)
}

// sameAsL reports whether p (its last element not followed) is the file fi describes.
func sameAsL(p string, fi fs.FileInfo) bool {
	st, err := lstatPath(p)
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
		strings.ContainsFunc(s, unicode.IsSpace) {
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
