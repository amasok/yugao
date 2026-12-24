package mcpserver

import (
	"context"
	"encoding/json"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/yugao/internal/readmodel"
)

// Attack tests of open_in_tui's web: true (mcp-tool-groups stage 2).

// pageGate: a take given back lets exactly one take again; a late giveBack of an older
// take does not undo a newer one.
func TestOpenInWebAttackGateGiveBack(t *testing.T) {
	t.Parallel()
	var g pageGate
	now := time.Now()
	if !g.take(now) {
		t.Fatal("first refused")
	}
	g.giveBack(now)
	g.giveBack(now) // twice must not widen anything
	if !g.take(now) {
		t.Fatal("refused after give back")
	}
	if g.take(now) {
		t.Fatal("two pages in the same minute after a double give back")
	}
	// A late give back of an older take (A) must not undo B's take.
	var h pageGate
	a := now
	b := now.Add(OpenPageGap)
	if !h.take(a) || !h.take(b) {
		t.Fatal("takes refused")
	}
	h.giveBack(a)
	if h.take(b.Add(time.Second)) {
		t.Error("A's late give back undid B's take: a second page within B's minute")
	}
}

// A give back must not let the minute go below a real earlier open: after an opened page
// at t0, a take at t0+gap that is given back leaves t0 (not zero), so t0+gap+1s is still
// allowed (a full minute passed since t0) but t0+gap-1s is not reachable.
func TestOpenInWebAttackGateGiveBackKeepsOpened(t *testing.T) {
	t.Parallel()
	var g pageGate
	t0 := time.Now()
	g.take(t0)
	t1 := t0.Add(OpenPageGap)
	g.take(t1)
	g.giveBack(t1)
	if g.take(t0.Add(OpenPageGap - time.Second)) {
		t.Error("taken within the minute of an opened page after a give back")
	}
}

// Many callers at once at the same clock, the web flipping between not running and
// running: never more than one page opened in the minute, and the not running ones are
// answered as not_running or "soon", never as an error of another kind. On a slow machine
// the store of so many callers may not be read in time, which is said as such.
func TestOpenInWebAttackConcurrentNotRunning(t *testing.T) {
	t.Parallel()
	w := newWebFix(t)
	target := "acme/api:" + w.id
	var calls, opened atomic.Int32
	w.srv.OpenPage = func(_ context.Context, path string) error {
		n := calls.Add(1)
		for range 200 {
			runtime.Gosched() // the other callers come meanwhile
		}
		if n%2 == 1 {
			return ErrWebNotRunning
		}
		opened.Add(1)
		return nil
	}
	cs := connect(t, w.srv, "claude-code")
	var wg sync.WaitGroup
	var bad atomic.Int32
	var delivered atomic.Int32
	for range 40 {
		wg.Go(func() {
			res := call(t, cs, "open_in_tui", map[string]any{"web": true, "target": target}, nil)
			if res.IsError {
				if !strings.Contains(text(res), "1 分に 1 回") && !strings.Contains(text(res), "承認待ちを読めませんでした") {
					bad.Add(1)
					t.Errorf("error: %s", text(res))
				}
				return
			}
			var out readmodel.TUIOpened
			if err := json.Unmarshal([]byte(text(res)), &out); err != nil {
				bad.Add(1)
				return
			}
			if out.Delivered {
				delivered.Add(1)
			} else if out.Reason != "not_running" {
				bad.Add(1)
				t.Errorf("answer: %s", text(res))
			}
		})
	}
	wg.Wait()
	if opened.Load() > 1 || delivered.Load() > 1 {
		t.Fatalf("opened %d, delivered %d in one minute", opened.Load(), delivered.Load())
	}
	// Whatever happened, the next ask within the same minute after a delivery is refused.
	if delivered.Load() == 1 {
		if res, _ := w.open(t, target, nil); !res.IsError {
			t.Error("a second page after a delivered one")
		}
	}
}

// The web is slow (not_running arrives late) while another ask is refused: the refused
// one must not reduce the minute, and after the give back exactly one page opens.
func TestOpenInWebAttackSlowNotRunningThenOne(t *testing.T) {
	t.Parallel()
	w := newWebFix(t)
	target := "acme/api:" + w.id
	release := make(chan struct{})
	entered := make(chan struct{}, 1)
	var n atomic.Int32
	var opened atomic.Int32
	w.srv.OpenPage = func(_ context.Context, _ string) error {
		if n.Add(1) == 1 {
			entered <- struct{}{}
			<-release
			return ErrWebNotRunning
		}
		opened.Add(1)
		return nil
	}
	cs := connect(t, w.srv, "claude-code")
	done := make(chan *mcp.CallToolResult)
	go func() {
		done <- call(t, cs, "open_in_tui", map[string]any{"web": true, "target": target}, nil)
	}()
	<-entered
	// While the first is in flight, the others are refused.
	for range 3 {
		if res, _ := w.open(t, target, nil); !res.IsError {
			t.Error("asked while another was in flight")
		}
	}
	close(release)
	res := <-done
	if res.IsError || !strings.Contains(text(res), "not_running") {
		t.Fatalf("slow: %s", text(res))
	}
	var wg sync.WaitGroup
	for range 10 {
		wg.Go(func() { call(t, cs, "open_in_tui", map[string]any{"web": true, "target": target}, nil) })
	}
	wg.Wait()
	if opened.Load() != 1 {
		t.Fatalf("%d pages opened after the give back", opened.Load())
	}
}

