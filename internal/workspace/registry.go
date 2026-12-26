package workspace

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/pelletier/go-toml/v2"

	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/termsafe"
)

// The host's one registration of repositories (openspec/changes/archive/2026-12-14-ghq-anywhere design.md 1
// 章): repos.toml in the settings' folder, which a sandbox cannot write. While there is
// none, the one folders.toml holds is used as it is, only read (1.3); the first write
// makes repos.toml from it, under the lock.

// The registration's file and its lock, in the settings' folder.
const (
	ReposFile     = "repos.toml"
	reposLockName = "repos.lock"
)

// The bounds of the registration (design.md 1.1・7 章).
const (
	MaxRegistry  = 1000
	reposVersion = 1
)

// MaxPlaces is how many places of worktrees an entry may have (openspec/changes/
// mcp-repos-bare design.md 1 章), counted as written.
const MaxPlaces = 8

// Places are where a registered repository's worktrees are, in the order written (none
// for the default): each "." , a relative ValidWorktrees, or an absolute path.
type Places []string

// Entry is a registered repository: its GitHub owner/name ("" when it is none) and the
// real path of its folder P chosen when it was registered ("" when it is not here).
// Worktrees is where its worktrees are (none for the default).
type Entry struct {
	GitHub    string
	Path      string
	Worktrees Places
	// Duplicate is set by Load when another entry's path is the same repository (the same
	// common directory): neither is read (design.md 1.1).
	Duplicate bool
}

// Key is the entry's key: its path, else its GitHub owner/name.
func (e Entry) Key() string {
	if e.Path != "" {
		return e.Path
	}
	return e.GitHub
}

// Registry is the registration kept in the settings' folder dir.
type Registry struct {
	dir  string
	home string // the user's home folder ("": none), refused as an entry's path
	// state is yugao's state folder ("": not known): an absolute place of worktrees that
	// holds it is not looked in (openspec/changes/archive/2026-12-15-mcp-repos-bare design.md 2 章).
	state string
	p     *probe // how its files and the entries' folders are looked at
}

// WithStateDir has r refuse also the places of worktrees that hold yugao's state folder
// dir, and gives r.
func (r *Registry) WithStateDir(dir string) *Registry {
	r.state = dir
	return r
}

// NewRegistry is the registration kept in dir ($XDG_CONFIG_HOME/yugao), for the user whose
// home folder is home ("" when there is none).
func NewRegistry(dir, home string) *Registry {
	return &Registry{dir: dir, home: home, p: osProbe()}
}

// Unmovable is what of folders.toml cannot be moved into repos.toml (design.md 1.3).
type Unmovable struct {
	// Unusable says why folders.toml may not be used at all ("" when it may).
	Unusable string
	// Over are the entries beyond MaxRegistry; Bad those that do not fit repos.toml's
	// rules (or folders.toml's own); SamePath those whose path was there already.
	Over, Bad, SamePath int
	// Inside: the settings' folder is in one of the repositories registered (counted in Bad).
	Inside bool
}

// Count is how many entries cannot be moved (Unusable is not counted).
func (u Unmovable) Count() int { return u.Over + u.Bad + u.SamePath }

// Any reports whether anything cannot be moved.
func (u Unmovable) Any() bool { return u.Unusable != "" || u.Count() > 0 }

// Entries are the registration as read.
type Entries struct {
	Repos []Entry
	// Planned is [planned] worktrees, the default place of the worktrees of the normal
	// form ("" when none is set or the one set may not be used).
	Planned string
	// Skipped is how many entries were not read (of the wrong form, beyond the bounds).
	Skipped int
	// Refused says why the registration may not be used ("" when it may).
	Refused string
	// FromFolders is set while there is no repos.toml: Repos were made from folders.toml,
	// and Unmovable is what of it could not be.
	FromFolders bool
	Unmovable   Unmovable
}

// The file's form.
type reposDoc struct {
	Version int          `toml:"version"`
	Planned *plannedDoc  `toml:"planned,omitempty"`
	Repo    []reposEntry `toml:"repo"`
}

