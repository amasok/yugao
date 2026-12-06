// Written from asagao's internal/privfile/owner_other.go.

//go:build !unix

package privfile

import (
	"errors"
	"os"
)

// checkOwner: the owner of a folder cannot be checked here, so none is used (the shared
// folder of [agent] exchange_dir is for unix only).
func checkOwner(os.FileInfo) error { return errors.New("この OS では使えません") }
