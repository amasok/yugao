package approvalkey

import "time"

// AgentSeenFile is the file, of an OthersGate's form, that keeps when an MCP server last
// took a tool call (openspec/changes/archive/2026-12-17-tui-redesign design-store.md 5 章): whether an agent
// is connected, for the screens. It is in yugao's state folder, not in the store (the
// reading tools write nothing to the store), and keeps a time only.
const AgentSeenFile = "agent-seen.json"

// AgentSeenKey is the reading AgentSeenFile keeps its time under.
const AgentSeenKey = "mcp"

// MarkSeen writes now as when an agent was last seen, in g (AgentSeenFile's gate).
func MarkSeen(g *OthersGate, now time.Time) error {
	return g.Update(func(r *OthersRecord) bool {
		r.Reads[AgentSeenKey] = now.UTC()
		return true
	})
}
