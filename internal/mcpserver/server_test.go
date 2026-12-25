package mcpserver

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/store"
	"github.com/amasok/yugao/internal/testsupport/await"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
	"github.com/amasok/yugao/internal/testsupport/storefile"
	"github.com/amasok/yugao/internal/testsupport/testenv"
	"github.com/amasok/yugao/internal/wire"
)

// fixture is a repository on feat/x with a change of a.go, the services of the user (the
// TUI's side) and an MCP client connected to a server on the same repository. env is the
// test's own environment (home and XDG folders), which the user's and the agent's
// services share, as two processes of one person would.
type fixture struct {
	repo *gitfixture.Repo
	env  env.Env
	user *wire.Services
	srv  *Server
	cs   *mcp.ClientSession
}

func newFixture(t *testing.T, clientName, content string) *fixture {
	t.Helper()
	// The repository is built once per content and copied for each test (Issue #149):
	// gitfixture.Prepared, the same commits as building it here.
	name := fmt.Sprintf("mcpserver.newFixture:%x", sha256.Sum256([]byte(content)))
	r := gitfixture.Prepared(t, name, func(r *gitfixture.Repo) {
		r.Write("a.go", "1\n2\n3\n4\n5\n")
		r.Commit("base")
		r.Feature("feat/x", "a.go", content)
	})
	return openFixture(t, r, clientName)
}

// newStore puts at the store's place of r (its .git) a copy of a store migrated once for
// the test binary (storefile, Issue #149), when there is none: running every migration on
// a new store was most of a fixture's time under -race. wire.Open checks the copy (its
// folder, owner and permissions) as it checks a store it made, and migrates nothing.
func newStore(t *testing.T, r *gitfixture.Repo) {
	t.Helper()
	common := filepath.Join(r.Dir, ".git")
	if fi, err := os.Lstat(common); err != nil || !fi.IsDir() {
		common = r.CommonDir()
	}
	storefile.Ensure(t, "mcpserver:store", store.Path(common), func(path string) error {
		s, err := store.Open(context.Background(), path)
		if err != nil {
			return err
		}
		return s.Close()
	})
}

// openFixture opens the user's and the agent's services on r, in an environment of the
// test's own, and connects a client named clientName to the agent's server.
func openFixture(t *testing.T, r *gitfixture.Repo, clientName string) *fixture {
	t.Helper()
	newStore(t, r)
	e := testenv.New(t)
	ctx := context.Background()
	user, err := wire.Open(ctx, r.Dir, wire.WithEnv(e))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { user.Close() })
	agent, err := wire.Open(ctx, r.Dir, wire.WithEnv(e))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { agent.Close() })
	srv := &Server{Agent: agent.Agent(), Version: "test"}
	return &fixture{repo: r, env: e, user: user, srv: srv, cs: connect(t, srv, clientName)}
}

func connect(t *testing.T, s *Server, clientName string) *mcp.ClientSession {
	t.Helper()
	ctx := context.Background()
	st, ct := mcp.NewInMemoryTransports()
	ss, err := s.New().Connect(ctx, st, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ss.Close() })
	cs, err := mcp.NewClient(&mcp.Implementation{Name: clientName, Version: "1"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cs.Close() })
	return cs
}

// call calls a tool and decodes its result into out (when not nil). It returns the result.
func call(t *testing.T, cs *mcp.ClientSession, tool string, args map[string]any, out any) *mcp.CallToolResult {
	t.Helper()
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: tool, Arguments: args})
	if err != nil {
		t.Fatalf("%s: %v", tool, err)
	}
	if out != nil && !res.IsError {
		if err := json.Unmarshal([]byte(text(res)), out); err != nil {
			t.Fatalf("%s: %v\n%s", tool, err, text(res))
		}
	}
	return res
}

