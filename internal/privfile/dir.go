// Written from asagao's internal/privfile/dir.go (what the shared folder uses: not the
// writing of asagao mcp --out-dir).

package privfile

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// Dir is a folder the user named ([agent] exchange_dir), checked by OpenDirAs. The names
// of its files are the caller's to check.
type Dir struct {
	path  string      // its real path
	shown string      // as it was named (absolute)
	info  os.FileInfo // what it was when checked, so a folder put in its place is noticed
}

// Called is how the errors of OpenDirAs call the folder, and what they tell to do instead.
type Called struct {
	Name   string // "[agent] exchange_dir のフォルダ"
	Advice string // "受け渡し専用のフォルダを作って exchange_dir に書いてください"
}

// OpenDirAs checks path for handing files over, the folder called as c says in its errors:
// an existing folder, not /, the home folder or a folder above it, nor in (or at) any of
// own (yugao's own folders), owned by the user and writable by no one else, no folder of
// its real path starting with ".", not ~/Library nor in it, without .git in it. It removes
// the temporary files a write that was stopped left there.
func OpenDirAs(path string, own []string, c Called) (*Dir, error) {
	name, advice := c.Name, c.Advice
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	real, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return nil, fmt.Errorf("%s %s が見つかりません: %w", name, path, err)
	}
	fi, err := os.Stat(real)
	if err != nil {
		return nil, err
	}
	if !fi.IsDir() {
		return nil, fmt.Errorf("%s %s はフォルダではありません", name, path)
	}
	if real == filepath.Dir(real) {
		return nil, fmt.Errorf("%sに / は使えません。%s", name, advice)
	}
	// compared as files, not as names: a case-insensitive file system has many names for one
	if home, err := os.UserHomeDir(); err == nil && under(home, fi) {
		return nil, fmt.Errorf("%sに、ホームフォルダとその上のフォルダは使えません。%s", name, advice)
	}
	for _, o := range own {
		if of, err := os.Stat(o); err == nil && under(real, of) {
			return nil, fmt.Errorf("%sに、yugao の設定・データのフォルダ (%s) は使えません", name, o)
		}
	}
	// not in a hidden folder at any level (~/.config/<tool>, <repo>/.claude, ...): other
	// tools' settings and keys are there
	for _, c := range strings.Split(real, string(filepath.Separator)) {
		if strings.HasPrefix(c, ".") {
			return nil, fmt.Errorf("%sに、. で始まるフォルダ (ほかの道具の設定のフォルダなど) とその中は使えません。%s", name, advice)
		}
	}
	if inLibrary(real) {
		return nil, fmt.Errorf("%sに、~/Library とその中 (アプリの設定とデータ) は使えません。%s", name, advice)
	}
	if err := checkOwner(fi); err != nil {
		return nil, fmt.Errorf("%s %s: %w", name, path, err)
	}
	if _, err := os.Lstat(filepath.Join(real, ".git")); err == nil {
		return nil, fmt.Errorf("%sに .git があります (リポジトリの根のようです)。中のファイルを書き換えないよう、%s", name, advice)
	}
	d := &Dir{path: real, shown: filepath.Clean(abs), info: fi}
	d.removeTemps(time.Now().Add(-staleTemp))
	return d, nil
}

// staleTemp is how old a temporary file is before OpenDirAs takes it for one a stopped
// write left (a younger one may be another yugao's write going on).
const staleTemp = 10 * time.Minute

// inLibrary reports whether real is ~/Library or in it (macOS's apps' settings and data).
func inLibrary(real string) bool {
	home, err := os.UserHomeDir()
	if err != nil {
		return false
	}
	h, err := filepath.EvalSymlinks(home)
	if err != nil {
		return false
	}
	rel, err := filepath.Rel(h, real)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return false
	}
	first, _, _ := strings.Cut(rel, string(filepath.Separator))
	return strings.EqualFold(first, "Library")
}

// Path is the folder as it was named (made absolute).
func (d *Dir) Path() string { return d.shown }

// removeTemps removes the temporary files of writes that were stopped: regular files last
// changed before before.
func (d *Dir) removeTemps(before time.Time) {
	root, err := os.OpenRoot(d.path)
	if err != nil {
		return
	}
	defer root.Close()
	dir, err := root.Open(".")
	if err != nil {
		return
	}
	names, _ := dir.Readdirnames(-1)
	dir.Close()
	for _, nm := range names {
		if strings.HasPrefix(nm, TempPrefix) {
			if fi, err := root.Lstat(nm); err == nil && fi.Mode().IsRegular() && fi.ModTime().Before(before) {
				_ = root.Remove(nm)
			}
		}
	}
}

// under reports whether the folder dir is p or one of the folders p is in (p's real path
// walked up to /).
func under(p string, dir os.FileInfo) bool {
	r, err := filepath.EvalSymlinks(p)
	if err != nil {
		return false
	}
	for {
		if fi, err := os.Stat(r); err == nil && os.SameFile(fi, dir) {
			return true
		}
		up := filepath.Dir(r)
		if up == r {
			return false
		}
		r = up
	}
}

