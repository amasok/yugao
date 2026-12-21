package webui

import (
	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/xdg"
)

// The folders of the cross-repo `yugao web`'s socket and lock (openspec/changes/archive/2026-12-15-web-anywhere
// design-open.md 2.1): the one rule of where they are, for the server, the wiring (the
// lock) and the opener (`yugao web open`, the MCP server's open_in_tui web: true). How a
// folder and a socket are checked is internal/localsock's.

// SocketFile is the socket's name in each of SocketDirs.
const SocketFile = "web.sock"

// SocketDirs are the folders the socket and the cross-repo web's lock may be in, in the
// order the opener tries them: $XDG_RUNTIME_DIR/yugao (when $XDG_RUNTIME_DIR is an
// absolute path) and $XDG_STATE_HOME/yugao/run. Nothing is made or checked: the server's
// wiring makes them (and uses $XDG_RUNTIME_DIR only when it is a folder of the user's own,
// 0700); every user checks a folder with localsock.CheckDir.
func SocketDirs(e env.Env) []string { return xdg.WebRunDirs(e) }
