package anchor

import (
	"crypto/sha256"
	"encoding/binary"
)

// digestVersion begins what FileDigest hashes: another way to hash gets another, so that
// no digest of the two is ever the same.
const digestVersion = "file-seen/1"

// gitlinkMode is the mode of a submodule.
const gitlinkMode = "160000"

// PathKey is what a path is told by where the path itself is not kept: its SHA-256.
func PathKey(path string) [32]byte { return sha256.Sum256([]byte(path)) }

// FileDigest is the digest of what the diff shows of one path: files are its files in the
// diff's order (two when its type changed, else one). It is the same as long as the same
// lines are added, removed and around them, wherever they are in the file: no line numbers,
// no text after the second @@ and no commits are in it. Of a file whose content the diff
// does not show (a binary file, a submodule), the object ids are. The texts are the bytes git
// gave, before anything is taken out to show them
// (openspec/changes/archive/2026-12-26-diff-reading design-seen.md 1 章).
func FileDigest(files ...File) [32]byte {
	h := sha256.New()
	buf := make([]byte, 0, 8<<10)
	flush := func() {
		h.Write(buf)
		buf = buf[:0]
	}
	num := func(n int) { buf = binary.BigEndian.AppendUint64(buf, uint64(n)) }
	// Every text has its length before it: none runs into the next.
	text := func(s string) {
		num(len(s))
		buf = append(buf, s...)
		if len(buf) >= 4<<10 {
			flush()
		}
	}
	flag := func(b bool) {
		if b {
			buf = append(buf, 1)
			return
		}
		buf = append(buf, 0)
	}
	text(digestVersion)
	num(len(files))
	for _, f := range files {
		text(string(f.Status))
		text(f.OldPath)
		text(f.Path)
		text(f.OldMode)
		text(f.NewMode)
		flag(f.Binary)
		if f.Binary || len(f.Hunks) == 0 || f.OldMode == gitlinkMode || f.NewMode == gitlinkMode {
			text(f.OldOID)
			text(f.NewOID)
		} else { // (they move with the base while the diff stays the same)
			text("")
			text("")
		}
		num(len(f.Hunks))
		for _, hk := range f.Hunks {
			num(len(hk.Lines))
			for _, l := range hk.Lines {
				text(string(l.Kind))
				flag(l.NoEOL)
				text(l.Text)
			}
		}
	}
	flush()
	var out [32]byte
	h.Sum(out[:0])
	return out
}
