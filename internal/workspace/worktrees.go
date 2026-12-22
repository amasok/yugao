package workspace

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/safefile"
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
	// Unusable is how many places written were left out as of the wrong form, a link,
	// another's or unreadable (openspec/changes/archive/2026-12-15-mcp-repos-bare design.md 3 章 の 2).
	Unusable int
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
	return f.p.findWorktrees(f.RepoDir(name), Places{dir}, "", "", "")
}

// RepoWorktrees looks for the worktrees of the repository at dir (P, of any form, found
// again as FindRepo finds it) in places, for at most a second in all
// (openspec/changes/archive/2026-12-15-mcp-repos-bare design.md 1・3 章):
//   - the normal form: one place relative to P (ValidWorktrees), required;
//   - forms 1 and 2: always right under P, then the places written ("." is right under P;
//     relative to P, or absolute);
//   - form 3: the absolute places written, at least one.
//
// For the bare forms Head is the branch G/HEAD names (design-bare.md 3 章). A place not
// there has no worktree, and is no error; one of the wrong form, a link, another's or
// unreadable is left out and counted in Unusable. Its errors spell no path. home (the
// user's home folder) and configDir (the settings' folder) are refused as an absolute
// place, and so is one that holds them ("": none).
func RepoWorktrees(dir string, places Places, home, configDir string) (Worktrees, error) {
	w, err := osProbe().findWorktrees(dir, places, home, configDir, "")
	return w, worktreesErr(err)
}

// RepoWorktrees is RepoWorktrees with r's home folder, settings' folder and state folder.
func (r *Registry) RepoWorktrees(dir string, places Places) (Worktrees, error) {
	w, err := r.p.findWorktrees(dir, places, r.home, r.dir, r.state)
	return w, worktreesErr(err)
}

// PlaceDirs are the real folders the worktrees of the repository at dir are looked for in
// (RepoWorktrees): what a merge's cleanup may remove one under (#258). A place left out
// there (not there, a link, another's) is not among them.
func (r *Registry) PlaceDirs(dir string, places Places) ([]string, error) {
	f, err := r.p.findRepo(dir)
	if err != nil {
		return nil, worktreesErr(err)
	}
	list, _, err := r.p.places(f, dir, places, r.home, []string{r.dir, r.state})
	if err != nil {
		return nil, worktreesErr(err)
	}
	var out []string
	for _, pl := range list {
		real, err := filepath.EvalSymlinks(pl.dir)
		if err != nil {
			continue
		}
		// The folder looked at, not one put in its place meanwhile.
		if fi, err := os.Lstat(real); err == nil && os.SameFile(fi, pl.fi) {
			out = append(out, real)
		}
	}
	return out, nil
}

// wtPlace is a place worktrees are looked for in.
type wtPlace struct {
	dir string // as spelt (absolute)
	rel string // as written when relative to P ("" right under P, or absolute)
	abs bool   // written as an absolute path: read as design.md 3 章 の 5 says
	fi  fs.FileInfo
}

// places are the places of repository r at dir to look in (design.md 3 章 の 2), in order,
// the same folder once, and how many were left out (Unusable). A form the places do not
// fit is an error.
func (pr *probe) places(r Found, dir string, places Places, home string, refused []string) ([]wtPlace, int, error) {
	switch {
	case len(places) > MaxPlaces:
		return nil, 0, &RepoError{tWorktreesUnusable}
	case r.Form == FormNameGit && len(places) == 0:
		return nil, 0, &RepoError{tNoPlace}
	case !r.Form.Bare() && (len(places) != 1 || !ValidWorktrees(places[0])):
		return nil, 0, &RepoError{tWorktreesUnusable}
	}
	var list []wtPlace
	if r.Form.Bare() && r.Form != FormNameGit {
		fi, err := os.Lstat(dir)
		if err != nil {
			return nil, 0, err
		}
		list = append(list, wtPlace{dir: dir, fi: fi})
	}
	unusable := 0
	for _, p := range places {
		pl, ok, err := pr.place(r, dir, p, home, refused)
		if err != nil {
			unusable++
			continue
		}
		if !ok || slices.ContainsFunc(list, func(o wtPlace) bool { return os.SameFile(o.fi, pl.fi) }) {
			continue
		}
		list = append(list, pl)
	}
	if r.Form == FormNameGit && len(list) == 0 && unusable > 0 {
		return nil, unusable, &RepoError{tWorktreesUnusable}
	}
	return list, unusable, nil
}

