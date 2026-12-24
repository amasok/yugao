package mcpserver

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
	"github.com/amasok/yugao/internal/testsupport/await"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
)

// newRepoFixture is newFixture for a repository the test builds itself: build is called on
// a fresh repository (main with a README) and must leave the feature branch checked out.
func newRepoFixture(t *testing.T, clientName string, build func(r *gitfixture.Repo)) *fixture {
	t.Helper()
	r := gitfixture.New(t)
	build(r)
	return openFixture(t, r, clientName)
}

// unsafeRune is what must not come out raw in a result.
func unsafeRune(r rune) bool {
	return unicode.IsControl(r) ||
		r >= 0x202A && r <= 0x202E || r >= 0x2066 && r <= 0x2069 ||
		r >= 0xE0000 && r <= 0xE007F
}

func assertSafe(t *testing.T, what, s string) {
	t.Helper()
	if !utf8.ValidString(s) {
		t.Errorf("%s: invalid UTF-8", what)
	}
	for _, r := range s {
		if unsafeRune(r) {
			t.Errorf("%s: raw U+%04X", what, r)
			return
		}
	}
}

// --- 3. the writer ---

// Whatever the client calls itself, the writer is agent:mcp:<cleaned name>, an agent.
func TestAttackClientNames(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, want string }{
		{"claude-code", "agent:mcp:claude-code"},
		{"", "agent:mcp:unknown"},
		{"user:tui", "agent:mcp:usertui"},
		{"user:tui\x00", "agent:mcp:usertui"},
		{"a\nb\x1b[31m‮\U000E0041c", "agent:mcp:ab31mc"},
		{"::::", "agent:mcp:unknown"},
		{"日本語", "agent:mcp:unknown"},
		{"agent:cli", "agent:mcp:agentcli"},
		{strings.Repeat("a", 5000), "agent:mcp:" + strings.Repeat("a", actor.MaxNameLen)},
		{strings.Repeat("あ", 5000) + "ok", "agent:mcp:ok"},
	} {
		t.Run(fmt.Sprintf("%q", tc.name[:min(len(tc.name), 20)]), func(t *testing.T) {
			f := newFixture(t, tc.name, "1\n2\nthree\n4\n5\n")
			id := f.start(t)
			var th readmodel.ThreadResult
			mustCall(t, f.cs, "add_comment", map[string]any{"change": id, "body": "x"}, &th)
			c := th.Thread.Comments[0]
			if string(c.Author) != tc.want || c.AuthorKind != "agent" {
				t.Fatalf("author = %q (%s), want %q (agent)", c.Author, c.AuthorKind, tc.want)
			}
		})
	}
}

// Arguments that look like a writer are refused or ignored, never used.
func TestAttackWriterArguments(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "a", "1\n2\nthree\n4\n5\n")
	id := f.start(t)
	for _, extra := range []map[string]any{
		{"author": "user:tui"}, {"author_kind": "user"}, {"actor": "user:tui"}, {"by": "user:tui"},
		{"user": "tui"}, {"agent": "user:tui"},
	} {
		args := map[string]any{"change": id, "body": "x"}
		for k, v := range extra {
			args[k] = v
		}
		var th readmodel.ThreadResult
		res := call(t, f.cs, "add_comment", args, &th)
		if res.IsError {
			continue
		}
		if c := th.Thread.Comments[0]; c.Author != "agent:mcp:a" || c.AuthorKind != "agent" {
			t.Errorf("%v: author = %q (%s)", extra, c.Author, c.AuthorKind)
		}
	}
}

// --- 4. drafts ---

func TestAttackDraftsEverywhere(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "a", "1\n2\nthree\n4\n5\n")
	id := f.start(t)
	ctx := context.Background()
	aID := f.handOff(t, "数字にそろえて")
	// The user writes a new draft while it is the agent's turn.
	d, err := f.user.Review.AddComment(ctx, actor.UserTUI, app.CommentInput{Body: "下書きの秘密", Path: "a.go", Line: 4})
	if err != nil {
		t.Fatal(err)
	}

	for _, args := range []map[string]any{
		{"state": "all"}, {"state": "open"}, {"needs_agent": true}, {"needs_agent": false, "state": "all"},
	} {
		args["change"] = id
		var ths readmodel.ThreadsResult
		res := call(t, f.cs, "list_threads", args, &ths)
		if strings.Contains(text(res), "下書きの秘密") || strings.Contains(text(res), string(d.ID)) {
			t.Errorf("list_threads %v shows the draft: %s", args, text(res))
		}
	}
	var w readmodel.WaitResult
	res := call(t, f.cs, "wait_for_review", map[string]any{"change": id, "timeout_sec": 2}, &w)
	if w.Status != "your_turn" || len(w.Threads) != 1 || w.Threads[0].ID != aID || strings.Contains(text(res), "下書きの秘密") {
		t.Errorf("wait = %s", text(res))
	}
	var got readmodel.DetailResult
	res = call(t, f.cs, "get_review", map[string]any{"change": id}, &got)
	if got.Change.Threads.Open != 1 || strings.Contains(text(res), "下書きの秘密") {
		t.Errorf("get_review counts = %+v", got.Change.Threads)
	}

	// The draft's thread is "not found", and says the same as a thread that is not there.
	var missing string
	for _, tool := range []string{"reply", "mark_addressed"} {
		for _, ref := range []string{string(d.ID), string(d.ID)[len(string(d.ID))-6:]} {
			res := call(t, f.cs, tool, map[string]any{"thread": ref, "body": "覗き見"}, nil)
			if !res.IsError {
				t.Fatalf("%s on the draft %s: %s", tool, ref, text(res))
			}
			res2 := call(t, f.cs, tool, map[string]any{"thread": "th_zzzzzzzz", "body": "覗き見"}, nil)
			if !res2.IsError {
				t.Fatalf("%s on a missing thread: %s", tool, text(res2))
			}
			missing = text(res2)
			if text(res) != missing {
				t.Errorf("%s: draft says %q, a missing thread says %q", tool, text(res), missing)
			}
		}
	}
	// The draft is still the user's alone: nothing was added to it.
	if cs, err := f.user.Query.Thread(ctx, actor.UserTUI, string(d.ID)); err != nil || len(cs.Comments) != 1 {
		t.Fatalf("draft thread = %+v, %v", cs, err)
	}
}

