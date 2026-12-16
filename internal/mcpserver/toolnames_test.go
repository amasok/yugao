package mcpserver

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// --tool-prefix (openspec/changes/archive/2026-12-15-mcp-tool-prefix design.md 1・2 章, 3.4 の 1・7 と「あわせて」).

func mustPrefix(t *testing.T, s string) ToolPrefix {
	t.Helper()
	p, err := ParseToolPrefix(s)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// prefixed is f with its client connected again to a server with the prefix p.
func (f *fixture) prefixed(t *testing.T, clientName, p string) *fixture {
	t.Helper()
	f.srv.ToolPrefix = mustPrefix(t, p)
	f.cs = connect(t, f.srv, clientName)
	return f
}

// 3.4-1: the names registered, with [mcp] repos empty and not, are names() exactly.
func TestNamesAreRegistered(t *testing.T) {
	t.Parallel()
	got := map[string]bool{}
	for _, s := range []*Server{{Version: "test"}, {Version: "test", Repos: onBook{}}} {
		// What the SDK holds, as a client without a prefix lists it.
		cs := connect(t, s, "c")
		tools, err := cs.ListTools(context.Background(), nil)
		if err != nil {
			t.Fatal(err)
		}
		prompts, err := cs.ListPrompts(context.Background(), nil)
		if err != nil {
			t.Fatal(err)
		}
		for _, tl := range tools.Tools {
			got[tl.Name] = true
			if s.publicTools[tl.Name] == nil {
				t.Errorf("%s: no public form", tl.Name)
			}
		}
		for _, p := range prompts.Prompts {
			got[p.Name] = true
			if s.publicPrompts[p.Name] == nil {
				t.Errorf("%s: no public form", p.Name)
			}
		}
	}
	var have []string
	for n := range got {
		have = append(have, n)
	}
	want := names()
	slices.Sort(have)
	slices.Sort(want)
	if !slices.Equal(have, want) {
		t.Errorf("registered %v, names() %v", have, want)
	}
	if len(want) != 24 {
		t.Errorf("names() = %d names, want 23 tools and 1 prompt", len(want))
	}
}

// 3.4-1: of every prefix of the form that puts one name before another's end, only
// draft_ makes another name, and ParseToolPrefix refuses exactly those.
func TestToolPrefixCollisions(t *testing.T) {
	t.Parallel()
	all := names()
	var colliding []string
	for _, a := range all {
		for _, b := range all {
			if a == b || !strings.HasSuffix(b, a) {
				continue
			}
			p := b[:len(b)-len(a)]
			if toolPrefixForm.MatchString(p) && !slices.Contains(colliding, p) {
				colliding = append(colliding, p)
			}
		}
	}
	if !slices.Equal(colliding, []string{"draft_"}) {
		t.Errorf("colliding prefixes %v, want [draft_]", colliding)
	}
	for _, p := range colliding {
		_, err := ParseToolPrefix(p)
		var ie *i18n.Error
		if !errors.As(err, &ie) {
			t.Errorf("%q: %v", p, err)
		}
	}
	// The names around draft_ are fine.
	for _, p := range []string{"draft", "draft__", "raft_", "yugao_", "a", "0", "_", "abcdefghijklmnop"} {
		if _, err := ParseToolPrefix(p); err != nil {
			t.Errorf("%q: %v", p, err)
		}
	}
	for _, p := range []string{"Y", "a-b", "a.b", "a b", "abcdefghijklmnopq", "ａ", "a\n", "\x00", "é"} {
		if _, err := ParseToolPrefix(p); err == nil {
			t.Errorf("%q: allowed", p)
		}
	}
}

// The refusals' texts quote the value through termsafe.
func TestToolPrefixRefusalText(t *testing.T) {
	t.Parallel()
	_, err := ParseToolPrefix("a\x1b[2J\u202eb")
	for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
		msg := i18n.Message(l, err)
		if strings.ContainsAny(msg, "\x1b\u202e") || !strings.HasPrefix(msg, `--tool-prefix "a[2Jb"`) {
			t.Errorf("%v: %q", l, msg)
		}
	}
	p := mustPrefix(t, "zz_")
	if got, want := p.Notice(i18n.En), "yugao mcp: tool names are zz_<tool> (e.g. zz_start_review). Rewrite the permission rules (allow, deny, ask) and the hooks' matchers for them."; got != want {
		t.Errorf("notice %q", got)
	}
	if (ToolPrefix{}).Notice(i18n.En) != "" {
		t.Error("a notice without a prefix")
	}
}