// place is the place p written for repository r at dir: ok is false when it is not there,
// or is not a place of the user's when relative (no worktree is looked for there, as
// before); an error is a place left out (Unusable).
func (pr *probe) place(r Found, dir, p, home string, refused []string) (wtPlace, bool, error) {
	switch {
	case p == ".":
		if !r.Form.Bare() || r.Form == FormNameGit {
			return wtPlace{}, false, &RepoError{tWorktreesUnusable}
		}
		return wtPlace{}, false, nil // right under P, looked in always
	case filepath.IsAbs(p) || r.Form == FormNameGit:
		fi, err := pr.absPlace(p, home, refused...)
		if err != nil || fi == nil {
			return wtPlace{}, false, err
		}
		return wtPlace{dir: p, abs: true, fi: fi}, true, nil
	case !ValidWorktrees(p):
		return wtPlace{}, false, &RepoError{tWorktreesUnusable}
	}
	place := dir
	var fi fs.FileInfo
	for _, e := range strings.Split(p, "/") {
		place = filepath.Join(place, e)
		var err error
		fi, err = os.Lstat(place)
		if errors.Is(err, fs.ErrNotExist) {
			return wtPlace{}, false, nil
		}
		if err != nil {
			return wtPlace{}, false, err
		}
		if fi.Mode()&fs.ModeSymlink != 0 || !fi.IsDir() || !pr.mine(fi) {
			return wtPlace{}, false, nil // not a place of the user's: no worktree is looked for there
		}
	}
	return wtPlace{dir: place, rel: p, fi: fi}, true, nil
}

func (pr *probe) findWorktrees(dir string, places Places, home, configDir, stateDir string) (Worktrees, error) {
	var out Worktrees
	r, err := pr.findRepo(dir)
	if err != nil {
		return out, err
	}
	list, unusable, err := pr.places(r, dir, places, home, []string{configDir, stateDir})
	out.Unusable = unusable
	if err != nil {
		return out, err
	}
	if pr.resolved != nil {
		pr.resolved()
	}
	// The real paths are that of the folder above the repository with the names checked
	// with Lstat above joined as they are (#99), as store/existing.go does: resolving the
	// links of the whole path now would follow a .git or a place made a link meanwhile
	// (to /net/<host>/…, say).
	real, err := realBelow(dir)
	if err != nil {
		return out, err
	}
	sub, err := filepath.Rel(dir, r.Common.String())
	if err != nil {
		return out, err
	}
	g := filepath.Join(real, sub)
	gfi, err := os.Lstat(g)
	if err != nil {
		return out, err
	}
	if gfi.Mode()&fs.ModeSymlink != 0 || !gfi.IsDir() || !pr.mine(gfi) || (checkPerms && gfi.Mode().Perm()&0o022 != 0) {
		return out, errSwapped
	}
	if r.Form.Bare() {
		out.Head = pr.headBranch(g)
	}
	gits := []string{g, r.Common.String()}
	deadline := time.Now().Add(pr.budget)
	for i, pl := range list {
		var names []string
		var more int
		if pl.abs {
			names, more, err = pr.readCandidates(pl, gits, deadline)
		} else {
			names, more, err = readNames(pl.dir)
		}
		if err != nil {
			if !r.Form.Bare() || (i == 0 && pl.rel == "" && !pl.abs) {
				return out, err // the normal form's one place, or P itself
			}
			out.Unusable++
			continue
		}
		out.More += more
		b := wtBase{g: g, gfi: gfi, gits: gits, places: []string{pl.dir}}
		// An absolute place has no link in it (absPlace): it is its real path.
		if !pl.abs {
			rp := real
			if pl.rel != "" {
				rp = filepath.Join(real, filepath.FromSlash(pl.rel))
			}
			if rp != pl.dir {
				b.places = append(b.places, rp)
			}
		}
		// The bare repository itself when it is right under the place (form 2's gitdir).
		skip := ""
		if filepath.Dir(r.Common.String()) == pl.dir {
			skip = filepath.Base(r.Common.String())
		}
		for _, n := range names {
			if n == skip || strings.EqualFold(n, ".git") {
				continue
			}
			if len(out.List)+out.Excluded+out.NoBranch >= MaxWorktrees || time.Now().After(deadline) {
				out.More++
				continue
			}
			switch branch, err := pr.worktreeBranch(b, filepath.Join(pl.dir, n), n); {
			case errors.Is(err, errNoBranch):
				out.NoBranch++
			case err != nil:
				out.Excluded++
			case strings.HasPrefix(branch, fixBranchPrefix):
				// A fix's worktree (yugao's own): not a planned PR, and not counted.
			default:
				d := n
				switch {
				case pl.abs:
					d = filepath.Join(pl.dir, n)
				case pl.rel != "":
					d = path.Join(pl.rel, n)
				}
				out.List = append(out.List, Worktree{Dir: d, Branch: branch})
			}
		}
	}
	return out, nil
}