// Targets: the scope's case is free (the owner/name is the user's registration's), a
// pull request's number, an over-long target, control characters and look-alikes are
// refused, and nothing is asked of the web for them.
func TestOpenInWebAttackTargets(t *testing.T) {
	t.Parallel()
	w := newWebFix(t)
	id := w.id
	bad := []string{
		"acme/api#1",
		"acme/api#" + id,
		"acme/api:" + id + "\n",
		"acme/api:" + id + "\x00",
		"acme/api:" + id + " ",
		" acme/api:" + id,
		"acme/api:" + id + "/../x",
		"acme/api:" + id + "?t=1",
		"acme/api:" + id + "#1",
		"acme/api:" + strings.Repeat("a", 400),
		"acme/api:" + id + strings.Repeat("x", 400),
		strings.Repeat("a", 400) + "/api:" + id,
		"acme/api:‮" + id,
		"acme​/api:" + id,
		"acme/api::" + id,
		"acme//api:" + id,
		"https://acme/api:" + id,
		"acme/api:",
		":" + id,
		"acme/api",
	}
	for _, tg := range bad {
		res, out := w.open(t, tg, nil)
		if !res.IsError && out.Delivered {
			t.Errorf("%q: delivered", tg)
		}
		if strings.Contains(text(res), "/c/") || strings.Contains(text(res), "http://") {
			t.Errorf("%q: a path or URL in %s", tg, text(res))
		}
	}
	if got := w.spy.got(); len(got) != 0 {
		t.Fatalf("asked %q", got)
	}
	// The scope's case differs: it is the same repository, the path is the registered one.
	res, out := w.open(t, "ACME/Api:"+id, nil)
	if res.IsError || !out.Delivered {
		t.Fatalf("upper case: %s", text(res))
	}
	got := w.spy.got()
	if len(got) != 1 || got[0] != "/c/acme%2Fapi/"+id {
		t.Errorf("asked %q: the typed case leaked into the path", got)
	}
}

// A path the agent could shape must never reach the web: the change comes from the list
// of waiting approvals, never from the typed target.
func TestOpenInWebAttackNoTypedPath(t *testing.T) {
	t.Parallel()
	w := newWebFix(t)
	for _, tg := range []string{
		"acme/api:" + w.id + "%2F..",
		"acme/api:..%2F" + w.id,
		"acme/api:" + strings.ToUpper(w.id),
		"acme/api:" + strings.ToLower(w.id),
	} {
		w.open(t, tg, nil)
		w.later(OpenPageGap)
	}
	for _, p := range w.spy.got() {
		if p != "/c/acme%2Fapi/"+w.id {
			t.Errorf("a path the list did not give: %q", p)
		}
	}
}

// repo: the registered one works; an unknown one is an error; another registered
// repository's change id is not found in this one; nothing is asked of the web.
func TestOpenInWebAttackRepo(t *testing.T) {
	t.Parallel()
	w := newWebFix(t)
	target := "acme/api:" + w.id
	for _, repo := range []string{"acme/unknown", "../x", "acme/api\n", strings.Repeat("a", 400), "/etc"} {
		res, out := w.open(t, target, map[string]any{"repo": repo})
		if out.Delivered {
			t.Errorf("repo %q: delivered", repo)
		}
		if strings.Contains(text(res), "/Users/") || strings.Contains(text(res), "/tmp") || strings.Contains(text(res), "/var/") {
			t.Errorf("repo %q: a local path in %s", repo, text(res))
		}
	}
	if got := w.spy.got(); len(got) != 0 {
		t.Fatalf("asked %q", got)
	}
}

// --tool-prefix: open_in_tui takes web with the prefix, the retired name is guided with
// the prefix on both names, and the unprefixed name is unknown (not guided as retired).
func TestOpenInWebAttackPrefix(t *testing.T) {
	t.Parallel()
	w := newWebFix(t)
	w.srv.ToolPrefix = mustPrefix(t, "zz_")
	cs := connect(t, w.srv, "claude-code")
	target := "acme/api:" + w.id
	res := call(t, cs, "zz_open_in_tui", map[string]any{"web": true, "target": target}, nil)
	var out readmodel.TUIOpened
	if res.IsError || json.Unmarshal([]byte(text(res)), &out) != nil || !out.Delivered || out.Via != "web" {
		t.Fatalf("prefixed web: %s", text(res))
	}
	for _, name := range []string{"zz_open_approval_page"} {
		res := call(t, cs, name, map[string]any{"change": w.id}, nil)
		if !res.IsError {
			t.Errorf("%s: called", name)
		}
	}
	res = call(t, cs, "zz_open_approval_page", nil, nil)
	if !strings.Contains(text(res), "zz_open_in_tui") || strings.Contains(text(res), " open_in_tui に") {
		t.Errorf("guide: %q", text(res))
	}
	if len(w.spy.got()) != 1 {
		t.Errorf("asked %q", w.spy.got())
	}
}
