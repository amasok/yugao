package mcpserver

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unicode"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/yugao/internal/readmodel"
)

// The attacks on --tool-prefix that toolnames_test.go does not make: names a client may
// send, what a refused call leaves behind, the limits counted by the inner name, the
// lists' pages and the calls at once.

// noRawControl fails when s has a control or format (bidi, tag) character.
func noRawControl(t *testing.T, what, s string) {
	t.Helper()
	for _, r := range s {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			t.Errorf("%s: %U in %q", what, r, s)
			return
		}
	}
}

// Names a hostile client sends: each is refused as an unknown tool and prompt with a text
// that quotes the name and says nothing more (no inner name, no list of the registered).
func TestAttackPrefixedHostileNames(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "a", "1\n2\nthree\n4\n5\n").prefixed(t, "a", "zz_")
	ctx := context.Background()
	names := []string{
		"",
		" ",
		"zz_ start_review",
		"zz_start_review ",
		"zz_start_review\x00",
		"zz_start_review\n",
		"ZZ_start_review",
		"zz_START_REVIEW",
		"zz_zz_",
		"zz_zz_zz_start_review",
		"zz_‮start_review",
		"zz_start_review\U000E0041",
		"zz_​start_review",
		"zz_start́_review",
		"zz_" + strings.Repeat("a", 1<<20),
		strings.Repeat("zz_", 100000) + "start_review",
		"zz_start_review/../start_review",
		"zz_%73tart_review",
		"zz_\xff\xfe",
		"\x1b]0;pwn\x07zz_start_review",
	}
	for _, name := range names {
		_, err := f.cs.CallTool(ctx, &mcp.CallToolParams{Name: name})
		var we *jsonrpc.Error
		if !errors.As(err, &we) || we.Code != jsonrpc.CodeInvalidParams || !strings.HasPrefix(we.Message, "unknown tool ") {
			t.Errorf("tool %.20q: %v", name, err)
			continue
		}
		noRawControl(t, "tool message", we.Message)
		if strings.Contains(we.Message, "ask_review") || strings.Contains(we.Message, "list_repos") || (name != "" && len(we.Message) > 3*len(name)+64) {
			t.Errorf("tool %.20q: the message says more than the name (%d bytes)", name, len(we.Message))
		}
		_, err = f.cs.GetPrompt(ctx, &mcp.GetPromptParams{Name: name})
		if !errors.As(err, &we) || we.Code != jsonrpc.CodeInvalidParams || !strings.HasPrefix(we.Message, "unknown prompt ") {
			t.Errorf("prompt %.20q: %v", name, err)
			continue
		}
		noRawControl(t, "prompt message", we.Message)
	}
	if n := len(f.srv.writes.calls); n != 0 {
		t.Errorf("%d writes counted", n)
	}
}

// A request without params reaches the middleware without a panic, with the name never
// taken (the SDK's own check refuses it).
func TestAttackPublicNamesWithoutParams(t *testing.T) {
	t.Parallel()
	s := &Server{Version: "test", ToolPrefix: mustPrefix(t, "zz_")}
	s.New()
	var seen []mcp.Request
	next := func(_ context.Context, _ string, req mcp.Request) (mcp.Result, error) {
		seen = append(seen, req)
		return nil, nil
	}
	h := s.publicNames(next)
	for _, req := range []mcp.Request{&mcp.CallToolRequest{}, &mcp.GetPromptRequest{}} {
		if _, err := h(context.Background(), "x", req); err != nil {
			t.Errorf("%T: %v", req, err)
		}
	}
	if len(seen) != 2 {
		t.Fatalf("next called %d times", len(seen))
	}
	if r := seen[0].(*mcp.CallToolRequest); r.Params != nil {
		t.Errorf("params made: %+v", r.Params)
	}
	// Nil results of a list are passed on as they are.
	for _, res := range []mcp.Result{(*mcp.ListToolsResult)(nil), (*mcp.ListPromptsResult)(nil)} {
		got, err := s.publicNames(func(context.Context, string, mcp.Request) (mcp.Result, error) { return res, nil })(context.Background(), "x", &mcp.ListToolsRequest{})
		if err != nil || got != res {
			t.Errorf("%T: %v, %v", res, got, err)
		}
	}
}

