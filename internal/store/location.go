package store

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/repopath"
	"github.com/amasok/yugao/internal/safefile"
)

// The store of a repository is <common directory>/yugao/yugao.db (ADR 0106).
const (
	DirName  = "yugao"
	FileName = "yugao.db"
)

// Path is where the store of the repository whose common directory is common lives.
func Path(common string) string { return filepath.Join(common, DirName, FileName) }

// OpenInRepo opens (making it if needed) the store of the repository whose common
// directory is common (absolute, its real path: gitrepo finds it). Before opening it
// checks, without following symbolic links (ADR 0106):
//
//   - the common directory: a directory of the current user's that neither the group nor
//     others may write;
//   - yugao/: a directory (not a symbolic link) of the current user's that only they may
//     read, write or enter (made 0700 when missing);
//   - yugao.db and its -wal and -shm (when there): regular files of the current user's
//     with one name only (no hard link; yugao.db is made 0600 when missing).
//
// After opening, it checks again that yugao/ and yugao.db are the same files it checked,
// and every connection checks that the file SQLite says it opened (PRAGMA database_list)
// is the yugao.db it checked (os.SameFile), so that one swapped in between is not used.
func OpenInRepo(ctx context.Context, common repopath.Common) (*Store, error) {
	return osOpening().openRepoStore(ctx, common, false)
}

// ErrNotNew is a store OpenNew was to make that is (partly) there already: nothing is
// made, opened or migrated.
var ErrNotNew = i18n.Errorf(tNotNew)

// OpenNew makes the store of the repository whose common directory is common and opens
// it as OpenInRepo does, only when there is none at all (openspec/changes/cross-planned
// design.md 4.2 の 3): yugao/ is made with Mkdir (or, there already, checked as OpenInRepo
// checks it and used only when none of yugao.db, -wal and -shm is in it, #99) and yugao.db
// with O_CREATE|O_EXCL; yugao.db there already (or a -wal or -shm beside it) is
// ErrNotNew, so that a store put there after the user was shown there was none is never
// migrated.
func OpenNew(ctx context.Context, common repopath.Common) (*Store, error) {
	return osOpening().openRepoStore(ctx, common, true)
}

func (o *opening) openRepoStore(ctx context.Context, cd repopath.Common, fresh bool) (*Store, error) {
	common := cd.String()
	ci, err := os.Lstat(common)
	if err != nil {
		return nil, err
	}
	if ci.Mode()&fs.ModeSymlink != 0 || !ci.IsDir() {
		return nil, i18n.Errorf(tCommonNotDir, common)
	}
	if !safefile.OwnedBy(ci, o.uid) {
		return nil, i18n.Errorf(tCommonNotMine, common)
	}
	if checkPerms && ci.Mode().Perm()&0o022 != 0 {
		return nil, i18n.Errorf(tCommonShared, common)
	}

	dir := filepath.Join(common, DirName)
	existed := false
	if fresh {
		if err := os.Mkdir(dir, 0o700); errors.Is(err, fs.ErrExist) {
			existed = true
		} else if err != nil {
			return nil, err
		}
	}
	di, err := os.Lstat(dir)
	if errors.Is(err, fs.ErrNotExist) {
		if err := os.Mkdir(dir, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
			return nil, err
		}
		di, err = os.Lstat(dir)
	}
	if err != nil {
		return nil, err
	}
	if err := o.checkDir(dir, di); err != nil {
		if existed {
			// Not a folder to make the store in: read again, the reader says why.
			return nil, ErrNotNew
		}
		return nil, err
	}

	path := filepath.Join(dir, FileName)
	if existed {
		// A yugao/ there already (with backups/ left, say) holds no store when none of
		// yugao.db, -wal and -shm is in it, as OpenExisting sees it (ErrNoData, #99): the
		// store is made in it, else every yes would be "it is there now" again.
		for _, p := range []string{path, path + "-wal", path + "-shm"} {
			if _, err := os.Lstat(p); !errors.Is(err, fs.ErrNotExist) {
				return nil, ErrNotNew
			}
		}
	}
	if fresh {
		f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0o600)
		if errors.Is(err, fs.ErrExist) {
			return nil, ErrNotNew
		} else if err != nil {
			return nil, err
		}
		made, serr := f.Stat()
		f.Close()
		if serr != nil {
			return nil, serr
		}
		// The file made, not one renamed over it meanwhile.
		if fi, err := os.Lstat(path); err != nil || !os.SameFile(made, fi) {
			return nil, ErrNotNew
		}
	}
	fi, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		// O_EXCL: a file (or a symbolic link, even a dangling one) put there meanwhile
		// makes this fail instead of being written through.
		f, cerr := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0o600)
		if cerr == nil {
			f.Close()
		} else if !errors.Is(cerr, fs.ErrExist) {
			return nil, cerr
		}
		fi, err = os.Lstat(path)
	}
	if err != nil {
		return nil, err
	}
	if err := o.checkFile(path, fi); err != nil {
		return nil, err
	}
	if checkPerms && fi.Mode().Perm()&0o077 != 0 {
		if err := os.Chmod(path, 0o600); err != nil {
			return nil, err
		}
	}
	for _, suffix := range []string{"-wal", "-shm"} {
		p := path + suffix
		si, err := os.Lstat(p)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if fresh {
			// A -wal put beside the new file would be read into it as the store.
			return nil, ErrNotNew
		}
		if err := o.checkFile(p, si); err != nil {
			return nil, err
		}
	}

	if o.open != nil {
		o.open()
	}
	// Every connection checks that SQLite opened the file checked above (yugao.db made a
	// link for the moment it is opened is not used, #27).
	s, err := o.openFileAs(ctx, path, o.checkOpenedFile(fi), fresh)
	if err != nil {
		return nil, err
	}
	di2, err1 := os.Lstat(dir)
	fi2, err2 := os.Lstat(path)
	if err1 != nil || err2 != nil || !os.SameFile(di, di2) || !os.SameFile(fi, fi2) || !singleLink(fi2) {
		s.Close()
		return nil, i18n.Errorf(tOpenSwapped, path)
	}
	return s, nil
}

