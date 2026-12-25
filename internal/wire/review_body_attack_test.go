package wire

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"strings"
	"testing"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/spf13/cobra"

	"github.com/amasok/yugao/internal/cli"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/mcpserver"
	"github.com/amasok/yugao/internal/readmodel"
)

// Attacks on #41: the empty conversation's thread on another person's pull request, through
// the entry points wire assembles (the status, the MCP server, the CLI). The rules of it are
// tested in app (review_body_test.go, #136).

// The empty thread does not count as work in the status's totals (the counts of the
// overview and the thread lists: app's TestAttackEmptyConversationCounts).
func TestAttackEmptyConversationCounts(t *testing.T) {
	t.Parallel()
	w := newTheirs(t)
	w.start(t)
	st := readStatus(t, w.repo.Dir)
	if st.Totals.Agent != 0 || st.Totals.Awaiting != 0 || st.Totals.Held != 0 || st.Totals.Failed != 0 {
		t.Errorf("totals = %+v", st.Totals)
	}
}

func mcpTool(t *testing.T, cs *mcpsdk.ClientSession, tool string, args map[string]any, out any) bool {
	t.Helper()
	res, err := cs.CallTool(ctx, &mcpsdk.CallToolParams{Name: tool, Arguments: args})
	if err != nil {
		t.Fatalf("%s: %v", tool, err)
	}
	var sb strings.Builder
	for _, c := range res.Content {
		if tc, ok := c.(*mcpsdk.TextContent); ok {
			sb.WriteString(tc.Text)
		}
	}
	if res.IsError {
		t.Logf("%s refused: %s", tool, sb.String())
		return false
	}
	if out != nil {
		if err := json.Unmarshal([]byte(sb.String()), out); err != nil {
			t.Fatalf("%s: %v\n%s", tool, err, sb.String())
		}
	}
	return true
}

// The agent finds the empty conversation through list_threads and drafts the body with
// draft_reply; the user approves and it goes as a review of only a body. The CLI too.
func TestAttackEmptyConversationMCPAndCLI(t *testing.T) {
	t.Parallel()
	w := newTheirs(t)
	c := w.start(t)
	giveTheirs(t, w, string(c.ID))
	m := w.openMCP(t)
	cs := connectMCP(t, &mcpserver.Server{Agent: m.Agent(), Version: "test"})
	var listed struct {
		Threads []readmodel.Thread `json:"threads"`
	}
	if !mcpTool(t, cs, "list_threads", map[string]any{"change": c.ID, "state": "all"}, &listed) {
		t.Fatal("list_threads refused")
	}
	ths := listed.Threads
	var conv *readmodel.Thread
	for i := range ths {
		if ths[i].GitHub != nil && ths[i].GitHub.Subject == "conversation" {
			conv = &ths[i]
		}
	}
	if conv == nil {
		t.Fatalf("the agent does not see the conversation: %+v", ths)
	}
	if !mcpTool(t, cs, "draft_reply", map[string]any{"thread": conv.ID, "body": "MCP の本文"}, nil) {
		t.Fatal("draft_reply refused")
	}
	// The CLI drafts again on the same thread: the draft is the latest of the agent.
	root := &cobra.Command{Use: "yugao", SilenceUsage: true, SilenceErrors: true}
	root.AddCommand(cli.Commands(func(context.Context) (*cli.Services, error) {
		return &cli.Services{Review: w.s.Review, Query: w.s.Query, Close: func() error { return nil }}, nil
	})...)
	var buf bytes.Buffer
	root.SetOut(&buf)
	root.SetErr(io.Discard)
	root.SetArgs([]string{"thread", "draft-reply", conv.ID, "--body", "CLI の本文"})
	if err := root.ExecuteContext(ctx); err != nil {
		t.Fatalf("cli: %v", err)
	}
	if _, _, err := w.s.Review.RequestReview(ctx, actor.AgentMCP("claude"), "", string(c.ID), "書きました"); err != nil {
		t.Fatal(err)
	}
	pv := w.prepareReview(t, string(c.ID))
	if pv.Body == nil || !pv.Body.CanSend || !strings.Contains(pv.Body.Body.String(), "CLI の本文") {
		t.Fatalf("body = %+v", pv.Body)
	}
	pv.Body.Selected = true
	pv.Event = readmodel.ReviewComment
	if _, err := w.s.Publish.ApproveReview(ctx, user, pv); err != nil {
		t.Fatalf("approve: %v", err)
	}
	w.send(t)
	ws := w.pulls.ReviewWrites()
	if len(ws) != 1 || !strings.Contains(ws[0].Body, "CLI の本文") || strings.Contains(ws[0].Body, "MCP の本文") {
		t.Fatalf("writes = %+v", ws)
	}
}