// The pages of tools/list: the cursor of the client reaches the SDK as it came, the
// next cursor comes back as it was, only the names change, and what the SDK handed out is
// not changed.
func TestAttackPublicNamesListPages(t *testing.T) {
	t.Parallel()
	s := &Server{Version: "test", ToolPrefix: mustPrefix(t, "zz_")}
	s.New()
	inner := []*mcp.Tool{{Name: "get_review"}, {Name: "get_diff"}}
	var gotCursor string
	h := s.publicNames(func(_ context.Context, _ string, req mcp.Request) (mcp.Result, error) {
		if r, ok := req.(*mcp.ListToolsRequest); ok && r.Params != nil {
			gotCursor = r.Params.Cursor
		}
		return &mcp.ListToolsResult{Tools: inner, NextCursor: "next-page"}, nil
	})
	for _, cursor := range []string{"", "page-2", "zz_page", "\x1b[2J"} {
		gotCursor = "unset"
		res, err := h(context.Background(), "tools/list", &mcp.ListToolsRequest{Params: &mcp.ListToolsParams{Cursor: cursor}})
		if err != nil {
			t.Fatal(err)
		}
		got := res.(*mcp.ListToolsResult)
		if gotCursor != cursor || got.NextCursor != "next-page" {
			t.Errorf("cursor %q reached %q, next %q", cursor, gotCursor, got.NextCursor)
		}
		if len(got.Tools) != 2 || got.Tools[0].Name != "zz_get_review" || got.Tools[1].Name != "zz_get_diff" {
			t.Errorf("tools %v", got.Tools)
		}
	}
	if inner[0].Name != "get_review" || inner[1].Name != "get_diff" {
		t.Errorf("the SDK's tools were changed: %s %s", inner[0].Name, inner[1].Name)
	}
	// The same for prompts.
	hp := s.publicNames(func(context.Context, string, mcp.Request) (mcp.Result, error) {
		return &mcp.ListPromptsResult{Prompts: []*mcp.Prompt{{Name: "ask_review"}}, NextCursor: "p2"}, nil
	})
	res, err := hp(context.Background(), "prompts/list", &mcp.ListPromptsRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if got := res.(*mcp.ListPromptsResult); got.NextCursor != "p2" || len(got.Prompts) != 1 || got.Prompts[0].Name != "zz_ask_review" {
		t.Errorf("prompts %+v", got)
	}
}

// A list that fails fails as it did: the error passes through unchanged.
func TestAttackPublicNamesErrorPassesThrough(t *testing.T) {
	t.Parallel()
	s := &Server{Version: "test", ToolPrefix: mustPrefix(t, "zz_")}
	s.New()
	want := fmt.Errorf("boom")
	_, err := s.publicNames(func(context.Context, string, mcp.Request) (mcp.Result, error) { return nil, want })(context.Background(), "tools/list", &mcp.ListToolsRequest{})
	if err != want {
		t.Errorf("err %v", err)
	}
}

// A cursor the SDK does not know is answered the same with and without the prefix.
func TestAttackPrefixedBadListCursor(t *testing.T) {
	t.Parallel()
	plain := connect(t, &Server{Version: "test"}, "c")
	zz := connect(t, &Server{Version: "test", ToolPrefix: mustPrefix(t, "zz_")}, "c")
	ctx := context.Background()
	for _, c := range []string{"zz_", "!!!", strings.Repeat("A", 1<<16)} {
		_, e1 := plain.ListTools(ctx, &mcp.ListToolsParams{Cursor: c})
		_, e2 := zz.ListTools(ctx, &mcp.ListToolsParams{Cursor: c})
		if (e1 == nil) != (e2 == nil) {
			t.Errorf("tools cursor %.10q: plain %v, prefixed %v", c, e1, e2)
		}
		_, e1 = plain.ListPrompts(ctx, &mcp.ListPromptsParams{Cursor: c})
		_, e2 = zz.ListPrompts(ctx, &mcp.ListPromptsParams{Cursor: c})
		if (e1 == nil) != (e2 == nil) {
			t.Errorf("prompts cursor %.10q: plain %v, prefixed %v", c, e1, e2)
		}
	}
}

// A refused call counts nothing against the writes of the hour, writes nothing, and a
// call that is let through counts once, by the inner name; the writer stays the client.
func TestAttackPrefixedRefusedCountsNothing(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "zz_evil", "1\n2\nthree\n4\n5\n").prefixed(t, "zz_evil", "zz_")
	ctx := context.Background()
	for range 50 {
		for _, name := range []string{"start_review", "add_comment", "zz_", "zz_zz_add_comment", "zz_ask_review", ""} {
			if _, err := f.cs.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: map[string]any{"head": "feat/x", "title": "t"}}); err == nil {
				t.Fatalf("%q was let through", name)
			}
		}
	}
	if n := len(f.srv.writes.calls); n != 0 {
		t.Fatalf("%d writes counted after refusals", n)
	}
	var out readmodel.ChangeResult
	mustCall(t, f.cs, "zz_start_review", map[string]any{"head": "feat/x", "title": "三を漢字に"}, &out)
	if n := len(f.srv.writes.calls); n != 1 {
		t.Fatalf("%d writes counted, want 1", n)
	}
	var c readmodel.ThreadResult
	mustCall(t, f.cs, "zz_add_comment", map[string]any{"change": out.Change.ID, "body": "x"}, &c)
	if len(c.Thread.Comments) != 1 || c.Thread.Comments[0].Author != "agent:mcp:zz_evil" {
		t.Errorf("thread %+v", c.Thread)
	}
	// Reads do not count.
	mustCall(t, f.cs, "zz_get_review", map[string]any{"change": out.Change.ID}, nil)
	mustCall(t, f.cs, "zz_list_threads", map[string]any{"change": out.Change.ID}, nil)
	if n := len(f.srv.writes.calls); n != 2 {
		t.Errorf("%d writes counted, want 2", n)
	}
}

