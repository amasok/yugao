package wire

import (
	"strings"
	"testing"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/mcpserver"
)

// A sync through the MCP server copies GitHub's title and body of the published pull
// request into pr_snapshots as they are (#166, design.md 3.3), through the fake GitHub and
// the real store; a second sync (no text change) keeps them.
func TestSyncCopiesTheTitleAndBodyAttack(t *testing.T) {
	t.Parallel()
	f := published(t)
	f.reviewed(t)
	prs := f.pulls.List()
	if len(prs) != 1 {
		t.Fatalf("%d pull requests", len(prs))
	}
	db := f.rawDB(t)
	read := func() (title, body string, textRead, cut int) {
		t.Helper()
		if err := db.QueryRow(`SELECT title, body, text_read, body_cut FROM pr_snapshots`).Scan(&title, &body, &textRead, &cut); err != nil {
			t.Fatal(err)
		}
		return
	}
	// Publishing writes a snapshot of its own: the text is read by the sync, not before.
	cs := connectMCP(t, &mcpserver.Server{Agent: f.openMCP(t).Agent(), Version: "test"})
	res, err := cs.CallTool(ctx, &mcpsdk.CallToolParams{Name: "sync_reviews", Arguments: map[string]any{"change": f.change}})
	if err != nil || res.IsError {
		t.Fatalf("sync: %v %+v", err, res)
	}
	title, body, textRead, cut := read()
	if textRead != 1 || cut != 0 {
		t.Fatalf("text_read %d, body_cut %d", textRead, cut)
	}
	if title != review.NormalizeNL(prs[0].Title) || body != review.NormalizeNL(prs[0].Body) {
		t.Errorf("copied %q / %q, GitHub has %q / %q", title, body, prs[0].Title, prs[0].Body)
	}
	if prs[0].Title == "" || strings.TrimSpace(title) == "" {
		t.Errorf("the title is empty: %q", title)
	}
	// What was created has yugao's marker in its body: the copy has it too (raw).
	if strings.Contains(prs[0].Body, "yugao:op=") && !strings.Contains(body, "yugao:op=") {
		t.Errorf("the marker is not in the copy: %q", body)
	}
}