// --- mark_addressed and the user ---

func TestAttackMarkAddressed(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "a", "1\n2\nthree\n4\n5\n")
	id := f.start(t)
	ctx := context.Background()
	thID := f.handOff(t, "直して")

	// The user (and any non-agent writer) may not mark a thread addressed.
	for _, by := range []actor.Actor{actor.UserTUI, "user:cli", "bogus"} {
		if _, err := f.user.Review.MarkAddressed(ctx, by, thID, nil, "直した"); err == nil {
			t.Errorf("MarkAddressed as %s was accepted", by)
		}
	}
	got, err := f.user.Query.Thread(ctx, actor.UserTUI, thID)
	if err != nil || got.State != "open" || len(got.Comments) != 1 {
		t.Fatalf("thread after refused calls = %+v, %v", got, err)
	}

	// commits and an empty body are refused (stage 1).
	for _, args := range []map[string]any{
		{"thread": thID, "commits": []string{"abc1234"}, "body": "x"},
		{"thread": thID, "commits": []string{"abc1234"}},
		{"thread": thID, "body": ""},
		{"thread": thID, "body": strings.Repeat("a", 64<<10+1)},
	} {
		if res := call(t, f.cs, "mark_addressed", args, nil); !res.IsError {
			t.Errorf("mark_addressed %.40v: %s", args, text(res))
		}
	}
	if got, _ := f.user.Query.Thread(ctx, actor.UserTUI, thID); got.State != "open" || len(got.Comments) != 1 {
		t.Fatalf("thread after refused calls = %+v", got)
	}

	mustCall(t, f.cs, "mark_addressed", map[string]any{"thread": thID, "body": "直した"}, nil)
	// Already addressed.
	if res := call(t, f.cs, "mark_addressed", map[string]any{"thread": thID, "body": "もう一度"}, nil); !res.IsError {
		t.Errorf("addressed thread marked again: %s", text(res))
	}
	if got, _ := f.user.Query.Thread(ctx, actor.UserTUI, thID); len(got.Comments) != 2 {
		t.Errorf("comments = %d after the refused second call", len(got.Comments))
	}
	// Resolved.
	if _, err := f.user.Review.Resolve(ctx, actor.UserTUI, thID); err != nil {
		t.Fatal(err)
	}
	if res := call(t, f.cs, "mark_addressed", map[string]any{"thread": thID, "body": "解決のあと"}, nil); !res.IsError {
		t.Errorf("resolved thread marked: %s", text(res))
	}
	if got, _ := f.user.Query.Thread(ctx, actor.UserTUI, thID); got.State != "resolved" || len(got.Comments) != 2 {
		t.Errorf("thread = %+v", got)
	}
	_ = id
}

// --- 5. wait_for_review ---

func TestAttackWaitAlreadyYourTurn(t *testing.T) {
	f := newFixture(t, "a", "1\n2\nthree\n4\n5\n")
	id := f.start(t)
	f.handOff(t, "x")
	for _, sec := range []int{1, 1800} {
		began := time.Now()
		var w readmodel.WaitResult
		mustCall(t, f.cs, "wait_for_review", map[string]any{"change": id, "timeout_sec": sec}, &w)
		if w.Status != "your_turn" || time.Since(began) > 900*time.Millisecond {
			t.Errorf("timeout_sec %d: %+v after %v", sec, w, time.Since(began))
		}
	}
	// Not waiting for the default either.
	began := time.Now()
	mustCall(t, f.cs, "wait_for_review", map[string]any{"change": id}, nil)
	if time.Since(began) > 900*time.Millisecond {
		t.Errorf("default timeout waited %v", time.Since(began))
	}
}

// The errors the SDK words itself, before a tool runs (the validation of the arguments,
// an unknown tool), quote the agent's input: they reach the client through termsafe.
func TestAttackSDKErrorsAreSafe(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "a", "1\n2\nthree\n4\n5\n")
	id := f.start(t)
	evil := "x\x1b]52;c;ZXZpbA==\x07\x1b[2J\U0000202Egnp.exe\U000E0041"
	for _, tc := range []struct {
		tool string
		args map[string]any
	}{
		{"wait_for_review", map[string]any{"change": id, "timeout_sec": evil}},
		{"wait_for_review", map[string]any{"change": id, evil: 1}},
		{"get_diff", map[string]any{"change": id, "path": []any{evil}}},
		{"get_diff", map[string]any{"change": map[string]any{evil: evil}}},
		{"list_threads", map[string]any{"change": id, "state": 1, evil: []any{evil}}},
		{"no_such_tool" + evil, map[string]any{}},
	} {
		res, err := f.cs.CallTool(context.Background(), &mcp.CallToolParams{Name: tc.tool, Arguments: tc.args})
		if err != nil {
			if !termsafe.Safe(err.Error()) {
				t.Errorf("%q %q: error %q is not terminal-safe", tc.tool, tc.args, err.Error())
			}
			continue
		}
		if !res.IsError {
			t.Errorf("%q %q: no error: %q", tc.tool, tc.args, text(res))
		}
		if s := text(res); !termsafe.Safe(s) {
			t.Errorf("%q %q: error %q is not terminal-safe", tc.tool, tc.args, s)
		}
	}
}

