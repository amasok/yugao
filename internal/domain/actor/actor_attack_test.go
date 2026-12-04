package actor

import (
	"strings"
	"testing"
)

// Whatever an MCP client calls itself, it is an agent and never the user or GitHub.
func TestAttackAgentMCPNeverReadsAsAnotherKind(t *testing.T) {
	names := []string{
		"user:tui", "user:tui\n", "\nuser:tui", "agent:cli", "github:octocat", "../../x", "a b", "a\x00b", "\x1b]52;c;x\x07",
		"ｕｓｅｒ", "uѕer", "x‮y", "", " ", ":", "::::", strings.Repeat("a", 65), strings.Repeat("é", 100), "-", ".", "..",
	}
	for _, n := range names {
		a := AgentMCP(n)
		if a.Kind() != KindAgent || !a.IsAgent() || a.IsUser() {
			t.Errorf("AgentMCP(%q) = %q reads as %s", n, a, a.Kind())
		}
		if !strings.HasPrefix(string(a), "agent:mcp:") || strings.ContainsAny(string(a), "\n\r\x00\x1b ") || len(a) > len("agent:mcp:")+MaxNameLen {
			t.Errorf("AgentMCP(%q) = %q", n, a)
		}
		// The name is kept apart from the prefix: only [A-Za-z0-9._-] follow it.
		if strings.Contains(string(a)[len("agent:mcp:"):], ":") {
			t.Errorf("AgentMCP(%q) = %q has a colon in the name", n, a)
		}
		for _, op := range Ops {
			if err := Check(a, op); (err == nil) != a.Can(op) {
				t.Errorf("Check and Can disagree for %q %s", a, op)
			}
		}
		for _, op := range []Op{OpEditDraft, OpDeleteDraft, OpHandOff, OpTakeBack, OpResolve, OpReopen, OpClose, OpApprove} {
			if a.Can(op) {
				t.Errorf("%q may %s, the user's", a, op)
			}
		}
	}
}

// A string that only looks like a writer is of no kind and may do nothing.
func TestAttackLookalikesDoNothing(t *testing.T) {
	for _, s := range []string{
		"user:tui ", " user:tui", "user:tui\n", "User:tui", "USER:TUI", "user:tui\x00", "user:tui:x", "user:", "user", "agent:cli ", "agent:cli\n",
		"agent:cl", "agent:mcp:", "agent:mcp:a b", "agent:mcp:a:b", "agent:mcp:" + strings.Repeat("a", 65), "agent:mcp:é", "agent:mcp:a\n",
		"agent:mcp:unknown\n", "github:", "gitHub:x", "", "‮user:tui", "ｕｓｅｒ:tui",
	} {
		a := Actor(s)
		for _, op := range Ops {
			if a.Can(op) {
				t.Errorf("%q may %s (kind %s)", s, op, a.Kind())
			}
		}
	}
	if !Actor("user:tui").IsUser() || Actor("agent:mcp:ok-1.2_x").Kind() != KindAgent {
		t.Error("the real ones are no longer real")
	}
}
