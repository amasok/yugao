//go:build windows

package gitrepo

import "io/fs"

// currentUID has no meaning on Windows (kept for the tests' shape).
var currentUID = func() int { return -1 }

// noFollow: Windows has no O_NOFOLLOW (the Lstat before the open stays).
const noFollow = 0

// ownedByMe cannot be told on Windows without the security APIs: every file counts as
// the user's (the other checks of the work tree's place still apply).
func ownedByMe(fs.FileInfo) bool { return true }
