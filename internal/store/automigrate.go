package store

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"strings"

	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/repopath"
)

// Migrating a registered repository's store without the user asked for each (#377,
// openspec/changes/archive/2026-12-25-store-auto-migrate design.md 3 章): the migration itself is
// OpenMigrateFrom's, and before it the copies already there are looked at (3.1).

// maxBackupNames is how many names of backups/ HasBackup reads: with more there, it
// answers that there is a copy (design.md 3.1).
const maxBackupNames = 4096

// MigrateFrom is OpenMigrateFrom with the store closed again: it migrates the store of
// the repository whose git folder is common to this build's version, only from version
// from, with every check and the copy of OpenMigrateFrom. backup is the name, in
// backups/, of the copy it took.
func MigrateFrom(ctx context.Context, common repopath.Common, from int) (backup string, err error) {
	s, err := osOpening().openMigrateFrom(ctx, common, from)
	if err != nil {
		return "", err
	}
	return s.copied, s.Close()
}

// HasBackup reports whether backups/ of the store of the repository whose git folder is
// common holds a copy of a store of version version (a name backupNamed gives,
// "yugao-v<version>-…"). The place is checked first as OpenExisting checks it (a store
// that is not there is ErrNoData), then only the names in backups/ are read, through the
// folder opened once and found to be a folder: no file is opened, and nothing is made (no
// backups/ is no copy). More names than maxBackupNames are a copy. A backups/ that is not
// a folder is an error: no copy could be taken there.
func HasBackup(common repopath.Common, version int) (bool, error) {
	return osOpening().hasBackup(common, version)
}

func (o *opening) hasBackup(common repopath.Common, version int) (bool, error) {
	p, err := o.checkExisting(common)
	if err != nil {
		return false, err
	}
	root, err := os.OpenRoot(p.dir)
	if err != nil {
		return false, err
	}
	defer root.Close()
	// The folder opened is the one that was checked (not one put in its place since).
	if opened, err := root.Stat("."); err != nil || !os.SameFile(p.di, opened) {
		return false, errBackupDir
	}
	fi, err := root.Lstat(BackupDir)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil || !fi.IsDir() {
		return false, errBackupDir
	}
	dir, err := root.Open(BackupDir)
	if err != nil {
		return false, errBackupDir
	}
	defer dir.Close()
	if opened, err := dir.Stat(); err != nil || !os.SameFile(fi, opened) {
		return false, errBackupDir
	}
	prefix := fmt.Sprintf("yugao-v%d-", version)
	for read := 0; ; {
		names, err := dir.Readdirnames(256)
		for _, n := range names {
			if strings.HasPrefix(n, prefix) {
				return true, nil
			}
		}
		read += len(names)
		switch {
		case errors.Is(err, io.EOF) || err == nil && len(names) == 0:
			return false, nil
		case err != nil:
			return false, errBackupDir
		case read >= maxBackupNames:
			return true, nil
		}
	}
}

// errBackupDir is a backups/ that cannot be looked at (not a folder, or changed while it
// was opened). Its words name no path.
var errBackupDir = i18n.Errorf(tBackupDir)