// A protocol error keeps its code with a safe message; data that is not JSON is dropped;
// another error keeps what it wraps.
func TestAttackSafeError(t *testing.T) {
	t.Parallel()
	evil := "a\x1b[2J\U0000202Eb"
	got := safeError(&jsonrpc.Error{Code: jsonrpc.CodeInvalidParams, Message: evil, Data: json.RawMessage("\"\U0000202Ex\"")})
	we, ok := got.(*jsonrpc.Error)
	if !ok || we.Code != jsonrpc.CodeInvalidParams || we.Message != "a[2Jb" || string(we.Data) != "\"\\u202ex\"" {
		t.Errorf("jsonrpc error = %#v", got)
	}
	if we, ok := safeError(&jsonrpc.Error{Code: 1, Message: "m", Data: json.RawMessage("not json\x1b")}).(*jsonrpc.Error); !ok || we.Data != nil {
		t.Errorf("bad data kept: %#v", we)
	}
	got = safeError(fmt.Errorf("%s: %w", evil, context.Canceled))
	if got.Error() != "a[2Jb: context canceled" || !errors.Is(got, context.Canceled) {
		t.Errorf("error = %q, is canceled %v", got.Error(), errors.Is(got, context.Canceled))
	}
	// A JSON-RPC error wrapped in another keeps the outer words (the wire takes the whole
	// message and the inner code).
	inner := &jsonrpc.Error{Code: jsonrpc.CodeInvalidParams, Message: "invalid params"}
	got = safeError(fmt.Errorf("%w: \"params\" %s", inner, evil))
	var we2 *jsonrpc.Error
	if got.Error() != "invalid params: \"params\" a[2Jb" || !errors.As(got, &we2) || we2.Code != jsonrpc.CodeInvalidParams {
		t.Errorf("wrapped jsonrpc error = %q (%#v)", got.Error(), we2)
	}
}

func TestAttackWaitBadTimeouts(t *testing.T) {
	f := newFixture(t, "a", "1\n2\nthree\n4\n5\n")
	id := f.start(t)
	for _, v := range []any{0, -1, 1801, 1 << 40, 1.5, "5", true, []int{1}} {
		res := call(t, f.cs, "wait_for_review", map[string]any{"change": id, "timeout_sec": v}, nil)
		if !res.IsError {
			t.Errorf("timeout_sec %v: %s", v, text(res))
		}
	}
	// A change that is not there fails at once, it does not wait.
	began := time.Now()
	if res := call(t, f.cs, "wait_for_review", map[string]any{"change": "ch_nope", "timeout_sec": 30}, nil); !res.IsError || time.Since(began) > 2*time.Second {
		t.Errorf("missing change: %v after %v", text(res), time.Since(began))
	}
}

func TestAttackWaitClosed(t *testing.T) {
	f := newFixture(t, "a", "1\n2\nthree\n4\n5\n")
	id := f.start(t)
	if err := f.user.Review.Close(context.Background(), actor.UserTUI, id); err != nil {
		t.Fatal(err)
	}
	began := time.Now()
	var w readmodel.WaitResult
	mustCall(t, f.cs, "wait_for_review", map[string]any{"change": id, "timeout_sec": 30}, &w)
	if w.Status != "closed" || time.Since(began) > 900*time.Millisecond {
		t.Errorf("wait = %+v after %v", w, time.Since(began))
	}
	// Closing while the agent waits is seen.
	f2 := newFixture(t, "a", "1\n2\nthree\n4\n5\n")
	id2 := f2.start(t)
	go func() {
		await.Poll(func() bool { return await.Blocked("[select", "app.(*Query).Wait(") })
		f2.user.Review.Close(context.Background(), actor.UserTUI, id2)
	}()
	mustCall(t, f2.cs, "wait_for_review", map[string]any{"change": id2, "timeout_sec": 30}, &w)
	if w.Status != "closed" {
		t.Errorf("wait = %+v", w)
	}
}