// The files of a shared folder ([agent] exchange_dir, openspec/changes/archive/2026-12-06-ask-agent
// design-command.md 5 章): yugao writes a question into it, and whatever is on the other
// side writes the answer, so nothing found there is trusted. Each call opens the folder
// anew, must find it still the one checked, and stays inside it (os.Root). The names are
// the caller's to check.

// ErrMoved is a folder that is not the one checked any more.
var ErrMoved = errors.New("フォルダが、確かめたときのものではありません (動かされたか、置き換えられました)")

// ErrNotRegular is a file that is not a regular file: a symbolic link, a FIFO, a folder,
// also one put in place of the file between looking at it and opening it.
var ErrNotRegular = errors.New("not a regular file")

// ErrChanged is a file that changed between looking at it and opening it: another file
// put at its name, or one still being written. It may be read again later.
var ErrChanged = errors.New("the file changed while it was opened")

// betweenLookAndOpen, when set (tests only), runs in ReadFile between the look and the open.
var betweenLookAndOpen func()

// same reports whether root is still the folder checked.
func (d *Dir) same(root *os.Root) bool {
	now, err := root.Stat(".")
	return err == nil && os.SameFile(now, d.info)
}

func (d *Dir) openRoot() (*os.Root, error) {
	root, err := os.OpenRoot(d.path)
	if err != nil {
		return nil, err
	}
	if !d.same(root) {
		root.Close()
		return nil, ErrMoved
	}
	return root, nil
}

// Create writes b to a new file name in the folder (0600): into a temporary file, synced,
// then given the name. A name that is there already is not replaced (fs.ErrExist).
func (d *Dir) Create(name string, b []byte) (err error) {
	root, err := d.openRoot()
	if err != nil {
		return err
	}
	defer root.Close()
	var rnd [8]byte
	_, _ = rand.Read(rnd[:])
	tmp := TempPrefix + hex.EncodeToString(rnd[:])
	f, err := root.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	// After a link the temporary name goes; after a rename there is none.
	defer func() { _ = root.Remove(tmp) }()
	if err := writeAll(f, b); err != nil {
		return err
	}
	// A link fails when the name is there, at once (a rename would replace it).
	err = root.Link(tmp, name)
	if err == nil || errors.Is(err, fs.ErrExist) {
		return err
	}
	// A file system without hard links: the name is looked at first, then renamed to.
	if _, lerr := root.Lstat(name); lerr == nil {
		return &os.PathError{Op: "create", Path: name, Err: fs.ErrExist}
	} else if !errors.Is(lerr, fs.ErrNotExist) {
		return lerr
	}
	return root.Rename(tmp, name)
}

// Lstat is the file name in the folder, a symbolic link not followed.
func (d *Dir) Lstat(name string) (os.FileInfo, error) {
	root, err := d.openRoot()
	if err != nil {
		return nil, err
	}
	defer root.Close()
	return root.Lstat(name)
}

// ReadFile reads the regular file name in the folder: at most max+1 bytes (more than max
// means it was bigger), and what it was when opened. A symbolic link, or what is not a
// regular file, is refused (ErrNotRegular): it is opened without waiting (a FIFO put in
// its place after the look does not stop the read). What was opened must be the regular
// file looked at, of the same size, else nothing is read (ErrChanged).
func (d *Dir) ReadFile(name string, max int64) ([]byte, os.FileInfo, error) {
	root, err := d.openRoot()
	if err != nil {
		return nil, nil, err
	}
	defer root.Close()
	before, err := root.Lstat(name)
	if err != nil {
		return nil, nil, err
	}
	if !before.Mode().IsRegular() {
		return nil, nil, ErrNotRegular
	}
	if betweenLookAndOpen != nil {
		betweenLookAndOpen()
	}
	f, err := root.OpenFile(name, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, nil, err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return nil, nil, err
	}
	if !fi.Mode().IsRegular() {
		return nil, nil, ErrNotRegular
	}
	if !os.SameFile(fi, before) || fi.Size() != before.Size() {
		return nil, nil, ErrChanged
	}
	b, err := io.ReadAll(io.LimitReader(f, max+1))
	if err != nil {
		return nil, nil, err
	}
	return b, fi, nil
}

// Remove removes the file name from the folder (a symbolic link itself, not what it
// points at).
func (d *Dir) Remove(name string) error {
	root, err := d.openRoot()
	if err != nil {
		return err
	}
	defer root.Close()
	return root.Remove(name)
}

// Sweep removes the files whose names match and that were last changed before before,
// and returns how many matching names are left. Folders are neither removed nor counted.
func (d *Dir) Sweep(match func(string) bool, before time.Time) (left int, err error) {
	root, err := d.openRoot()
	if err != nil {
		return 0, err
	}
	defer root.Close()
	dir, err := root.Open(".")
	if err != nil {
		return 0, err
	}
	names, err := dir.Readdirnames(-1)
	dir.Close()
	if err != nil {
		return 0, err
	}
	for _, nm := range names {
		if !match(nm) {
			continue
		}
		fi, err := root.Lstat(nm)
		if err != nil || fi.IsDir() {
			continue
		}
		if fi.ModTime().Before(before) && root.Remove(nm) == nil {
			continue
		}
		left++
	}
	return left, nil
}
