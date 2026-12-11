//go:build unix

package env

import (
	"errors"
	"syscall"
)

// canRun asks the system whether the current user may run p, as exec.LookPath does: a
// file with an execute bit for others only is passed over. Where the call is not allowed
// (ENOSYS, EPERM: some sandboxes) the bits alone decide.
func canRun(p string) error {
	err := syscall.Access(p, 0x1) // X_OK
	if err == nil || errors.Is(err, syscall.ENOSYS) || errors.Is(err, syscall.EPERM) {
		return nil
	}
	return err
}