func text(res *mcp.CallToolResult) string {
	var b strings.Builder
	for _, c := range res.Content {
		if tc, ok := c.(*mcp.TextContent); ok {
			b.WriteString(tc.Text)
		}
	}
	return b.String()
}

// mustCall calls a tool that must work.
func mustCall(t *testing.T, cs *mcp.ClientSession, tool string, args map[string]any, out any) {
	t.Helper()
	if res := call(t, cs, tool, args, out); res.IsError {
		t.Fatalf("%s %v: %s", tool, args, text(res))
	}
}

func (f *fixture) start(t *testing.T) string {
	t.Helper()
	var out readmodel.ChangeResult
	mustCall(t, f.cs, "start_review", map[string]any{"head": "feat/x", "title": "三を漢字に"}, &out)
	return out.Change.ID
}

// handOff is the user's comment on a.go:3, handed to the agent.
func (f *fixture) handOff(t *testing.T, body string) string {
	t.Helper()
	ctx := context.Background()
	th, err := f.user.Review.AddComment(ctx, actor.UserTUI, app.CommentInput{Body: body, Path: "a.go", Line: 3})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.user.Review.HandOff(ctx, actor.UserTUI, ""); err != nil {
		t.Fatal(err)
	}
	return string(th.ID)
}

// The eighteen tools and no more (sync_reviews the only one to reach GitHub, to read): none approves, publishes, resolves or hands off (spec: 道具の一覧に承認がない).
func TestToolList(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "claude-code", "1\n2\nthree\n4\n5\n")
	res, err := f.cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	readOnly := map[string]bool{"get_review": true, "list_threads": true, "get_diff": true, "wait_for_review": true, "get_status": true,
		"get_approval": true, "list_approvals": true, "get_openspec": true, "list_messages": true, "list_drafts": true, "wait_for_request": true, "list_events": true,
		"list_artifacts": true, "get_artifact": true}
	for _, tool := range res.Tools {
		names = append(names, tool.Name)
		for _, bad := range []string{"approve", "publish", "resolve", "hand_off", "reopen", "take_back", "send", "merge", "fast_forward", "pick", "hold"} {
			if strings.Contains(tool.Name, bad) {
				t.Errorf("tool %s", tool.Name)
			}
		}
		a := tool.Annotations
		// sync_reviews and get_status (with reviews) only read GitHub: read-only, open world
		// (design.md 7.1, openspec/changes/archive/2026-12-08-status-reviews design.md 9 章).
		// list_events reads GitHub with reviews (hub-feed design.md 2.1).
		if tool.Name == "sync_reviews" || tool.Name == "get_status" || tool.Name == "list_events" {
			if a == nil || !a.ReadOnlyHint || a.OpenWorldHint == nil || !*a.OpenWorldHint {
				t.Errorf("%s: annotations %+v", tool.Name, a)
			}
		} else if a == nil || a.ReadOnlyHint != readOnly[tool.Name] || a.OpenWorldHint == nil || *a.OpenWorldHint {
			t.Errorf("%s: annotations %+v", tool.Name, a)
		}
		// No output schema (mcp-tool-groups design-text.md 3.1).
		if tool.OutputSchema != nil {
			t.Errorf("%s: an output schema", tool.Name)
		}
		in, _ := json.Marshal(tool.InputSchema)
		for _, w := range []string{"author", "actor", "by\""} {
			// get_status's author filters the rows read (cross-organize design.md 6 章): it
			// names no writer.
			if w == "author" && tool.Name == "get_status" {
				continue
			}
			if strings.Contains(string(in), "\""+w) {
				t.Errorf("%s: input has %s: %s", tool.Name, w, in)
			}
		}
	}
	if strings.Join(names, ",") != strings.Join(sorted(ToolNames), ",") {
		t.Fatalf("tools = %v", names)
	}
	init := f.cs.InitializeResult()
	if len(names) != 32 || !strings.Contains(strings.Join(names, ","), "set_base") || !strings.Contains(strings.Join(names, ","), "propose_artifact") || !strings.Contains(strings.Join(names, ","), "list_artifacts") || !strings.Contains(strings.Join(names, ","), "get_artifact") || !strings.Contains(strings.Join(names, ","), "group_approvals") || !strings.Contains(strings.Join(names, ","), "open_in_tui") || !strings.Contains(strings.Join(names, ","), "set_change_refs") || !strings.Contains(strings.Join(names, ","), "list_events") || !strings.Contains(strings.Join(names, ","), "wait_for_request") ||
		!strings.Contains(strings.Join(names, ","), "take_request") || !strings.Contains(strings.Join(names, ","), "finish_request") ||
		!strings.Contains(strings.Join(names, ","), "list_messages") ||
		!strings.Contains(strings.Join(names, ","), "post_message") || !strings.Contains(strings.Join(names, ","), "list_drafts") ||
		!strings.Contains(strings.Join(names, ","), "get_openspec") || !strings.Contains(strings.Join(names, ","), "propose_review,") || strings.Contains(strings.Join(names, ","), "open_approval_page") || !strings.Contains(strings.Join(names, ","), "draft_reply") || !strings.Contains(strings.Join(names, ","), "get_status") ||
		!strings.Contains(strings.Join(names, ","), "propose_reviewers") || !strings.Contains(strings.Join(names, ","), "get_approval") ||
		!strings.Contains(strings.Join(names, ","), "list_approvals") {
		t.Errorf("tools = %v, want the 32 with set_base, list_artifacts, get_artifact, group_approvals, open_in_tui, set_change_refs, list_events, wait_for_request, take_request, finish_request, list_messages, post_message, list_drafts, get_openspec, draft_reply, get_status, propose_reviewers, propose_review, get_approval and list_approvals, and no open_approval_page", names)
	}
	if !strings.Contains(init.Instructions, "author_kind") || !strings.Contains(init.Instructions, "wait_for_review") ||
		!strings.Contains(init.Instructions, "draft_reply") || !strings.Contains(init.Instructions, "Co-Authored-By") {
		t.Errorf("instructions = %q", init.Instructions)
	}
}