// 3.4-7: with no prefix, Public and Internal give the name back as it is.
func TestNoPrefixKeepsNames(t *testing.T) {
	t.Parallel()
	for _, p := range []ToolPrefix{{}, mustPrefix(t, "")} {
		for _, n := range append(names(), "", "zz_start_review", "x\x1b") {
			if p.Public(n) != n {
				t.Errorf("Public(%q) = %q", n, p.Public(n))
			}
			if got, ok := p.Internal(n); !ok || got != n {
				t.Errorf("Internal(%q) = %q, %v", n, got, ok)
			}
		}
	}
	p := mustPrefix(t, "zz_")
	if got, ok := p.Internal("zz_"); ok {
		t.Errorf("Internal(P) = %q", got)
	}
	if got, ok := p.Internal("zz_get_diff"); !ok || got != "get_diff" {
		t.Errorf("Internal = %q, %v", got, ok)
	}
	if _, ok := p.Internal("zzget_diff"); ok {
		t.Error("Internal without P")
	}
}

// 3.4-7: New puts publicNames in only with a prefix. A middleware added outside it sees
// the copies publicNames puts in tools/list with zz_, and the SDK's own tools without.
func TestNoPrefixNoMiddleware(t *testing.T) {
	t.Parallel()
	for _, p := range []string{"", "zz_"} {
		s := &Server{Version: "test", ToolPrefix: mustPrefix(t, p)}
		srv := s.New()
		var copies, others int
		srv.AddReceivingMiddleware(func(next mcp.MethodHandler) mcp.MethodHandler {
			return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
				res, err := next(ctx, method, req)
				if l, ok := res.(*mcp.ListToolsResult); ok && l != nil {
					for _, tl := range l.Tools {
						if s.publicTools[strings.TrimPrefix(tl.Name, p)] == tl {
							copies++
						} else {
							others++
						}
					}
				}
				return res, err
			}
		})
		st, ct := mcp.NewInMemoryTransports()
		ss, err := srv.Connect(context.Background(), st, nil)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { ss.Close() })
		cs, err := mcp.NewClient(&mcp.Implementation{Name: "c", Version: "1"}, nil).Connect(context.Background(), ct, nil)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { cs.Close() })
		if _, err := cs.ListTools(context.Background(), nil); err != nil {
			t.Fatal(err)
		}
		if p == "" && (copies != 0 || others != len(ToolNames)) || p != "" && (copies != len(ToolNames) || others != 0) {
			t.Errorf("%q: %d copies, %d of the SDK's", p, copies, others)
		}
	}
}

// A request without params is refused as unknown, not passed on with its name as it is.
func TestPrefixedNoParams(t *testing.T) {
	t.Parallel()
	s := &Server{Version: "test", ToolPrefix: mustPrefix(t, "zz_")}
	s.New()
	h := s.publicNames(func(context.Context, string, mcp.Request) (mcp.Result, error) {
		t.Error("passed on")
		return nil, nil
	})
	_, err := h(context.Background(), "tools/call", &mcp.CallToolRequest{})
	refused(t, err, `unknown tool ""`)
	_, err = h(context.Background(), "prompts/get", &mcp.GetPromptRequest{})
	refused(t, err, `unknown prompt ""`)
}

// A second New of the same Server does not change what the first server's middleware
// reads: its lists and calls still work.
func TestPrefixedNewTwice(t *testing.T) {
	t.Parallel()
	s := &Server{Version: "test", ToolPrefix: mustPrefix(t, "zz_")}
	first := connect(t, s, "c")
	s.Repos = onBook{}
	_ = s.New()
	l, err := first.ListTools(context.Background(), nil)
	if err != nil || len(l.Tools) != len(ToolNames) {
		t.Fatalf("first server's tools after a second New: %v, %v", l, err)
	}
	_, err = first.CallTool(context.Background(), &mcp.CallToolParams{Name: "zz_list_repos"})
	refused(t, err, `unknown tool "zz_list_repos"`)
}

