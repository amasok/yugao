//go:build !unix

package approvalkey

import "errors"

func mkfifo(string) error { return errors.New("no FIFO") }
