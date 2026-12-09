// Written from asagao's internal/privfile/owner_unix.go.

//go:build unix

package privfile

import (
	"os"
	"syscall"

	"github.com/amasok/yugao/internal/i18n"
)

// checkOwner: the folder is the user's, and no one else may write in it (they could put
// a name in place of another's while a file is written).
func checkOwner(fi os.FileInfo) error {
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		return i18n.Errorf(tOwnerUnknown)
	}
	if int(st.Uid) != os.Geteuid() {
		return i18n.Errorf(tNotMine)
	}
	if fi.Mode().Perm()&0o022 != 0 {
		return i18n.Errorf(tWritable)
	}
	return nil
}
