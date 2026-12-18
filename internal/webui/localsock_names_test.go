//go:build unix

package webui

import "github.com/amasok/yugao/internal/localsock"

// The names the socket's tests used before the ground of the socket moved to
// internal/localsock (openspec/changes/archive/2026-12-18-tui-open design.md 1 章): the tests stay as they
// were and check the web through localsock.
const (
	maxSocketPath = localsock.MaxPath
	staleTries    = localsock.StaleTries
)

var errLiveSocket = localsock.ErrLive

func removeStaleWith(p string, knock func(string) error) error {
	return localsock.RemoveStaleWith(p, knock)
}
