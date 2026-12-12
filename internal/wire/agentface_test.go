package wire

import (
	"testing"

	"github.com/amasok/yugao/internal/app"
)

// TestAgentIsTheAgentsSide checks what the agents' entry points are given (#143): the
// CLI's (Open) has no sync, so the user's sync with the key that signs never reaches an
// agent; the MCP server's (OpenMCP) has the agent's sync, the one OpenMCP built.
func TestAgentIsTheAgentsSide(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)

	user := f.open(t).Agent()
	if user.Review == nil || user.Query == nil {
		t.Fatalf("Open's Agent = %+v, want the review and the query", user)
	}
	if user.Sync != nil {
		t.Errorf("Open's Agent has a sync (%T): the user's sync, which signs, reaches the CLI", user.Sync)
	}

	m := f.openMCP(t)
	agent := m.Agent()
	if agent.Review == nil || agent.Query == nil || agent.Sync == nil {
		t.Fatalf("OpenMCP's Agent = %+v, want the review, the query and the sync", agent)
	}
	if s, ok := agent.Sync.(*app.Sync); !ok || s != m.Sync {
		t.Errorf("OpenMCP's Agent's sync is not the agent's sync OpenMCP built")
	}
}
