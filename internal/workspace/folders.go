// Package workspace is the cross-repo view's side of the host (openspec/changes/archive/2026-12-05-cross-repo-view
// design.md 3-4 章): the registration of a folder's repositories in the host's settings
// (folders.toml, which a sandbox cannot write), and the folders right under the folder,
// looked at with Lstat only. It runs no git and writes nothing in the folder or the
// repositories.
//
// The registration of the whole host is repos.toml (registry.go), read and changed through
// Book (book.go); folders.toml is its old form, only read while there is no repos.toml.
// forms.go finds a repository's form (ordinary, or one of the bare ones), worktrees.go the
// worktrees of a registered repository, and scope.go the key of a repository shown outside
// (its registration's owner/name; one registered twice is not used). Locate (registry.go)
// finds a repository under ghq's roots when it is registered
// (openspec/changes/archive/2026-12-14-ghq-anywhere).
//
// Only internal/wire imports the package (ADR 0111).
package workspace

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/pelletier/go-toml/v2"

	"github.com/amasok/yugao/internal/filelock"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/safefile"
	"github.com/amasok/yugao/internal/termsafe"
)

// The registration's file and its lock, in the settings' folder.
const (
	FoldersFile = "folders.toml"
	lockName    = "folders.lock"
)

// The bounds of the registration (design.md 3.2).
const (
	MaxFile      = 1 << 20
	MaxFolders   = 100
	MaxRepos     = 100
	maxNameBytes = 255
	// maxWorktreesDepth is how many names the worktrees' place may have (design.md 1 章).
	maxWorktreesDepth = 3
	lockWait          = 5 * time.Second
)

// Repo is a registered repository: its name right under the folder, and its GitHub
// owner/name as chosen when it was registered ("" when it is none).
type Repo struct {
	Name   string
	GitHub string
}

// Registration is a folder's registration.
type Registration struct {
	Repos []Repo
	// Worktrees is where the folder's registered repositories keep their worktrees,
	// relative to each (ValidWorktrees): "" when none is set or the one set may not be
	// used (counted in Skipped).
	Worktrees string
	// Skipped is how many entries were not used (of the wrong form, beyond the bounds).
	Skipped int
	// Refused says why the registration may not be used or written ("" when it may).
	Refused string
}

// Folder is the registration of one folder (its real path) in the settings' folder dir.
type Folder struct {
	dir  string // the settings' folder ($XDG_CONFIG_HOME/yugao)
	path string // the folder's real, absolute path
	p    *probe // how its files are looked at
}

// New is the registration of folder (its symbolic links resolved) kept in dir.
func New(dir, folder string) (*Folder, error) {
	abs, err := filepath.Abs(folder)
	if err != nil {
		return nil, err
	}
	real, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return nil, err
	}
	return &Folder{dir: dir, path: real, p: osProbe()}, nil
}

// Path is the folder's real path.
func (f *Folder) Path() string { return f.path }

// ConfigDir is the settings' folder.
func (f *Folder) ConfigDir() string { return f.dir }

