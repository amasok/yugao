//go:build linux

package store

import (
	"errors"

	"golang.org/x/sys/unix"
)

// bornOf は path のファイルかフォルダ (リンクならたどらない) が作られた時刻。Linux は消した
// ばかりのファイルの inode の番号を次に作るファイルに使い回すので、yugao.db の代わりに置いた
// 写しが Lstat の見た番号を持ち、os.SameFile が真になる。作られた時刻で両者を見分ける。
// 時刻を持たないファイルシステムや、statx を使えない環境 (ENOSYS、seccomp の EPERM) では
// zero の born を返す (そのときは inode の番号だけを比べる)。時刻の細かさはクロックの 1 刻み
// なので、同じ刻みの中で消して作り直したものは見分けられない。
func bornOf(path string) (born, error) {
	var st unix.Statx_t
	err := unix.Statx(unix.AT_FDCWD, path, unix.AT_SYMLINK_NOFOLLOW|unix.AT_STATX_SYNC_AS_STAT, unix.STATX_BTIME, &st)
	if errors.Is(err, unix.ENOSYS) || errors.Is(err, unix.EPERM) {
		return born{}, nil
	}
	if err != nil {
		return born{}, err
	}
	if st.Mask&unix.STATX_BTIME == 0 {
		return born{}, nil
	}
	return born{sec: st.Btime.Sec, nsec: int64(st.Btime.Nsec), ok: true}, nil
}
