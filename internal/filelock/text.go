package filelock

import "github.com/amasok/yugao/internal/i18n"

// The errors of the lock in both languages (Issue #46). The text of busy is the caller's.
var tNotRegular = i18n.New("%s が普通のファイルではありません", "%s is not a regular file")

// tNoLocks is a file system where flock cannot be used (unix only; its folder, the error).
var tNoLocks = i18n.New(
	"%s のファイルシステムではファイルのロック (flock) が使えないため、書き込めません (%w)。yugao のフォルダを、ロックの使えるディスクに移してください (XDG_CONFIG_HOME・XDG_STATE_HOME を変える。docs/troubleshooting.md)",
	"Cannot write: the file system of %s does not support file locks (flock) (%w). Move yugao's folders to a disk that supports them (set XDG_CONFIG_HOME and XDG_STATE_HOME; see docs/en/troubleshooting.md)")
