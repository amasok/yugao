//go:build linux || darwin

package main

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/mcpserver"
	"github.com/amasok/yugao/internal/tuiopen"
)

// fromDesk is a running TUI that keeps every place, and records who gave it.
type fromDesk struct {
	mu   sync.Mutex
	from []string
}

func (d *fromDesk) Deliver(_ tuiopen.Place, from string, _ time.Time) (string, string, string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.from = append(d.from, from)
	return tuiopen.StateHeld, tuiopen.WhyApproval, ""
}
func (*fromDesk) Info() (bool, string, time.Time) { return false, "", time.Time{} }
func (*fromDesk) Where() []string                 { return nil }
func (*fromDesk) Activity() string                { return tuiopen.ActivityIdle }
func (*fromDesk) Quit(time.Time) (bool, string)   { return false, "" }
func (*fromDesk) Remade(string)                   {}
func (*fromDesk) GaveUp(string)                   {}

// open_in_tui's way (tui-open design.md 6 章): from mcp:<client>; the named TUI not
// running is delivered: false (not_running) though another runs, not an error.
func TestMCPOpenInTUI(t *testing.T) {
	t.Parallel()
	e := tuiOpenEnv(t)
	open := mcpOpenInTUI(e)
	out, err := open(context.Background(), mcpserver.TUIOpenRequest{Target: "acme/api#1", From: "mcp:claude"})
	if err != nil || out.Delivered || out.Reason != "not_running" {
		t.Errorf("none: %+v %v", out, err)
	}
	d := &fromDesk{}
	runningTUI(t, e, "", d)
	out, err = open(context.Background(), mcpserver.TUIOpenRequest{Target: "acme/api#1", Lane: "prj", From: "mcp:claude"})
	if err != nil || out.Delivered || out.Reason != "not_running" || out.Lane != "prj" {
		t.Errorf("named, none of that name: %+v %v", out, err)
	}
	out, err = open(context.Background(), mcpserver.TUIOpenRequest{Target: "acme/api#1", From: "mcp:claude"})
	if err != nil || !out.Delivered || out.State != "held" {
		t.Errorf("given: %+v %v", out, err)
	}
	// (why it was held is not the agent's to know: open-approval-move design.md 4.4)
	if out.HeldReason != "" {
		t.Errorf("held_reason %q told to an agent", out.HeldReason)
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if len(d.from) != 1 || d.from[0] != "mcp:claude" {
		t.Errorf("from %v", d.from)
	}
}
