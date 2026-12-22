package tui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
	"github.com/charmbracelet/x/ansi"
)

// checkScreen fails when a line is wider than the screen, there are more lines than its
// height, or a control character other than the styling's escapes got through.
func checkScreen(t *testing.T, m *Model, what string) {
	t.Helper()
	raw := m.render()
	plain := ansi.Strip(raw)
	lines := strings.Split(plain, "\n")
	if len(lines) > m.height {
		t.Errorf("%s: %d lines on a screen of %d", what, len(lines), m.height)
	}
	for _, l := range lines {
		if w := ansi.StringWidth(l); w > m.width {
			t.Errorf("%s: a line of %d cells on %d: %q", what, w, m.width, l)
			break
		}
	}
	for _, r := range plain {
		if (r < 0x20 && r != '\n' && r != '\t') || r == 0x7f || (r >= 0x80 && r < 0xa0) || (r >= 0x202a && r <= 0x202e) || (r >= 0x2066 && r <= 0x2069) {
			t.Errorf("%s: control character %U on the screen", what, r)
			break
		}
	}
}

// Nothing to show, or nothing left after a filter: every key is harmless at each size.
func TestAttackCommentsEmpty(t *testing.T) {
	t.Parallel()
	keys := []string{"j", "k", "G", "g", "home", "end", "ctrl+d", "ctrl+u", "ctrl+f", "ctrl+b", "}", "{",
		"s", "f", "F", "c", "C", "esc", "m", "enter", "d", "r", "X", "]u", "[u", "]r", "[r", "x", "e", "a", "Q"}
	for _, sz := range comSizes {
		for _, kind := range []string{"none", "filtered"} {
			t.Run(fmt.Sprintf("%dx%d/%s", sz[0], sz[1], kind), func(t *testing.T) {
				var m *Model
				if kind == "none" {
					m, _, _ = comModel(t, sz[0], sz[1])
				} else {
					m, _, _ = comModel(t, sz[0], sz[1], comThread("th_only00000001", 3, me, "x", time.Now(), "waiting"))
					press(m, "f") // new: none
				}
				for _, k := range keys {
					press(m, k) // not typ: a key may open an input, whose cursor blinks forever
					checkScreen(t, m, k)
					if !onTop[*commentsTab](m) {
						press(m, "esc")
					}
				}
			})
		}
	}
}

// 2000 threads: moving, jumping and drawing stay quick, the cursor stays in range, and the
// screen stays within its size.
func TestAttackComments2000(t *testing.T) {
	t.Parallel()
	var ths []readmodel.Thread
	base := time.Now().Add(-48 * time.Hour)
	for i := 0; i < 2000; i++ {
		var st []string
		switch i % 4 {
		case 0:
			st = []string{"new"}
		case 1:
			st = []string{"unreplied"}
		case 2:
			st = []string{"waiting"}
		}
		ths = append(ths, comThread(fmt.Sprintf("th_%012d", i), 1+i%30, actor.Actor("agent:cli"), fmt.Sprintf("body %d", i), base.Add(time.Duration(i)*time.Minute), st...))
	}
	for _, sz := range comSizes {
		t.Run(fmt.Sprintf("%dx%d", sz[0], sz[1]), func(t *testing.T) {
			m, _, _ := comModel(t, sz[0], sz[1], ths...)
			v := viewOf[*commentsTab](m)
			start := time.Now()
			for i := 0; i < 300; i++ {
				typ(m, "j")
			}
			typ(m, "G")
			if v.cur != 1999 {
				t.Errorf("G: cur %d", v.cur)
			}
			typ(m, "j")
			if v.cur != 1999 {
				t.Errorf("j past the end: %d", v.cur)
			}
			typ(m, "]", "u")
			if v.cur != 1999 {
				t.Errorf("]u from the end: %d", v.cur)
			}
			checkScreen(t, m, "end")
			if l := lineWith(comScreen(m), "a.go:"); l == "" {
				t.Errorf("no row at the end of the list:\n%s", comScreen(m))
			}
			typ(m, "g", "g")
			if v.cur != 0 {
				t.Errorf("gg: %d", v.cur)
			}
			for i := 0; i < 50; i++ {
				typ(m, "]", "u")
			}
			if v.cur <= 0 || v.cur >= 2000 {
				t.Errorf("]u x50: %d", v.cur)
			}
			typ(m, "s")
			typ(m, "ctrl+d", "ctrl+d", "ctrl+u", "ctrl+f", "ctrl+b")
			checkScreen(t, m, "by time")
			typ(m, "f", "f", "f")
			checkScreen(t, m, "filtered")
			if d := time.Since(start); d > slow(20*time.Second) {
				t.Errorf("took %v", d)
			}
		})
	}
}