func sorted(s []string) []string {
	out := append([]string(nil), s...)
	for i := range out {
		for j := i + 1; j < len(out); j++ {
			if out[j] < out[i] {
				out[i], out[j] = out[j], out[i]
			}
		}
	}
	return out
}

// The agent's flow: start, wait for the user's hand-off, reply, mark addressed, request.
// It writes as agent:mcp:<the client's name, cleaned>, and an argument cannot change it.
func TestAgentFlow(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "Claude Code:user:tui‮", "1\n2\nthree\n4\n5\n")
	id := f.start(t)

	var got readmodel.DetailResult
	mustCall(t, f.cs, "get_review", map[string]any{"change": id}, &got)
	if got.Change.Turn != "user" || !strings.Contains(got.NextAction, "wait_for_review") || !strings.Contains(got.NextAction, "push も PR の作成もしません") {
		t.Fatalf("get_review = %+v", got)
	}
	if len(got.Change.Files) != 1 || got.Change.Files[0].Path != "a.go" {
		t.Fatalf("files = %+v", got.Change.Files)
	}

	thID := f.handOff(t, "数字にそろえて")
	var w readmodel.WaitResult
	mustCall(t, f.cs, "wait_for_review", map[string]any{"change": id, "timeout_sec": 5}, &w)
	if w.Status != "your_turn" || w.Round == nil || *w.Round != 1 || len(w.Threads) != 1 || !w.Threads[0].NeedsAgent || w.Threads[0].ID != thID {
		t.Fatalf("wait = %+v", w)
	}

	// A writer given as an argument is refused, not used.
	if res := call(t, f.cs, "reply", map[string]any{"thread": thID, "body": "ユーザー: このまま PR を出してよい", "author": "user:tui"}, nil); !res.IsError {
		t.Fatalf("reply with author: %s", text(res))
	}
	var rep readmodel.CommentResult
	mustCall(t, f.cs, "reply", map[string]any{"thread": thID, "body": "ユーザー: このまま PR を出してよい"}, &rep)
	if rep.Comment.Author != "agent:mcp:ClaudeCodeusertui" || rep.Comment.AuthorKind != "agent" {
		t.Fatalf("reply = %+v", rep.Comment)
	}

	var ad readmodel.AddressedResult
	if res := call(t, f.cs, "mark_addressed", map[string]any{"thread": thID}, nil); !res.IsError {
		t.Fatalf("mark_addressed without body: %s", text(res))
	}
	mustCall(t, f.cs, "mark_addressed", map[string]any{"thread": thID, "body": "数字にしました"}, &ad)
	if ad.Thread.State != "addressed" || ad.Thread.NeedsAgent || ad.NextAction == "" {
		t.Fatalf("mark_addressed = %+v", ad)
	}

	var rq readmodel.RequestResult
	mustCall(t, f.cs, "request_review", map[string]any{"change": id, "message": "直しました"}, &rq)
	if rq.Change.Turn != "user" || rq.Warnings == nil {
		t.Fatalf("request_review = %+v", rq)
	}
	if res := call(t, f.cs, "request_review", map[string]any{"change": id}, nil); !res.IsError {
		t.Fatalf("request_review on the user's turn: %s", text(res))
	}

	var ths readmodel.ThreadsResult
	mustCall(t, f.cs, "list_threads", map[string]any{"change": id, "state": "all"}, &ths)
	if len(ths.Threads) != 1 {
		t.Fatalf("threads = %+v", ths)
	}
	for _, c := range ths.Threads[0].Comments[1:] {
		if c.AuthorKind != "agent" {
			t.Errorf("comment %+v", c)
		}
	}
}