type plannedDoc struct {
	Worktrees string `toml:"worktrees,omitempty"`
}

type reposEntry struct {
	GitHub string `toml:"github,omitempty"`
	Path   string `toml:"path,omitempty"`
	// Worktrees is a string (one place) or an array of strings (design.md 1 章): read
	// with placesOf, written with placesValue.
	Worktrees any `toml:"worktrees,omitempty"`
}

// placesOf are the places v (an entry's worktrees as read) holds: none for nothing or "",
// one for a string, those of an array of at most MaxPlaces non-empty strings. Another type,
// an empty string in an array or more than MaxPlaces is not of the form (false).
func placesOf(v any) (Places, bool) {
	var all []string
	switch x := v.(type) {
	case nil:
		return nil, true
	case string:
		if x == "" {
			return nil, true
		}
		return Places{x}, true
	case []string:
		all = x
	case []any:
		for _, it := range x {
			s, ok := it.(string)
			if !ok {
				return nil, false
			}
			all = append(all, s)
		}
	default:
		return nil, false
	}
	if len(all) > MaxPlaces {
		return nil, false
	}
	var out Places
	for _, s := range all {
		if s == "" {
			return nil, false
		}
		if !slices.ContainsFunc(out, func(o string) bool { return samePath(o, s) }) {
			out = append(out, s)
		}
	}
	return out, true
}

// placesValue is how ps is written (design.md 1 章): nothing for none, a string for one,
// an array for more.
func placesValue(ps Places) any {
	switch len(ps) {
	case 0:
		return nil
	case 1:
		return ps[0]
	}
	return []string(slices.Clone(ps))
}

// ValidRepoGitHub reports whether s may be an entry's github (design.md 1.1): ValidGitHub,
// and a name not ending with .git in any case (not to be taken for form 3's name.git).
func ValidRepoGitHub(s string) bool {
	return ValidGitHub(s) && !strings.HasSuffix(strings.ToLower(s), ".git")
}

// ValidEntryWorktrees reports whether s may be an entry's worktrees (design.md 1.1): ""
// (none), ".", a relative ValidWorktrees, or an absolute path as filepath.Clean spells it
// that is not / nor the home folder (form 3's place, design-bare.md 2.1; the settings'
// folder is checked by Registry and when read). home is the user's home folder ("": none).
func ValidEntryWorktrees(s, home string) bool {
	switch {
	case s == "" || s == "." || ValidWorktrees(s):
		return true
	case filepath.IsAbs(s):
		return validAbsPathSyntax(s) && !isHome(s, home)
	}
	return false
}

// validAbsPathSyntax reports whether p is an absolute path as filepath.Clean spells it,
// not /, of visible characters without control characters.
func validAbsPathSyntax(p string) bool {
	return filepath.IsAbs(p) && filepath.Clean(p) == p && filepath.Dir(p) != p &&
		termsafe.Visible(p) == p && !hasControl(p)
}

// isHome reports whether p (or its real path) is the user's home folder home (never when
// home is "": there is no home folder).
func isHome(p, home string) bool {
	if home == "" {
		return false
	}
	return samePath(filepath.Clean(home), p) || samePath(realPath(home), realPath(p))
}

// inDir reports whether p (or its real path) is dir (or its real path) or inside it.
func inDir(p, dir string) bool {
	if dir == "" {
		return false
	}
	rp := realPath(p) // a link on the way may lead into dir
	for _, d := range []string{dir, realPath(dir)} {
		if within(p, d) || within(rp, d) {
			return true
		}
	}
	return false
}

// validPath reports whether p may be an entry's path (design.md 1.1): absolute, as
// filepath.Clean spells it, of visible characters, not / nor the home folder, not the
// settings' folder nor in it.
func (r *Registry) validPath(p string) bool {
	return validAbsPathSyntax(p) && !isHome(p, r.home) && !inDir(p, r.dir)
}