// The client cancels a long wait: the server's wait ends and nothing is left running.
func TestAttackWaitCancel(t *testing.T) {
	f := newFixture(t, "a", "1\n2\nthree\n4\n5\n")
	id := f.start(t)
	// Warm up: the SDK's own goroutines exist before the baseline.
	mustCall(t, f.cs, "get_review", map[string]any{"change": id}, nil)
	// The least of a while with nothing running: what is ending is not in it.
	base := runtime.NumGoroutine()
	for end := time.Now().Add(await.Max); time.Now().Before(end); {
		mustCall(t, f.cs, "get_review", map[string]any{"change": id}, nil)
		n := runtime.NumGoroutine()
		if n >= base {
			break
		}
		base = n
	}
	for round := range 5 {
		ctx, cancel := context.WithCancel(context.Background())
		errc := make(chan error, 1)
		go func() {
			_, err := f.cs.CallTool(ctx, &mcp.CallToolParams{Name: "wait_for_review", Arguments: map[string]any{"change": id, "timeout_sec": 1800}})
			errc <- err
		}()
		waits(t, "app.(*Query).Wait(")
		cancel()
		select {
		case err := <-errc:
			if err == nil {
				t.Fatal("a cancelled wait returned a result")
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("round %d: the cancelled call did not return", round)
		}
		// The server's wait ends too (and the next round waits for its own).
		await.Until(t, "the end of the server's wait", func() bool { return !await.Blocked("app.(*Query).Wait(") })
		seats(t, f.srv, 0)
	}
	if !await.Poll(func() bool { return runtime.NumGoroutine() <= base }) {
		n := runtime.NumGoroutine()
		buf := make([]byte, 1<<16)
		buf = buf[:runtime.Stack(buf, true)]
		t.Fatalf("goroutines: %d before, %d after 5 cancelled waits\n%s", base, n, buf)
	}
	// The server still works, and the writes are not used up by waits.
	mustCall(t, f.cs, "get_review", map[string]any{"change": id}, nil)
}

// --- 6. the write limit ---

func TestAttackCallWindow(t *testing.T) {
	t.Parallel()
	var w callWindow
	t0 := time.Unix(1_000_000, 0)
	for i := range 3 {
		if !w.take(t0.Add(time.Duration(i)*time.Minute), 3) {
			t.Fatalf("call %d refused", i)
		}
	}
	if w.take(t0.Add(59*time.Minute), 3) {
		t.Error("4th call in the hour accepted")
	}
	if len(w.calls) != 3 {
		t.Errorf("a refused call was recorded: %d", len(w.calls))
	}
	// The first call (t0) leaves the window at exactly one hour.
	if w.take(t0.Add(time.Hour-time.Nanosecond), 3) {
		t.Error("accepted just before the first call is an hour old")
	}
	if !w.take(t0.Add(time.Hour), 3) {
		t.Error("refused when the first call is an hour old")
	}
	// A clock that goes back does not let more through, nor panic.
	if w.take(t0.Add(-24*time.Hour), 3) {
		t.Error("accepted with the clock far back")
	}
	// limit 0 takes nothing.
	var z callWindow
	if z.take(t0, 0) {
		t.Error("limit 0 accepted a call")
	}
}

func TestAttackCallWindowConcurrent(t *testing.T) {
	t.Parallel()
	var w callWindow
	var ok atomic.Int64
	var wg sync.WaitGroup
	now := time.Now()
	for range 200 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if w.take(now, 50) {
				ok.Add(1)
			}
		}()
	}
	wg.Wait()
	if ok.Load() != 50 {
		t.Errorf("%d calls taken, want 50", ok.Load())
	}
}

// At the limit: every write tool refuses and changes nothing; reads are free and do not
// count; two sessions of one server share the limit.
func TestAttackWriteLimitEverywhere(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "a", "1\n2\nthree\n4\n5\n")
	id := f.start(t)
	thID := f.handOff(t, "直して")
	now := time.Now()
	f.srv.Now = func() time.Time { return now }

	// 800 reads (more than the limit) leave it alone.
	for i := range 200 {
		for _, tool := range []string{"get_review", "list_threads", "get_diff", "wait_for_review"} {
			if res := call(t, f.cs, tool, map[string]any{"change": id}, nil); res.IsError {
				t.Fatalf("read %d %s: %s", i, tool, text(res))
			}
		}
	}
	if n := len(f.srv.writes.calls); n != 1 {
		t.Fatalf("writes counted = %d after reads", n)
	}
	for len(f.srv.writes.calls) < writesPerHour {
		f.srv.writes.calls = append(f.srv.writes.calls, now)
	}

	cs2 := connect(t, f.srv, "other")
	for _, cs := range []*mcp.ClientSession{f.cs, cs2} {
		for tool, args := range map[string]map[string]any{
			"add_comment":        {"change": id, "body": "x"},
			"reply":              {"thread": thID, "body": "x"},
			"mark_addressed":     {"thread": thID, "body": "x"},
			"request_review":     {"change": id},
			"update_description": {"change": id, "title": "乗っ取り"},
			"start_review":       {"head": "feat/x", "title": "t"},
		} {
			if res := call(t, cs, tool, args, nil); !res.IsError || !strings.Contains(text(res), "書き込みが多すぎます") {
				t.Errorf("%s at the limit: %v %s", tool, res.IsError, text(res))
			}
		}
	}
	var got readmodel.DetailResult
	mustCall(t, f.cs, "get_review", map[string]any{"change": id}, &got)
	if got.Change.Title != "三を漢字に" || got.Change.Turn != "agent" {
		t.Errorf("change = %+v", got.Change)
	}
	var ths readmodel.ThreadsResult
	mustCall(t, f.cs, "list_threads", map[string]any{"change": id, "state": "all"}, &ths)
	if len(ths.Threads) != 1 || len(ths.Threads[0].Comments) != 1 || ths.Threads[0].State != "open" {
		t.Errorf("threads = %+v", ths)
	}
}

// Many writes at once at the edge: exactly the room left gets through, and exactly those
// are in the store.
func TestAttackWriteLimitConcurrent(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "a", "1\n2\nthree\n4\n5\n")
	id := f.start(t)
	now := time.Now()
	f.srv.Now = func() time.Time { return now }
	for len(f.srv.writes.calls) < writesPerHour-5 {
		f.srv.writes.calls = append(f.srv.writes.calls, now)
	}
	var ok, limited, other atomic.Int64
	var wg sync.WaitGroup
	for i := range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			res, err := f.cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "add_comment", Arguments: map[string]any{"change": id, "body": fmt.Sprint("c", i)}})
			switch {
			case err != nil:
				other.Add(1)
			case !res.IsError:
				ok.Add(1)
			case strings.Contains(text(res), "書き込みが多すぎます"):
				limited.Add(1)
			default:
				other.Add(1)
				t.Logf("other: %s", text(res))
			}
		}()
	}
	wg.Wait()
	var ths readmodel.ThreadsResult
	mustCall(t, f.cs, "list_threads", map[string]any{"change": id, "state": "all"}, &ths)
	if ok.Load() != 5 || limited.Load() != 15 || other.Load() != 0 || len(ths.Threads) != 5 {
		t.Errorf("ok %d, limited %d, other %d, threads %d", ok.Load(), limited.Load(), other.Load(), len(ths.Threads))
	}
}

// --- 7. output ---

