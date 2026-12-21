package tui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// agentLongModel is the agent tab with a conversation of 60 one-line messages ("発言 01" to
// "発言 60") and the proposals ps.
func agentLongModel(t *testing.T, ps []readmodel.DraftItem) (*Model, *convWrites) {
	t.Helper()
	w := &convWrites{}
	m, c := viewModel(t, func(o *Options) { o.Review = w })
	at := time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)
	for i := 1; i <= 60; i++ {
		c.msgs = append(c.msgs, readmodel.Message{ID: fmt.Sprintf("msg_%02d", i), Author: "agent:mcp:claude", AuthorKind: "agent",
			Kind: "say", Body: termsafe.TextOf(fmt.Sprintf("発言 %02d", i)), CreatedAt: at})
	}
	c.drafts = ps
	m.stack[len(m.stack)-1] = m.newTabs(tabAgent)
	navPump(m, m.loadConv())
	m.height = 30
	return m, w
}

func threeProposals() []readmodel.DraftItem {
	var ps []readmodel.DraftItem
	for _, th := range []string{"th_1", "th_2", "th_3"} {
		ps = append(ps, readmodel.DraftItem{Thread: th, Kind: "line", Path: "a.go", Line: 3, Body: termsafe.TextOf("提案 " + th),
			WrittenBy: "agent:mcp:claude", AuthorKind: "agent", Proposal: "waiting"})
	}
	return ps
}

// j/k (and down/up) pick the next and the previous proposal, as ]p/[p do, stopping at the
// ends; a acts on the one picked. The conversation does not move with them (#247).
func TestAgentTabJKPickProposals(t *testing.T) {
	t.Parallel()
	for _, width := range []int{140, 80} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			t.Parallel()
			m, w := agentLongModel(t, threeProposals())
			m.width = width
			screenOf(m)
			tabs := m.top().(*tabsView)
			pick := func(keys ...string) string {
				typ(m, keys...)
				screenOf(m)
				return tabs.agent.sel
			}
			if got := pick("j"); got != "th_2" {
				t.Fatalf("j: %q", got)
			}
			if got := pick("down"); got != "th_3" {
				t.Fatalf("down: %q", got)
			}
			// The change's whole talk is the last row.
			if got := pick("j", "j"); got != agentWholeID {
				t.Fatalf("j at the end: %q", got)
			}
			if got := pick("k", "k"); got != "th_2" {
				t.Fatalf("k: %q", got)
			}
			if got := pick("up", "k"); got != "th_1" {
				t.Fatalf("up, k: %q", got)
			}
			if got := pick("]", "p"); got != "th_2" {
				t.Fatalf("]p: %q", got)
			}
			if tabs.agent.back != 0 {
				t.Errorf("j/k moved the conversation: back %d", tabs.agent.back)
			}
			typ(m, "a")
			if got := w.got(); got != "accept user:tui th_2" {
				t.Fatalf("a after j: %q", got)
			}
		})
	}
}

// With no proposal j/k do nothing (and do not scroll); with one they stay on it.
func TestAgentTabJKFewProposals(t *testing.T) {
	t.Parallel()
	m, w := agentLongModel(t, nil)
	m.width = 140
	before := screenOf(m)
	typ(m, "j", "k", "down", "up")
	if after := screenOf(m); after != before {
		t.Errorf("j/k with no proposal changed the screen:\n%s\n---\n%s", before, after)
	}
	typ(m, "a")
	if got := w.got(); got != "" || m.status != tConvNoneHere.In(m.lang) {
		t.Errorf("a with no proposal: %q status %q", got, m.status)
	}

	m, w = agentLongModel(t, threeProposals()[:1])
	m.width = 80
	screenOf(m)
	tabs := m.top().(*tabsView)
	for _, k := range []string{"k", "j", "k"} {
		typ(m, k)
		want := "th_1"
		if k == "j" {
			want = agentWholeID // (the change's whole talk, after it)
		}
		if tabs.agent.sel != want {
			t.Fatalf("%s with one proposal: %q", k, tabs.agent.sel)
		}
	}
	typ(m, "a")
	if got := w.got(); got != "accept user:tui th_1" {
		t.Errorf("a with one proposal: %q", got)
	}
}

// ctrl+u/ctrl+d scroll the conversation by half of it, gg goes to its first message and G
// back to its end; on the narrow screen (proposals above) as well (#247).
func TestAgentTabCtrlDUScrollConversation(t *testing.T) {
	t.Parallel()
	for _, width := range []int{140, 80} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			t.Parallel()
			m, _ := agentLongModel(t, threeProposals())
			m.width = width
			tabs := m.top().(*tabsView)
			tabs.agent.sel = agentWholeID // (the words on no thread are the whole talk's flow)
			out := screenOf(m)
			if !strings.Contains(out, "発言 60") || strings.Contains(out, "発言 01") {
				t.Fatalf("not at the end:\n%s", out)
			}
			typ(m, "ctrl+u")
			out = screenOf(m)
			if strings.Contains(out, "発言 60") {
				t.Fatalf("ctrl+u did not scroll up:\n%s", out)
			}
			up := tabs.agent.back
			if up <= 0 || up != tabs.agent.convRoom/2 {
				t.Fatalf("ctrl+u: back %d, want half of %d", up, tabs.agent.convRoom)
			}
			typ(m, "ctrl+u")
			screenOf(m)
			if tabs.agent.back != 2*up {
				t.Errorf("ctrl+u twice: back %d, want %d", tabs.agent.back, 2*up)
			}
			typ(m, "ctrl+d")
			screenOf(m)
			if tabs.agent.back != up {
				t.Errorf("ctrl+d: back %d, want %d", tabs.agent.back, up)
			}
			typ(m, "ctrl+d", "ctrl+d")
			if out := screenOf(m); tabs.agent.back != 0 || !strings.Contains(out, "発言 60") {
				t.Errorf("ctrl+d past the end: back %d\n%s", tabs.agent.back, out)
			}
			typ(m, "g", "g")
			out = screenOf(m)
			if !strings.Contains(out, "発言 01") || strings.Contains(out, "発言 60") {
				t.Fatalf("gg: not at the start:\n%s", out)
			}
			// From the start, ctrl+d moves at once (back was brought down to the first line).
			typ(m, "ctrl+d")
			if out := screenOf(m); strings.Contains(out, "発言 01") {
				t.Errorf("ctrl+d after gg did not move:\n%s", out)
			}
			typ(m, "G")
			if out := screenOf(m); !strings.Contains(out, "発言 60") || tabs.agent.back != 0 {
				t.Errorf("G: back %d\n%s", tabs.agent.back, out)
			}
			typ(m, "ctrl+b")
			screenOf(m)
			if tabs.agent.back != tabs.agent.convRoom {
				t.Errorf("ctrl+b: back %d, want %d", tabs.agent.back, tabs.agent.convRoom)
			}
			typ(m, "ctrl+f")
			screenOf(m)
			if tabs.agent.back != 0 {
				t.Errorf("ctrl+f: back %d", tabs.agent.back)
			}
			if tabs.agent.sel != agentWholeID {
				t.Errorf("scrolling moved the proposal: %q", tabs.agent.sel)
			}
		})
	}
}