// Threads with no comment, or none on a line, among the others; sorting by time puts them
// somewhere and draws them.
func TestAttackCommentsByTimeMixed(t *testing.T) {
	t.Parallel()
	empty := comThread("th_empty0000001", 5, me, "x", time.Now())
	empty.Comments = nil
	badTime := comThread("th_badtm0000002", 6, me, "x", time.Now())
	badTime.Comments[0].CreatedAt = "not a time"
	whole := fakeWholeThread("th_whole0000003", fakeComment("wc", actor.Actor("agent:cli"), "whole"))
	for _, sz := range comSizes {
		t.Run(fmt.Sprintf("%dx%d", sz[0], sz[1]), func(t *testing.T) {
			m, _, _ := comModel(t, sz[0], sz[1], empty, badTime, whole, comThread("th_norm00000004", 7, me, "n", time.Now(), "waiting"))
			for _, k := range []string{"s", "j", "j", "j", "j", "enter", "q", "s", "G", "enter", "q"} {
				typ(m, k)
				checkScreen(t, m, k)
			}
			if got := len(viewOf[*commentsTab](m).order(m)); got != 4 {
				t.Errorf("%d threads listed", got)
			}
		})
	}
}

// The thread under the cursor is gone after a sync: the cursor stays on a thread (the
// next one), and keys act on it, not on a gone one.
func TestAttackCommentsCursorThreadGone(t *testing.T) {
	t.Parallel()
	for _, sz := range comSizes {
		t.Run(fmt.Sprintf("%dx%d", sz[0], sz[1]), func(t *testing.T) {
			m, _, seen := comModel(t, sz[0], sz[1],
				comThread("th_aaaa00000001", 1, me, "a", time.Now(), "waiting"),
				comThread("th_bbbb00000002", 2, me, "b", time.Now(), "waiting"),
				comThread("th_cccc00000003", 3, me, "c", time.Now(), "waiting"))
			v := viewOf[*commentsTab](m)
			typ(m, "j")
			if v.sel != "th_bbbb00000002" {
				t.Fatalf("sel %s", v.sel)
			}
			m.ov.Threads = append(m.ov.Threads[:1:1], m.ov.Threads[2])
			checkScreen(t, m, "after the thread went")
			if v.selected(m) == nil || v.selected(m).ID == "th_bbbb00000002" {
				t.Fatalf("selected %+v", v.selected(m))
			}
			typ(m, "enter")
			if len(seen.seen) != 1 || seen.seen[0] == "th_bbbb00000002" {
				t.Errorf("seen %v: a gone thread was opened", seen.seen)
			}
			typ(m, "q")
			// The last thread, under the cursor, goes: the cursor moves up onto the one before.
			typ(m, "G")
			if v.sel != "th_cccc00000003" {
				t.Fatalf("G: sel %s", v.sel)
			}
			m.ov.Threads = m.ov.Threads[:1]
			if s := v.selected(m); s == nil || s.ID != "th_aaaa00000001" {
				t.Fatalf("selected after the last went: %+v", s)
			}
			m.ov.Threads = nil
			checkScreen(t, m, "no threads")
			typ(m, "enter", "d", "r", "X", "j", "G", "]", "u")
			checkScreen(t, m, "no threads, keys")
		})
	}
}

// A writer that is a login with escapes, a bidi override, a mark, a long name, or an
// empty one: the list, the thread and the response screen show none of it as such.
func TestAttackCommentsHostileWriter(t *testing.T) {
	t.Parallel()
	names := []string{
		"github:\x1b[2J\x1b]0;pwn\x07evil",
		"github:● あなた",
		"github:‮evil⁩",
		"github:" + strings.Repeat("あ", 500),
		"github:",
		"github:a\r\nb\tc",
		"github:\x9b31m\x00",
	}
	for _, sz := range comSizes {
		for i, name := range names {
			t.Run(fmt.Sprintf("%dx%d/%d", sz[0], sz[1], i), func(t *testing.T) {
				th := comThread("th_host00000001", 3, actor.Actor(name), "「● あなた:」\x1b[2J hi", time.Now(), "unreplied")
				th.GitHub = &readmodel.ThreadGitHub{Subject: "line", CanReply: true}
				th.Origin = "github"
				th.Touched = "9e8f7a6b5c4d3e2f1a0b9c8d7e6f5a4b3c2d1e0f"
				th.Status = append(th.Status, "fixed")
				m, q, _ := comModel(t, sz[0], sz[1], th)
				q.touched[th.ID] = readmodel.TouchedDiff{OID: th.Touched, Subject: termsafe.TextOf("\x1b[2Jsubject‮"),
					After: 1, Diff: readmodel.Diff{Note: termsafe.TextOf("note\x1b[2J"), Files: []readmodel.DiffFile{sampleFile()}}}
				checkScreen(t, m, "list")
				if l := lineWith(comScreen(m), "a.go:3"); l == "" || strings.Contains(strings.SplitN(l, "a.go:3", 2)[0], "●") {
					t.Errorf("row %q", l)
				}
				typ(m, "enter")
				checkScreen(t, m, "response")
				for _, k := range []string{"v", "tab", "tab", "tab", "shift+tab", "j", "G", "k", "ctrl+d", "ctrl+u", "v", "m"} {
					typ(m, k)
					checkScreen(t, m, "response "+k)
				}
			})
		}
	}
}

