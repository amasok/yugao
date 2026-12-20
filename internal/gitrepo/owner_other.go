//go:build !unix

package gitrepo

import "os"

// ownedByMe is true where the temporary folder is the user's own (Windows).
func ownedByMe(os.FileInfo) bool { return true }

// permDenies is true: Windows keeps no Unix permission bits (a folder in the user's
// profile is the user's own).
func permDenies(os.FileInfo, os.FileMode) bool { return true }