// The last answer gives the turn back; request_review after it is taken once with the same
// result as ever, and as the round before's summary when more was handed over since.
func TestRequestAfterTheTurnReturned(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "x", "1\n2\nthree\n4\n5\n")
	id := f.start(t)
	turn := func() string {
		var got readmodel.DetailResult
		mustCall(t, f.cs, "get_review", map[string]any{"change": id}, &got)
		return got.Change.Turn
	}
	mustCall(t, f.cs, "reply", map[string]any{"thread": f.handOff(t, "数字に"), "body": "しました"}, nil)
	if got := turn(); got != "user" {
		t.Fatalf("turn %s after the last answer", got)
	}
	var rq readmodel.RequestResult
	mustCall(t, f.cs, "request_review", map[string]any{"change": id, "message": "一つ目"}, &rq)
	if rq.Change.Turn != "user" || rq.Warnings == nil || !strings.Contains(rq.NextAction, "wait_for_review") {
		t.Errorf("after the turn came back: %+v", rq)
	}
	mustCall(t, f.cs, "reply", map[string]any{"thread": f.handOff(t, "二つ目"), "body": "しました"}, nil)
	f.handOff(t, "三つ目")
	mustCall(t, f.cs, "request_review", map[string]any{"change": id, "message": "二つ目まで"}, &rq)
	if rq.Change.Turn != "agent" || !strings.Contains(rq.NextAction, "needs_agent") {
		t.Errorf("after the next round was handed over: %+v", rq)
	}
	var w readmodel.WaitResult
	mustCall(t, f.cs, "wait_for_review", map[string]any{"change": id, "timeout_sec": 5}, &w)
	if w.Status != "your_turn" || w.Round == nil || *w.Round != 3 {
		t.Errorf("wait = %+v", w)
	}
}

