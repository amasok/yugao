//go:build linux || darwin

package tuiopen

import (
	"context"
	"errors"
	"net"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/localsock"
)

// Odd requests with a tab, sent straight to the socket: none reaches the desk.
func TestServerTabAttack(t *testing.T) {
	t.Parallel()
	dir := sockDir(t)
	d := &fakeDesk{}
	// A clock that goes 2 minutes at each look, so the 10 a minute does not stop the cases.
	var ticks atomic.Int64
	tm := defaultTiming
	tm.now = func() time.Time { return time.Now().Add(time.Duration(ticks.Add(1)) * 2 * time.Minute) }
	srv := startServer(t, dir, self(""), d, tm)
	head := `{"v":1,"op":"open","home":"` + testHome + `","from":"cli","target":"acme/api:add",`
	cases := map[string]string{
		// A tab that is not a string: a bad request (the decoder), not a place.
		head + `"tab":1}`:                    `{"error":"bad request"}`,
		head + `"tab":true}`:                 `{"error":"bad request"}`,
		head + `"tab":["agent"]}`:            `{"error":"bad request"}`,
		head + `"tab":{"a":"b"}}`:            `{"error":"bad request"}`,
		head + `"tab":"agent",}`:             `{"error":"bad request"}`,
		head + `"tab":"agent"}x`:             `{"error":"bad request"}`,
		head + `"tab":"agent","tab":"spec"}`: `{"error":"bad tab"}`,
		// A value near agent, or with control characters: bad tab.
		head + `"tab":"AGENT"}`:                             `{"error":"bad tab"}`,
		head + `"tab":" agent"}`:                            `{"error":"bad tab"}`,
		head + `"tab":"agent "}`:                            `{"error":"bad tab"}`,
		head + `"tab":"agent\n"}`:                           `{"error":"bad tab"}`,
		head + `"tab":"agent\u0000"}`:                       `{"error":"bad tab"}`,
		head + `"tab":"\u001b[31magent"}`:                   `{"error":"bad tab"}`,
		head + `"tab":"аgent"}`:                             `{"error":"bad tab"}`, // a Cyrillic a
		head + `"tab":"agent​"}`:                            `{"error":"bad tab"}`,
		head + `"tab":"` + strings.Repeat("a", 3000) + `"}`: `{"error":"bad request"}`, // over the 1 KiB line
		// With the other forms of a place.
		head + `"tab":"agent","approval":true}`:                       `{"error":"bad request"}`,
		head + `"tab":"agent","approvals":true}`:                      `{"error":"bad request"}`,
		head + `"tab":"agent","approvals_lane":"prj"}`:                `{"error":"bad request"}`,
		head + `"tab":"spec","approval":true}`:                        `{"error":"bad request"}`,
		`{"v":1,"op":"open","home":"` + testHome + `","tab":"agent"}`: `{"error":"bad request"}`,
		`{"v":1,"op":"open","home":"` + testHome + `","tab":"spec"}`:  `{"error":"bad request"}`,
	}
	for line, want := range cases {
		got := raw(t, srv.path, line, true)
		if got != want {
			l := line
			if len(l) > 200 {
				l = l[:200]
			}
			t.Errorf("%s = %s, want %s", l, got, want)
		}
	}
	if n, _, _ := d.counts(); n != 0 {
		t.Errorf("the desk got %d", n)
	}
}

// A huge request line with a tab is cut off, and the desk is not reached.
func TestServerTabHuge(t *testing.T) {
	t.Parallel()
	dir := sockDir(t)
	d := &fakeDesk{}
	srv := startServer(t, dir, self(""), d, defaultTiming)
	line := `{"v":1,"op":"open","home":"` + testHome + `","target":"acme/api:add","tab":"agent","from":"` +
		strings.Repeat("a", 1<<20) + `"}`
	if got := raw(t, srv.path, line, true); got == `{"state":"opened"}` {
		t.Errorf("a 1 MiB line opened: %s", got)
	}
	if n, _, _ := d.counts(); n != 0 {
		t.Errorf("the desk got %d", n)
	}
	// The server still serves.
	if got := raw(t, srv.path, tabLine(map[string]any{"target": "acme/api:add", "tab": "agent"}), true); got != `{"state":"opened"}` {
		t.Errorf("after: %s", got)
	}
}

