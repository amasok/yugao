package wire

import (
	"path/filepath"

	"github.com/amasok/yugao/internal/approvalkey"
)

// TUILayout is the TUI's layout kept in the state folder's tui-layout.json
// (approvalkey.TUILayoutFile; openspec/changes/archive/2026-12-23-overview-split design.md 3 章), read now.
// cmd/yugao makes one and gives it to every screen (tui.Options.Layout).
func TUILayout(opts ...Option) *approvalkey.TUILayout {
	state, err := stateDirOf(newOptions(opts))
	return approvalkey.NewTUILayout(filepath.Join(state, approvalkey.TUILayoutFile), err)
}