// readCandidates are the names in the absolute place pl, sorted, of the folders (not
// links) whose .git is a regular file whose gitdir line is spelt as a record of the git
// folder gits name (design.md 3 章 の 5), of at most worktreesCounted entries read, and
// how many more may be (1 when there are more entries, or the time ran out). Nothing
// else is checked here, and nothing spelt in a file is looked at: those found are checked
// as every worktree is (worktreeBranch).
func (pr *probe) readCandidates(pl wtPlace, gits []string, deadline time.Time) ([]string, int, error) {
	root, err := openRootAt(pl.dir, pl.fi)
	if err != nil {
		return nil, 0, err
	}
	defer root.Close()
	d, err := root.Open(".")
	if err != nil {
		return nil, 0, err
	}
	defer d.Close()
	var names []string
	more, read := 0, 0
	for read < worktreesCounted {
		es, rerr := d.ReadDir(min(worktreesRead, worktreesCounted-read))
		read += len(es)
		for _, e := range es {
			n := e.Name()
			if strings.HasPrefix(n, ".") || e.Type()&fs.ModeSymlink != 0 || !e.IsDir() {
				continue // a link is not followed (/net/<host>, /Volumes)
			}
			names = append(names, n)
		}
		if errors.Is(rerr, io.EOF) || (rerr == nil && len(es) == 0) {
			break
		}
		if rerr != nil {
			return nil, 0, rerr
		}
	}
	if read >= worktreesCounted {
		if extra, _ := d.ReadDir(1); len(extra) > 0 {
			more = 1
		}
	}
	sort.Strings(names)
	var out []string
	for _, n := range names {
		if time.Now().After(deadline) {
			return out, more + 1, nil
		}
		if !ValidName(n) {
			continue
		}
		fi, err := root.Lstat(n)
		if err != nil || fi.Mode()&fs.ModeSymlink != 0 || !fi.IsDir() {
			continue
		}
		b, _, err := pr.readSmallIn(root, filepath.Join(n, ".git"), maxGitfile)
		if err != nil {
			continue
		}
		p, ok := oneLine(b, "gitdir: ")
		if !ok {
			continue
		}
		p = resolveIn(filepath.Join(pl.dir, n), p)
		if id := filepath.Base(p); !ValidName(id) || !spelt(p, gits, "worktrees", id) {
			continue
		}
		out = append(out, n)
	}
	return out, more, nil
}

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