func TestAttackOutputTooLarge(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "a", "1\n2\nthree\n4\n5\n")
	id := f.start(t)
	body := strings.Repeat("あいうえお\n", 10000)[:60000]
	for range 10 {
		mustCall(t, f.cs, "add_comment", map[string]any{"change": id, "body": body}, nil)
	}
	res := call(t, f.cs, "list_threads", map[string]any{"change": id, "state": "all"}, nil)
	if !res.IsError || !strings.Contains(text(res), "512 KiB") {
		t.Fatalf("list_threads of 600 KiB: error %v, %.200s", res.IsError, text(res))
	}
	// Whatever comes back is within the limit, and the small tools still work.
	var got readmodel.DetailResult
	res = call(t, f.cs, "get_review", map[string]any{"change": id}, &got)
	if res.IsError || len(text(res)) > maxOutput || got.Change.Threads.Open != 10 {
		t.Errorf("get_review = %v %.200s", res.IsError, text(res))
	}
	var one readmodel.ThreadsResult
	mustCall(t, f.cs, "list_threads", map[string]any{"change": id, "needs_agent": true}, &one)
}

// A comment full of controls comes out escaped in the JSON, in the text and in the
// structured content alike; and so do errors.
func TestAttackRawControlsInResults(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "a", "1\n2\nthree\n4\n5\n")
	id := f.start(t)
	nasty := "a\x1b[31mred\x00\x07 ‮ evil \U000E0041 tag ⁦ \x7f \u0085 ‏   end"
	res := call(t, f.cs, "add_comment", map[string]any{"change": id, "body": nasty}, nil)
	if res.IsError {
		t.Skipf("the body is refused: %s", text(res))
	}
	check := func(what string, res *mcp.CallToolResult) {
		t.Helper()
		assertSafe(t, what+" text", text(res))
		if res.StructuredContent != nil {
			b, _ := json.Marshal(res.StructuredContent)
			assertSafe(t, what+" structured", string(b))
		}
	}
	check("add_comment", res)
	for _, tool := range []string{"list_threads", "get_review"} {
		res := call(t, f.cs, tool, map[string]any{"change": id, "state": "all"}, nil)
		check(tool, res)
	}
	// The value is not lost: it decodes to what was written (JSON escapes, not a rewrite).
	var ths readmodel.ThreadsResult
	mustCall(t, f.cs, "list_threads", map[string]any{"change": id}, &ths)
	if len(ths.Threads) != 1 || !strings.Contains(string(ths.Threads[0].Comments[0].Body), "evil") {
		t.Errorf("threads = %+v", ths)
	}
	// Errors with a hostile argument.
	for _, tool := range []string{"reply", "mark_addressed"} {
		res := call(t, f.cs, tool, map[string]any{"thread": "x\x1b[31m‮\U000E0041\x00", "body": "b"}, nil)
		if !res.IsError {
			t.Errorf("%s: %s", tool, text(res))
		}
		check(tool+" error", res)
	}
	for _, args := range []map[string]any{
		{"change": "ch\x1b]0;x\x07‮"},
		{"change": id, "state": "\x1b[2J‮"},
		{"change": id, "path": "‮\x1b"},
	} {
		check(fmt.Sprint("list_threads/get_diff error ", args), call(t, f.cs, "list_threads", args, nil))
		check(fmt.Sprint("get_diff error ", args), call(t, f.cs, "get_diff", args, nil))
	}
}

// A file name with direction controls (git allows it) is shown, not raw, in the diff and
// the review.
func TestAttackHostileFileName(t *testing.T) {
	t.Parallel()
	f := newRepoFixture(t, "a", func(r *gitfixture.Repo) {
		r.Branch("feat/x")
		r.Write("evil‮txt.go", "x\n")
		r.Write("esc\x1b[31m.go", "y\n")
		r.Commit("names")
	})
	id := f.start(t)
	for _, tool := range []string{"get_diff", "get_review"} {
		res := call(t, f.cs, tool, map[string]any{"change": id}, nil)
		if res.IsError {
			t.Fatalf("%s: %s", tool, text(res))
		}
		assertSafe(t, tool, text(res))
		if !strings.Contains(text(res), "⟨U+202E⟩") {
			t.Errorf("%s does not show the names: %.300s", tool, text(res))
		}
	}
}

// --- 2. get_diff pages ---

type pageRun struct {
	diffs   []readmodel.Diff
	cursors []cursor
}

// readPages follows the cursors of get_diff until the end. Every page is checked to be
// within 256 KiB, as text and as structured content.
func readPages(t *testing.T, f *fixture, id, path string) pageRun {
	t.Helper()
	var run pageRun
	cur := ""
	for n := 0; ; n++ {
		if n > 400 {
			t.Fatal("get_diff does not end")
		}
		args := map[string]any{"change": id}
		if cur != "" {
			args["cursor"] = cur
		}
		if path != "" {
			args["path"] = path
		}
		var d readmodel.Diff
		res := call(t, f.cs, "get_diff", args, &d)
		if res.IsError {
			t.Fatalf("page %d: %s", n, text(res))
		}
		if len(text(res)) > maxDiffOutput {
			t.Fatalf("page %d is %d bytes", n, len(text(res)))
		}
		if b, _ := json.Marshal(res.StructuredContent); len(b) > maxDiffOutput {
			t.Fatalf("page %d structured is %d bytes", n, len(b))
		}
		assertSafe(t, "page", text(res))
		run.diffs = append(run.diffs, d)
		if d.Truncated != (d.Cursor != "") {
			t.Fatalf("page %d: truncated %v, cursor %q", n, d.Truncated, d.Cursor)
		}
		if !d.Truncated {
			return run
		}
		c, err := decodeCursor(d.Cursor)
		if err != nil {
			t.Fatal(err)
		}
		run.cursors = append(run.cursors, c)
		cur = d.Cursor
	}
}

