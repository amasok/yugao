package store

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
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
func OpenInRepo(ctx context.Context, common string) (*Store, error) {
	return openRepoStore(ctx, common, false)
}

// ErrNotNew is a store OpenNew was to make that is (partly) there already: nothing is
// made, opened or migrated.
var ErrNotNew = errors.New("データが既にあります")

// OpenNew makes the store of the repository whose common directory is common and opens
// it as OpenInRepo does, only when there is none at all (openspec/changes/cross-planned
// design.md 4.2 の 3): yugao/ is made with Mkdir and yugao.db with O_CREATE|O_EXCL, and
// either there already (or a -wal or -shm in the new folder) is ErrNotNew, so that a store
// put there after the user was shown there was none is never migrated.
func OpenNew(ctx context.Context, common string) (*Store, error) {
	return openRepoStore(ctx, common, true)
}

func openRepoStore(ctx context.Context, common string, fresh bool) (*Store, error) {
	ci, err := os.Lstat(common)
	if err != nil {
		return nil, err
	}
	if ci.Mode()&fs.ModeSymlink != 0 || !ci.IsDir() {
		return nil, fmt.Errorf("%s がディレクトリではないので開きません", common)
	}
	if !ownedByMe(ci) {
		return nil, fmt.Errorf("%s の持ち主が今の利用者ではないので開きません", common)
	}
	if checkPerms && ci.Mode().Perm()&0o022 != 0 {
		return nil, fmt.Errorf("%s をグループかほかの人が書けるので開きません (core.sharedRepository などの設定のリポジトリでは使えません)", common)
	}

	dir := filepath.Join(common, DirName)
	if fresh {
		if err := os.Mkdir(dir, 0o700); errors.Is(err, fs.ErrExist) {
			return nil, ErrNotNew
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
	if err := checkDir(dir, di); err != nil {
		return nil, err
	}

	path := filepath.Join(dir, FileName)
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
	if err := checkFile(path, fi); err != nil {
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
		if err := checkFile(p, si); err != nil {
			return nil, err
		}
	}

	if openHook != nil {
		openHook()
	}
	// Every connection checks that SQLite opened the file checked above (yugao.db made a
	// link for the moment it is opened is not used, #27).
	s, err := openFileAs(ctx, path, checkOpenedFile(fi), fresh)
	if err != nil {
		return nil, err
	}
	di2, err1 := os.Lstat(dir)
	fi2, err2 := os.Lstat(path)
	if err1 != nil || err2 != nil || !os.SameFile(di, di2) || !os.SameFile(fi, fi2) || !singleLink(fi2) {
		s.Close()
		return nil, fmt.Errorf("%s が開く間にすり替わったので開きません", path)
	}
	return s, nil
}

// checkDir is nil when yugao/ (dir, as Lstat saw it in fi) may be used.
func checkDir(dir string, fi fs.FileInfo) error {
	if fi.Mode()&fs.ModeSymlink != 0 {
		return fmt.Errorf("%s がシンボリックリンクなので開きません", dir)
	}
	if !fi.IsDir() {
		return fmt.Errorf("%s がディレクトリではないので開きません", dir)
	}
	if !ownedByMe(fi) {
		return fmt.Errorf("%s の持ち主が今の利用者ではないので開きません", dir)
	}
	if checkPerms && fi.Mode().Perm()&0o077 != 0 {
		return fmt.Errorf("%s の権限が広すぎます (0700 にしてください)", dir)
	}
	return nil
}

// checkFile is nil when a file of the store (path, as Lstat saw it in fi) may be used.
func checkFile(path string, fi fs.FileInfo) error {
	if fi.Mode()&fs.ModeSymlink != 0 {
		return fmt.Errorf("%s がシンボリックリンクなので開きません", path)
	}
	if !fi.Mode().IsRegular() {
		return fmt.Errorf("%s が普通のファイルではないので開きません", path)
	}
	if !ownedByMe(fi) {
		return fmt.Errorf("%s の持ち主が今の利用者ではないので開きません", path)
	}
	// A hard link to it elsewhere (#63) would let what yugao writes be read, or what is
	// written there be read as the store, through another name the checks above never see.
	if !singleLink(fi) {
		return fmt.Errorf("%s がハードリンクなので開きません", path)
	}
	return nil
}