// absPlace checks an absolute place p (design-bare.md 2.1, openspec/changes/
// mcp-repos-bare design.md 2・3 章): absolute, as filepath.Clean spells it, of visible
// characters, not /, the home folder, nor one of the refused folders (the settings' and
// the state's), inside one or holding one, every element a folder that is not a link, the
// last one the user's. It gives the last element as looked at; a place not made yet is no
// place (nil, no error); one of the wrong form is a *RepoError. home is the user's home
// folder ("": none; so is a refused folder "").
func (pr *probe) absPlace(p, home string, refused ...string) (fs.FileInfo, error) {
	if !validAbsPlace(p, home, refused...) {
		return nil, &RepoError{tWorktreesUnusable}
	}
	var elems []string
	for q := p; filepath.Dir(q) != q; q = filepath.Dir(q) {
		elems = append(elems, q)
	}
	var fi fs.FileInfo
	for i := len(elems) - 1; i >= 0; i-- {
		var err error
		fi, err = os.Lstat(elems[i])
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		if fi.Mode()&fs.ModeSymlink != 0 || !fi.IsDir() {
			return nil, &RepoError{tWorktreesUnusable}
		}
		if i == 0 && !pr.mine(fi) {
			return nil, &RepoError{tWorktreesUnusable}
		}
	}
	return fi, nil
}

// validAbsPlace reports whether p is spelt as an absolute place may be: validAbsPathSyntax,
// not the home folder, neither inside nor holding one of the refused folders.
func validAbsPlace(p, home string, refused ...string) bool {
	if !validAbsPathSyntax(p) || isHome(p, home) {
		return false
	}
	for _, d := range refused {
		if inDir(p, d) || holds(p, d) {
			return false
		}
	}
	return true
}

// holds reports whether the folder p (or its real path) holds dir (or its real path).
func holds(p, dir string) bool {
	if dir == "" {
		return false
	}
	rp := realPath(p)
	for _, d := range []string{dir, realPath(dir)} {
		if within(d, p) || within(d, rp) {
			return true
		}
	}
	return false
}

// ErrPlaceMany is more places than MaxPlaces, ErrPlaceForm places that do not fit the
// repository's form (design.md 1・2 章): the caller shows its own words for them.
var (
	ErrPlaceMany = i18n.Errorf(tPlaceMany, MaxPlaces)
	ErrPlaceForm = i18n.Errorf(tPlaceForm)
)

// CheckPlaces checks places before they are written for a repository of form
// (design.md 2 章): none is the default again; at most MaxPlaces (ErrPlaceMany), each of
// the form ValidEntryWorktrees says and not "" (tBadWorktrees); the normal form takes one
// relative place, form 3 absolute ones only (ErrPlaceForm); an absolute place may not be
// the home folder nor be inside or hold the settings' or the state's folder
// (tWorktreesUnusable). Nothing is looked at but the paths' spelling (and their links).
func CheckPlaces(form Form, places Places, home, configDir, stateDir string) error {
	if len(places) > MaxPlaces {
		return ErrPlaceMany
	}
	for _, p := range places {
		if p == "" || !ValidEntryWorktrees(p, home) {
			return i18n.Errorf(tBadWorktrees, termsafe.Visible(p))
		}
	}
	for _, p := range places {
		switch {
		case !form.Bare() && (len(places) > 1 || !ValidWorktrees(p)):
			return ErrPlaceForm
		case form == FormNameGit && !filepath.IsAbs(p):
			return ErrPlaceForm
		case filepath.IsAbs(p) && !validAbsPlace(p, home, configDir, stateDir):
			return &RepoError{tWorktreesUnusable}
		}
	}
	return nil
}