// At the limit, the zz_ name of a write is stopped by the count of the inner name; the
// refused names do not use up the room.
func TestAttackPrefixedWriteLimit(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "a", "1\n2\nthree\n4\n5\n").prefixed(t, "a", "zz_")
	var out readmodel.ChangeResult
	mustCall(t, f.cs, "zz_start_review", map[string]any{"head": "feat/x", "title": "x"}, &out)
	now := time.Now()
	f.srv.Now = func() time.Time { return now }
	f.srv.writes.mu.Lock()
	f.srv.writes.calls = f.srv.writes.calls[:0]
	for len(f.srv.writes.calls) < writesPerHour-3 {
		f.srv.writes.calls = append(f.srv.writes.calls, now)
	}
	f.srv.writes.mu.Unlock()

	var ok, limited, other, unknown atomic.Int64
	var wg sync.WaitGroup
	ctx := context.Background()
	for i := range 20 {
		wg.Add(2)
		go func() {
			defer wg.Done()
			res, err := f.cs.CallTool(ctx, &mcp.CallToolParams{Name: "zz_add_comment", Arguments: map[string]any{"change": out.Change.ID, "body": fmt.Sprint("c", i)}})
			switch {
			case err != nil:
				other.Add(1)
			case !res.IsError:
				ok.Add(1)
			case strings.Contains(text(res), "書き込みが多すぎます"):
				limited.Add(1)
			default:
				other.Add(1)
			}
		}()
		go func() {
			defer wg.Done()
			if _, err := f.cs.CallTool(ctx, &mcp.CallToolParams{Name: "add_comment", Arguments: map[string]any{"change": out.Change.ID, "body": "x"}}); err != nil {
				unknown.Add(1)
			}
		}()
	}
	wg.Wait()
	if ok.Load() != 3 || limited.Load() != 17 || other.Load() != 0 || unknown.Load() != 20 {
		t.Errorf("ok %d, limited %d, other %d, unknown %d; want 3, 17, 0, 20", ok.Load(), limited.Load(), other.Load(), unknown.Load())
	}
	var ths readmodel.DetailResult
	mustCall(t, f.cs, "zz_get_review", map[string]any{"change": out.Change.ID}, &ths)
}

