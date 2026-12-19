//go:build linux || darwin

package tuiopen

import (
	"strings"
	"testing"
	"time"
)

// More forms of approvals / approvals_lane from the socket (#221): a wrong type, null, a
// repeated key and a lane with control characters never reach the desk as a place.
func TestAttackApprovalsRequestForms(t *testing.T) {
	t.Parallel()
	dir := sockDir(t)
	d := &fakeDesk{}
	clock := &atClock{}
	clock.set(time.Unix(1_800_000_000, 0))
	tm := defaultTiming
	tm.now = clock.now
	srv := startServer(t, dir, self(""), d, tm)
	o := `{"v":1,"op":"open","home":"` + testHome + `","from":"cli"`
	for line, want := range map[string]string{
		o + `,"approvals":1}`:                                          `{"error":"bad request"}`,
		o + `,"approvals":"true"}`:                                     `{"error":"bad request"}`,
		o + `,"approvals":true,"approvals_lane":["a"]}`:                `{"error":"bad request"}`,
		o + `,"approvals":true,"approvals_lane":1}`:                    `{"error":"bad request"}`,
		o + `,"approvals":true,"approvals_lane":"a\nb"}`:               `{"error":"bad target"}`,
		o + `,"approvals":true,"approvals_lane":"a\u0000"}`:            `{"error":"bad target"}`,
		o + `,"approvals":true,"approvals_lane":"‮ab"}`:                `{"error":"bad target"}`,
		o + `,"approvals":true,"approvals_lane":"ａb"}`:                 `{"error":"bad target"}`,
		o + `,"approvals":false,"approvals_lane":"a"}`:                 `{"error":"bad request"}`,
		o + `,"approvals":null,"target":"a/b#1","approvals_lane":"a"}`: `{"error":"bad request"}`,
		o + `,"approvals":true,"approval":true,"approvals_lane":"a"}`:  `{"error":"bad request"}`,
		o + `,"approvals":true,"target":"","approval":true}`:           `{"error":"bad request"}`,
	} {
		clock.add(2 * openWindow)
		if got := raw(t, srv.path, line, true); got != want {
			t.Errorf("%.200q = %s, want %s", line[len(o):], got, want)
		}
	}
	if n, _, _ := d.counts(); n != 0 {
		t.Errorf("the desk got %d", n)
	}
	// An empty approvals_lane is none (the TUI's filter stays), and 64 characters pass.
	for line, want := range map[string]string{
		o + `,"approvals":true,"approvals_lane":""}`:                                `cli approvals:`,
		o + `,"approvals":true,"approvals_lane":null}`:                              `cli approvals:`,
		o + `,"approvals":true,"approvals_lane":"` + strings.Repeat("a", 64) + `"}`: `cli approvals:` + strings.Repeat("a", 64),
	} {
		clock.add(2 * openWindow)
		d.mu.Lock()
		d.got = nil
		d.mu.Unlock()
		if got := raw(t, srv.path, line, true); got != `{"state":"opened"}` {
			t.Errorf("%.100q = %s", line, got)
			continue
		}
		d.mu.Lock()
		g := d.got
		d.mu.Unlock()
		if len(g) != 1 || g[0] != want {
			t.Errorf("%.60q: desk got %q, want %q", line, g, want)
		}
	}
}
