package webui

import (
	"errors"
	"io/fs"
	"os"
	"runtime"

	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/safefile"
	"github.com/amasok/yugao/internal/xdg"
)

// The folders of the cross-repo `yugao web`'s socket and lock (openspec/changes/archive/2026-12-15-web-anywhere
// design-open.md 2.1): the one rule of where they are, for the server, the wiring (the
// lock) and the opener (`yugao web open`, the MCP server's open_approval_page).

const (
	// SocketFile is the socket's name in each of SocketDirs.
	SocketFile = "web.sock"
	// maxSocketPath is the most bytes of a socket's path: macOS's sun_path is 104 bytes,
	// the last one the NUL.
	maxSocketPath = 103
)

// SocketDirs are the folders the socket and the cross-repo web's lock may be in, in the
// order the opener tries them: $XDG_RUNTIME_DIR/yugao (when $XDG_RUNTIME_DIR is an
// absolute path) and $XDG_STATE_HOME/yugao/run. Nothing is made or checked: the server's
// wiring makes them (and uses $XDG_RUNTIME_DIR only when it is a folder of the user's own,
// 0700); every user checks a folder with CheckSocketDir.
func SocketDirs(e env.Env) []string { return xdg.WebRunDirs(e) }

// errUnsafeDir is a folder of the socket that is a link, another user's or not 0700.
var errUnsafeDir = errors.New("unsafe socket folder")

// CheckSocketDir checks d is a folder (not a link) of the user's own that no one else may
// use (0700): fs.ErrNotExist when it is not there, errUnsafeDir when it does not check.
func CheckSocketDir(d string) error {
	fi, err := os.Lstat(d)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return fs.ErrNotExist
		}
		return errUnsafeDir
	}
	if !PrivateDir(fi) {
		return errUnsafeDir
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

// socketPathOK reports whether p fits in a socket's address.
func socketPathOK(p string) bool { return len(p) <= maxSocketPath }

// ownSocket reports whether fi is a socket (not a link) of the user's own.
func ownSocket(fi fs.FileInfo) bool {
	return fi.Mode().Type() == fs.ModeSocket && safefile.OwnedByMe(fi)
}
