//go:build darwin

package store

import (
	"os"
	"syscall"
)

// bornOf は path のファイルかフォルダ (リンクならたどらない) が作られた時刻 (Lstat の
// Birthtimespec)。
func bornOf(path string) (born, error) {
	fi, err := os.Lstat(path)
	if err != nil {
		return born{}, err
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		return born{}, nil
	}
	return born{sec: st.Birthtimespec.Sec, nsec: st.Birthtimespec.Nsec, ok: true}, nil
}
