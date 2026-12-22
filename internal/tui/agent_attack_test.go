package tui

import (
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// Nothing is written on a key that has nothing to act on: a, e and x with no proposal (or
// only the user's own draft), or with only an accepted one; and an empty or all-space
// message is not said.
func TestAgentTabKeysWithoutProposalWriteNothingAttack(t *testing.T) {
	t.Parallel()
	m, w := agentTabModel(t)
	m.conv.drafts = []readmodel.DraftItem{
		{Thread: "th_mine", Kind: "thread_reply", Body: "私の下書き", WrittenBy: "user:tui", AuthorKind: "user"},
		{Thread: "th_done", Kind: "review_body", Body: "済", AuthorKind: "agent", Proposal: "accepted", Picked: true},
	}
	for _, k := range []string{"a", "e", "x"} {
		typ(m, k)
		if got := w.got(); got != "" {
			t.Fatalf("%s wrote %q", k, got)
		}
		if m.input != nil {
			t.Fatalf("%s opened an input on an accepted proposal", k)
		}
	}
	m.conv.drafts = nil
	for _, k := range []string{"a", "e", "x"} {
		typ(m, k)
		if w.got() != "" || m.input != nil || m.status != tConvNoneHere.In(m.lang) {
			t.Fatalf("%s with no proposal: %q input %v status %q", k, w.got(), m.input != nil, m.status)
		}
	}
	for _, body := range []string{"", "   \n\t "} {
		keyCmd(m, "i")
		if m.input == nil {
			t.Fatal("i opened nothing")
		}
		m.input.setText(body)
		typ(m, "ctrl+s")
		if w.got() != "" || len(w.says) != 0 {
			t.Fatalf("an empty message was said: %q", w.got())
		}
		m.input = nil
	}
}

// The user's own draft is never taken as a proposal: not shown, not acted on, and ]p/[p move
// only over the agents'; the cursor does not leave the list at either end.
func TestAgentTabProposalCursorAttack(t *testing.T) {
	t.Parallel()
	m, w := agentTabModel(t)
	tabs := m.top().(*tabsView)
	typ(m, "[", "p")
	if tabs.agent.sel != "th_wait" {
		t.Errorf("[p at the start: %q", tabs.agent.sel)
	}
	typ(m, "]", "p", "]", "p", "]", "p")
	if tabs.agent.sel != agentWholeID {
		t.Errorf("]p past the end: %q", tabs.agent.sel)
	}
	// A picked thread that is gone falls back to the first, not to a stale one.
	tabs.agent.sel = "th_gone"
	screenOf(m)
	typ(m, "a")
	if got := w.got(); got != "accept user:tui th_wait" {
		t.Errorf("a with a gone pick: %q", got)
	}
	// The user's own thread is never the one acted on, even when picked by id.
	tabs.agent.sel = "th_mine"
	typ(m, "x")
	if got := w.got(); strings.Contains(got, "th_mine") {
		t.Errorf("acted on the user's draft: %q", got)
	}
}

// What is said by others is drawn without their control characters, in the conversation, the
// proposals and the side pane: no ESC, BEL, CR, nor a line broken out of its row.
func TestAgentTabControlCharactersAttack(t *testing.T) {
	t.Parallel()
	m, c := viewModel(t, nil)
	evil := termsafe.TextOf("悪\x1b[2J\x1b]0;t\x07\rの文")
	c.msgs = []readmodel.Message{{ID: "msg_1", Author: termsafe.TextOf("agent:mcp:ev\x1b[31mil"), AuthorKind: "agent", Kind: "say",
		Body: evil, Path: termsafe.TextOf("a\x1b[1m.go"), Line: 2, CreatedAt: time.Now()}}
	c.drafts = []readmodel.DraftItem{{Thread: "th_x", Kind: "line", Path: termsafe.TextOf("p\x1b[1m.go"), Line: 3, Body: evil,
		WrittenBy: "agent:mcp:ev", AuthorKind: "agent", Proposal: "waiting"}}
	m.stack[len(m.stack)-1] = m.newTabs(tabAgent)
	navPump(m, m.loadConv())
	for _, w := range []int{140, 80} {
		m.width = w
		raw := m.render()
		for _, bad := range []string{"\x07", "\r", "\x1b[2J", "\x1b]0"} {
			if strings.Contains(raw, bad) {
				t.Errorf("width %d: the screen has %q", w, bad)
			}
		}
	}
	m.convPane = false
	m.stack[len(m.stack)-1] = m.newTabs(tabDiff)
	m.convPane = true
	m.width = 140
	navPump(m, m.loadConv())
	raw := m.render()
	for _, bad := range []string{"\x07", "\r", "\x1b[2J", "\x1b]0"} {
		if strings.Contains(raw, bad) {
			t.Errorf("pane: the screen has %q", bad)
		}
	}
}

// A key of the side pane is the pane's only when it is on: with it off, a, e and x are not
// taken as acting on a proposal.
func TestDiffPaneKeysOffWriteNothingAttack(t *testing.T) {
	t.Parallel()
	w := &convWrites{}
	m := diffModel([]readmodel.DiffFile{sampleFile()})
	m.opt.Review = w
	m.conv = convState{key: "k", change: m.changeID, drafts: []readmodel.DraftItem{
		{Thread: "th_wait", Kind: "line", Path: "a.go", Line: 3, Body: "案", AuthorKind: "agent", Proposal: "waiting"}}}
	for _, k := range []string{"a", "x"} {
		if cmd := keyCmd(m, k); cmd != nil {
			cmd()
		}
	}
	if got := w.got(); strings.Contains(got, "accept") || strings.Contains(got, "discard") {
		t.Errorf("the pane was off: %q", got)
	}
	// On, with only an accepted one and the user's: nothing to act on.
	m.conv.drafts = []readmodel.DraftItem{{Thread: "th_done", Kind: "line", Path: "a.go", Line: 3, Body: "済", AuthorKind: "agent", Proposal: "accepted"}}
	typ(m, "A")
	for _, k := range []string{"a", "e", "x"} {
		if cmd := keyCmd(m, k); cmd != nil {
			cmd()
		}
	}
	if got := w.got(); strings.Contains(got, "accept") || strings.Contains(got, "discard") || strings.Contains(got, "edit") {
		t.Errorf("acted on an accepted one: %q", got)
	}
}
