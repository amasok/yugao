// Package localsock is the ground of yugao's sockets on this computer (UNIX sockets),
// for the cross-repo web and the TUI (openspec/changes/archive/2026-12-18-tui-open design.md 1 章, 8 章):
// the folder is 0700 and the user's own (not a link), the socket 0600, and every
// connection's peer must be of the user's own uid. What is said on a socket (the codes,
// the words, the rates) is the caller's.
package localsock

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"

	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/safefile"
	"github.com/amasok/yugao/internal/xdg"
)

// MaxPath is the most bytes of a socket's path: macOS's sun_path is 104 bytes, the last
// one the NUL.
const MaxPath = 103

// StaleTries is how many times RemoveStale knocks when the knock fails for a passing
// reason (the system busy).
const StaleTries = 5

// The errors, on every system (a caller without a build tag compares them on Windows too).
var (
	// ErrUnsafeDir is a folder of the socket that is a link, another user's or not 0700,
	// or a socket's path that is not right in the folder given.
	ErrUnsafeDir = errors.New("unsafe socket folder")
	// ErrUnsupported is a system without the sockets (Windows).
	ErrUnsupported = errors.New("sockets are not supported on this system")
	// ErrLive is a socket that still answers, or a file that is not a socket of the
	// user's own: it is not removed.
	ErrLive = errors.New("a socket that answers, or another file, is in the way")
	// ErrOtherUser is a connection whose peer is not of the user's own uid (or whose uid
	// cannot be read).
	ErrOtherUser = errors.New("the peer is another user")
	// ErrBadLine is a request that is not one line within the bytes and the time given.
	ErrBadLine = errors.New("not one line of a request")
	// ErrUnsafe is a folder, socket or peer that does not check (a link, another user's,
	// not 0700, not a socket, not right in the folder given).
	ErrUnsafe = errors.New("unsafe socket")
	// ErrNotThere is no folder, no socket or no server answering.
	ErrNotThere = errors.New("no socket answers")
	// ErrPathLong is a socket's path over MaxPath: refused on every system alike, though
	// Linux's sun_path (108 bytes) would take a few bytes more than macOS's.
	ErrPathLong = errors.New("socket path too long")
)

// CheckDir checks d is a folder (not a link) of the user's own that no one else may use
// (0700): fs.ErrNotExist when it is not there, ErrUnsafeDir when it does not check.
func CheckDir(d string) error {
	fi, err := os.Lstat(d)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return fs.ErrNotExist
		}
		return ErrUnsafeDir
	}
	if !PrivateDir(fi) {
		return ErrUnsafeDir
	}
	return nil
}

// PrivateDir reports whether fi is a folder (not a link) of the user's own that no one
// else may use (0700; Windows has no such mode).
func PrivateDir(fi fs.FileInfo) bool {
	if !fi.IsDir() || fi.Mode()&fs.ModeSymlink != 0 || !safefile.OwnedByMe(fi) {
		return false
	}
	return runtime.GOOS == "windows" || fi.Mode().Perm()&0o077 == 0
}

// PathOK reports whether p fits in a socket's address.
func PathOK(p string) bool { return len(p) <= MaxPath }

// OwnSocket reports whether fi is a socket (not a link) of the user's own.
func OwnSocket(fi fs.FileInfo) bool {
	return fi.Mode().Type() == fs.ModeSocket && safefile.OwnedByMe(fi)
}

// HomeMark is a mark of the folders of the tool's own files in e (xdg.OwnDirs: the
// settings, which list the registered repositories, the data and the cache), not the
// paths themselves: a caller asks only a server that runs with the same folders. A
// relative folder is made absolute from the working folder first (the server runs
// elsewhere).
func HomeMark(e env.Env) string {
	h := sha256.New()
	for _, d := range xdg.OwnDirs(e) {
		// One not known (xdg.Known) stays "": it is not the working directory.
		if a, err := filepath.Abs(d); d != "" && err == nil {
			d = a
		}
		h.Write([]byte(d))
		h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil)[:16])
}
