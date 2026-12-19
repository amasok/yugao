//go:build !unix

package gitrepo

import "os"

// ownedByMe is true where the temporary folder is the user's own (Windows).
func ownedByMe(os.FileInfo) bool { return true }