// validEntryWorktrees reports whether s may be an entry's worktrees in r: "" (none), ".",
// a relative ValidWorktrees, or an absolute path that also passes validPath (not /, the
// home folder, nor the settings' folder or inside it).
func (r *Registry) validEntryWorktrees(s string) bool {
	if s == "" || s == "." || ValidWorktrees(s) {
		return true
	}
	return r.validPath(s)
}

// hasControl reports whether s holds a control character (a newline, ESC, DEL).
func hasControl(s string) bool {
	return strings.ContainsFunc(s, func(c rune) bool { return c < 0x20 || c == 0x7f })
}

// insideAny is why the registration may not be used when the settings' folder is in one
// of the paths (a sandbox can write there), "" when it is not.
func (r *Registry) insideAny(es []Entry) string {
	if r.dir == "" {
		return ""
	}
	dirs := []string{r.dir, realPath(r.dir)}
	for _, e := range es {
		if e.Path == "" {
			continue
		}
		rp := realPath(e.Path)
		for _, d := range dirs {
			if within(d, e.Path) || within(d, rp) {
				// No path: the reason reaches an agent (get_status's planned.reason).
				return tSettingsInRepo.In(i18n.Default())
			}
		}
	}
	return ""
}

// Load reads the registration: repos.toml, or while there is none what folders.toml
// holds (FromFolders, only read). No settings' folder or no file is no registration. A
// repos.toml that may not be used (a link, another user's, writable by others, too large,
// not TOML, the settings' folder in a registered path) is Refused, with no repositories.
func (r *Registry) Load() (Entries, error) {
	d, err := r.read()
	if errors.Is(err, fs.ErrNotExist) {
		es, u := r.fromFolders()
		out := Entries{Repos: es, FromFolders: true, Unmovable: u}
		r.p.markDuplicates(out.Repos)
		return out, nil
	}
	if err != nil {
		l := i18n.Default()
		return Entries{Refused: tReposUnreadable.F(l, termsafe.String(i18n.Message(l, baseOnly(err))))}, nil
	}
	out := r.entries(d)
	if why := r.insideAny(out.Repos); why != "" {
		return Entries{Refused: why}, nil
	}
	r.p.markDuplicates(out.Repos)
	return out, nil
}

// entries are d's entries, checked (design.md 1.1).
func (r *Registry) entries(d reposDoc) Entries {
	var out Entries
	if d.Planned != nil && d.Planned.Worktrees != "" {
		if ValidWorktrees(d.Planned.Worktrees) {
			out.Planned = d.Planned.Worktrees
		} else {
			out.Skipped++
		}
	}
	paths := map[string]bool{}
	githubs := map[string]bool{}
	for _, e := range d.Repo {
		x, ok := r.checkEntry(e)
		if !ok {
			out.Skipped++
			continue
		}
		if !r.unique(x, paths, githubs) {
			continue
		}
		if len(out.Repos) >= MaxRegistry {
			out.Skipped++
			continue
		}
		r.remember(x, paths, githubs)
		out.Repos = append(out.Repos, x)
	}
	return out
}

// checkEntry is e as an Entry, and whether it is of the right form.
func (r *Registry) checkEntry(e reposEntry) (Entry, bool) {
	x := Entry{GitHub: e.GitHub, Path: e.Path}
	ps, ok := placesOf(e.Worktrees)
	if !ok {
		return x, false
	}
	x.Worktrees = ps
	switch {
	case x.GitHub == "" && x.Path == "":
		return x, false
	case x.GitHub != "" && !ValidRepoGitHub(x.GitHub):
		return x, false
	case x.Path != "" && !r.validPath(x.Path):
		return x, false
	}
	for _, p := range ps {
		if !r.validEntryWorktrees(p) {
			return x, false
		}
	}
	return x, true
}

// unique reports whether x is not registered yet: the same path is the first one only,
// and so is the same github without a path.
func (r *Registry) unique(x Entry, paths, githubs map[string]bool) bool {
	if x.Path != "" {
		return !paths[pathKey(x.Path)]
	}
	return !githubs[strings.ToLower(x.GitHub)]
}