// asJSON is v as JSON read back into maps and slices.
func asJSON(t *testing.T, v any) any {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	var out any
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

// describedJSON is asJSON of v with every "description" string through p's Text.
func describedJSON(t *testing.T, p ToolPrefix, v any) any {
	t.Helper()
	doc := asJSON(t, v)
	var walk func(any)
	walk = func(x any) {
		switch x := x.(type) {
		case map[string]any:
			for k, y := range x {
				if s, ok := y.(string); ok && k == "description" {
					x[k] = p.Text(s)
					continue
				}
				walk(y)
			}
		case []any:
			for _, y := range x {
				walk(y)
			}
		}
	}
	walk(doc)
	return doc
}

// What the client sees with zz_ is what it sees without, with zz_ before each tool's
// and prompt's name and the names in the descriptions and the instructions through Text,
// however many times it lists.
func TestPrefixedLists(t *testing.T) {
	t.Parallel()
	p := mustPrefix(t, "zz_")
	for _, repos := range []RepoBook{nil, onBook{}} {
		plain := connect(t, &Server{Version: "test", Repos: repos}, "c")
		zz := connect(t, &Server{Version: "test", Repos: repos, ToolPrefix: mustPrefix(t, "zz_")}, "c")
		ctx := context.Background()
		want, err := plain.ListTools(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		wantP, err := plain.ListPrompts(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		for range 2 {
			got, err := zz.ListTools(ctx, nil)
			if err != nil {
				t.Fatal(err)
			}
			if len(got.Tools) != len(want.Tools) {
				t.Fatalf("%d tools, want %d", len(got.Tools), len(want.Tools))
			}
			for i, tl := range got.Tools {
				w := *want.Tools[i]
				w.Name = "zz_" + w.Name
				w.Description = p.Text(w.Description)
				a, b := asJSON(t, tl), describedJSON(t, p, &w)
				if !reflect.DeepEqual(a, b) {
					t.Errorf("tool %s:\n%v\nwant\n%v", tl.Name, a, b)
				}
			}
			gotP, err := zz.ListPrompts(ctx, nil)
			if err != nil {
				t.Fatal(err)
			}
			w := *wantP.Prompts[0]
			w.Name = "zz_ask_review"
			if a, b := asJSON(t, gotP.Prompts), describedJSON(t, p, []*mcp.Prompt{&w}); !reflect.DeepEqual(a, b) {
				t.Errorf("prompts %v\nwant %v", a, b)
			}
		}
		if zz.InitializeResult().Instructions != p.Text(plain.InitializeResult().Instructions) {
			t.Error("the instructions differ")
		}
	}
}

// refused is the JSON-RPC error of a call or get that was refused.
func refused(t *testing.T, err error, want string) {
	t.Helper()
	var we *jsonrpc.Error
	if !errors.As(err, &we) || we.Code != jsonrpc.CodeInvalidParams || we.Message != want {
		t.Errorf("error %v, want %q", err, want)
	}
}

// The inner names, names with another prefix and names not registered are refused as
// unknown, quoting the name as it came (quoted with its control characters escaped, as
// the SDK does, and through termsafe), and write nothing.
func TestPrefixedRefusesOtherNames(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "a", "1\n2\nthree\n4\n5\n").prefixed(t, "a", "zz_")
	ctx := context.Background()
	for name, want := range map[string]string{
		"start_review":           `unknown tool "start_review"`,
		"zz_list_repos":          `unknown tool "zz_list_repos"`,
		"zz_":                    `unknown tool "zz_"`,
		"zz_zz_start_review":     `unknown tool "zz_zz_start_review"`,
		"yy_start_review":        `unknown tool "yy_start_review"`,
		"zz_ask_review":          `unknown tool "zz_ask_review"`,
		"zz_start\x1b[2J_review": `unknown tool "zz_start\x1b[2J_review"`,
		"\u202ezz_start_review":  `unknown tool "\u202ezz_start_review"`,
		"zz_\u202estart_review":  `unknown tool "zz_\u202estart_review"`,
	} {
		_, err := f.cs.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: map[string]any{"head": "feat/x", "title": "x"}})
		refused(t, err, want)
	}
	for name, want := range map[string]string{
		"ask_review":       `unknown prompt "ask_review"`,
		"zz_foo":           `unknown prompt "zz_foo"`,
		"zz_start_review":  `unknown prompt "zz_start_review"`,
		"zz_ask\x07review": `unknown prompt "zz_ask\areview"`,
	} {
		_, err := f.cs.GetPrompt(ctx, &mcp.GetPromptParams{Name: name, Arguments: map[string]string{"question": "q"}})
		refused(t, err, want)
	}
	board, err := f.user.Query.Board(ctx, actor.UserTUI)
	if err != nil {
		t.Fatal(err)
	}
	if len(board) != 0 {
		t.Errorf("written: %+v", board)
	}
	// The same names without a prefix are as before: the inner names work.
	plain := connect(t, &Server{Agent: f.srv.Agent, Version: "test"}, "a")
	_, err = plain.CallTool(ctx, &mcp.CallToolParams{Name: "zz_start_review"})
	refused(t, err, `unknown tool "zz_start_review"`)
}