// headBranch is the branch G/HEAD names (at most 256 bytes, "ref: refs/heads/<b>"), ""
// when it cannot be read or names none.
func (pr *probe) headBranch(g string) string {
	p := filepath.Join(g, "HEAD")
	fi, err := os.Lstat(p)
	if err != nil || !fi.Mode().IsRegular() || fi.Size() > maxSmallRef {
		return ""
	}
	b, err := pr.readSmall(p, fi, maxSmallRef)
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

// fixBranchPrefix is review.FixBranchPrefix (workspace reads no domain package): the
// worktrees of the fixes yugao makes (openspec/changes/archive/2026-12-17-tui-redesign design-agent.md 5.1)
// are never planned PRs, so they are not listed.
const fixBranchPrefix = "yugao/fix-"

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
func (pr *probe) worktreeBranch(b wtBase, w, n string) (string, error) {
	g, gfi := b.g, b.gfi
	if !ValidName(n) || termsafe.Visible(n) != n {
		return "", errNotWorktree
	}
	wfi, err := os.Lstat(w)
	if err != nil || wfi.Mode()&fs.ModeSymlink != 0 || !wfi.IsDir() || !pr.mine(wfi) {
		return "", errNotWorktree
	}
	// The worktree's gitfile names a record of g's.
	wroot, err := openRootAt(w, wfi)
	if err != nil {
		return "", errNotWorktree
	}
	gitfile, dotgit, err := pr.readSmallIn(wroot, ".git", maxGitfile)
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
	if !ValidName(id) || !spelt(p, b.gits, "worktrees", id) || !pr.sameAs(filepath.Dir(filepath.Dir(p)), gfi) {
		return "", errNotWorktree
	}
	// The record, taken from g (not from the path the gitfile spells).
	wts := filepath.Join(g, "worktrees")
	if _, err := pr.privateDir(wts); err != nil {
		return "", errNotWorktree
	}
	a := filepath.Join(wts, id)
	afi, err := pr.privateDir(a)
	if err != nil {
		return "", errNotWorktree
	}
	root, err := openRootAt(a, afi)
	if err != nil {
		return "", errNotWorktree
	}
	defer root.Close()
	// commondir names g back: a record of another repository's .git does not.
	bs, _, err := pr.readSmallIn(root, "commondir", maxSmallRef)
	if err != nil {
		return "", errNotWorktree
	}
	c, ok := oneLine(bs, "")
	if !ok {
		return "", errNotWorktree
	}
	if cp := resolveIn(a, c); !spelt(cp, b.gits) || !pr.sameAs(cp, gfi) {
		return "", errNotWorktree
	}
	// gitdir names the worktree's .git back: a record written in .git/worktrees for a
	// folder elsewhere does not give that folder. Its folder is compared too, so that a
	// hard link to another worktree's gitfile is not that worktree.
	bs, _, err = pr.readSmallIn(root, "gitdir", maxRecordGitdir)
	if err != nil {
		return "", errNotWorktree
	}
	back, ok := oneLine(bs, "")
	if !ok {
		return "", errNotWorktree
	}
	bp := resolveIn(a, back)
	if !spelt(bp, b.places, n, ".git") || !pr.sameAsL(bp, dotgit) || !pr.sameAs(filepath.Dir(bp), wfi) {
		return "", errNotWorktree
	}
	bs, _, err = pr.readSmallIn(root, "HEAD", maxSmallRef)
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

// sameAs reports whether p (its links followed) is the file fi describes. p is a path read
// from a file: it is looked at with pr.stat (the tests watch that no path elsewhere is).
func (pr *probe) sameAs(p string, fi fs.FileInfo) bool {
	st, err := pr.stat(p)
	return err == nil && os.SameFile(st, fi)
}

// sameAsL reports whether p (its last element not followed) is the file fi describes.
func (pr *probe) sameAsL(p string, fi fs.FileInfo) bool {
	st, err := pr.lstat(p)
	return err == nil && os.SameFile(st, fi)
}

// privateDir checks that p is a folder of the user's, not a link, that neither the
// group nor others may write.
func (pr *probe) privateDir(p string) (fs.FileInfo, error) {
	fi, err := os.Lstat(p)
	if err != nil {
		return nil, err
	}
	if fi.Mode()&fs.ModeSymlink != 0 || !fi.IsDir() || !pr.mine(fi) || (checkPerms && fi.Mode().Perm()&0o022 != 0) {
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
func (pr *probe) readSmallIn(root *os.Root, name string, max int64) ([]byte, fs.FileInfo, error) {
	return safefile.ReadIn(root, name, pr.smallPolicy(max, errNotWorktree))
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