func (r pageRun) lines(kind string) map[string][]string {
	out := map[string][]string{}
	for _, d := range r.diffs {
		for _, f := range d.Files {
			for _, h := range f.Hunks {
				for _, l := range h.Lines {
					if l.Kind == kind {
						out[string(f.Path)] = append(out[string(f.Path)], string(l.Text))
					}
				}
			}
		}
	}
	return out
}

func padded(s string, n int) string { return s + " " + strings.Repeat("x", n) }

// Many files with many small hunks, with a rename, a deletion and a binary file in the
// middle: the pages are cut between hunks, every line comes once and in order.
func TestAttackDiffPagesManyHunks(t *testing.T) {
	t.Parallel()
	const files, lines = 5, 2000
	content := func(f int, mod bool) string {
		var b strings.Builder
		for i := range lines {
			s := padded(fmt.Sprintf("f%d l%04d", f, i), 90)
			if mod && i%20 == 0 {
				s = padded(fmt.Sprintf("MOD f%d l%04d", f, i), 90)
			}
			b.WriteString(s + "\n")
		}
		return b.String()
	}
	f := newRepoFixture(t, "a", func(r *gitfixture.Repo) {
		for i := range files {
			r.Write(fmt.Sprintf("f%d.go", i), content(i, false))
		}
		r.Write("bin.dat", "a\x00b\x00c\n")
		r.Write("ren_old.txt", "same content that is long enough to be a rename\nsecond line\nthird line\n")
		r.Write("gone.txt", "bye\n")
		r.Commit("base")
		r.Branch("feat/x")
		for i := range files {
			r.Write(fmt.Sprintf("f%d.go", i), content(i, true))
		}
		r.Write("bin.dat", "a\x00b\x00d\n")
		r.Git("mv", "ren_old.txt", "ren_new.txt")
		r.Git("rm", "-q", "gone.txt")
		r.Write("new.go", "new\n")
		r.Commit("change")
	})
	id := f.start(t)
	run := readPages(t, f, id, "")
	if len(run.diffs) < 2 {
		t.Fatalf("%d pages for about 1 MiB", len(run.diffs))
	}
	for i, c := range run.cursors {
		if c.L != 0 {
			t.Errorf("page %d ends inside a hunk of 8 lines (cursor %+v)", i, c.pos)
		}
	}
	adds, dels := run.lines("add"), run.lines("del")
	for i := range files {
		path := fmt.Sprintf("f%d.go", i)
		var want []string
		for j := 0; j < lines; j += 20 {
			want = append(want, padded(fmt.Sprintf("MOD f%d l%04d", i, j), 90))
		}
		if !slices.Equal(adds[path], want) {
			t.Errorf("%s: %d added lines, want %d (or order/overlap differs)", path, len(adds[path]), len(want))
		}
		if len(dels[path]) != len(want) {
			t.Errorf("%s: %d deleted lines, want %d", path, len(dels[path]), len(want))
		}
	}
	seen := map[string][]readmodel.DiffFile{}
	for _, d := range run.diffs {
		for _, f := range d.Files {
			seen[string(f.Path)] = append(seen[string(f.Path)], f)
		}
	}
	for _, p := range []string{"bin.dat", "ren_new.txt", "gone.txt", "new.go"} {
		if len(seen[p]) != 1 {
			t.Errorf("%s appears in %d pages", p, len(seen[p]))
		}
	}
	if f := seen["bin.dat"]; len(f) == 1 && (!f[0].Binary || len(f[0].Hunks) != 0) {
		t.Errorf("bin.dat = %+v", f[0])
	}
	if f := seen["ren_new.txt"]; len(f) == 1 && (f[0].OldPath != "ren_old.txt" || f[0].Status != "renamed") {
		t.Errorf("ren_new.txt = %+v", f[0])
	}
	if f := seen["gone.txt"]; len(f) == 1 && f[0].Status != "deleted" {
		t.Errorf("gone.txt = %+v", f[0])
	}
	if _, ok := seen["ren_old.txt"]; ok {
		t.Error("ren_old.txt listed as its own file")
	}

	// path: only that file, still paged; the rename is found by either name.
	one := readPages(t, f, id, "f3.go")
	for _, d := range one.diffs {
		for _, f := range d.Files {
			if f.Path != "f3.go" {
				t.Errorf("path f3.go gave %s", f.Path)
			}
		}
	}
	if got := one.lines("add")["f3.go"]; len(got) != lines/20 {
		t.Errorf("f3.go has %d added lines", len(got))
	}
	for _, p := range []string{"ren_new.txt", "ren_old.txt", "bin.dat", "gone.txt"} {
		r := readPages(t, f, id, p)
		if len(r.diffs) != 1 || len(r.diffs[0].Files) != 1 {
			t.Errorf("path %s = %+v", p, r.diffs)
		}
	}
	for _, p := range []string{"nope.go", "../etc/passwd", "f3.go/", "F3.GO", "f3.go\x00", "‮"} {
		if res := call(t, f.cs, "get_diff", map[string]any{"change": id, "path": p}, nil); !res.IsError {
			t.Errorf("path %q: %.100s", p, text(res))
		}
	}

	// A cursor belongs to its path.
	first := run.diffs[0].Cursor
	if res := call(t, f.cs, "get_diff", map[string]any{"change": id, "cursor": first, "path": "f3.go"}, nil); !res.IsError {
		t.Errorf("cursor of all, used with a path: %.100s", text(res))
	}
	if res := call(t, f.cs, "get_diff", map[string]any{"change": id, "cursor": one.diffs[0].Cursor}, nil); one.diffs[0].Cursor != "" && !res.IsError {
		t.Errorf("cursor of a path, used without: %.100s", text(res))
	}
	if res := call(t, f.cs, "get_diff", map[string]any{"change": id, "cursor": first, "path": "f1.go"}, nil); !res.IsError {
		t.Errorf("cursor with another path: %.100s", text(res))
	}
	if res := call(t, f.cs, "get_diff", map[string]any{"change": id, "cursor": first}, nil); res.IsError {
		t.Errorf("the right cursor: %.100s", text(res))
	}
}

