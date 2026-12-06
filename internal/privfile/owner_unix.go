// Written from asagao's internal/privfile/owner_unix.go.

//go:build unix

package privfile

import (
	"errors"
	"os"
	"syscall"
)

// checkOwner: the folder is the user's, and no one else may write in it (they could put
// a name in place of another's while a file is written).
func checkOwner(fi os.FileInfo) error {
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		return errors.New("持ち主が分かりません")
	}
	if int(st.Uid) != os.Geteuid() {
		return errors.New("自分のフォルダではありません")
	}
	if fi.Mode().Perm()&0o022 != 0 {
		return errors.New("ほかの人も書けるフォルダです (chmod go-w で外してください)")
	}
	return nil
}
