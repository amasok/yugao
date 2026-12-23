//go:build linux || darwin

package tuiopen

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/localsock"
)

// Why a place was only kept (openspec/changes/archive/2026-12-23-open-approval-move design.md 4 章).

// The TUI says why only when it kept the place, was asked, by cli, and in a word of the
// table: a caller of a former version gets the answer it knows, an agent nothing.
func TestServerWhy(t *testing.T) {
	t.Parallel()
	const place = "acme/api#42"
	for _, c := range []struct {
		name, state, why, from string
		ask                    bool
		want                   string
	}{
		{"asked", StateHeld, WhyApproval, "cli", true, `{"state":"held","why":"approval"}`},
		{"not asked", StateHeld, WhyApproval, "cli", false, `{"state":"held"}`},
		{"an agent asks", StateHeld, WhyApproval, "mcp:x", true, `{"state":"held"}`},
		{"opened", StateOpened, WhyApproval, "cli", true, `{"state":"opened"}`},
		{"queued", StateQueued, WhyBusy, "cli", true, `{"state":"queued"}`},
		{"no word of the table", StateHeld, "acme/api is open", "cli", true, `{"state":"held"}`},
		{"none", StateHeld, "", "cli", true, `{"state":"held"}`},
	} {
		srv := startServer(t, sockDir(t), self(""), &fakeDesk{state: c.state, why: c.why}, defaultTiming)
		f := map[string]any{"target": place, "from": c.from, "approval": true}
		if c.ask {
			f["why"] = true
		}
		if got := raw(t, srv.path, tabLine(f), true); got != c.want {
			t.Errorf("%s: %s, want %s", c.name, got, c.want)
		}
	}
	srv := startServer(t, sockDir(t), self(""), &fakeDesk{}, defaultTiming)
	if got := raw(t, srv.path, tabLine(map[string]any{"target": place, "why": "yes"}), true); got != `{"error":"bad request"}` {
		t.Errorf("why of another type: %s", got)
	}
}

// saidTUI listens at a socket, records each line it gets and answers what says of it.
type saidTUI struct {
	mu    sync.Mutex
	lines []string
}

func (s *saidTUI) got() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.lines...)
}

func newSaidTUI(t *testing.T, says func(line []byte) string) (*saidTUI, Running) {
	t.Helper()
	dir := sockDir(t)
	if err := EnsureDir(dir); err != nil {
		t.Fatal(err)
	}
	path := pidSock(dir, 1)
	ln, err := localsock.Listen(dir, path)
	if err != nil {
		t.Fatal(err)
	}
	s := &saidTUI{}
	socks := localsock.Serve(context.Background(), []*localsock.Listener{ln}, 8, func(c *net.UnixConn) {
		defer c.Close()
		_ = c.SetDeadline(time.Now().Add(5 * time.Second))
		line, err := bufio.NewReader(c).ReadBytes('\n')
		if err != nil {
			return
		}
		s.mu.Lock()
		s.lines = append(s.lines, string(line))
		s.mu.Unlock()
		_, _ = c.Write([]byte(says(line) + "\n"))
	})
	t.Cleanup(socks.Close)
	return s, Running{PID: 1, dir: dir, path: path, home: testHome}
}

// beforeWhy answers as a TUI that knows tab and not why: held, or a bad request.
func beforeWhy(line []byte) string {
	var req struct {
		oldRequest
		Tab string `json:"tab,omitempty"`
	}
	dec := json.NewDecoder(bytes.NewReader(line))
	dec.DisallowUnknownFields()
	if dec.Decode(&req) != nil {
		return `{"error":"bad request"}`
	}
	return `{"state":"held"}`
}

// asks are whether each line asks why.
func asks(lines []string) []bool {
	out := []bool{}
	for _, l := range lines {
		out = append(out, strings.Contains(l, `"why":true`))
	}
	return out
}