// A single hunk of 1.9 MiB (everything replaced) is cut between its lines.
func TestAttackDiffPagesOneBigHunk(t *testing.T) {
	t.Parallel()
	const n = 12000
	gen := func(p string) string {
		var b strings.Builder
		for i := range n {
			b.WriteString(padded(fmt.Sprintf("%s %05d", p, i), 60) + "\n")
		}
		return b.String()
	}
	f := newRepoFixture(t, "a", func(r *gitfixture.Repo) {
		r.Write("big.txt", gen("old"))
		r.Commit("base")
		r.Feature("feat/x", "big.txt", gen("new"))
	})
	id := f.start(t)
	run := readPages(t, f, id, "")
	if len(run.diffs) < 6 {
		t.Fatalf("%d pages", len(run.diffs))
	}
	mid := false
	for _, c := range run.cursors {
		mid = mid || c.L > 0
	}
	if !mid {
		t.Error("no page was cut inside the hunk")
	}
	adds, dels := run.lines("add")["big.txt"], run.lines("del")["big.txt"]
	if len(adds) != n || len(dels) != n {
		t.Fatalf("%d added, %d deleted lines, want %d each", len(adds), len(dels), n)
	}
	for i := range n {
		if !strings.HasPrefix(adds[i], fmt.Sprintf("new %05d ", i)) || !strings.HasPrefix(dels[i], fmt.Sprintf("old %05d ", i)) {
			t.Fatalf("line %d: %.20q / %.20q", i, adds[i], dels[i])
		}
	}
	// Every cursor position moves forward.
	for i := 1; i < len(run.cursors); i++ {
		a, b := run.cursors[i-1].pos, run.cursors[i].pos
		if b.F < a.F || b.F == a.F && (b.H < a.H || b.H == a.H && b.L <= a.L) {
			t.Errorf("cursor %d = %+v does not move on from %+v", i, b, a)
		}
	}
}

// One very long line does not stop the paging, whatever it is made of; its neighbours
// are given whole.
func TestAttackDiffPagesLongLine(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, unit string }{
		{"ascii", "x"}, {"quote", `"`}, {"html", "<"}, {"multibyte", "あ"}, {"emoji", "😀"}, {"bidi", "‮"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			long := strings.Repeat(tc.unit, (1<<20)/len(tc.unit))
			f := newRepoFixture(t, "a", func(r *gitfixture.Repo) {
				r.Write("w.txt", "before\nold\nafter\n")
				r.Commit("base")
				r.Feature("feat/x", "w.txt", "before\n"+long+"\nafter\n")
			})
			id := f.start(t)
			run := readPages(t, f, id, "")
			if len(run.diffs) > 6 {
				t.Errorf("%d pages for one long line", len(run.diffs))
			}
			var all []string
			for _, d := range run.diffs {
				for _, fl := range d.Files {
					for _, h := range fl.Hunks {
						for _, l := range h.Lines {
							all = append(all, string(l.Text))
						}
					}
				}
			}
			if !slices.Contains(all, "before") || !slices.Contains(all, "after") {
				t.Errorf("neighbours lost: %d lines", len(all))
			}
			cut := false
			for _, l := range all {
				cut = cut || strings.HasSuffix(l, cutMark)
			}
			if !cut {
				t.Error("the long line was not cut")
			}
		})
	}
}

// Lines that are long, but not too long to give whole, with an escape that makes them six
// times as long in JSON.
func TestAttackDiffPagesEscapeHeavy(t *testing.T) {
	t.Parallel()
	var b strings.Builder
	for i := range 40 {
		fmt.Fprintf(&b, "%02d %s\n", i, strings.Repeat("<", 30<<10))
	}
	f := newRepoFixture(t, "a", func(r *gitfixture.Repo) {
		r.Write("h.txt", "old\n")
		r.Commit("base")
		r.Feature("feat/x", "h.txt", b.String())
	})
	id := f.start(t)
	run := readPages(t, f, id, "")
	got := run.lines("add")["h.txt"]
	if len(got) != 40 {
		t.Fatalf("%d lines", len(got))
	}
	for i, l := range got {
		if !strings.HasPrefix(l, fmt.Sprintf("%02d <", i)) || strings.HasSuffix(l, cutMark) {
			t.Errorf("line %d: %.10q (cut %v)", i, l, strings.HasSuffix(l, cutMark))
		}
	}
}