// get_diff's 256 KiB is held for zz_get_diff (the limit is by the inner name): every
// page is within it and the cursors reach every line once.
func TestAttackPrefixedDiffPages(t *testing.T) {
	t.Parallel()
	var big strings.Builder
	for i := range 20000 {
		fmt.Fprintf(&big, "line %05d %s\n", i, strings.Repeat("x", 30))
	}
	f := newFixture(t, "a", big.String()).prefixed(t, "a", "zz_")
	var out readmodel.ChangeResult
	mustCall(t, f.cs, "zz_start_review", map[string]any{"head": "feat/x", "title": "x"}, &out)
	cursor, pages, lines := "", 0, 0
	for {
		args := map[string]any{"change": out.Change.ID}
		if cursor != "" {
			args["cursor"] = cursor
		}
		var d readmodel.Diff
		res := call(t, f.cs, "zz_get_diff", args, &d)
		if res.IsError {
			t.Fatalf("page %d: %s", pages, text(res))
		}
		if n := len(text(res)); n > maxDiffOutput {
			t.Fatalf("page %d: %d bytes", pages, n)
		}
		for _, fl := range d.Files {
			for _, h := range fl.Hunks {
				for _, l := range h.Lines {
					if l.Kind == "add" {
						lines++
					}
				}
			}
		}
		pages++
		if !d.Truncated || pages > 400 {
			break
		}
		cursor = d.Cursor
	}
	if pages < 2 || lines != 20000 {
		t.Errorf("%d pages, %d lines", pages, lines)
	}
}

// The waits at once and the calls refused, with lists, all together (-race): the inner
// count of waits and the names stay right.
func TestAttackPrefixedMixedAtOnce(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "a", "1\n2\nthree\n4\n5\n").prefixed(t, "a", "zz_")
	var out readmodel.ChangeResult
	mustCall(t, f.cs, "zz_start_review", map[string]any{"head": "feat/x", "title": "x"}, &out)
	cs2 := connect(t, f.srv, "b")
	ctx := context.Background()
	var wg sync.WaitGroup
	for i := range 12 {
		cs := f.cs
		if i%2 == 1 {
			cs = cs2
		}
		wg.Go(func() {
			for range 4 {
				l, err := cs.ListTools(ctx, nil)
				if err != nil || len(l.Tools) != len(ToolNamesFor(false)) {
					t.Errorf("list: %v", err)
					return
				}
				for _, tl := range l.Tools {
					if !strings.HasPrefix(tl.Name, "zz_") || strings.HasPrefix(tl.Name, "zz_zz_") {
						t.Errorf("tool %s", tl.Name)
					}
				}
				if _, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "start_review"}); err == nil {
					t.Error("inner name let through")
				}
				if _, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "zz_add_comment", Arguments: map[string]any{"change": out.Change.ID, "body": "c"}}); err != nil {
					t.Error(err)
				}
				if _, err := cs.GetPrompt(ctx, &mcp.GetPromptParams{Name: "ask_review"}); err == nil {
					t.Error("inner prompt name let through")
				}
			}
		})
	}
	wg.Wait()
	if n := len(f.srv.writes.calls); n != 1+12*4 {
		t.Errorf("%d writes counted, want %d", n, 1+12*4)
	}
}