func (r *Registry) remember(x Entry, paths, githubs map[string]bool) {
	if x.Path != "" {
		paths[pathKey(x.Path)] = true
	} else {
		githubs[strings.ToLower(x.GitHub)] = true
	}
}

func pathKey(p string) string {
	if foldPaths {
		return strings.ToLower(p)
	}
	return p
}

// markDuplicates marks the entries whose paths are the same repository (their common
// directories the same file): neither is read.
func (p *probe) markDuplicates(es []Entry) {
	type seen struct {
		fi fs.FileInfo
		i  int
	}
	var all []seen
	for i := range es {
		if es[i].Path == "" {
			continue
		}
		f, err := p.findRepo(es[i].Path)
		if err != nil {
			continue
		}
		fi, err := os.Stat(f.Common.String())
		if err != nil {
			continue
		}
		for _, s := range all {
			if os.SameFile(s.fi, fi) {
				es[s.i].Duplicate = true
				es[i].Duplicate = true
			}
		}
		all = append(all, seen{fi, i})
	}
}

// read reads repos.toml: no settings' folder or no file is fs.ErrNotExist.
func (r *Registry) read() (reposDoc, error) {
	var d reposDoc
	fi, err := os.Lstat(r.dir)
	if err != nil {
		return d, err
	}
	if err := r.p.checkDir(fi); err != nil {
		return d, err
	}
	b, err := r.p.readFile(filepath.Join(r.dir, ReposFile))
	if err != nil {
		return d, err
	}
	if err := toml.Unmarshal(b, &d); err != nil {
		return d, fmt.Errorf("%s", termsafe.Clip(err.Error(), 200))
	}
	return d, nil
}

// fromFolders is the registration made from folders.toml (design.md 1.3), only read: an
// entry for each registered repository of each folder (MaxFolders × MaxRepos), and what
// of it could not be made.
func (r *Registry) fromFolders() ([]Entry, Unmovable) {
	var u Unmovable
	var d doc
	fi, err := os.Lstat(r.dir)
	if err == nil {
		err = r.p.checkDir(fi)
	}
	var b []byte
	if err == nil {
		b, err = r.p.readFile(filepath.Join(r.dir, FoldersFile))
	}
	if errors.Is(err, fs.ErrNotExist) {
		return nil, u
	}
	if err == nil {
		if uerr := toml.Unmarshal(b, &d); uerr != nil {
			err = fmt.Errorf("%s", termsafe.Clip(uerr.Error(), 200))
		}
	}
	if err != nil {
		l := i18n.Default()
		u.Unusable = termsafe.String(i18n.Message(l, err))
		return nil, u
	}
	var out []Entry
	paths := map[string]bool{}
	folders := map[string]bool{}
	for i, fd := range d.Folder {
		if i >= MaxFolders || !filepath.IsAbs(fd.Path) || filepath.Clean(fd.Path) != fd.Path || folders[fd.Path] {
			u.Bad += max(len(fd.Repo), 1)
			continue
		}
		folders[fd.Path] = true
		f := &Folder{dir: r.dir, path: fd.Path, p: r.p}
		inside := f.inside() != ""
		wt := fd.Worktrees
		if wt != "" && !ValidWorktrees(wt) {
			wt = ""
		}
		names := map[string]bool{}
		n := 0
		for _, rd := range fd.Repo {
			k := strings.ToLower(rd.Name)
			if ValidName(rd.Name) && r.insideAny([]Entry{{Path: filepath.Join(fd.Path, rd.Name)}}) != "" {
				u.Inside = true
			}
			if !ValidName(rd.Name) || names[k] || n >= MaxRepos || inside {
				u.Bad++
				continue
			}
			names[k] = true
			n++
			x := Entry{GitHub: rd.GitHub, Path: filepath.Join(fd.Path, rd.Name)}
			if wt != "" {
				x.Worktrees = Places{wt}
			}
			if x.GitHub != "" && !ValidRepoGitHub(x.GitHub) || !r.validPath(x.Path) || r.insideAny([]Entry{x}) != "" {
				u.Bad++
				continue
			}
			if paths[pathKey(x.Path)] {
				u.SamePath++
				continue
			}
			if len(out) >= MaxRegistry {
				u.Over++
				continue
			}
			paths[pathKey(x.Path)] = true
			out = append(out, x)
		}
	}
	return out, u
}

