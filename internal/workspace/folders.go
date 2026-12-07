// Package workspace is the cross-repo view's side of the host (openspec/changes/archive/2026-12-05-cross-repo-view
// design.md 3-4 章): the registration of a folder's repositories in the host's settings
// (folders.toml, which a sandbox cannot write), and the folders right under the folder,
// looked at with Lstat only. It runs no git and writes nothing in the folder or the
// repositories.
package workspace

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/pelletier/go-toml/v2"

	"github.com/amasok/yugao/internal/termsafe"
)

// The registration's file and its lock, in the settings' folder.
const (
	FoldersFile = "folders.toml"
	lockName    = "folders.lock"
)

// The bounds of the registration (design.md 3.2).
const (
	MaxFile       = 1 << 20
	MaxFolders    = 100
	MaxRepos      = 100
	maxNameBytes  = 255
	lockWait      = 5 * time.Second
	foldersHeader = "# yugao が横断の画面の a / x で書き換える。手で直してもよい (書き換えるとコメントは消える)。\n"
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
	// Skipped is how many entries were not used (of the wrong form, beyond the bounds).
	Skipped int
	// Refused says why the registration may not be used or written ("" when it may).
	Refused string
}

// Folder is the registration of one folder (its real path) in the settings' folder dir.
type Folder struct {
	dir  string // the settings' folder ($XDG_CONFIG_HOME/yugao)
	path string // the folder's real, absolute path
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
	return &Folder{dir: dir, path: real}, nil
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
	Path string    `toml:"path"`
	Repo []repoDoc `toml:"repo"`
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
			return fmt.Sprintf("設定のフォルダ (%s) がこのフォルダの中にあるので、登録を使えません", termsafe.Visible(f.dir))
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
		return Registration{Refused: "folders.toml を読めません: " + termsafe.String(err.Error())}, nil
	}
	return f.registration(d), nil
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
	if err := checkDir(fi); err != nil {
		return d, err
	}
	b, err := readFile(filepath.Join(f.dir, FoldersFile))
	if err != nil {
		return d, err
	}
	if err := toml.Unmarshal(b, &d); err != nil {
		return d, fmt.Errorf("%s", clip(err.Error(), 200))
	}
	return d, nil
}

func checkDir(fi fs.FileInfo) error {
	switch {
	case fi.Mode()&fs.ModeSymlink != 0:
		return errors.New("設定のフォルダがシンボリックリンクです")
	case !fi.IsDir():
		return errors.New("設定のフォルダがフォルダではありません")
	case !ownedByMe(fi):
		return errors.New("設定のフォルダの持ち主が今の利用者ではありません")
	case checkPerms && fi.Mode().Perm()&0o022 != 0:
		return errors.New("設定のフォルダをグループかほかの人が書けます")
	}
	return nil
}

var errSwapped = errors.New("読む間にすり替わりました")

// readFile reads path: not a link (O_NOFOLLOW), a regular file of the user's that the
// group and others may not write, at most MaxFile bytes. A writer replaces the file by
// rename, so a reader can see it change between Lstat and open: that is tried again a
// few times before it is refused.
func readFile(path string) ([]byte, error) {
	for range 4 {
		b, err := readFileOnce(path)
		if !errors.Is(err, errSwapped) {
			return b, err
		}
	}
	return nil, errSwapped
}

func readFileOnce(path string) ([]byte, error) {
	fi, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if fi.Mode()&fs.ModeSymlink != 0 {
		return nil, errors.New("シンボリックリンクです")
	}
	if !fi.Mode().IsRegular() {
		return nil, errors.New("普通のファイルではありません")
	}
	fd, err := os.OpenFile(path, os.O_RDONLY|noFollow, 0)
	if err != nil {
		return nil, err
	}
	defer fd.Close()
	st, err := fd.Stat()
	if err != nil {
		return nil, err
	}
	switch {
	case !os.SameFile(fi, st) || !st.Mode().IsRegular():
		return nil, errSwapped
	case !ownedByMe(st):
		return nil, errors.New("持ち主が今の利用者ではありません")
	case checkPerms && st.Mode().Perm()&0o022 != 0:
		return nil, errors.New("グループかほかの人が書けます")
	case st.Size() > MaxFile:
		return nil, errors.New("1 MiB を超えています")
	}
	b, err := io.ReadAll(io.LimitReader(fd, MaxFile+1))
	if err != nil {
		return nil, err
	}
	if len(b) > MaxFile {
		return nil, errors.New("1 MiB を超えています")
	}
	return b, nil
}