// Every tool is reached with its zz_ name: no call is refused as unknown.
func TestPrefixedReachesEveryTool(t *testing.T) {
	t.Parallel()
	for _, repos := range []RepoBook{nil, onBook{}} {
		zz := connect(t, &Server{Version: "test", Repos: repos, ToolPrefix: mustPrefix(t, "zz_")}, "c")
		want := ToolNamesFor(repos != nil)
		for _, n := range want {
			// The wrong argument stops every tool before it does anything, past the name.
			res, err := zz.CallTool(context.Background(), &mcp.CallToolParams{Name: "zz_" + n, Arguments: map[string]any{"no_such_argument": 1}})
			if err != nil {
				t.Errorf("%s: %v", n, err)
				continue
			}
			if !res.IsError {
				t.Errorf("%s: %s", n, text(res))
			}
		}
		_, err := zz.GetPrompt(context.Background(), &mcp.GetPromptParams{Name: "zz_ask_review", Arguments: map[string]string{"question": ""}})
		var we *jsonrpc.Error
		if err == nil || errors.As(err, &we) && strings.Contains(we.Message, "unknown prompt") {
			t.Errorf("zz_ask_review: %v", err)
		}
	}
}

// The agent's flow with zz_: it writes as agent:mcp:<client> and the prompt answers.
func TestPrefixedFlow(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "a", "1\n2\nthree\n4\n5\n").prefixed(t, "claude-code", "zz_")
	var out readmodel.ChangeResult
	mustCall(t, f.cs, "zz_start_review", map[string]any{"head": "feat/x", "title": "三を漢字に"}, &out)
	id := out.Change.ID
	thID := f.handOff(t, "数字にそろえて")
	var w readmodel.WaitResult
	mustCall(t, f.cs, "zz_wait_for_review", map[string]any{"change": id, "timeout_sec": 5}, &w)
	if w.Status != "your_turn" {
		t.Fatalf("wait = %+v", w)
	}
	var rep readmodel.CommentResult
	mustCall(t, f.cs, "zz_reply", map[string]any{"thread": thID, "body": "はい"}, &rep)
	if rep.Comment.Author != "agent:mcp:claude-code" {
		t.Errorf("reply = %+v", rep.Comment)
	}
	var d readmodel.Diff
	mustCall(t, f.cs, "zz_get_diff", map[string]any{"change": id}, &d)
	res, err := f.cs.GetPrompt(context.Background(), &mcp.GetPromptParams{Name: "zz_ask_review", Arguments: map[string]string{"question": "読んで", "change": id}})
	if err != nil || len(res.Messages) == 0 {
		t.Fatalf("prompt: %v", err)
	}
}

// The waits at once are counted by the inner name: the fifth zz_wait_for_review is
// refused.
func TestPrefixedWaitsAtOnce(t *testing.T) {
	f := newFixture(t, "a", "1\n2\nthree\n4\n5\n").prefixed(t, "a", "zz_")
	var out readmodel.ChangeResult
	mustCall(t, f.cs, "zz_start_review", map[string]any{"head": "feat/x", "title": "x"}, &out)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	errs := make(chan error, maxWaits)
	for range maxWaits {
		go func() {
			_, err := f.cs.CallTool(ctx, &mcp.CallToolParams{Name: "zz_wait_for_review", Arguments: map[string]any{"change": out.Change.ID, "timeout_sec": 30}})
			errs <- err
		}()
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		f.srv.busy.mu.Lock()
		n := f.srv.busy.n["wait_for_review"]
		f.srv.busy.mu.Unlock()
		if n == maxWaits {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("%d waits running", n)
		}
		time.Sleep(20 * time.Millisecond)
	}
	res := call(t, f.cs, "zz_wait_for_review", map[string]any{"change": out.Change.ID, "timeout_sec": 1}, nil)
	if !res.IsError || !strings.Contains(text(res), "同時に多すぎます") {
		t.Fatalf("one more: %s", text(res))
	}
	cancel()
	for range maxWaits {
		<-errs
	}
}

// Lists and calls at once (run with -race): the names stay as they are.
func TestPrefixedAtOnce(t *testing.T) {
	t.Parallel()
	zz := connect(t, &Server{Version: "test", ToolPrefix: mustPrefix(t, "zz_")}, "c")
	ctx := context.Background()
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			for range 5 {
				l, err := zz.ListTools(ctx, nil)
				if err != nil {
					t.Error(err)
					return
				}
				for _, tl := range l.Tools {
					if !strings.HasPrefix(tl.Name, "zz_") || strings.HasPrefix(tl.Name, "zz_zz_") {
						t.Errorf("tool %s", tl.Name)
					}
				}
				p, err := zz.ListPrompts(ctx, nil)
				if err != nil || len(p.Prompts) != 1 || p.Prompts[0].Name != "zz_ask_review" {
					t.Errorf("prompts %v, %v", p, err)
				}
				if _, err := zz.CallTool(ctx, &mcp.CallToolParams{Name: "zz_get_review", Arguments: map[string]any{"x": 1}}); err != nil {
					t.Error(err)
				}
				_, err = zz.CallTool(ctx, &mcp.CallToolParams{Name: "get_review"})
				refused(t, err, `unknown tool "get_review"`)
			}
		})
	}
	wg.Wait()
}