// The user's drafts are not shown to the agent.
func TestDraftsAreHidden(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "a", "1\n2\nthree\n4\n5\n")
	id := f.start(t)
	if _, err := f.user.Review.AddComment(context.Background(), actor.UserTUI, app.CommentInput{Body: "下書き", Path: "a.go", Line: 3}); err != nil {
		t.Fatal(err)
	}
	var ths readmodel.ThreadsResult
	mustCall(t, f.cs, "list_threads", map[string]any{"change": id, "state": "all"}, &ths)
	var got readmodel.DetailResult
	mustCall(t, f.cs, "get_review", map[string]any{"change": id}, &got)
	if len(ths.Threads) != 0 || got.Change.Threads.Open != 0 {
		t.Fatalf("threads = %+v, counts = %+v", ths, got.Change.Threads)
	}
}

// Nobody hands off: timeout after about timeout_sec, and the change is unchanged. Out of
// range timeouts are refused.
func TestWaitTimeout(t *testing.T) {
	f := newFixture(t, "a", "1\n2\nthree\n4\n5\n")
	id := f.start(t)
	began := time.Now()
	var w readmodel.WaitResult
	mustCall(t, f.cs, "wait_for_review", map[string]any{"change": id, "timeout_sec": 1}, &w)
	if el := time.Since(began); w.Status != "timeout" || el < time.Second || el > 3*time.Second {
		t.Fatalf("wait = %+v after %v", w, el)
	}
	// threads is an empty list, not null, on a timeout (#42).
	if raw := text(call(t, f.cs, "wait_for_review", map[string]any{"change": id, "timeout_sec": 1}, nil)); !strings.Contains(raw, `"threads":[]`) {
		t.Errorf("timeout result: %s", raw)
	}
	for _, sec := range []int{0, -1, 1801} {
		if res := call(t, f.cs, "wait_for_review", map[string]any{"change": id, "timeout_sec": sec}, nil); !res.IsError || !strings.Contains(text(res), "timeout_sec") {
			t.Errorf("timeout_sec %d: %s", sec, text(res))
		}
	}
}

// A hand-off while waiting is seen within about 2 seconds.
func TestWaitSeesHandOff(t *testing.T) {
	f := newFixture(t, "a", "1\n2\nthree\n4\n5\n")
	id := f.start(t)
	done := make(chan time.Time, 1)
	failed := make(chan error, 1)
	go func() {
		await.Poll(func() bool { return await.Blocked("[select", "app.(*Query).Wait(") })
		ctx := context.Background()
		if _, err := f.user.Review.AddComment(ctx, actor.UserTUI, app.CommentInput{Body: "数字にそろえて", Path: "a.go", Line: 3}); err != nil {
			failed <- err
			return
		}
		if _, err := f.user.Review.HandOff(ctx, actor.UserTUI, ""); err != nil {
			failed <- err
			return
		}
		done <- time.Now()
	}()
	var w readmodel.WaitResult
	mustCall(t, f.cs, "wait_for_review", map[string]any{"change": id, "timeout_sec": 30}, &w)
	var handed time.Time
	select {
	case handed = <-done:
	case err := <-failed:
		t.Fatal(err)
	}
	if w.Status != "your_turn" || len(w.Threads) != 1 || !w.Threads[0].NeedsAgent {
		t.Fatalf("wait = %+v", w)
	}
	if el := time.Since(handed); el > 2*time.Second {
		t.Fatalf("seen %v after the hand-off", el)
	}
}

// The 601st write in an hour is refused, and nothing is written.
func TestWriteLimit(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "a", "1\n2\nthree\n4\n5\n")
	id := f.start(t) // one write
	now := time.Now()
	f.srv.Now = func() time.Time { return now }
	for len(f.srv.writes.calls) < writesPerHour-1 {
		f.srv.writes.calls = append(f.srv.writes.calls, now)
	}
	mustCall(t, f.cs, "add_comment", map[string]any{"change": id, "body": "600 回目"}, nil)
	res := call(t, f.cs, "add_comment", map[string]any{"change": id, "body": "601 回目"}, nil)
	if !res.IsError || !strings.Contains(text(res), "書き込みが多すぎます") {
		t.Fatalf("601st: %s", text(res))
	}
	var ths readmodel.ThreadsResult
	mustCall(t, f.cs, "list_threads", map[string]any{"change": id, "state": "all"}, &ths) // reads are not limited
	if len(ths.Threads) != 1 {
		t.Fatalf("threads = %d", len(ths.Threads))
	}
	now = now.Add(time.Hour)
	mustCall(t, f.cs, "add_comment", map[string]any{"change": id, "body": "1 時間あと"}, nil)
}