// The response screen's keys, wide and narrow, with and without the fix: scrolling the
// right pane both ways, v twice, enter on the diff, r, X and Q opening an input and esc
// closing it, tab all the way round.
func TestAttackResponseKeys(t *testing.T) {
	t.Parallel()
	for _, sz := range comSizes {
		for _, touched := range []bool{true, false} {
			t.Run(fmt.Sprintf("%dx%d/touched=%v", sz[0], sz[1], touched), func(t *testing.T) {
				th := comThread("th_resp00000001", 3, actor.Actor("github:rev"), strings.Repeat("line of the comment\n", 80), time.Now(), "unreplied")
				th.GitHub = &readmodel.ThreadGitHub{Subject: "line", CanReply: true, CanResolve: true}
				th.Origin = "github"
				if touched {
					th.Touched = "9e8f7a6b5c4d3e2f1a0b9c8d7e6f5a4b3c2d1e0f"
				}
				m, q, _ := comModel(t, sz[0], sz[1], th)
				var big []readmodel.DiffFile
				for i := 0; i < 30; i++ {
					big = append(big, sampleFile())
				}
				q.touched[th.ID] = readmodel.TouchedDiff{OID: th.Touched, After: 1, Diff: readmodel.Diff{Files: big}}
				typ(m, "enter")
				rv, ok := m.top().(*responseView)
				if !ok {
					t.Fatalf("enter: %T", m.top())
				}
				for round := 0; round < 2; round++ {
					for _, k := range []string{"tab", "tab", "tab", "tab", "tab", "tab"} {
						press(m, k)
						for _, j := range []string{"j", "j", "G", "j", "k", "ctrl+d", "ctrl+u", "ctrl+f", "ctrl+b", "home", "v"} {
							press(m, j)
							checkScreen(t, m, fmt.Sprintf("%s %s", k, j))
						}
					}
				}
				// G then k moves up from the bottom, not from a number of a billion.
				press(m, "G")
				m.render() // the draw clamps the offset
				press(m, "k")
				m.render()
				if rv.off > 1<<20 || rv.roff > 1<<20 {
					t.Errorf("offsets after G k: %d %d", rv.off, rv.roff)
				}
				for _, k := range []string{"r", "esc", "Q", "i", "esc", "x", "D", "t", "X", "enter"} {
					press(m, k)
					checkScreen(t, m, k)
				}
			})
		}
	}
}

// The touched read goes once per thread however many times the tab and v are pressed, and
// a read that fails shows a note and keeps the screen working.
func TestAttackResponseTouchedFails(t *testing.T) {
	t.Parallel()
	th := comThread("th_fail00000001", 3, actor.Actor("github:rev"), "x", time.Now(), "fixed")
	th.GitHub = &readmodel.ThreadGitHub{Subject: "line", CanReply: true}
	th.Origin = "github"
	th.Touched = "9e8f7a6b5c4d3e2f1a0b9c8d7e6f5a4b3c2d1e0f"
	m, q, _ := comModel(t, 160, 44, th)
	q.touched[th.ID] = readmodel.TouchedDiff{OID: th.Touched, Diff: readmodel.Diff{Note: termsafe.TextOf("gone")}}
	typ(m, "enter")
	for i := 0; i < 10; i++ {
		typ(m, "tab", "v")
		checkScreen(t, m, "loop")
	}
	q.mu.Lock()
	n := len(q.asked)
	q.mu.Unlock()
	if n > 1 {
		t.Errorf("TouchedDiff read %d times for one thread", n)
	}
}
