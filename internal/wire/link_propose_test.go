package wire

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/mcpserver"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// start_review {pr} on the user's own pull request through the MCP server
// (openspec/changes/archive/2026-12-15-link-own-pr design-ui.md 6 章「案を作る」「承認の前」「出力の形」): an
// open change with a link proposal, nothing fetched nor written to GitHub; get_approval
// has link_pr open and publish_pr closed; sync_reviews is refused without asking GitHub.
func TestStartReviewOnOwnPRProposesALink(t *testing.T) {
	t.Parallel()
	w := readyForMCP(t)
	w.register(t, "octo/hello")
	w.pulls.Add(fakegithub.PR{Number: 3, Head: "feat/x", Base: "main", Title: "Fix \x1b[31mcache"})
	w.pulls.EditReview(3, func(r *fakegithub.ReviewData) {
		r.HeadOID, r.BaseOID, r.HeadRepo, r.Commits = w.repo.OID("feat/x"), w.repo.OID("main"), "octo/hello", 1
	})
	m := w.openMCP(t)
	show, err := OpenApproval(ctx, w.repo.Dir, WithEnv(tenv(t)))
	if err != nil {
		t.Fatal(err)
	}
	cs := connectMCP(t, &mcpserver.Server{Agent: m.Agent(), Approval: show, Version: "test"})
	call := func(name string, args map[string]any, v any) (string, bool) {
		t.Helper()
		res, err := cs.CallTool(ctx, &mcpsdk.CallToolParams{Name: name, Arguments: args})
		if err != nil {
			t.Fatal(err)
		}
		var sb strings.Builder
		for _, c := range res.Content {
			if tc, ok := c.(*mcpsdk.TextContent); ok {
				sb.WriteString(tc.Text)
			}
		}
		if !res.IsError && v != nil {
			if err := json.Unmarshal([]byte(sb.String()), v); err != nil {
				t.Fatalf("%s: %v: %s", name, err, sb.String())
			}
		}
		return sb.String(), res.IsError
	}

	var r readmodel.ChangeResult
	if out, bad := call("start_review", map[string]any{"pr": 3}, &r); bad {
		t.Fatalf("start_review: %s", out)
	}
	lp := r.Change.LinkProposal
	if r.Change.State != "open" || r.Change.Role != "mine" || lp == nil || lp.PRNumber != 3 || lp.Head.String() != "feat/x" ||
		lp.Base.String() != "main" || lp.State != readmodel.LinkAwaitingApproval || !strings.HasPrefix(lp.ProposedBy, "agent:mcp:") {
		t.Fatalf("change = %+v, proposal %+v", r.Change, lp)
	}
	if !strings.Contains(r.NextAction, "TUI の B") || strings.Contains(r.Change.Title.String(), "\x1b") {
		t.Errorf("next_action = %q, title %q", r.NextAction, r.Change.Title)
	}
	id := r.Change.ID

	// Again: the same change, still one proposal.
	var again readmodel.ChangeResult
	if out, bad := call("start_review", map[string]any{"pr": 3}, &again); bad || again.Change.ID != id {
		t.Fatalf("again: %s %+v", out, again.Change)
	}

	var a2, a1 readmodel.Approval
	call("get_approval", map[string]any{"change": id}, &a2)
	if len(a2.Screens) != 2 || a2.Screens[0].Kind != readmodel.ScreenLink || !a2.Screens[0].Opens ||
		a2.Screens[0].TUIKey != "B" || a2.Screens[0].Link == nil || a2.Screens[0].PRNumber != 3 ||
		a2.Screens[1].Kind != readmodel.ScreenPublish || a2.Screens[1].Opens {
		t.Fatalf("v2 = %+v", a2.Screens)
	}
	if l := a2.Screens[0].Link; l.Head.String() != "feat/x" || l.HeadOID != w.repo.OID("feat/x") ||
		strings.Contains(l.Title.String(), "\x1b") {
		t.Errorf("link = %+v", l)
	}
	call("get_approval", map[string]any{"change": id, "schema_version": 1}, &a1)
	if a1.HiddenScreens != 1 || len(a1.Screens) != 1 || a1.Screens[0].Kind != readmodel.ScreenPublish {
		t.Errorf("v1 = %+v (hidden %d)", a1.Screens, a1.HiddenScreens)
	}

	n := len(w.fake.Queries())
	if out, bad := call("sync_reviews", map[string]any{"change": id}, nil); !bad || !strings.Contains(out, "承認待ち") {
		t.Errorf("sync_reviews = %v %s", bad, out)
	}
	if got := len(w.fake.Queries()); got != n {
		t.Errorf("sync_reviews asked GitHub %d times", got-n)
	}
	noMutation(t, w.fake)
	if w.ref(t, "refs/yugao/pr/3/head") != "" {
		t.Error("the own PR was fetched")
	}
}