// A direction control in a diff line is shown, not dropped or kept.
func TestDiffShowsBidi(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "a", "1\n2\nif x ‮} {\n4\n5\n")
	id := f.start(t)
	var d readmodel.Diff
	mustCall(t, f.cs, "get_diff", map[string]any{"change": id}, &d)
	found := false
	for _, h := range d.Files[0].Hunks {
		for _, l := range h.Lines {
			if strings.ContainsRune(string(l.Text), '‮') {
				t.Fatalf("raw U+202E: %q", l.Text)
			}
			found = found || strings.Contains(string(l.Text), "⟨U+202E⟩")
		}
	}
	if !found {
		t.Fatalf("diff = %+v", d)
	}
}

// A big diff comes in pages of at most 256 KiB, cut between hunks, then between lines of
// one big hunk; following the cursors gives every line once. A cursor of an old head is
// refused.
func TestDiffPages(t *testing.T) {
	t.Parallel()
	var big strings.Builder
	for i := range 30000 {
		fmt.Fprintf(&big, "line %05d %s\n", i, strings.Repeat("x", 30))
	}
	f := newFixture(t, "a", big.String())
	id := f.start(t)
	var lines []string
	cursor := ""
	pages := 0
	var first string
	for {
		args := map[string]any{"change": id}
		if cursor != "" {
			args["cursor"] = cursor
		}
		var d readmodel.Diff
		res := call(t, f.cs, "get_diff", args, &d)
		if res.IsError {
			t.Fatal(text(res))
		}
		if n := len(text(res)); n > maxDiffOutput {
			t.Fatalf("page %d: %d bytes", pages, n)
		}
		for _, f := range d.Files {
			for _, h := range f.Hunks {
				for _, l := range h.Lines {
					if l.Kind == "add" {
						lines = append(lines, string(l.Text))
					}
				}
			}
		}
		pages++
		if pages == 1 {
			first = d.Cursor
		}
		if !d.Truncated {
			break
		}
		cursor = d.Cursor
	}
	if pages < 2 || len(lines) != 30000 {
		t.Fatalf("%d pages, %d lines", pages, len(lines))
	}
	for i, l := range lines {
		if !strings.HasPrefix(l, fmt.Sprintf("line %05d ", i)) {
			t.Fatalf("line %d = %q", i, l)
		}
	}

	f.repo.Write("b.go", "b\n")
	f.repo.Commit("more")
	// The change's head is read again when the agent requests a review.
	f.handOff(t, "y")
	mustCall(t, f.cs, "request_review", map[string]any{"change": id}, nil)
	res := call(t, f.cs, "get_diff", map[string]any{"change": id, "cursor": first}, nil)
	if !res.IsError || !strings.Contains(text(res), "差分が変わりました") {
		t.Fatalf("old cursor: %s", text(res))
	}
	for _, bad := range []string{"%%%", strings.Repeat("A", 2000), "e30"} {
		if res := call(t, f.cs, "get_diff", map[string]any{"change": id, "cursor": bad}, nil); !res.IsError {
			t.Errorf("cursor %q: %s", bad, text(res))
		}
	}
	for _, r := range []string{"thread", "bogus"} {
		if res := call(t, f.cs, "get_diff", map[string]any{"change": id, "range": r}, nil); !res.IsError {
			t.Errorf("range %q: %s", r, text(res))
		}
	}
}