// UnmovableError is a first write refused because something of folders.toml cannot be
// moved and the caller did not say it may be left (design.md 1.3): show it, and write
// again with leave when the user says yes.
type UnmovableError struct{ Unmovable Unmovable }

func (e *UnmovableError) Error() string { return e.Localize(i18n.Default()) }

// Localize writes the error in l (i18n.Localizer).
func (e *UnmovableError) Localize(l i18n.Lang) string {
	u := e.Unmovable
	if u.Unusable != "" {
		return tFoldersUnusable.F(l, u.Unusable)
	}
	return tUnmovable.N(l, u.Count(), u.Count(), u.Over, u.Bad, u.SamePath)
}

// Add registers e (design.md 1.1): a path already registered, or a github without a path
// already registered without one, is left as it is. A path that is the same repository as
// another entry's is refused. leave says what of folders.toml cannot be moved may be left
// when this is the first write (else that is an *UnmovableError).
func (r *Registry) Add(e Entry, leave bool) error {
	if len(e.Worktrees) > MaxPlaces {
		return i18n.Errorf(tBadEntry, termsafe.Visible(e.Key()))
	}
	x, ok := r.checkEntry(reposEntry{GitHub: e.GitHub, Path: e.Path, Worktrees: placesValue(e.Worktrees)})
	if !ok {
		return i18n.Errorf(tBadEntry, termsafe.Visible(e.Key()))
	}
	if why := r.insideAny([]Entry{x}); why != "" {
		return errors.New(why)
	}
	return r.change(leave, func(d *reposDoc) error {
		var newFI fs.FileInfo
		if x.Path != "" {
			if f, err := r.p.findRepo(x.Path); err == nil {
				newFI, _ = os.Stat(f.Common.String())
			}
		}
		for _, have := range d.Repo {
			if x.Path != "" && have.Path != "" && pathKey(have.Path) == pathKey(x.Path) {
				return nil
			}
			if x.Path == "" && have.Path == "" && strings.EqualFold(have.GitHub, x.GitHub) {
				return nil
			}
			if newFI != nil && have.Path != "" {
				if f, err := r.p.findRepo(have.Path); err == nil {
					if fi, err := os.Stat(f.Common.String()); err == nil && os.SameFile(fi, newFI) {
						return i18n.Errorf(tSameRepo, termsafe.Visible(have.Path))
					}
				}
			}
		}
		if len(d.Repo) >= MaxRegistry {
			return i18n.Errorf(tTooManyEntries, MaxRegistry)
		}
		d.Repo = append(d.Repo, reposEntry{GitHub: x.GitHub, Path: x.Path, Worktrees: placesValue(x.Worktrees)})
		return nil
	})
}

// SetPath gives the GitHub repository gh, registered without a path before it was fetched
// (design-github.md 3 章), the path p where it was fetched: the entries of gh without a
// path are replaced by one with p (nothing more when p is registered already).
func (r *Registry) SetPath(gh, p string, leave bool) error {
	x, ok := r.checkEntry(reposEntry{GitHub: gh, Path: p})
	if !ok || gh == "" || p == "" {
		return i18n.Errorf(tBadEntry, termsafe.Visible(gh))
	}
	if why := r.insideAny([]Entry{x}); why != "" {
		return errors.New(why)
	}
	return r.change(leave, func(d *reposDoc) error {
		kept := d.Repo[:0]
		have := false
		for _, e := range d.Repo {
			if e.Path == "" && strings.EqualFold(e.GitHub, gh) {
				continue
			}
			have = have || (e.Path != "" && pathKey(e.Path) == pathKey(p))
			kept = append(kept, e)
		}
		d.Repo = kept
		if have {
			return nil
		}
		if len(d.Repo) >= MaxRegistry {
			return i18n.Errorf(tTooManyEntries, MaxRegistry)
		}
		d.Repo = append(d.Repo, reposEntry{GitHub: x.GitHub, Path: x.Path})
		return nil
	})
}

