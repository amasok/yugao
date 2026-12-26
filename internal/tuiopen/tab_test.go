//go:build linux || darwin

package tuiopen

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/localsock"
)

func tabLine(fields map[string]any) string {
	m := map[string]any{"v": 1, "op": "open", "home": testHome, "from": "cli"}
	for k, v := range fields {
		m[k] = v
	}
	b, _ := json.Marshal(m)
	return string(b)
}

// The tab of a place (agent-watch design-status.md 12.2・12.3): agent with a target only;
// another value is bad tab, with approval, approvals or no target a bad request.
func TestServerTab(t *testing.T) {
	t.Parallel()
	dir := sockDir(t)
	d := &fakeDesk{}
	srv := startServer(t, dir, self(""), d, defaultTiming)
	cases := map[string]string{
		tabLine(map[string]any{"target": "acme/api:add", "tab": "spec"}):                    `{"error":"bad tab"}`,
		tabLine(map[string]any{"target": "acme/api:add", "tab": "Agent"}):                   `{"error":"bad tab"}`,
		tabLine(map[string]any{"target": "acme/api:add", "tab": "agent", "approval": true}): `{"error":"bad request"}`,
		tabLine(map[string]any{"approvals": true, "tab": "agent"}):                          `{"error":"bad request"}`,
		tabLine(map[string]any{"tab": "agent"}):                                             `{"error":"bad request"}`,
		tabLine(map[string]any{"target": "add-limiter", "tab": "agent"}):                    `{"error":"bad target"}`,
	}
	for line, want := range cases {
		if got := raw(t, srv.path, line, true); got != want {
			t.Errorf("%s = %s, want %s", line, got, want)
		}
	}
	if n, _, _ := d.counts(); n != 0 {
		t.Errorf("the desk got %d", n)
	}
	if got := raw(t, srv.path, tabLine(map[string]any{"target": "acme/api#42", "tab": "agent"}), true); got != `{"state":"opened"}` {
		t.Errorf("open = %s", got)
	}
	d.mu.Lock()
	got := d.got
	d.mu.Unlock()
	if len(got) != 1 || got[0] != "cli acme/api#42 tab:agent" {
		t.Errorf("delivered %q", got)
	}
}

// Send gives the tab, and says the TUI's bad tab as refused / bad_tab.
func TestSendTab(t *testing.T) {
	t.Parallel()
	dir := sockDir(t)
	d := &fakeDesk{state: StateHeld}
	startServer(t, dir, self("prj"), d, defaultTiming)
	ctx := context.Background()
	r, err := ByLane(ctx, dir, "prj", testHome)
	if err != nil {
		t.Fatal(err)
	}
	if state, _, err := Send(ctx, r, Place{Target: "acme/api:add", Tab: TabAgent}, "mcp:claude"); err != nil || state != StateHeld {
		t.Fatalf("Send = %q, %v", state, err)
	}
	d.mu.Lock()
	got := d.got
	d.mu.Unlock()
	if len(got) != 1 || got[0] != "mcp:claude acme/api:add tab:agent" {
		t.Errorf("delivered %q", got)
	}
	_, _, err = Send(ctx, r, Place{Target: "acme/api:add", Tab: "spec"}, "cli")
	var f *Failure
	if !errors.As(err, &f) || f.Code != 2 || f.Reason != ReasonRefused || f.Detail != "bad_tab" {
		t.Errorf("bad tab = %v", err)
	}
}

// oldRequest is a request as a TUI before tab knew it.
type oldRequest struct {
	V             int    `json:"v"`
	Op            string `json:"op"`
	Home          string `json:"home"`
	From          string `json:"from,omitempty"`
	Target        string `json:"target,omitempty"`
	Approval      bool   `json:"approval,omitempty"`
	Approvals     bool   `json:"approvals,omitempty"`
	ApprovalsLane string `json:"approvals_lane,omitempty"`
}

// oldTUI listens at a socket of dir and answers as a TUI that does not know tab: an
// unknown key is a bad request; an open it knows is opened.
func oldTUI(t *testing.T, dir string) Running {
	t.Helper()
	if err := EnsureDir(dir); err != nil {
		t.Fatal(err)
	}
	path := pidSock(dir, 1)
	ln, err := localsock.Listen(dir, path)
	if err != nil {
		t.Fatal(err)
	}
	// (8 at a time: a connection answered may still have its place when the next one comes)
	socks := localsock.Serve(context.Background(), []*localsock.Listener{ln}, 8, func(c *net.UnixConn) {
		defer c.Close()
		_ = c.SetDeadline(time.Now().Add(5 * time.Second))
		line, err := bufio.NewReader(c).ReadBytes('\n')
		if err != nil {
			return
		}
		var req oldRequest
		dec := json.NewDecoder(bytes.NewReader(line))
		dec.DisallowUnknownFields()
		a := `{"state":"opened"}` + "\n"
		if dec.Decode(&req) != nil {
			a = `{"error":"bad request"}` + "\n"
		}
		_, _ = c.Write([]byte(a))
	})
	t.Cleanup(socks.Close)
	return Running{PID: 1, dir: dir, path: path, home: testHome}
}

// A TUI too old to know tab refuses it (design-status.md 12.3): refused with old_tui, not
// bad_request; without a tab the same TUI opens, and its bad request stays bad_request.
func TestSendTabOldTUI(t *testing.T) {
	t.Parallel()
	r := oldTUI(t, sockDir(t))
	ctx := context.Background()
	_, _, err := Send(ctx, r, Place{Target: "acme/api:add", Tab: TabAgent}, "cli")
	var f *Failure
	if !errors.As(err, &f) || f.Code != 2 || f.Reason != ReasonRefused || f.Detail != DetailOldTUI || f.Running == nil {
		t.Errorf("old TUI = %#v", err)
	}
	if state, _, err := Send(ctx, r, Place{Target: "acme/api:add"}, "cli"); err != nil || state != StateOpened {
		t.Errorf("no tab = %q, %v", state, err)
	}
}