// Add registers repos for the folder (those registered already, ignoring case, are left
// as they are). It writes under the lock, reading the file again first, through a
// temporary file renamed in place: nothing is changed when it fails.
func (f *Folder) Add(repos []Repo) error {
	for _, r := range repos {
		if !ValidName(r.Name) {
			return fmt.Errorf("登録できない名前です: %q", termsafe.Visible(r.Name))
		}
		if r.GitHub != "" && !ValidGitHub(r.GitHub) {
			return fmt.Errorf("GitHub の owner/name の形ではありません: %q", termsafe.Visible(r.GitHub))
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
				return fmt.Errorf("1 つのフォルダに登録できるのは %d までです", MaxRepos)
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
	if err := checkDir(fi); err != nil {
		return err
	}
	unlock, err := lockFile(filepath.Join(f.dir, lockName))
	if err != nil {
		return err
	}
	defer unlock()
	d, err := f.read()
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("folders.toml を読めません: %s", termsafe.String(err.Error()))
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
			return fmt.Errorf("登録できるフォルダは %d までです", MaxFolders)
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
	return writeFile(f.dir, FoldersFile, append([]byte(foldersHeader), b...))
}

// writeFile writes name in dir through a temporary file (0600, synced) renamed in place.
func writeFile(dir, name string, b []byte) error {
	if len(b) > MaxFile {
		return errors.New("folders.toml が 1 MiB を超えます")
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

// lockFile takes the lock path, waiting up to lockWait. The lock is the system's lock on
// the open file (flock; LockFileEx on Windows), not the file's being there: the system
// lets it go when its holder dies, so a lock left by a dead yugao is free with no
// guessing from its age (a takeover by age let two waiters both remove the lock and both
// hold it, and a write was lost: issue #39). The file is opened not through a link and
// must be a regular one. A holder removes the file before it lets the lock go, so a
// waiter that locks a file no longer at path (or no longer the one there) tries again.
// What is at path is looked at with Lstat before it is opened (Windows opens through a
// link): a link or any other not regular file is refused.
func lockFile(path string) (func(), error) {
	deadline := time.Now().Add(lockWait)
	for {
		unlock, err := tryLockFile(path)
		if unlock != nil || err != nil {
			return unlock, err
		}
		if time.Now().After(deadline) {
			return nil, errors.New("folders.toml を、ほかの yugao が書き換えています。しばらくしてからもう一度")
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// tryLockFile tries the lock once: nil and no error when another holds it, or the file at
// path changed while it was being opened (lockFile waits and tries again).
func tryLockFile(path string) (func(), error) {
	notRegular := errors.New("folders.lock が普通のファイルではありません")
	before, err := os.Lstat(path)
	switch {
	case err == nil && !before.Mode().IsRegular():
		return nil, notRegular
	case err != nil && !errors.Is(err, fs.ErrNotExist):
		return nil, err
	}
	flag := os.O_RDWR | noFollow
	if before == nil {
		flag |= os.O_CREATE | os.O_EXCL
	}
	fd, err := os.OpenFile(path, flag, 0o600)
	if err != nil {
		if errors.Is(err, fs.ErrExist) || errors.Is(err, fs.ErrNotExist) {
			return nil, nil // made or removed by another in between
		}
		return nil, err
	}
	fi, err := fd.Stat()
	if err == nil && !fi.Mode().IsRegular() {
		err = notRegular
	}
	if err != nil {
		fd.Close()
		return nil, err
	}
	if before != nil && !os.SameFile(before, fi) {
		fd.Close() // put in place of what was looked at (through a link on Windows)
		return nil, nil
	}
	locked, err := tryLock(fd)
	if err != nil || !locked {
		fd.Close()
		return nil, err
	}
	if pi, err := os.Lstat(path); err != nil || !os.SameFile(fi, pi) {
		fd.Close() // the holder before removed it: lock the one at path next time
		return nil, nil
	}
	return func() {
		if removeOnUnlock {
			os.Remove(path)
		}
		fd.Close()
	}, nil
}

// realPath is p without symbolic links, as far as it exists: the part not made yet is
// joined to the real path of the folder above it that is.
func realPath(p string) string {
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

// within reports whether p is dir or inside it.
func within(p, dir string) bool {
	ap, err1 := filepath.Abs(p)
	ad, err2 := filepath.Abs(dir)
	if err1 != nil || err2 != nil {
		return false
	}
	rel, err := filepath.Rel(ad, ap)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

// clip makes s safe to show, on one line, at most n characters.
func clip(s string, n int) string {
	s = strings.Join(strings.Fields(termsafe.String(s)), " ")
	if r := []rune(s); len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return s
}