// Many places with tabs at once: each is delivered with its own tab, none mixed up.
func TestServerTabConcurrent(t *testing.T) {
	t.Parallel()
	dir := sockDir(t)
	d := &fakeDesk{}
	srv := startServer(t, dir, self(""), d, defaultTiming)
	done := make(chan string, 8)
	for i := 0; i < 8; i++ {
		tab := ""
		if i%2 == 0 {
			tab = "agent"
		}
		go func() {
			f := map[string]any{"target": "acme/api:add"}
			if tab != "" {
				f["tab"] = tab
			}
			done <- raw(t, srv.path, tabLine(f), true)
		}()
	}
	for i := 0; i < 8; i++ {
		<-done
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	withTab := 0
	for _, g := range d.got {
		if strings.HasSuffix(g, " tab:agent") {
			withTab++
		}
	}
	if withTab > 4 {
		t.Errorf("%d delivered with a tab, want at most 4: %q", withTab, d.got)
	}
}

// answerTUI listens at a socket and answers every line with answer.
func answerTUI(t *testing.T, dir, answer string) Running {
	t.Helper()
	if err := EnsureDir(dir); err != nil {
		t.Fatal(err)
	}
	path := pidSock(dir, 1)
	ln, err := localsock.Listen(dir, path)
	if err != nil {
		t.Fatal(err)
	}
	// More at once than a test sends in a row: a connection answered may still hold its place
	// when the next one comes, and one over the most is closed without an answer.
	socks := localsock.Serve(context.Background(), []*localsock.Listener{ln}, 8, func(c *net.UnixConn) {
		defer c.Close()
		_ = c.SetDeadline(time.Now().Add(5 * time.Second))
		buf := make([]byte, 4096)
		_, _ = c.Read(buf)
		_, _ = c.Write([]byte(answer + "\n"))
	})
	t.Cleanup(socks.Close)
	return Running{PID: 1, dir: dir, path: path, home: testHome}
}

// Only a place with a tab says old_tui: a bad request of a place without one stays a
// bad request, and the other refusals of a place with a tab keep their own detail.
func TestSendOldTUIOnlyWithTab(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	r := answerTUI(t, sockDir(t), `{"error":"bad request"}`)
	for _, p := range []Place{
		{Target: "acme/api:add"},
		{Target: "acme/api:add", Approval: true},
		{Approvals: true},
		{Approvals: true, ApprovalsLane: "prj"},
	} {
		_, _, err := Send(ctx, r, p, "cli")
		var f *Failure
		if !errors.As(err, &f) || f.Detail != "bad_request" {
			t.Errorf("%+v = %#v, want bad_request", p, err)
		}
	}
	for _, c := range []struct{ ans, detail string }{
		{`{"error":"bad target"}`, "bad_target"},
		{`{"error":"other repo"}`, "other_repo"},
		{`{"error":"not registered"}`, "not_registered"},
		{`{"error":"too many"}`, "too_many"},
		{`{"error":"off"}`, "off"},
		{`{"error":"bad tab"}`, "bad_tab"},
	} {
		r := answerTUI(t, sockDir(t), c.ans)
		_, _, err := Send(ctx, r, Place{Target: "acme/api:add", Tab: TabAgent}, "cli")
		var f *Failure
		if !errors.As(err, &f) || f.Detail != c.detail || f.Reason != ReasonRefused {
			t.Errorf("%s = %#v, want %s", c.ans, err, c.detail)
		}
	}
}

// A new TUI refuses a place with a tab and approval as a bad request. Send with such a
// place (a caller's mistake, which the CLI and MCP stop first) must not say the TUI is old.
func TestSendTabApprovalNotOld(t *testing.T) {
	t.Parallel()
	dir := sockDir(t)
	startServer(t, dir, self("prj"), &fakeDesk{}, defaultTiming)
	ctx := context.Background()
	r, err := ByLane(ctx, dir, "prj", testHome)
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = Send(ctx, r, Place{Target: "acme/api:add", Tab: TabAgent, Approval: true}, "cli")
	var f *Failure
	if !errors.As(err, &f) {
		t.Fatalf("err = %v", err)
	}
	if f.Detail == DetailOldTUI {
		t.Errorf("a current TUI's bad request said as old_tui")
	}
}
