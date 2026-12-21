package tui

import (
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// A request an agent put back in the queue (queued, with the agent's word) says so on its
// row of section 4 and in its preview, the word as the agent's own and made safe
// (openspec/changes/archive/2026-12-22-agent-watch design-wait.md 4.2).
func TestDashApprovalsReleased(t *testing.T) {
	t.Parallel()
	pub := xrow("api", dashPubID, "user")
	pub.State, pub.PRNumber, pub.Title = "published", 7, "Mine published"
	api := okRepo("api", pub)
	api.Requests = []readmodel.CrossRequest{
		{ID: dashStuckRQ, ChangeID: dashPubID, PR: 7, Title: "Mine published", Kind: "reply", State: "queued", Threads: 1,
			ResultNote: termsafe.TextOf("prj-b の担当です\x1b[31m"), CreatedAt: reposNow.Add(-time.Hour), UpdatedAt: reposNow.Add(-time.Minute)},
	}
	c := reposModel(t, reposOpts(), 160, 40, regOf("api"), map[string]readmodel.CrossRepo{"api": api})
	rpress(c, "d")
	rpress(c, "4")
	s := crossScreen(c)
	if !strings.Contains(s, "待っている ・ 戻されました (agent の申告: prj-b の担当です") {
		t.Errorf("no released mark:\n%s", s)
	}
	if strings.Contains(s, "\x1b[31m") || strings.Contains(s, "agent の申告「prj-b") {
		t.Errorf("the word is not shown as released, or not made safe:\n%s", s)
	}
	// A queued request with no word (never taken) says nothing of a release.
	api.Requests[0].ResultNote = ""
	c = reposModel(t, reposOpts(), 160, 40, regOf("api"), map[string]readmodel.CrossRepo{"api": api})
	rpress(c, "d")
	rpress(c, "4")
	if s := crossScreen(c); strings.Contains(s, "戻されました") {
		t.Errorf("a request never taken is shown released:\n%s", s)
	}
}
