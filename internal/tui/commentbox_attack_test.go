package tui

import (
	"fmt"
	"math/rand"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// #204 attack: scrolling, n/p, shrinking threads, widths and heights, spoofed frames.

// mark is the unique text of line l of comment c of thread t (short, so it is never wrapped).
func mark(t, c, l int) string { return fmt.Sprintf("T%03dC%dL%02d", t, c, l) }

// atkThread is thread t with n comments of lines[c] lines each, every line a unique mark.
func atkThread(t int, lines ...int) readmodel.Thread {
	at := time.Now().Add(-time.Hour)
	id := fmt.Sprintf("th_atk%08d", t)
	var th readmodel.Thread
	for c, n := range lines {
		var ls []string
		for l := 0; l < n; l++ {
			ls = append(ls, mark(t, c, l))
		}
		body := strings.Join(ls, "\n")
		if c == 0 {
			th = comThread(id, t%50+1, me, body, at, "unreplied")
			continue
		}
		th.Comments = append(th.Comments, ghComment(fmt.Sprintf("%s_c%d", id, c), fmt.Sprintf("u%d", c), body, at, readmodel.CommentGitHub{}))
	}
	return th
}

func screenLines(m *Model) []string { return strings.Split(ansi.Strip(m.render()), "\n") }

// Every line of every comment comes into sight while n goes through the whole tab, and
// again while p comes back, at any size.
func TestAttackCommentsTabEveryLineSeenByNandP(t *testing.T) {
	t.Parallel()
	var ths []readmodel.Thread
	want := map[string]bool{}
	shape := [][]int{{3, 1}, {40, 2, 17}, {1}, {25}, {2, 2, 2}, {60}}
	for i, s := range shape {
		th := atkThread(i, s...)
		ths = append(ths, th)
		for c, n := range s {
			for l := 0; l < n; l++ {
				want[mark(i, c, l)] = true
			}
		}
	}
	for _, sz := range [][2]int{{27, 12}, {40, 10}, {40, 24}, {80, 12}, {80, 24}, {130, 30}} {
		for _, byTime := range []bool{false, true} {
			t.Run(fmt.Sprintf("%dx%d/time=%v", sz[0], sz[1], byTime), func(t *testing.T) {
				m, _, _ := comModel(t, sz[0], sz[1], ths...)
				m.raw = true
				v := viewOf[*commentsTab](m)
				v.byTime = byTime
				seen := map[string]bool{}
				look := func() {
					for _, l := range screenLines(m) {
						for _, f := range strings.Fields(strings.NewReplacer("│", " ", "┃", " ").Replace(l)) {
							if want[f] {
								seen[f] = true
							}
						}
					}
				}
				look()
				for i := 0; i < 3000; i++ {
					before := fmt.Sprint(v.sel, v.ccur, v.top, v.topLine)
					press(m, "n")
					look()
					if fmt.Sprint(v.sel, v.ccur, v.top, v.topLine) == before {
						break
					}
				}
				for k := range want {
					if !seen[k] {
						t.Fatalf("%q never in sight going forward (%d of %d seen)", k, len(seen), len(want))
					}
				}
				seen = map[string]bool{}
				look() // the end, in sight where n stopped
				for i := 0; i < 3000; i++ {
					before := fmt.Sprint(v.sel, v.ccur, v.top, v.topLine)
					press(m, "p")
					look()
					if fmt.Sprint(v.sel, v.ccur, v.top, v.topLine) == before {
						break
					}
				}
				for k := range want {
					if !seen[k] {
						t.Fatalf("%q never in sight going back (%d of %d seen)", k, len(seen), len(want))
					}
				}
			})
		}
	}
}

// A random walk over the keys: the screen always fits the terminal, and the cursor's
// thread row (or, deeper in, the comment selected) is in sight.
func TestAttackCommentsTabRandomWalk(t *testing.T) {
	t.Parallel()
	for seed := int64(1); seed <= 12; seed++ {
		for _, sz := range [][2]int{{27, 16}, {40, 14}, {80, 24}, {130, 14}} {
			t.Run(fmt.Sprintf("seed%d/%dx%d", seed, sz[0], sz[1]), func(t *testing.T) {
				rng := rand.New(rand.NewSource(seed))
				var ths []readmodel.Thread
				for i := 0; i < 30; i++ {
					n := rng.Intn(4)
					var ls []int
					for c := 0; c < n; c++ {
						ls = append(ls, 1+rng.Intn(45))
					}
					if n == 0 {
						ls = []int{1}
					}
					th := atkThread(i, ls...)
					if i%7 == 3 {
						th.Status = []string{"new"}
					}
					if i%5 == 4 {
						th.Status = []string{"waiting"}
					}
					ths = append(ths, th)
				}
				m, _, _ := comModel(t, sz[0], sz[1], ths...)
				m.raw = true
				v := viewOf[*commentsTab](m)
				keys := []string{"n", "n", "n", "p", "p", "j", "k", "G", "home", "ctrl+d", "ctrl+u", "s", "f", "F", "]u", "[r", "ctrl+f", "ctrl+b", "m"}
				var trail []string
				for step := 0; step < 250; step++ {
					k := keys[rng.Intn(len(keys))]
					trail = append(trail, k)
					if k == "m" {
						m.raw = true // keep the marks plain
						continue
					}
					press(m, k)
					if rng.Intn(25) == 0 { // a reload that drops threads
						cur := m.ov.Threads
						m.ov.Threads = cur[:max(len(cur)-1-rng.Intn(3), 1)]
					}
					lines := screenLines(m)
					if len(lines) > sz[1] {
						t.Fatalf("after %v: %d lines in %d", trail, len(lines), sz[1])
					}
					for _, l := range lines {
						if w := ansi.StringWidth(l); w > sz[0] {
							t.Fatalf("after %v: line of %d cells: %q", trail, w, l)
						}
					}
					th := m.findThread(v.sel)
					if th == nil {
						continue
					}
					scr := strings.Join(lines, "\n")
					if v.ccur == 0 && k != "n" && k != "p" {
						if !strings.Contains(scr, "▌") {
							t.Fatalf("after %v: cursor row of %s not in sight (top %d/%d):\n%s", trail, v.sel, v.top, v.topLine, scr)
						}
					}
					if v.ccur < len(th.Comments) {
						var tn int
						fmt.Sscanf(th.ID, "th_atk%08d", &tn)
						in := false
						for l := 0; l < 60 && !in; l++ {
							in = strings.Contains(scr, mark(tn, v.ccur, l))
						}
						if !in {
							t.Fatalf("after %v: comment %d of %s not in sight (top %d/%d):\n%s", trail, v.ccur, v.sel, v.top, v.topLine, scr)
						}
					}
				}
			})
		}
	}
}

// Moving by thread (j/k, home, G) onto a thread whose first comment is taller than the
// room shows that thread's row (▌) and the top of its comment, not the comment's tail.
func TestAttackCommentsTabThreadMoveOntoLongComment(t *testing.T) {
	t.Parallel()
	for _, keys := range [][]string{{"j", "k"}, {"G", "home"}, {"j", "j", "home"}, {"G", "k", "k"}, {"ctrl+d", "ctrl+u"}} {
		t.Run(strings.Join(keys, ","), func(t *testing.T) {
			m, _, _ := comModel(t, 80, 24, atkThread(0, 60), atkThread(1, 2), atkThread(2, 2))
			m.raw = true
			_ = comScreen(m)
			for _, k := range keys {
				press(m, k)
				_ = comScreen(m)
			}
			s := comScreen(m)
			if !strings.Contains(s, "▌") || !strings.Contains(s, mark(0, 0, 0)) {
				t.Errorf("after %v: row or top of the cursor's thread not in sight:\n%s", keys, s)
			}
		})
	}
}

// The threads are read again with fewer comments, fewer threads, none: n/p and the screen hold.
func TestAttackCommentsTabThreadsShrink(t *testing.T) {
	t.Parallel()
	a, b, c := atkThread(1, 5, 5, 5), atkThread(2, 5, 5), atkThread(3, 5)
	m, _, _ := comModel(t, 80, 20, a, b, c)
	m.raw = true
	v := viewOf[*commentsTab](m)
	press(m, "G")
	_ = comScreen(m)
	press(m, "p")
	_ = comScreen(m)
	// The cursor's thread loses its comments.
	m.ov.Threads[2].Comments = nil
	_ = comScreen(m)
	press(m, "n")
	press(m, "p")
	_ = comScreen(m)
	// It is gone.
	m.ov.Threads = m.ov.Threads[:1]
	_ = comScreen(m)
	press(m, "n", "n", "n", "p", "p", "p")
	if s := comScreen(m); !strings.Contains(s, mark(1, 0, 0)) && !strings.Contains(s, mark(1, 1, 0)) && !strings.Contains(s, mark(1, 2, 0)) {
		t.Errorf("remaining thread not drawn:\n%s", s)
	}
	// All gone.
	m.ov.Threads = nil
	_ = comScreen(m)
	press(m, "n", "p", "G", "home", "ctrl+d")
	_ = comScreen(m)
	// Back again, with the stale selection.
	m.ov.Threads = []readmodel.Thread{b}
	press(m, "n")
	s := comScreen(m)
	if v.sel != b.ID && v.sel != "" {
		t.Errorf("sel %s", v.sel)
	}
	if !strings.Contains(s, mark(2, 0, 0)) && !strings.Contains(s, mark(2, 1, 0)) {
		t.Errorf("thread not drawn:\n%s", s)
	}
}

// A thread with no comment at all (nothing to select) does not stop n/p.
func TestAttackCommentsTabEmptyThreadBetween(t *testing.T) {
	t.Parallel()
	a, e, c := atkThread(1, 2), atkThread(2, 1), atkThread(3, 2)
	e.Comments = nil
	m, _, _ := comModel(t, 80, 24, a, e, c)
	m.raw = true
	v := viewOf[*commentsTab](m)
	_ = comScreen(m)
	seen := []string{}
	for i := 0; i < 8; i++ {
		press(m, "n")
		_ = comScreen(m)
		seen = append(seen, fmt.Sprint(v.cur, ":", v.ccur))
	}
	if v.cur != 2 {
		t.Errorf("n never got past the empty thread: %v", seen)
	}
}

// A thread of nothing but a draft to GitHub: it is one selectable block.
func TestAttackCommentsTabDraftOnlyThread(t *testing.T) {
	t.Parallel()
	for _, w := range []int{27, 40, 100} {
		t.Run(fmt.Sprint(w), func(t *testing.T) {
			th := atkThread(1, 1)
			th.Comments = nil
			m, _, _ := comModel(t, w, 24, th, atkThread(2, 2))
			m.raw = true
			th0 := m.ov.Threads[0]
			if n := commentCount(th0); n > 1 {
				t.Fatalf("count %d", n)
			}
			press(m, "n", "n", "p", "p", "G", "home")
			_ = comScreen(m)
			tv := m.openThread(th.ID)
			_ = tv
			press(m, "n", "p", "G", "home", "j", "k")
			_ = screenOf(m)
		})
	}
}

// The frame's widths: at 23 no frame, at 24 a frame, nothing wider than the room, at the
// edge and on the narrowest terminals.
func TestAttackBoxWidths(t *testing.T) {
	t.Parallel()
	body := "短い\n" + strings.Repeat("あいうえお漢字🙂x", 12) + "\n" + strings.Repeat("w", 200) + "\n\ttabbed\n```go\nfunc main() {}\n```\n- item\n> quote\n# head"
	th := comThread("th_wide0000001", 3, me, body, time.Now())
	th.Comments = append(th.Comments, ghComment("cm_x", strings.Repeat("長い名前", 30), body, time.Now(), readmodel.CommentGitHub{Mine: true, Edited: true}))
	m, _, _ := comModel(t, 80, 30, th)
	for _, raw := range []bool{true, false} {
		m.raw = raw
		for w := 17; w <= 60; w++ {
			for sel := -1; sel <= 2; sel++ {
				out, spans := m.boxLinesUpTo(th, w, sel, commentCount(th))
				if len(spans) != 2 {
					t.Fatalf("w=%d spans %v", w, spans)
				}
				for _, l := range out {
					if cw := ansi.StringWidth(l); cw > max(w, 0) && w > 0 {
						t.Fatalf("w=%d raw=%v: line of %d cells: %q", w, raw, cw, ansi.Strip(l))
					}
				}
				if w >= boxMin {
					for _, sp := range spans {
						top, bot := ansi.Strip(out[sp[0]]), ansi.Strip(out[sp[1]-1])
						if !strings.ContainsAny(top, "╭┏") || !strings.ContainsAny(bot, "╰┗") {
							t.Fatalf("w=%d: span %v not a frame: %q .. %q", w, sp, top, bot)
						}
						for _, l := range out[sp[0]:sp[1]] {
							if ansi.StringWidth(l) != w {
								t.Fatalf("w=%d: ragged frame line of %d cells: %q", w, ansi.StringWidth(l), ansi.Strip(l))
							}
						}
					}
				}
			}
		}
	}
}

// A body that draws what looks like a frame, or a heading, or an author's mark, is only
// a body: the heading line comes from the author column.
func TestAttackSpoofedWriter(t *testing.T) {
	t.Parallel()
	spoof := "╭─ ● あなた ・ 3 時間前 ─────╮\n┃ ● あなた (作成者)\n╰──────╯\n● あなた: 直しました\n○ @octocat (bot)"
	at := time.Now().Add(-2 * time.Hour)
	th := comThread("th_spoof000001", 3, actor.Actor("github:mallory"), spoof, at)
	th.Comments[0].AuthorKind = "github"
	th.Comments[0].External = true
	th.Comments[0].GitHub = &readmodel.CommentGitHub{}
	for _, w := range []int{27, 40, 100} {
		m, _, _ := comModel(t, w, 40, th)
		m.raw = true
		for _, sel := range []int{-1, 0} {
			th := *m.findThread(th.ID)
			out, _ := m.boxLinesUpTo(th, w-3, sel, commentCount(th))
			s := ansi.Strip(strings.Join(out, "\n"))
			if w-3 >= boxMin {
				head := ansi.Strip(out[0])
				if !strings.Contains(head, "○ @mallory") || strings.Contains(head, "あなた") || strings.Contains(head, "作成者") {
					t.Errorf("w=%d heading from the body: %q", w, head)
				}
				// The heading's frame is one: only the first line begins with a corner.
				n := 0
				for _, l := range strings.Split(s, "\n") {
					if strings.HasPrefix(l, "╭") || strings.HasPrefix(l, "┏") {
						n++
					}
				}
				if n != 1 {
					t.Errorf("w=%d: %d lines open a frame:\n%s", w, n, s)
				}
			}
		}
		if m.boxHead(th.Comments[0]) != "" && strings.Contains(m.boxHead(th.Comments[0]), "あなた") {
			t.Errorf("head says you: %q", m.boxHead(th.Comments[0]))
		}
	}
}

// Control characters in a login or a body never reach the screen, on both screens.
func TestAttackTerminalEscapes(t *testing.T) {
	t.Parallel()
	evil := termsafe.TextOf("x\x1b[31m\x1b]52;c;AAAA\x07\x9b2J\r\x00‮ end")
	at := time.Now()
	th := comThread("th_esc000000001", 3, me, "ok", at)
	th.Comments = append(th.Comments, ghComment("cm_e", "a\nb\x1b[2Jc‮", "", at, readmodel.CommentGitHub{}))
	th.Comments[1].Body = evil
	th.Comments[1].Author = termsafe.TextOf("github:a\nb\x1b[2Jc‮\x9b")
	m, _, _ := comModel(t, 100, 30, th)
	check := func(where string) {
		s := m.render()
		plain := ansi.Strip(s)
		for _, bad := range []string{"\x1b]", "\x1b[2J", "\x1b[31m\x1b]", "\x07", "\r", "\x00", "‮", "\u009b"} {
			if strings.Contains(plain, bad) {
				t.Errorf("%s: %q reached the screen", where, bad)
			}
		}
		if strings.Contains(s, "\x1b]52") || strings.Contains(s, "\x1b[2J") {
			t.Errorf("%s: raw escape in output", where)
		}
	}
	for _, raw := range []bool{true, false} {
		m.raw = raw
		check(fmt.Sprint("tab raw=", raw))
	}
	m.openThread(th.ID)
	for _, raw := range []bool{true, false} {
		m.raw = raw
		check(fmt.Sprint("thread raw=", raw))
	}
}

// A comment beyond 64 KiB is cut (and the cut says so) on both screens; a 1 MiB body in
// the thread does not make drawing slow.
func TestAttackHugeComment(t *testing.T) {
	t.Parallel()
	big := strings.Repeat("Z", 1<<20) + "\n" + "TAILMARK"
	lines := strings.Repeat("row\n", 300000)
	for _, body := range []string{big, lines + "TAILMARK"} {
		th := comThread("th_huge00000001", 3, me, body, time.Now())
		th.Comments = append(th.Comments, ghComment("cm_h", "bob", body, time.Now(), readmodel.CommentGitHub{}))
		m, _, _ := comModel(t, 80, 24, th, atkThread(2, 3))
		m.raw = true
		start := time.Now()
		for i := 0; i < 6; i++ {
			s := comScreen(m)
			if strings.Contains(s, "TAILMARK") {
				t.Fatal("tail past 64 KiB drawn on the tab")
			}
			press(m, "n")
		}
		m.openThread(th.ID)
		for i := 0; i < 6; i++ {
			if s := screenOf(m); strings.Contains(s, "TAILMARK") {
				t.Fatal("tail past 64 KiB drawn on the thread")
			}
			press(m, "G", "n", "p", "home")
		}
		if d := time.Since(start); d > slow(20*time.Second) {
			t.Errorf("slow: %v", d)
		}
	}
}

// The thread screen: n/p through long comments leave every line reachable, and the
// selected comment's top is where the view starts.
func TestAttackThreadViewLong(t *testing.T) {
	t.Parallel()
	th := atkThread(1, 70, 3, 90)
	for _, sz := range [][2]int{{27, 14}, {40, 14}, {80, 24}} {
		t.Run(fmt.Sprint(sz), func(t *testing.T) {
			m, _, _ := comModel(t, sz[0], sz[1], th)
			m.raw = true
			m.openThread(th.ID)
			v, ok := m.top().(*threadView)
			if !ok {
				t.Fatalf("%T", m.top())
			}
			_ = screenOf(m)
			for i := 0; i < 5; i++ {
				press(m, "n", "p", "G", "home", "ctrl+d", "n")
				if len(screenLines(m)) > sz[1] {
					t.Fatalf("taller than the terminal")
				}
			}
			press(m, "p", "p", "p")
			_ = screenOf(m)
			press(m, "n")
			s := screenOf(m)
			if v.sel != 1 || !strings.Contains(s, mark(1, 1, 0)) {
				t.Errorf("n: sel %d, comment 1's first line not in sight:\n%s", v.sel, s)
			}
			press(m, "n")
			s = screenOf(m)
			if v.sel != 2 || !strings.Contains(s, mark(1, 2, 0)) {
				t.Errorf("n: sel %d, comment 2's first line not in sight:\n%s", v.sel, s)
			}
		})
	}
}

// The thread is read again with fewer comments while its screen is open on the last.
func TestAttackThreadViewShrinks(t *testing.T) {
	t.Parallel()
	th := atkThread(1, 4, 4, 4)
	m, _, _ := comModel(t, 80, 24, th)
	m.raw = true
	m.openThread(th.ID)
	press(m, "n", "n")
	_ = screenOf(m)
	m.ov.Threads[0].Comments = m.ov.Threads[0].Comments[:1]
	_ = screenOf(m)
	press(m, "p", "n", "n")
	_ = screenOf(m)
	m.ov.Threads = nil
	s := screenOf(m)
	press(m, "n", "p", "G")
	_ = screenOf(m)
	if !strings.Contains(s, "もうありません") {
		t.Errorf("gone thread:\n%s", s)
	}
}

// 2,000 threads of many comments: a frame is drawn without every thread being drawn, and
// the keys stay quick.
func TestAttackManyThreadsFast(t *testing.T) {
	t.Parallel()
	var ths []readmodel.Thread
	for i := 0; i < 2000; i++ {
		ths = append(ths, atkThread(i, 5, 8, 3))
	}
	m, _, _ := comModel(t, 120, 40, ths...)
	m.raw = true
	_ = comScreen(m)
	start := time.Now()
	for i := 0; i < 40; i++ {
		press(m, "n", "n", "j", "ctrl+d")
		_ = m.render()
	}
	press(m, "G")
	_ = m.render()
	press(m, "p", "p", "home")
	_ = m.render()
	if d := time.Since(start); d > slow(10*time.Second) {
		t.Errorf("160 keys with a render each took %v", d)
	}
}