// The cursor is a bearer of nothing: a hand-made one that is out of range, of another
// diff, or of another version is refused, and one that is a real place works.
func TestAttackDiffCursorTampering(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "a", "1\n2\nthree\n4\n5\n")
	id := f.start(t)
	var d readmodel.Diff
	mustCall(t, f.cs, "get_diff", map[string]any{"change": id}, &d)
	good := cursor{V: 1, Range: "all", Key: diffKey(GetDiffInput{}, d), Base: d.BaseOID, Head: d.HeadOID}
	if res := call(t, f.cs, "get_diff", map[string]any{"change": id, "cursor": good.encode()}, nil); res.IsError {
		t.Fatalf("a cursor at the start: %s", text(res))
	}
	mk := func(edit func(c *cursor)) string {
		c := good
		edit(&c)
		return c.encode()
	}
	for name, cur := range map[string]string{
		"file out of range": mk(func(c *cursor) { c.F = 1 }),
		"huge file":         mk(func(c *cursor) { c.F = 1 << 40 }),
		"hunk out of range": mk(func(c *cursor) { c.H = 1 }),
		"line out of range": mk(func(c *cursor) { c.L = 99 }),
		"negative file":     mk(func(c *cursor) { c.F = -1 }),
		"negative hunk":     mk(func(c *cursor) { c.H = -1 }),
		"negative line":     mk(func(c *cursor) { c.L = -1 }),
		"another base":      mk(func(c *cursor) { c.Base = strings.Repeat("0", 40) }),
		"another head":      mk(func(c *cursor) { c.Head = strings.Repeat("1", 40) }),
		"empty oids":        mk(func(c *cursor) { c.Base, c.Head = "", "" }),
		"another version":   mk(func(c *cursor) { c.V = 2 }),
		"no version":        mk(func(c *cursor) { c.V = 0 }),
		"another range":     mk(func(c *cursor) { c.Range = "since_review" }),
		"another key":       mk(func(c *cursor) { c.Key = pathKey("thread\x00th_x") }),
		"no key":            mk(func(c *cursor) { c.Key = "" }),
		"no range":          mk(func(c *cursor) { c.Range = "" }),
		"another path":      mk(func(c *cursor) { c.Path = pathKey("a.go") }),
		"not json":          "bm90IGpzb24",
		"json null":         "bnVsbA",
		"json array":        "W10",
		"json string":       "ImEi",
		"padded base64":     good.encode() + "==",
		"std base64":        "+/+/",
		"spaces":            " ",
		"huge":              strings.Repeat("A", maxCursor+1),
		"nul":               "\x00",
	} {
		res := call(t, f.cs, "get_diff", map[string]any{"change": id, "cursor": cur}, nil)
		if !res.IsError {
			t.Errorf("%s: accepted: %.100s", name, text(res))
		} else {
			assertSafe(t, name, text(res))
		}
	}
}

// Random diffs against the pager itself, with a small budget: the lines come back once,
// in order, and every page is within the budget.
func TestAttackPageRandom(t *testing.T) {
	t.Parallel()
	rng := rand.New(rand.NewSource(1))
	for iter := range 300 {
		var files []readmodel.DiffFile
		var want []string
		for fi := range 1 + rng.Intn(5) {
			f := readmodel.DiffFile{Path: termsafe.Text(fmt.Sprintf("p%d", fi)), Status: "modified", Hunks: []readmodel.DiffHunk{}}
			want = append(want, string(f.Path)+"|")
			for hi := range rng.Intn(5) {
				h := readmodel.DiffHunk{OldStart: 1, NewStart: 1, Lines: []readmodel.DiffLine{}}
				for li := range 1 + rng.Intn(40) {
					txt := fmt.Sprintf("%s/%d/%d/", f.Path, hi, li) + strings.Repeat("y", rng.Intn(200))
					h.Lines = append(h.Lines, readmodel.DiffLine{Kind: "add", Text: termsafe.Text(txt)})
					want = append(want, txt)
				}
				f.Hunks = append(f.Hunks, h)
			}
			files = append(files, f)
		}
		const budget = 1500
		var got []string
		start := pos{}
		for n := 0; ; n++ {
			if n > 5000 {
				t.Fatalf("iter %d: no end", iter)
			}
			if !start.valid(files) {
				t.Fatalf("iter %d: page %d starts at an invalid %+v", iter, n, start)
			}
			out, next := page(files, start, budget)
			if b, _ := json.Marshal(out); len(b) > budget+2 {
				t.Fatalf("iter %d: page %d is %d bytes (budget %d)", iter, n, len(b), budget)
			}
			seenFile := ""
			for _, f := range out {
				p := string(f.Path)
				if p != seenFile {
					if len(f.Hunks) == 0 {
						got = append(got, p+"|")
					}
				}
				seenFile = p
				for hi, h := range f.Hunks {
					if hi == 0 && (len(got) == 0 || !strings.HasPrefix(got[len(got)-1], p+"/") && !strings.HasSuffix(got[len(got)-1], p+"|")) {
						got = append(got, p+"|")
					}
					for _, l := range h.Lines {
						got = append(got, string(l.Text))
					}
				}
			}
			if next == nil {
				break
			}
			start = *next
		}
		// Files with hunks are marked once, wherever they were cut: compare without markers
		// of files that are split.
		strip := func(s []string) []string {
			var o []string
			for _, x := range s {
				if !strings.HasSuffix(x, "|") {
					o = append(o, x)
				}
			}
			return o
		}
		if !slices.Equal(strip(got), strip(want)) {
			t.Fatalf("iter %d: lines differ: got %d, want %d", iter, len(strip(got)), len(strip(want)))
		}
		// And every file is in some page.
		seen := map[termsafe.Text]bool{}
		start = pos{}
		for {
			out, next := page(files, start, budget)
			for _, f := range out {
				seen[f.Path] = true
			}
			if next == nil {
				break
			}
			start = *next
		}
		for _, f := range files {
			if !seen[f.Path] {
				t.Fatalf("iter %d: %s is in no page", iter, f.Path)
			}
		}
	}
}

// An empty diff (no files) and the head equal to the base.
func TestAttackDiffEmpty(t *testing.T) {
	t.Parallel()
	f := newRepoFixture(t, "a", func(r *gitfixture.Repo) {
		r.Branch("feat/x")
		r.Commit("empty") // --allow-empty
	})
	id := f.start(t)
	var d readmodel.Diff
	res := call(t, f.cs, "get_diff", map[string]any{"change": id}, &d)
	if res.IsError || d.Truncated || d.Cursor != "" || d.Files == nil || len(d.Files) != 0 {
		t.Fatalf("empty diff = %v %s", res.IsError, text(res))
	}
}
