package wire

import (
	"path/filepath"
	"time"

	"github.com/amasok/yugao/internal/approvalkey"
)

// AgentSeen is what the MCP server calls when it takes a tool call: it writes the time in
// the state folder's agent-seen.json (approvalkey.AgentSeenFile; openspec/changes/archive/2026-12-17-tui-redesign
// design-store.md 5 章). The server calls it at most once a minute.
func AgentSeen(opts ...Option) func(now time.Time) error {
	o := newOptions(opts)
	g := approvalkey.NewOthersGate(filepath.Join(stateDirOf(o), approvalkey.AgentSeenFile), approvalkey.NoRepo())
	return func(now time.Time) error { return approvalkey.MarkSeen(g, now) }
}