// Remove takes the entries whose key is key out of the registration.
func (r *Registry) Remove(key string, leave bool) error {
	return r.change(leave, func(d *reposDoc) error {
		kept := d.Repo[:0]
		for _, e := range d.Repo {
			x := Entry{GitHub: e.GitHub, Path: e.Path}
			if x.Key() != key {
				kept = append(kept, e)
			}
		}
		d.Repo = kept
		return nil
	})
}

// SetWorktrees sets where the worktrees of the entries whose key is key are: places, each
// ValidEntryWorktrees and not "", at most MaxPlaces (none, or one "", for the default).
// The places' fit to the repository's form is CheckPlaces's.
func (r *Registry) SetWorktrees(key string, places Places, leave bool) error {
	if len(places) == 1 && places[0] == "" {
		places = nil
	}
	if len(places) > MaxPlaces {
		return ErrPlaceMany
	}
	for _, p := range places {
		if p == "" || !r.validEntryWorktrees(p) {
			return i18n.Errorf(tBadWorktrees, termsafe.Visible(p))
		}
	}
	ps, _ := placesOf([]string(places))
	return r.change(leave, func(d *reposDoc) error {
		for i, e := range d.Repo {
			if (Entry{GitHub: e.GitHub, Path: e.Path}).Key() == key {
				d.Repo[i].Worktrees = placesValue(ps)
			}
		}
		return nil
	})
}

// SetPlanned sets [planned] worktrees, the default place of the normal form's worktrees
// (ValidWorktrees, or "" for none).
func (r *Registry) SetPlanned(dir string, leave bool) error {
	if dir != "" && !ValidWorktrees(dir) {
		return i18n.Errorf(tBadWorktrees, termsafe.Visible(dir))
	}
	return r.change(leave, func(d *reposDoc) error {
		if dir == "" {
			d.Planned = nil
		} else {
			d.Planned = &plannedDoc{Worktrees: dir}
		}
		return nil
	})
}

// change changes the registration with fn under the lock, through a temporary file
// renamed in place (design.md 1.1). When there is no repos.toml yet, it is made from
// folders.toml read again under the lock (design.md 1.3), which is left as it is; what
// of it cannot be moved is an *UnmovableError unless leave.
func (r *Registry) change(leave bool, fn func(*reposDoc) error) error {
	if err := os.MkdirAll(r.dir, 0o700); err != nil {
		return err
	}
	fi, err := os.Lstat(r.dir)
	if err != nil {
		return err
	}
	if err := r.p.checkDir(fi); err != nil {
		return err
	}
	unlock, err := lockFile(filepath.Join(r.dir, reposLockName))
	if err != nil {
		return err
	}
	defer unlock()
	d, err := r.read()
	switch {
	case errors.Is(err, fs.ErrNotExist):
		es, u := r.fromFolders()
		if u.Any() && !leave {
			return &UnmovableError{Unmovable: u}
		}
		d = reposDoc{}
		for _, e := range es {
			d.Repo = append(d.Repo, reposEntry{GitHub: e.GitHub, Path: e.Path, Worktrees: placesValue(e.Worktrees)})
		}
	case err != nil:
		return i18n.Errorf(tReposUnreadable, termsafe.ErrorText(err))
	}
	if why := r.insideAny(r.entries(d).Repos); why != "" {
		return errors.New(why)
	}
	if err := fn(&d); err != nil {
		return err
	}
	d.Version = reposVersion
	if why := r.insideAny(r.entries(d).Repos); why != "" {
		return errors.New(why)
	}
	b, err := toml.Marshal(d)
	if err != nil {
		return err
	}
	return writeFile(r.dir, ReposFile, append([]byte(tReposHeader.In(i18n.Default())), b...))
}

