package tui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/readmodel"
)

// Attacks on the lists of the overview of another person's pull request
// (openspec/changes/archive/2026-12-23-review-parity design.md 3.3).

func longDesc() string { return strings.Repeat("説明の行\n\n", 60) }

// The change closed while the overview is open (X, or another process), after a thread was
// selected: j and k read the overview again.
func TestAttackTheirsOverviewClosedAfterSelected(t *testing.T) {
	t.Parallel()
	for _, key := range []string{"j", "k"} {
		m := theirsModel(120, 24, longDesc(), sentThreads()...)
		o := m.oview
		press(m, "G")
		m.render()
		press(m, "k")
		m.render()
		if !o.selOn {
			t.Fatal("nothing selected")
		}
		if key == "j" {
			o.sel = 0
		}
		m.ov.State = "closed"
		m.render()
		press(m, "g", "g")
		m.render()
		if key == "k" {
			press(m, "ctrl+d")
			m.render()
		}
		off := o.off
		press(m, key)
		m.render()
		if o.off == off {
			t.Errorf("%s does not scroll the closed overview (off %d, sel %d, selOn %v)", key, o.off, o.sel, o.selOn)
		}
	}
}

// The threads go (a sync) after one was selected: no key acts on a row that is not there,
// and j still moves.
func TestAttackTheirsOverviewThreadsGone(t *testing.T) {
	t.Parallel()
	for _, left := range []int{0, 1} {
		m := theirsModel(120, 24, longDesc(), sentThreads()...)
		o := m.oview
		press(m, "G")
		m.render()
		press(m, "k")
		m.render()
		if !o.selOn || o.sel != 2 {
			t.Fatalf("on %v sel %d", o.selOn, o.sel)
		}
		m.ov.Threads = m.ov.Threads[:left]
		m.render()
		if o.selOn {
			t.Errorf("left %d: still selected", left)
		}
		press(m, "enter")
		press(m, "n") // (noWrites panics)
		if len(m.stack) != 2 {
			t.Errorf("left %d: a screen opened", left)
		}
		press(m, "g", "g")
		m.render()
		off := o.off
		press(m, "j")
		m.render()
		if o.off != off+1 {
			t.Errorf("left %d: j does not scroll (%d → %d)", left, off, o.off)
		}
	}
}

// Narrow and tiny screens draw and take the keys.
func TestAttackTheirsOverviewSizes(t *testing.T) {
	t.Parallel()
	for _, size := range [][2]int{{99, 30}, {60, 12}, {40, 8}, {20, 5}, {10, 3}, {1, 1}, {0, 0}, {120, 6}, {100, 24}} {
		var ths []readmodel.Thread
		for i := range 30 {
			ths = append(ths, viewerThread(fmt.Sprintf("th_%02d", i), "a.go", i+1, "指摘", "waiting"))
		}
		m := theirsModel(size[0], size[1], longDesc(), ths...)
		for _, k := range []string{"enter", "j", "k", "G", "j", "k", "k", "g", "g", "j", "ctrl+d", "j", "ctrl+u", "k"} {
			press(m, k)
			m.render()
			o := m.oview
			if o.selOn && !o.onScreen(o.sel) {
				t.Errorf("%v after %s: selected off the screen (sel %d)", size, k, o.sel)
			}
			if m.ov != nil && len(m.stack) != 2 {
				t.Fatalf("%v after %s: left the overview", size, k)
			}
		}
	}
}

// Every thread is reached with j, in order, and k comes back over them.
func TestAttackTheirsOverviewThroughAll(t *testing.T) {
	t.Parallel()
	for _, h := range []int{10, 24, 60} {
		var ths []readmodel.Thread
		for i := range 30 {
			ths = append(ths, viewerThread(fmt.Sprintf("th_%02d", i), "a.go", i+1, "指摘", "waiting"))
		}
		m := theirsModel(120, h, longDesc(), ths...)
		o := m.oview
		m.render()
		seen := map[int]bool{}
		for range 600 {
			press(m, "j")
			m.render()
			if o.selOn {
				seen[o.sel] = true
			}
		}
		if len(seen) != 30 {
			t.Errorf("h %d: j reached %d of 30", h, len(seen))
		}
		seen = map[int]bool{}
		if o.selOn {
			seen[o.sel] = true // where k starts
		}
		for range 600 {
			press(m, "k")
			m.render()
			if o.selOn {
				seen[o.sel] = true
			}
		}
		if len(seen) != 30 {
			t.Errorf("h %d: k reached %d of 30", h, len(seen))
		}
		if o.off != 0 {
			t.Errorf("h %d: k stops at %d", h, o.off)
		}
	}
}

// Words like the marks in a comment do not change what the row and the heading say.
func TestAttackTheirsOverviewWordsInBody(t *testing.T) {
	t.Parallel()
	m := theirsModel(120, 60, "説明", viewerThread("th_A", "a.go", 1, "返事あり 解決 \x1b[31m赤 ‮ 右", "waiting"))
	s := comScreen(m)
	if !strings.Contains(s, "返事あり 0 / 相手の返事待ち 1 / 新 0 / 解決 0") {
		t.Errorf("heading:\n%s", s)
	}
	if strings.Contains(s, "‮") {
		t.Errorf("direction control shown:\n%q", s)
	}
}
