package tuiopen

import (
	"os"

	"github.com/amasok/yugao/internal/localsock"
)

// EnsureDir makes the folder of the sockets (0700) when it is not there, and checks it
// (design.md 2.1): a link, another user's or one others may open is refused, never
// changed.
func EnsureDir(dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	return localsock.CheckDir(dir)
}