// A TUI that does not know why refuses the form: the place is given once more without it,
// and taken once. From an agent why is not asked at all.
func TestSendWhyFormerTUI(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	p := Place{Target: "acme/api:add", Approval: true}
	s, r := newSaidTUI(t, beforeWhy)
	state, why, err := Send(ctx, r, p, "cli")
	if err != nil || state != StateHeld || why != "" {
		t.Errorf("cli: %q %q %v", state, why, err)
	}
	if got := asks(s.got()); !reflect.DeepEqual(got, []bool{true, false}) {
		t.Errorf("asked %v", got)
	}
	s, r = newSaidTUI(t, beforeWhy)
	if state, why, err := Send(ctx, r, p, "mcp:claude"); err != nil || state != StateHeld || why != "" {
		t.Errorf("mcp: %q %q %v", state, why, err)
	}
	if got := asks(s.got()); !reflect.DeepEqual(got, []bool{false}) {
		t.Errorf("mcp asked %v", got)
	}
	// It knows the tab: the second is taken. One that knows neither: old_tui, from the
	// second answer, and no third request.
	s, r = newSaidTUI(t, beforeWhy)
	if state, _, err := Send(ctx, r, Place{Target: "acme/api:add", Tab: TabAgent}, "cli"); err != nil || state != StateHeld || len(s.got()) != 2 {
		t.Errorf("tab: %q %v %d", state, err, len(s.got()))
	}
	s, r = newSaidTUI(t, func([]byte) string { return `{"error":"bad request"}` })
	var f *Failure
	if _, _, err := Send(ctx, r, Place{Target: "acme/api:add", Tab: TabAgent}, "cli"); !errors.As(err, &f) || f.Detail != DetailOldTUI || len(s.got()) != 2 {
		t.Errorf("knows no tab: %v, %d requests", err, len(s.got()))
	}
}

// Only a refusal of the form is sent again: another refusal, an answer or a broken one is
// what it is (a place taken must not come twice).
func TestSendWhyOnce(t *testing.T) {
	t.Parallel()
	for _, ans := range []string{`{"error":"too many"}`, `{"error":"bad target"}`, `{"state":"held"}`, `{"state":"opened"}`,
		`{"state":"held","error":"bad request"}`, `{"x":1}`, ``} {
		s, r := newSaidTUI(t, func([]byte) string { return ans })
		_, _, _ = Send(context.Background(), r, Place{Target: "acme/api:add"}, "cli")
		if n := len(s.got()); n != 1 {
			t.Errorf("%s: %d requests", ans, n)
		}
	}
}

// The caller takes a word of the table of a place held only; the state stays.
func TestSendWhyAnswer(t *testing.T) {
	t.Parallel()
	for ans, want := range map[string][2]string{
		`{"state":"held","why":"approval"}`:         {StateHeld, WhyApproval},
		`{"state":"held","why":"unfinished"}`:       {StateHeld, WhyUnfinished},
		`{"state":"held","why":"busy"}`:             {StateHeld, WhyBusy},
		`{"state":"held","why":"recent_key"}`:       {StateHeld, WhyRecentKey},
		`{"state":"held","why":"just_moved"}`:       {StateHeld, WhyJustMoved},
		`{"state":"held","why":"\u001b[31mbusy"}`:   {StateHeld, ""},
		`{"state":"held","why":"lunch"}`:            {StateHeld, ""},
		`{"state":"opened","why":"busy"}`:           {StateOpened, ""},
		`{"state":"queued","why":"busy"}`:           {StateQueued, ""},
		`{"error":"bad target","why":"recent_key"}`: {"", ""},
	} {
		_, r := newSaidTUI(t, func([]byte) string { return ans })
		state, why, _ := Send(context.Background(), r, Place{Target: "acme/api:add"}, "cli")
		if state != want[0] || why != want[1] {
			t.Errorf("%s = %q %q, want %q", ans, state, why, want)
		}
	}
	// An agent's Send does not take one it did not ask for.
	_, r := newSaidTUI(t, func([]byte) string { return `{"state":"held","why":"busy"}` })
	if _, why, _ := Send(context.Background(), r, Place{Target: "acme/api:add"}, "mcp:claude"); why != "" {
		t.Errorf("mcp: %q", why)
	}
}
