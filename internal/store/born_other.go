//go:build !linux && !darwin

package store

// bornOf は、作られた時刻を読まない OS では zero の born を返す (そのときは inode の番号だけで
// 置き換えを見分ける)。
func bornOf(string) (born, error) { return born{}, nil }
