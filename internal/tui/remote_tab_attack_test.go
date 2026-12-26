package tui

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
)

// Odd tabs given to the view: it answers a refusal and nothing changes.
func TestRemoteTabAttack(t *testing.T) {
	t.Parallel()
	c, log, _ := remoteModel(t, nil)
	before := crossScreen(c)
	for _, tab := range []string{
		"spec", "AGENT", " agent", "agent ", "agent\n", "agent\x00", "\x1b[31magent", "аgent",
		strings.Repeat("agent", 2000),
	} {
		got, cmd := giveTab(c, remoteChange, tab, "mcp:claude")
		runAll(c, cmd)
		if got.refusal != remoteBadTab || got.state != "" {
			t.Errorf("%.20q = %+v", tab, got)
		}
	}
	// A tab with a place of another repo or not registered: the tab is checked first.
	if got, _ := giveTab(c, "other/repo:x", "spec", "cli"); got.refusal != remoteBadTab {
		t.Errorf("other repo + bad tab = %+v", got)
	}
	// A tab with no target, and approvals with approval.
	reply := make(chan remoteReply, 1)
	_, cmd := c.Update(remoteMsg{tab: "agent", from: "cli", at: c.opt.Now(), reply: reply})
	runAll(c, cmd)
	if got := <-reply; got.state != "" || got.refusal == "" {
		t.Errorf("no target = %+v", got)
	}
	if len(log.got()) != 0 || crossScreen(c) != before || c.given.kept != nil {
		t.Errorf("a refused tab changed the view")
	}
}

// A place with a tab held, then replaced by one without: the mark and ctrl+o follow the
// last place (no stale agent tab).
func TestRemoteTabHeldReplaced(t *testing.T) {
	t.Parallel()
	c, _, k := remoteModel(t, nil)
	if got, _ := giveTab(c, remoteChange, "agent", "mcp:claude"); got.state != remoteHeld {
		t.Fatalf("%+v", got)
	}
	k.add(3 * time.Second)
	if got, _ := giveTab(c, remoteChange, "", "mcp:claude"); got.state != remoteHeld {
		t.Fatalf("second: %+v", got)
	}
	if c.given.kept == nil || c.given.kept.at.agentTab {
		t.Fatalf("kept %+v", c.given.kept)
	}
	if l := bottomLine(c); strings.Contains(l, "(agent)") {
		t.Errorf("stale mark: %q", l)
	}
	k.add(3 * time.Second)
	c.enterTab = tabOverview
	_, cmd := c.Update(tea.KeyPressMsg{Code: 'o', Mod: tea.ModCtrl})
	runAll(c, cmd)
	if c.enterTab == tabAgent {
		t.Errorf("ctrl+o went to the agent tab for a place without one")
	}
}