// Locate finds the folders of the GitHub repository gh under the roots of ghq
// (design.md 1.2): <root>/github.com/<owner>/<name> and <name>.git, the spelling as it
// is first, else ignoring case (the first 2,000 names of a folder read). Each found is
// checked as FindRepo checks it: Err says why one may not be used. The same folder found
// twice is given once.
func Locate(roots []string, gh string) []Located { return osProbe().locate(roots, gh) }

func (pr *probe) locate(roots []string, gh string) []Located {
	var out []Located
	if !ValidRepoGitHub(gh) {
		return nil
	}
	owner, name, _ := strings.Cut(gh, "/")
	var seen []fs.FileInfo
	for _, root := range roots {
		if !filepath.IsAbs(root) {
			continue
		}
		host, ok := pr.child(root, "github.com")
		if !ok {
			continue
		}
		od, ok := pr.child(host, owner)
		if !ok {
			continue
		}
		for _, n := range []string{name, name + ".git"} {
			p, ok := lookup(od, n)
			if !ok {
				continue
			}
			fi, err := os.Lstat(p)
			if err != nil {
				continue
			}
			dup := false
			for _, s := range seen {
				dup = dup || os.SameFile(s, fi)
			}
			if dup {
				continue
			}
			seen = append(seen, fi)
			f, err := pr.findRepo(p)
			out = append(out, Located{Path: p, Found: f, Err: worktreesErr(err)})
		}
	}
	return out
}

// Located is a folder Locate found: Err is why it may not be used (nil when it may).
type Located struct {
	Path  string
	Found Found
	Err   error
}

// maxFoldRead is how many names of a folder are read to match one ignoring case.
const maxFoldRead = 2000

// child is the folder name in dir (found by lookup) when it is a folder of the user's,
// not a link.
func (pr *probe) child(dir, name string) (string, bool) {
	p, ok := lookup(dir, name)
	if !ok {
		return "", false
	}
	fi, err := os.Lstat(p)
	if err != nil || fi.Mode()&fs.ModeSymlink != 0 || !fi.IsDir() || !pr.mine(fi) {
		return "", false
	}
	return p, true
}

// lookup is name in dir as the folder spells it: the name itself when dir holds it (or
// when it is there and dir has more names than are read), else the one name of the first
// maxFoldRead that is the same ignoring case.
func lookup(dir, name string) (string, bool) {
	names, more := foldNames(dir)
	exact := false
	var folded []string
	for _, n := range names {
		if n == name {
			exact = true
		} else if strings.EqualFold(n, name) {
			folded = append(folded, n)
		}
	}
	if exact {
		return filepath.Join(dir, name), true
	}
	if more {
		if _, err := os.Lstat(filepath.Join(dir, name)); err == nil && len(folded) == 0 {
			return filepath.Join(dir, name), true
		}
	}
	if len(folded) == 1 {
		return filepath.Join(dir, folded[0]), true
	}
	return "", false
}

// foldNames are the first maxFoldRead names of dir (not a link), sorted, and whether it
// has more.
func foldNames(dir string) ([]string, bool) {
	fi, err := os.Lstat(dir)
	if err != nil || fi.Mode()&fs.ModeSymlink != 0 || !fi.IsDir() {
		return nil, false
	}
	d, err := os.OpenFile(dir, os.O_RDONLY|noFollow, 0)
	if err != nil {
		return nil, false
	}
	defer d.Close()
	if st, err := d.Stat(); err != nil || !os.SameFile(fi, st) {
		return nil, false
	}
	names, err := d.Readdirnames(maxFoldRead)
	more := false
	if err == nil && len(names) == maxFoldRead {
		extra, _ := d.Readdirnames(1)
		more = len(extra) > 0
	}
	sort.Strings(names)
	return names, more
}