// badFile is why a file or folder of the store may not be used (the reason of a fileError).
type badFile int

const (
	badSymlink badFile = iota + 1
	badNotDir
	badNotRegular
	badNotMine
	badHardLink
	badTooOpen // yugao/ open to the group or others
)

// fileTexts are the errors of checkDir and checkFile, which carry the whole path.
var fileTexts = map[badFile]i18n.Text{
	badSymlink:    tFileSymlink,
	badNotDir:     tFileNotDir,
	badNotRegular: tFileNotRegular,
	badNotMine:    tFileNotMine,
	badHardLink:   tFileHardLink,
	badTooOpen:    tFileTooOpenDir,
}

// fileError is a file or folder of the store that checkDir or checkFile refused: its reason
// is a value, so that placeErr does not read the text (which is in the language shown).
type fileError struct {
	path   string
	reason badFile
}

func (e *fileError) Error() string { return e.Localize(i18n.Default()) }

func (e *fileError) Localize(l i18n.Lang) string {
	if t, ok := fileTexts[e.reason]; ok {
		return t.F(l, e.path)
	}
	return tFileUnknownWhat.F(l, e.path)
}

// checkDir is nil when yugao/ (dir, as Lstat saw it in fi) may be used.
func (o *opening) checkDir(dir string, fi fs.FileInfo) error {
	if fi.Mode()&fs.ModeSymlink != 0 {
		return &fileError{dir, badSymlink}
	}
	if !fi.IsDir() {
		return &fileError{dir, badNotDir}
	}
	if !safefile.OwnedBy(fi, o.uid) {
		return &fileError{dir, badNotMine}
	}
	if checkPerms && fi.Mode().Perm()&0o077 != 0 {
		return &fileError{dir, badTooOpen}
	}
	return nil
}

// checkFile is nil when a file of the store (path, as Lstat saw it in fi) may be used.
func (o *opening) checkFile(path string, fi fs.FileInfo) error {
	if fi.Mode()&fs.ModeSymlink != 0 {
		return &fileError{path, badSymlink}
	}
	if !fi.Mode().IsRegular() {
		return &fileError{path, badNotRegular}
	}
	if !safefile.OwnedBy(fi, o.uid) {
		return &fileError{path, badNotMine}
	}
	// A hard link to it elsewhere (#63) would let what yugao writes be read, or what is
	// written there be read as the store, through another name the checks above never see.
	if !singleLink(fi) {
		return &fileError{path, badHardLink}
	}
	return nil
}
