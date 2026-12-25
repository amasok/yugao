//go:build !unix

package wire

// ownGroup is not known here: yugao's own screen is then not found, and the user chooses.
func ownGroup() int { return 0 }
