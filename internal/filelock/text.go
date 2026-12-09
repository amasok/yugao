package filelock

import "github.com/amasok/yugao/internal/i18n"

// The errors of the lock in both languages (Issue #46). The text of busy is the caller's.
var tNotRegular = i18n.New("%s が普通のファイルではありません", "%s is not a regular file")
