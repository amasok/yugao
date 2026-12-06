// Written from asagao's internal/privfile/privfile.go (only what the shared folder of
// [agent] exchange_dir uses).

// Package privfile is a folder the user named for handing files over to and from another
// side ([agent] exchange_dir, Issue #35, openspec/changes/archive/2026-12-06-ask-agent design-command.md 5 章):
// checked before use (OpenDirAs), then read and written only inside it (os.Root), never
// through a symbolic link, the files yugao writes readable by the user only (0600) and
// given their names whole, so that a reader never sees one half written.
package privfile

import (
	"errors"
	"os"
)

// TempPrefix starts the name of the temporary file a file is written to before it is
// given its name.
const TempPrefix = ".yugao-tmp-"

// writeAll writes b to f, made 0600, synced and closed.
func writeAll(f *os.File, b []byte) (err error) {
	defer func() { err = errors.Join(err, f.Close()) }()
	if err := f.Chmod(0o600); err != nil {
		return err
	}
	if _, err := f.Write(b); err != nil {
		return err
	}
	return f.Sync()
}
