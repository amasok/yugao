package wire

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"testing"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/spf13/cobra"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/cli"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/mcpserver"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// Attacks on #41: the empty conversation's thread on another person's pull request.

func convCount(t *testing.T, s *Services, id string) int {
	t.Helper()
	ths, err := s.Query.Threads(ctx, user, id, app.ThreadFilter{State: "all"})
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, th := range ths {
		if th.GitHub != nil && th.GitHub.Subject == string(review.SubjectConversation) {
			n++
		}
	}
	return n
}

// Many syncs (also from another process) make one conversation thread only.
func TestAttackEmptyConversationOnce(t *testing.T) {
	t.Parallel()
	w := newTheirs(t)
	c := w.start(t)
	m := w.openMCP(t)
	for i := 0; i < 4; i++ {
		if _, err := w.s.Sync.SyncPR(ctx, user, c.ID, app.SyncOptions{Force: true}); err != nil {
			t.Fatal(err)
		}
		if _, err := m.Sync.SyncPR(ctx, actor.AgentMCP("claude"), c.ID, app.SyncOptions{Force: true}); err != nil {
			t.Fatal(err)
		}
	}
	if n := convCount(t, w.s, c.ID); n != 1 {
		t.Fatalf("conversation threads = %d", n)
	}
}

// On the viewer's own pull request an empty conversation makes no thread, as before.
func TestAttackEmptyConversationOursNone(t *testing.T) {
	t.Parallel()
	f := published(t)
	f.pulls.EditReview(1, func(r *fakegithub.ReviewData) { r.HeadOID = f.repo.OID("feat/x") })
	for i := 0; i < 2; i++ {
		if _, err := f.s.Sync.SyncPR(ctx, user, f.change, app.SyncOptions{Force: true}); err != nil {
			t.Fatal(err)
		}
	}
	if n := convCount(t, f.s, f.change); n != 0 {
		t.Fatalf("conversation threads on our own pull request = %d", n)
	}
	ths, err := f.s.Query.Threads(ctx, actor.AgentMCP("claude"), f.change, app.ThreadFilter{State: "all"})
	if err != nil || len(ths) != 0 {
		t.Fatalf("agent's threads = %+v, %v", ths, err)
	}
}

// The empty thread does not count as work for anyone.
func TestAttackEmptyConversationCounts(t *testing.T) {
	t.Parallel()
	w := newTheirs(t)
	c := w.start(t)
	ov, err := w.s.Query.Overview(ctx, user, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if ov.Unresolved != 0 || ov.NeedsAgent != 0 {
		t.Errorf("counts = %d unresolved, %d needs agent", ov.Unresolved, ov.NeedsAgent)
	}
	if ov.GH != nil && (ov.GH.Awaiting != 0 || ov.GH.New != 0) {
		t.Errorf("board = %+v", ov.GH)
	}
	if ov.PR != nil && ov.PR.NotHanded != 0 {
		t.Errorf("pr = %+v", ov.PR)
	}
	st := readStatus(t, w.repo.Dir)
	if st.Totals.Agent != 0 || st.Totals.Awaiting != 0 || st.Totals.Held != 0 || st.Totals.Failed != 0 {
		t.Errorf("totals = %+v", st.Totals)
	}
	// With the filter of what is open and not for the agent, the thread is still one
	// (the user's body goes on it), and the agent's own list shows it too.
	for _, a := range []actor.Actor{user, actor.AgentMCP("claude"), actor.AgentCLI} {
		ths, err := w.s.Query.Threads(ctx, a, c.ID, app.ThreadFilter{State: "open"})
		if err != nil {
			t.Fatal(err)
		}
		if len(ths) != 1 {
			t.Errorf("%s sees %d threads", a, len(ths))
		}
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
	giveTheirs(t, w, c.ID)
	m := w.openMCP(t)
	cs := connectMCP(t, &mcpserver.Server{Review: m.Review, Query: m.Query, Version: "test"})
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
	if _, _, err := w.s.Review.RequestReview(ctx, actor.AgentMCP("claude"), c.ID, "書きました"); err != nil {
		t.Fatal(err)
	}
	pv := w.prepareReview(t, c.ID)
	if pv.Body == nil || !pv.Body.CanSend || !strings.Contains(pv.Body.Body, "CLI の本文") {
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

// A body sent, then synced: GitHub's review body lands in the same single conversation
// thread, however many times it is synced.
func TestAttackEmptyConversationAfterSend(t *testing.T) {
	t.Parallel()
	w := newTheirs(t)
	c := w.start(t)
	w.draftBody(t, c.ID, "送った本文")
	pv := w.prepareReview(t, c.ID)
	pv.Event = readmodel.ReviewRequestChanges
	if pv.Body == nil || !pv.Body.Selected {
		t.Fatalf("body = %+v", pv.Body)
	}
	if _, err := w.s.Publish.ApproveReview(ctx, user, pv); err != nil {
		t.Fatal(err)
	}
	w.send(t)
	if len(w.pulls.ReviewWrites()) != 1 {
		t.Fatalf("writes = %s", reviewWrites(w.pulls.ReviewWrites()))
	}
	for i := 0; i < 2; i++ {
		if _, err := w.s.Sync.SyncPR(ctx, user, c.ID, app.SyncOptions{Force: true}); err != nil {
			t.Fatal(err)
		}
	}
	conv := w.convThread(t, c.ID)
	found := false
	for _, cm := range conv.Comments {
		if strings.Contains(cm.Body, "送った本文") && !cm.Draft {
			found = true
		}
	}
	if !found {
		t.Errorf("GitHub's review body is not in the conversation: %+v", conv.Comments)
	}
}

// #37 stays: an existing pending review takes no body (also on an empty conversation); with
// none, the body goes with the make.
func TestAttackEmptyConversationPending(t *testing.T) {
	t.Parallel()
	w := newTheirs(t)
	c := w.start(t)
	w.draftBody(t, c.ID, "本文です")
	w.pulls.SetPending(2, &fakegithub.Pending{ID: "PRR_e", Commit: w.head})
	pv := w.prepareReview(t, c.ID)
	pv.SendMode = readmodel.SendPending
	pv.Body.Selected = true
	if !pv.BodyBlocked() {
		t.Fatalf("not blocked: %+v", pv.PendingReview)
	}
	if _, err := w.s.Publish.ApproveReview(ctx, user, pv); !errors.Is(err, app.ErrPendingNoBody) {
		t.Fatalf("approve = %v", err)
	}
	w.send(t)
	if n := len(w.pulls.Writes()); n != 0 {
		t.Errorf("writes = %s", writeOps(w.pulls.Writes()))
	}

	w2 := newTheirs(t)
	c2 := w2.start(t)
	w2.draftBody(t, c2.ID, "本文です")
	pv = w2.prepareReview(t, c2.ID)
	pv.SendMode = readmodel.SendPending
	if pv.BodyBlocked() || pv.Body == nil || !pv.Body.Selected {
		t.Fatalf("body = %+v", pv.Body)
	}
	if _, err := w2.s.Publish.ApproveReview(ctx, user, pv); err != nil {
		t.Fatalf("approve: %v", err)
	}
	w2.send(t)
	pr := w2.pulls.PendingOf(2)
	if pr == nil || !strings.Contains(pr.Body, "本文です") {
		t.Fatalf("pending = %+v (writes %s)", pr, writeOps(w2.pulls.Writes()))
	}
}