var githubForm = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]{0,38}/[A-Za-z0-9._-]{1,100}$`)

// ValidGitHub reports whether s is a GitHub owner/name yugao reads (design.md 3.2).
func ValidGitHub(s string) bool {
	if !githubForm.MatchString(s) {
		return false
	}
	name := s[strings.IndexByte(s, '/')+1:]
	return name != "." && name != ".."
}

// ValidName reports whether s is a name right under a folder: one element of a path, of
// visible characters, at most 255 bytes.
func ValidName(s string) bool {
	return s != "" && s != "." && s != ".." && len(s) <= maxNameBytes && !strings.ContainsAny(s, `/\`) &&
		termsafe.Visible(s) == s && !strings.ContainsFunc(s, func(r rune) bool { return r < 0x20 || r == 0x7f })
}

// The file's form.
type doc struct {
	Folder []folderDoc `toml:"folder"`
}

type folderDoc struct {
	Path string `toml:"path"`
	// Worktrees is where the registered repositories keep their worktrees, relative to
	// each (openspec/changes/cross-planned design.md 1 章): "" when none is set.
	Worktrees string    `toml:"worktrees,omitempty"`
	Repo      []repoDoc `toml:"repo"`
}

type repoDoc struct {
	Name   string `toml:"name"`
	GitHub string `toml:"github"`
}

// inside is why the registration may not be used when the settings' folder is in the
// folder (a sandbox can write there), "" when it is not.
func (f *Folder) inside() string {
	for _, d := range []string{f.dir, realPath(f.dir)} {
		if within(d, f.path) {
			// No path: the reason reaches an agent (get_status's planned.reason).
			return tSettingsInside.In(i18n.Default())
		}
	}
	return ""
}

// Load reads the folder's registration. No settings' folder or no file is no
// registration. A registration that may not be used (the settings' folder inside the
// folder, a file or folder that is a link, another user's, writable by others, too
// large, not TOML) is Refused, with no repositories.
func (f *Folder) Load() (Registration, error) {
	if why := f.inside(); why != "" {
		return Registration{Refused: why}, nil
	}
	d, err := f.read()
	if errors.Is(err, fs.ErrNotExist) {
		return Registration{}, nil
	}
	if err != nil {
		l := i18n.Default()
		return Registration{Refused: tFoldersUnreadable.F(l, termsafe.String(i18n.Message(l, baseOnly(err))))}, nil
	}
	return f.registration(d), nil
}

// baseOnly is err with the path of an error of the operating system (fs.PathError) cut to
// its last name: a refusal's reason reaches an agent (get_status's planned.reason), and
// the whole path holds the home folder's (the user's name).
func baseOnly(err error) error {
	if pe, ok := err.(*fs.PathError); ok {
		return &fs.PathError{Op: pe.Op, Path: filepath.Base(pe.Path), Err: pe.Err}
	}
	return err
}

// registration is this folder's part of d, its entries checked.
func (f *Folder) registration(d doc) Registration {
	var out Registration
	found := false
	for i, fd := range d.Folder {
		if i >= MaxFolders {
			out.Skipped++
			continue
		}
		if fd.Path != f.path || !filepath.IsAbs(fd.Path) || filepath.Clean(fd.Path) != fd.Path {
			continue
		}
		if found { // the same path again: only the first is used
			continue
		}
		found = true
		if fd.Worktrees != "" {
			if ValidWorktrees(fd.Worktrees) {
				out.Worktrees = fd.Worktrees
			} else {
				out.Skipped++
			}
		}
		names := map[string]bool{}
		for _, r := range fd.Repo {
			if !ValidName(r.Name) {
				out.Skipped++
				continue
			}
			k := strings.ToLower(r.Name)
			if names[k] {
				continue
			}
			if len(out.Repos) >= MaxRepos {
				out.Skipped++
				continue
			}
			names[k] = true
			gh := r.GitHub
			if gh != "" && !ValidGitHub(gh) {
				out.Skipped++
				gh = ""
			}
			out.Repos = append(out.Repos, Repo{Name: r.Name, GitHub: gh})
		}
	}
	return out
}

// read reads the file: no settings' folder or no file is fs.ErrNotExist.
func (f *Folder) read() (doc, error) {
	var d doc
	fi, err := os.Lstat(f.dir)
	if err != nil {
		return d, err
	}
	if err := f.p.checkDir(fi); err != nil {
		return d, err
	}
	b, err := f.p.readFile(filepath.Join(f.dir, FoldersFile))
	if err != nil {
		return d, err
	}
	if err := toml.Unmarshal(b, &d); err != nil {
		return d, fmt.Errorf("%s", termsafe.Clip(err.Error(), 200))
	}
	return d, nil
}

func (p *probe) checkDir(fi fs.FileInfo) error {
	switch {
	case fi.Mode()&fs.ModeSymlink != 0:
		return i18n.Errorf(tDirSymlink)
	case !fi.IsDir():
		return i18n.Errorf(tDirNotDir)
	case !p.mine(fi):
		return i18n.Errorf(tDirNotMine)
	case checkPerms && fi.Mode().Perm()&0o022 != 0:
		return i18n.Errorf(tDirWritable)
	}
	return nil
}

var errSwapped = i18n.Errorf(tSwapped)

// readFile reads path: not a link (O_NOFOLLOW), a regular file of the user's that the
// group and others may not write, at most MaxFile bytes. A writer replaces the file by
// rename, so a reader can see it change between Lstat and open: that is tried again a
// few times before it is refused.
func (p *probe) readFile(path string) ([]byte, error) {
	b, _, err := safefile.Read(path, safefile.Policy{
		Max:          MaxFile,
		Owner:        p.mine,
		NoGroupWrite: true,
		Retry:        3,
		Errors: safefile.Errors{
			Link:       i18n.Errorf(tFileSymlink),
			NotRegular: i18n.Errorf(tFileNotRegular),
			Swapped:    errSwapped,
			NotMine:    i18n.Errorf(tFileNotMine),
			Writable:   i18n.Errorf(tFileWritable),
			TooLarge:   i18n.Errorf(tFileOver),
		},
	})
	return b, err
}

// Add registers repos for the folder (those registered already, ignoring case, are left
// as they are). It writes under the lock, reading the file again first, through a
// temporary file renamed in place: nothing is changed when it fails.
func (f *Folder) Add(repos []Repo) error {
	for _, r := range repos {
		if !ValidName(r.Name) {
			return i18n.Errorf(tBadName, termsafe.Visible(r.Name))
		}
		if r.GitHub != "" && !ValidGitHub(r.GitHub) {
			return i18n.Errorf(tBadGitHub, termsafe.Visible(r.GitHub))
		}
	}
	return f.change(true, func(fd *folderDoc) error {
		have := map[string]bool{}
		for _, r := range fd.Repo {
			have[strings.ToLower(r.Name)] = true
		}
		for _, r := range repos {
			k := strings.ToLower(r.Name)
			if have[k] {
				continue
			}
			if len(fd.Repo) >= MaxRepos {
				return i18n.Errorf(tTooManyRepos, MaxRepos)
			}
			have[k] = true
			fd.Repo = append(fd.Repo, repoDoc{Name: r.Name, GitHub: r.GitHub})
		}
		return nil
	})
}

// Remove takes name (ignoring case) out of the folder's registration.
func (f *Folder) Remove(name string) error {
	return f.change(false, func(fd *folderDoc) error {
		kept := fd.Repo[:0]
		for _, r := range fd.Repo {
			if !strings.EqualFold(r.Name, name) {
				kept = append(kept, r)
			}
		}
		fd.Repo = kept
		return nil
	})
}

// SetWorktrees sets where the folder's registered repositories keep their worktrees
// (openspec/changes/cross-planned design.md 1 章, the TUI's p): dir relative to each
// repository (ValidWorktrees), or "" to set none. It writes as Add does, the
// registration's repositories left as they are.
func (f *Folder) SetWorktrees(dir string) error {
	if dir != "" && !ValidWorktrees(dir) {
		return i18n.Errorf(tBadWorktrees, termsafe.Visible(dir))
	}
	return f.change(dir != "", func(fd *folderDoc) error {
		fd.Worktrees = dir
		return nil
	})
}

// ValidWorktrees reports whether s may be where the worktrees are kept (design.md 1 章):
// a relative path of 1 to 3 names right under each other, as filepath.Clean spells it with
// slashes, none of them .git (in any case).
func ValidWorktrees(s string) bool {
	if s == "" || strings.HasPrefix(s, "/") || filepath.IsAbs(s) || path.Clean(s) != s {
		return false
	}
	parts := strings.Split(s, "/")
	if len(parts) > maxWorktreesDepth {
		return false
	}
	for _, p := range parts {
		if !ValidName(p) || strings.EqualFold(p, ".git") {
			return false
		}
	}
	return true
}

// Forget takes the folder's whole entry out of the registration, so that it no longer
// holds one of the MaxFolders places (Remove leaves the entry, without its repositories).
// The tests take out the folders they registered with it: they share one folders.toml.
func (f *Folder) Forget() error {
	return f.change(false, func(*folderDoc) error { return errForget })
}

// errForget is what change's fn returns to take the folder's entry out.
var errForget = errors.New("forget the folder")

// change changes the folder's entry with fn, under the lock (design.md 3.3). Without add,
// a folder with no entry is left as it is (nothing is written).
func (f *Folder) change(add bool, fn func(*folderDoc) error) error {
	if why := f.inside(); why != "" {
		return errors.New(why)
	}
	if err := os.MkdirAll(f.dir, 0o700); err != nil {
		return err
	}
	fi, err := os.Lstat(f.dir)
	if err != nil {
		return err
	}
	if err := f.p.checkDir(fi); err != nil {
		return err
	}
	unlock, err := lockFile(filepath.Join(f.dir, lockName))
	if err != nil {
		return err
	}
	defer unlock()
	d, err := f.read()
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return i18n.Errorf(tFoldersUnreadable, termsafe.ErrorText(err))
	}
	i := -1
	for j, fd := range d.Folder {
		if fd.Path == f.path {
			i = j
			break
		}
	}
	if i < 0 {
		if !add {
			return nil // nothing registered: nothing to take out
		}
		if len(d.Folder) >= MaxFolders {
			return i18n.Errorf(tTooManyFolders, MaxFolders)
		}
		d.Folder = append(d.Folder, folderDoc{Path: f.path})
		i = len(d.Folder) - 1
	}
	if err := fn(&d.Folder[i]); errors.Is(err, errForget) {
		d.Folder = append(d.Folder[:i], d.Folder[i+1:]...)
	} else if err != nil {
		return err
	}
	b, err := toml.Marshal(d)
	if err != nil {
		return err
	}
	return writeFile(f.dir, FoldersFile, append([]byte(tFoldersHeader.In(i18n.Default())), b...))
}

// writeFile writes name in dir through a temporary file (0600, synced) renamed in place.
func writeFile(dir, name string, b []byte) error {
	if len(b) > MaxFile {
		return i18n.Errorf(tFoldersOver)
	}
	tmp, err := os.CreateTemp(dir, "."+name+".*")
	if err != nil {
		return err
	}
	_, err = io.Copy(tmp, bytes.NewReader(b))
	if err == nil {
		err = tmp.Chmod(0o600)
	}
	if err == nil {
		err = tmp.Sync()
	}
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp.Name(), filepath.Join(dir, name))
	}
	if err != nil {
		os.Remove(tmp.Name())
	}
	return err
}

// lockFile takes the lock path, waiting up to lockWait (the system's lock on the file:
// filelock, issue #39).
func lockFile(path string) (func(), error) {
	return filelock.LockOr(path, lockWait, i18n.Errorf(tFoldersBusy))
}

// realPath is p without symbolic links, as far as it exists: the part not made yet is
// joined to the real path of the folder above it that is.
func realPath(p string) string {
	p = filepath.Clean(p)
	rest := ""
	for q := p; ; {
		if r, err := filepath.EvalSymlinks(q); err == nil {
			return filepath.Join(r, rest)
		}
		parent := filepath.Dir(q)
		if parent == q {
			return p
		}
		rest = filepath.Join(filepath.Base(q), rest)
		q = parent
	}
}

// within reports whether p is dir or inside it (safefile.Within).
func within(p, dir string) bool { return safefile.Within(p, dir) }
