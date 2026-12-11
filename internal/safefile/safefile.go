// Package safefile reads a small regular file that someone else may be able to change
// (a gitfile, a git config, yugao's own settings and records), in one way: looked at with
// Lstat, opened without following a link at the last element or waiting on a FIFO
// (O_NOFOLLOW|O_NONBLOCK), and checked to be the same regular file that was looked at
// before it is read, with an upper bound on its size (Issue #131). The caller chooses what
// else is checked (Policy) and which errors are given back (Errors). It also holds the
// checks shared with those reads: whose a file is (OwnedBy) and whether a path is inside
// a folder (Within, Under). The standard library only.
package safefile

import (
	"bytes"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// The errors given back when the Policy's Errors does not name another.
var (
	ErrLink       = errors.New("safefile: a symbolic link")
	ErrNotRegular = errors.New("safefile: not a regular file")
	ErrSwapped    = errors.New("safefile: the file changed while it was opened")
	ErrNotMine    = errors.New("safefile: the file is not the user's")
	ErrWritable   = errors.New("safefile: the group or others may write the file")
	ErrTooLarge   = errors.New("safefile: the file is too large")
	ErrNUL        = errors.New("safefile: the file has a NUL byte")
)

// Errors are the errors a read gives back for each reason it refuses a file, so that each
// caller keeps its own messages. A nil one is the package's (ErrLink...). An error of the
// system (the file does not exist, cannot be opened) is given back as it is, but for a
// link met at the open (a link put in place of the file after it was looked at), which is
// Swapped.
type Errors struct {
	Link       error // the path is a symbolic link (when Policy.FollowLink is false)
	NotRegular error // a folder, a FIFO, a device...
	Swapped    error // another file was at the path when it was opened
	NotMine    error // Policy.Owner refused the file
	Writable   error // Policy.NoGroupWrite refused the file
	TooLarge   error // more than Policy.Max bytes
	NUL        error // Policy.NoNUL refused the file
}

// Policy is what a read checks on top of the file being the regular file looked at.
type Policy struct {
	// Max is the most bytes read (more than 0); a larger file is TooLarge.
	Max int64
	// Owner, when set, must accept the file (OwnedByMe, or OwnedBy with the user the
	// caller trusts).
	Owner func(fs.FileInfo) bool
	// NoGroupWrite refuses a file the group or others may write (where the permission
	// bits say who may write: not on Windows).
	NoGroupWrite bool
	// NoNUL refuses a file with a NUL byte (a text file of one or a few lines).
	NoNUL bool
	// Retry is how many more times the file is looked at and opened when it changed in
	// between (a writer that replaces it by rename), before it is Swapped.
	Retry int
	// FollowLink reads the file a symbolic link at path leads to (a settings file the user
	// links from elsewhere): the path is resolved first, and the resolved one is read as
	// any other, not following a link put there after.
	FollowLink bool
	// Errors are the errors given back.
	Errors Errors
}

// Read reads the file at path as p says. It gives back the open file's information too.
func Read(path string, p Policy) ([]byte, fs.FileInfo, error) {
	if p.FollowLink {
		real, err := filepath.EvalSymlinks(path)
		if err != nil {
			return nil, nil, err
		}
		path = real
	}
	return p.read(
		func() (fs.FileInfo, error) { return os.Lstat(path) },
		func() (*os.File, error) { return os.OpenFile(path, os.O_RDONLY|openFlags, 0) },
	)
}

// ReadSeen reads the file at path the caller has looked at already as seen (and checked
// in its own way): the file opened must be that one. It is not tried again.
func ReadSeen(path string, seen fs.FileInfo, p Policy) ([]byte, fs.FileInfo, error) {
	if k := p.looked(seen); k != ok {
		return nil, nil, p.err(k)
	}
	b, st, k, err := p.open(seen, func() (*os.File, error) { return os.OpenFile(path, os.O_RDONLY|openFlags, 0) })
	if k != ok {
		return nil, nil, p.err(k)
	}
	return b, st, err
}

// ReadIn reads the file name in root as Read does (FollowLink is not used: os.Root does
// not leave root).
func ReadIn(root *os.Root, name string, p Policy) ([]byte, fs.FileInfo, error) {
	p.FollowLink = false
	return p.read(
		func() (fs.FileInfo, error) { return root.Lstat(name) },
		func() (*os.File, error) { return root.OpenFile(name, os.O_RDONLY|openFlags, 0) },
	)
}

// kind is why a file is refused (ok: it is not).
type kind int

const (
	ok kind = iota
	link
	notRegular
	swapped
	notMine
	writable
	tooLarge
	nul
)

func (p Policy) err(k kind) error {
	pick := func(e, def error) error {
		if e != nil {
			return e
		}
		return def
	}
	switch k {
	case link:
		return pick(p.Errors.Link, ErrLink)
	case notRegular:
		return pick(p.Errors.NotRegular, ErrNotRegular)
	case swapped:
		return pick(p.Errors.Swapped, ErrSwapped)
	case notMine:
		return pick(p.Errors.NotMine, ErrNotMine)
	case writable:
		return pick(p.Errors.Writable, ErrWritable)
	case tooLarge:
		return pick(p.Errors.TooLarge, ErrTooLarge)
	case nul:
		return pick(p.Errors.NUL, ErrNUL)
	}
	return nil
}

func (p Policy) read(lstat func() (fs.FileInfo, error), open func() (*os.File, error)) ([]byte, fs.FileInfo, error) {
	for try := 0; ; try++ {
		fi, err := lstat()
		if err != nil {
			return nil, nil, err
		}
		if k := p.looked(fi); k != ok {
			return nil, nil, p.err(k)
		}
		b, st, k, err := p.open(fi, open)
		if k == swapped && try < p.Retry {
			continue
		}
		if k != ok {
			return nil, nil, p.err(k)
		}
		return b, st, err
	}
}

// looked checks the file as it was looked at, before it is opened.
func (p Policy) looked(fi fs.FileInfo) kind {
	switch {
	case fi.Mode()&fs.ModeSymlink != 0:
		return link
	case !fi.Mode().IsRegular():
		return notRegular
	}
	return p.attrs(fi)
}

// attrs checks the owner, the permissions and the size of a regular file.
func (p Policy) attrs(fi fs.FileInfo) kind {
	switch {
	case p.Owner != nil && !p.Owner(fi):
		return notMine
	case p.NoGroupWrite && checkPerms && fi.Mode().Perm()&0o022 != 0:
		return writable
	case fi.Size() > p.Max:
		return tooLarge
	}
	return ok
}

// open opens the file looked at as fi and reads it. The kind is not ok when the file is
// refused; the error is the system's otherwise.
func (p Policy) open(fi fs.FileInfo, open func() (*os.File, error)) ([]byte, fs.FileInfo, kind, error) {
	if p.Max <= 0 {
		panic("safefile: Policy.Max is not set")
	}
	f, err := open()
	if err != nil {
		if isLinkErr(err) {
			return nil, nil, swapped, nil
		}
		return nil, nil, ok, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, nil, ok, err
	}
	if !st.Mode().IsRegular() || !os.SameFile(fi, st) {
		return nil, nil, swapped, nil
	}
	if k := p.attrs(st); k != ok {
		return nil, nil, k, nil
	}
	b, err := io.ReadAll(io.LimitReader(f, p.Max+1))
	if err != nil {
		return nil, nil, ok, err
	}
	switch {
	case int64(len(b)) > p.Max:
		return nil, nil, tooLarge, nil
	case p.NoNUL && bytes.IndexByte(b, 0) >= 0:
		return nil, nil, nul, nil
	}
	return b, st, ok, nil
}

// OwnedByMe reports whether the file fi describes is the current user's (always true on
// Windows, which has no owner in the file's mode).
func OwnedByMe(fi fs.FileInfo) bool { return OwnedBy(fi, os.Getuid()) }

// Within reports whether path p is dir or inside it, as names (made absolute; without
// case on macOS and Windows, whose file systems compare names so). Links are not
// resolved: give real paths, or use Under.
func Within(p, dir string) bool {
	ap, err1 := filepath.Abs(p)
	ad, err2 := filepath.Abs(dir)
	if err1 != nil || err2 != nil {
		return false
	}
	if foldPaths {
		ap, ad = strings.ToLower(ap), strings.ToLower(ad)
	}
	rel, err := filepath.Rel(ad, ap)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

// Under reports whether the folder dir is the folder p or one of the folders p is in, as
// files: p's real path is walked up to the root, each folder compared with dir. A file
// system without case, or a folder reached by two names, is no way around it.
func Under(p string, dir fs.FileInfo) bool {
	abs, err := filepath.Abs(p)
	if err != nil {
		return false
	}
	r, err := filepath.EvalSymlinks(abs)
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
