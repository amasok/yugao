package tui

import (
	"context"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// Attacks on the cleanup after a merge on the screens (#258, openspec/changes/archive/2026-12-23-pr-followup
// design-merge.md 2・3.8).

// A merge sent while a run of the cleanup is under way (the one on opening, or an earlier
// merge's large worktree): that run read the store before the merge was written, so another
// has to follow it.
func TestAttackCleanupAskedWhileOneRuns(t *testing.T) {
	t.Parallel()
	cl := &fakeCleaner{}
	m, _ := viewModel(t, func(o *Options) { o.Cleanup = cl })
	first := m.clean()
	if first == nil {
		t.Fatal("not run")
	}
	msg := first() // it has read what is to be done: nothing
	m.gotSend(sendMsg{res: readmodel.SendResult{Merged: []string{m.changeID}}})
	m.update(msg)
	if !m.cleaning {
		t.Errorf("runs %q and none under way: the merge sent meanwhile is never cleaned up in this process", cl.said())
	}
}

// The cleanup on a screen gone into does not let the TUI leave the work tree it started in
// while that screen types or asks.
func TestAttackHereStaysWhileInnerAsks(t *testing.T) {
	t.Parallel()
	h := newHere(t, true)
	c := h.c
	c.here.opt.Cleanup = &fakeCleaner{}
	c.here.moveOut = true
	in := New(context.Background(), Options{Query: h.q, Review: noWrites{}, Poll: -1, SyncPoll: -1})
	c.inner, c.innerCancel = in, func() {}
	in.confirm = &confirmState{text: "?"}
	if cmd := c.moveDue(); cmd != nil || c.after.moving {
		t.Fatal("left while the screen gone into asked")
	}
	in.confirm, in.sending = nil, true
	if cmd := c.moveDue(); cmd != nil || c.after.moving {
		t.Fatal("left while the screen gone into sent")
	}
	in.sending = false
	if cmd := c.moveDue(); !quits(cmd) || !c.after.moving {
		t.Fatal("did not leave")
	}
	if cmd := c.moveDue(); cmd != nil {
		t.Error("left twice")
	}
}

// 80 cells, in English: the keys of the screen are all there, and nothing is wider.
func TestAttackMergeCleanupNarrowEnglish(t *testing.T) {
	t.Parallel()
	m, _ := viewModel(t, func(o *Options) { o.Lang = i18n.En })
	m.width, m.height = 80, 40
	ms := mergeCleaning(m.changeID, ignoredTree)
	ms.pv.Cleanup.Items[0].Shown = termsafe.PathText("~/src/" + strings.Repeat("very-long-folder/", 8) + "feat-due-date")
	ms.pv.Cleanup.Toggle(0)
	m.pushView(ms)
	s := ansi.Strip(m.render())
	t.Logf("\n%s", s)
	for _, want := range []string{"remove the worktree", "delete the local branch", "space", "esc", "3 ignored files go too"} {
		if !strings.Contains(s, want) {
			t.Errorf("lacks %q", want)
		}
	}
	for _, line := range strings.Split(s, "\n") {
		if w := ansi.StringWidth(line); w > 80 {
			t.Errorf("%d cells: %q", w, line)
		}
	}
}
