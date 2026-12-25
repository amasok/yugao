package tui

import (
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// The proposals' screens pushed at (design-tui.md 4.1・4.2, design-write.md 3.3).

// While a name is typed, every key of the list and of every screen is a letter of it; what
// is pasted loses its controls, and nothing is written by any of it.
func TestAttackArtifactNameKeys(t *testing.T) {
	t.Parallel()
	m, _, hand := draftFixture(t, 120, 24, i18n.Ja)
	artKeys(m, "a", "j", "c")
	for _, k := range []string{"q", "?", "x", "e", "c", "o", "n", "y", "j", "k", ":", "/"} {
		artKeys(m, k)
	}
	v, ok := m.top().(*artifactsView)
	if !ok || !v.naming || v.name != "q?xeconyjk:/" || m.confirm != nil || m.input != nil {
		t.Fatalf("top %T, view %+v", m.top(), v)
	}
	artKeys(m, "esc", "c")
	m.Update(tea.PasteMsg{Content: "a\x1b[2J\x1b]0;t\x07b\u202ec\x00d"})
	if strings.ContainsAny(v.name, "\x1b\x07\u202e\x00") || strings.Contains(m.render(), "\x1b[2J") {
		t.Errorf("pasted name = %q", v.name)
	}
	artKeys(m, "esc")
	if v.naming || v.name != "" || len(hand.calls) != 0 {
		t.Errorf("after esc: naming %v, name %q, calls %q", v.naming, v.name, hand.calls)
	}
}

// What was read for one change never opens an input on another, nor over an input.
func TestAttackArtifactEditLate(t *testing.T) {
	t.Parallel()
	m, c, _ := draftFixture(t, 120, 24, i18n.Ja)
	artKeys(m, "a")
	_, cmd := m.Update(keyMsg("e"))
	msgs := msgsOf(cmd)
	id := m.changeID
	m.changeID = "chg_other"
	for _, msg := range msgs {
		settle(m, func() tea.Msg { return msg })
	}
	if m.input != nil {
		t.Fatalf("an input opened on another change: %+v", m.input)
	}
	m.changeID = id
	// e twice before the first answer: one input, and what was typed in it stays.
	_, first := m.Update(keyMsg("e"))
	_, second := m.Update(keyMsg("e"))
	settle(m, first)
	if m.input == nil || m.input.change != c.ov.ID {
		t.Fatalf("input = %+v", m.input)
	}
	m.input.ta.SetValue("typed")
	settle(m, second)
	if m.input.body() != "typed" {
		t.Errorf("the second answer wrote over: %q", m.input.body())
	}
}

// An artifact that changed since it was handed is taken back by n, never handed anew.
func TestAttackArtifactHandStale(t *testing.T) {
	t.Parallel()
	m, c, hand := artFixture(t, 120, 24, i18n.Ja)
	settleWrite(m, c, func(c *fakeChange) {
		c.arts.Items[2].Handed, c.arts.Items[2].HandedStale = false, true
	})
	artKeys(m, "a", "n")
	if len(hand.calls) != 1 || !strings.HasSuffix(hand.calls[0], " false") {
		t.Errorf("calls = %q", hand.calls)
	}
}

// Ten proposals with long wide names, narrow, in the ASCII set too: no line is wider than
// the screen, the cursor stays on its proposal when rows come in before it, and discarding
// takes the one that was asked about.
func TestAttackArtifactDraftsManyNarrow(t *testing.T) {
	for _, ascii := range []bool{false, true} {
		useASCIIGlyphs(ascii)
		t.Cleanup(func() { useASCIIGlyphs(false) })
		for _, w := range []int{40, 60, 80, 120} {
			m, c, hand := draftFixture(t, w, 16, i18n.Ja)
			settleWrite(m, c, func(c *fakeChange) {
				d := c.arts.Drafts[0]
				c.arts.Drafts = nil
				for _, p := range []string{"b", "c", "d", "e", "f", "g", "h", "i", "j"} {
					d.Name = termsafe.TextOf(p + strings.Repeat("\u3042", 60))
					d.Replaces = 123456
					c.arts.Drafts = append(c.arts.Drafts, d)
				}
				c.countArts()
			})
			artKeys(m, "a")
			check := func(where string) {
				for _, l := range strings.Split(screenOf(m), "\n") {
					if cellWidth(l) > w {
						t.Errorf("ascii %v, %d cells, %s: a line of %d: %q", ascii, w, where, cellWidth(l), l)
					}
				}
				if ascii && strings.Contains(screenOf(m), "✎") {
					t.Errorf("%s: the mark of the other set:\n%s", where, screenOf(m))
				}
			}
			check("top")
			for range 30 {
				artKeys(m, "j")
				check("down")
			}
			for range 30 {
				artKeys(m, "k")
			}
			artKeys(m, "j", "j") // on the d... one
			v := m.top().(*artifactsView)
			on := v.curName
			settleWrite(m, c, func(c *fakeChange) {
				d := c.arts.Drafts[0]
				d.Name = "a"
				c.arts.Drafts = append([]readmodel.ArtifactDraft{d}, c.arts.Drafts...)
				c.countArts()
			})
			if got, ok := v.draft(); !ok || got.Name.String() != on {
				t.Errorf("the cursor left %q for %q", on, got.Name)
			}
			artKeys(m, "x")
			artKeys(m, "y")
			if want := []string{"discard user:tui " + on + " m1"}; !slices.Equal(hand.calls, want) {
				t.Errorf("calls = %q, want %q", hand.calls, want)
			}
			artKeys(m, "c")
			check("naming or refused")
		}
	}
}
