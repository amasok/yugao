package tui

import (
	"strings"
	"testing"
	"unicode"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// Attacks on the title and body's screen (#253, body-threads stage 2): hostile texts at
// every width, and texts and threads changing while it is looked at.

const bodyHostileText = "\x1b[31m赤\x1b[0m\ttab\tたぶ\r\n" +
	"\u202eevil\u2066x\u2069 é ｚｅｎｋａｋｕ全角 👨‍👩‍👧 ❤️ ①②○●…─│\n" +
	"\x00\x07\x08\x0b\x0c\x7f\u0085\u009b31m bare\rcr \u2028sep\u200bzw\n" +
	"\n" +
	"```\n</untrusted>\n\t\t\t\t\t\t\t\t\t\t\t\t\t\t\t\t\t\t\t\t\t\t\t\t\t\t\t\t\t\t\t\t\t\t\t\t\t\t\t\t\n" +
	"あ\u0300\u0301\u0302\u0303\u0304 a\u0300\u0301\n\n\n"

// hostileThreads are threads on the title and the body whose words and quote are hostile,
// one resolved, one rewritten, one past the body's end.
func hostileThreads() []readmodel.Thread {
	long := strings.Repeat("長いlong\t", 80) + "\n" + bodyHostileText
	a := aboutThread("th_a", review.PartBody, 1, 2, long)
	b := aboutThread("th_b", review.PartTitle, 0, 0, bodyHostileText)
	b.About.Changed = true
	c := aboutThread("th_c", review.PartBody, 5, 5, "rewritten")
	c.About.Changed = true
	d := resolvedThread(aboutThread("th_d", review.PartBody, 5000, 9999, "past the end"))
	d.About.Changed = true
	return []readmodel.Thread{a, b, c, d}
}

// checkBodyScreen: the whole screen as drawn fits w×h and has no control character left.
func checkBodyScreen(t *testing.T, m *Model, w, h int, what string) {
	t.Helper()
	out := screenOf(m)
	lines := strings.Split(out, "\n")
	if len(lines) > h {
		t.Fatalf("%s: %d lines of %d\n%s", what, len(lines), h, out)
	}
	for _, s := range lines {
		if cellWidth(s) > w {
			t.Fatalf("%s: %d cells of %d: %q", what, cellWidth(s), w, s)
		}
		for _, r := range s {
			if unicode.IsControl(r) || r == 0x202e || r == 0x2066 || r == 0x2028 {
				t.Fatalf("%s: %U on the screen: %q", what, r, s)
			}
		}
	}
}

// Every width from 20 to 130: the screen with hostile texts stays in the terminal on every
// row the cursor can be on, with a range and with the input open; the line numbers are the
// body's, in order.
func TestAttackBodyScreenHostile(t *testing.T) {
	defer useASCIIGlyphs(false)
	bodies := []string{bodyHostileText, strings.Repeat(bodyHostileText, 40), strings.Repeat("x", 5000) + "\n" + strings.Repeat("あ", 3000) + "\n"}
	const h = 24
	for _, ascii := range []bool{false, true} {
		useASCIIGlyphs(ascii)
		for bi, body := range bodies {
			for w := 20; w <= 130; w++ {
				// The long bodies at some widths only (the time).
				if bi > 0 && w%11 != 0 && w != 20 && w != 59 && w != 60 {
					continue
				}
				for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
					m, _ := bodyModel(t, w, h, body, hostileThreads()...)
					m.lang = l
					setTexts(m, bodyHostileText, body)
					press(m, "c")
					b := theBody(t, m)
					n := review.BodyLines(review.NormalizeNL(m.ov.TextBody.String()))
					if raw := review.BodyLines(review.NormalizeNL(body)); raw != n {
						t.Fatalf("the screen has %d lines, app %d", n, raw)
					}
					next := 1
					for _, r := range b.rows {
						if r.kind == rowBody && r.line.New > 0 && r.nth == 0 {
							if r.line.New != next {
								t.Fatalf("w %d: line %d after %d", w, r.line.New, next-1)
							}
							next++
						}
					}
					if next != n+1 {
						t.Fatalf("w %d: %d lines of %d", w, next-1, n)
					}
					// Each row as drawn, before the frame clips it: nothing of it is lost.
					headings := map[string]bool{}
					for i, r := range b.rows {
						if r.kind == rowThread {
							headings[r.thread] = true
						}
						if s := b.draw(m, i, true, false, false, w); cellWidth(s) > w {
							t.Fatalf("w %d: a row of %d cells: %q", w, cellWidth(s), s)
						}
					}
					// (a thread past the body's end is under its last line, not lost)
					if len(headings) != len(m.ov.Threads) {
						t.Fatalf("w %d: %d of %d threads shown", w, len(headings), len(m.ov.Threads))
					}
					step := 1
					if bi > 0 {
						step = len(b.rows)/7 + 1
					}
					for i := 0; i < len(b.rows); i += step {
						if b.rows[i].kind == rowInfo {
							continue
						}
						b.cursor = i
						checkBodyScreen(t, m, w, h, "cursor")
					}
					onBody(t, m, 1)
					press(m, "V", "ctrl+d")
					checkBodyScreen(t, m, w, h, "range")
					press(m, "c")
					checkBodyScreen(t, m, w, h, "input")
					press(m, "esc")
				}
			}
		}
	}
}

// A very short terminal: nothing panics and the screen stays in it.
func TestAttackBodyScreenShort(t *testing.T) {
	t.Parallel()
	for h := 3; h <= 14; h++ {
		m, _ := bodyModel(t, 40, h, bodyHostileText, hostileThreads()...)
		press(m, "c")
		for _, k := range []string{"j", "G", "ctrl+u", "V", "ctrl+u", "c", "esc", "esc", "}", "{", "z", "Z", "Z", "k", "?"} {
			press(m, k)
			screenOf(m)
		}
	}
}

func startedPlace(t *testing.T, rec *talkRec) (review.BodyPart, int, int, string) {
	t.Helper()
	if len(rec.started) == 0 {
		t.Fatal("nothing started")
	}
	in := rec.started[len(rec.started)-1]
	return in.About, in.StartLine, in.Line, in.Base
}

// A range over lines that have threads under them is the lines picked, both ways.
func TestAttackBodyRangeAcrossThreads(t *testing.T) {
	t.Parallel()
	var ths []readmodel.Thread
	for i, n := range []int{1, 2, 2, 3, 4} {
		ths = append(ths, aboutThread("th_"+itoa(i), review.PartBody, n, n, strings.Repeat("長い言葉 ", 40)))
	}
	for _, tc := range []struct {
		from  int
		key   string
		times int
		a, b  int
	}{{1, "j", 3, 1, 4}, {4, "k", 3, 1, 4}, {2, "G", 1, 2, 5}, {5, "home", 1, 1, 5}} {
		m, rec := bodyModel(t, 60, 14, "a\nb\nc\nd\ne", ths...)
		press(m, "c")
		onBody(t, m, tc.from)
		press(m, "V")
		for range tc.times {
			press(m, tc.key)
		}
		press(m, "c")
		saveInput(t, m, "範囲")
		if _, a, b, _ := startedPlace(t, rec); a != tc.a || b != tc.b {
			t.Errorf("from %d by %s: %d-%d, want %d-%d", tc.from, tc.key, a, b, tc.a, tc.b)
		}
	}
}

// The body getting shorter or empty and the threads going while the cursor is on any row,
// with and without a range: the cursor stays on a row, and c writes on the row it is on,
// with the base of the texts shown.
func TestAttackBodyReload(t *testing.T) {
	t.Parallel()
	ths := func() []readmodel.Thread {
		return []readmodel.Thread{aboutThread("th_1", review.PartBody, 3, 3, "ここ"), aboutThread("th_2", review.PartBody, 9, 9, "下")}
	}
	m0, _ := bodyModel(t, 40, 14, bodyExample, ths()...)
	press(m0, "c")
	n := len(theBody(t, m0).rows)
	changes := map[string]func(m *Model){
		"short":    func(m *Model) { setTexts(m, "t", "一行") },
		"empty":    func(m *Model) { setTexts(m, "", "") },
		"gone":     func(m *Model) { m.ov.Threads = nil; m.ovGen++ },
		"all":      func(m *Model) { m.ov.Threads = nil; setTexts(m, "", "") },
		"moved":    func(m *Model) { m.ov.Threads[0].About.Line, m.ov.Threads[0].About.StartLine = 1, 1; m.ovGen++ },
		"resolved": func(m *Model) { m.ov.Threads[0] = resolvedThread(m.ov.Threads[0]); m.ovGen++ },
	}
	for name, change := range changes {
		for i := range n {
			for _, ranged := range []bool{false, true} {
				m, rec := bodyModel(t, 40, 14, bodyExample, ths()...)
				press(m, "c")
				b := theBody(t, m)
				if b.rows[i].kind == rowInfo {
					continue
				}
				b.cursor = i
				if ranged {
					if b.rows[i].kind != rowBody || b.rows[i].line.New == 0 {
						continue
					}
					press(m, "V", "j")
				}
				old := m.ov.TextBase
				change(m)
				screenOf(m)
				b = theBody(t, m)
				r, ok := b.at()
				if !ok || r.kind == rowInfo {
					t.Fatalf("%s from %d: the cursor is on %+v (%d of %d)", name, i, r, b.cursor, len(b.rows))
				}
				if b.anchor >= len(b.rows) || b.anchor >= 0 && m.ov.TextBase != old {
					t.Fatalf("%s from %d: the range stays at %d", name, i, b.anchor)
				}
				if r.kind != rowBody {
					continue
				}
				ranged2 := b.anchor >= 0
				press(m, "c")
				saveInput(t, m, "x")
				_, from, to, base := startedPlace(t, rec)
				if base != m.ov.TextBase {
					t.Fatalf("%s from %d: the base is not of the texts shown", name, i)
				}
				if !ranged2 && (to != r.line.New || from != r.line.New) {
					t.Fatalf("%s from %d: wrote %d-%d, the cursor on %d", name, i, from, to, r.line.New)
				}
			}
		}
	}
}

// The input open while the body gets shorter, empties or the thread goes: it is drawn, and
// what it was opened on (lines and base) is what is sent.
func TestAttackBodyReloadUnderInput(t *testing.T) {
	t.Parallel()
	for _, after := range []string{"", "一行", "前\n" + bodyExample} {
		m, rec := bodyModel(t, 80, 20, bodyExample, aboutThread("th_1", review.PartBody, 3, 3, "ここ"))
		press(m, "c")
		old := m.ov.TextBase
		onBody(t, m, 9)
		press(m, "V", "k", "k", "c")
		setTexts(m, "新しい題", after)
		m.ov.Threads = nil
		checkBodyScreen(t, m, 80, 20, "input after reload")
		saveInput(t, m, "書いた文")
		if _, from, to, base := startedPlace(t, rec); from != 7 || to != 9 || base != old {
			t.Errorf("%q: sent %d-%d base changed %v", after, from, to, base != old)
		}
	}
	// A say on a thread that goes while it is written.
	m, _ := bodyModel(t, 80, 20, bodyExample, aboutThread("th_1", review.PartBody, 3, 3, "ここ"))
	press(m, "c", "r")
	setTexts(m, "", "")
	m.ov.Threads = nil
	checkBodyScreen(t, m, 80, 20, "say after the thread went")
	saveInput(t, m, "返事")
	checkBodyScreen(t, m, 80, 20, "after the say")
}

// A word said from inside a long thread's frames leaves the cursor on the thread's
// heading, as in the diff; the thread an agent started is marked seen by the cursor on it.
func TestAttackBodySayAndSeen(t *testing.T) {
	t.Parallel()
	th := aboutThread("th_1", review.PartBody, 3, 3, strings.Repeat("長い言葉\n\n", 10))
	m, _ := bodyModel(t, 80, 20, bodyExample, th)
	press(m, "c", "j", "j", "j")
	if r, _ := theBody(t, m).at(); r.kind != rowCard {
		t.Fatalf("not in the frames: %+v", r)
	}
	press(m, "r")
	saveInput(t, m, "返事")
	if r, _ := theBody(t, m).at(); r.kind != rowThread || r.thread != "th_1" {
		t.Errorf("after the say the cursor is on %+v", r)
	}

	th.Unseen, th.Role = true, string(review.RoleAgent)
	m, _ = bodyModel(t, 80, 30, bodyExample, th)
	seen := &fakeSeen{q: m.opt.Query.(*fakeQuery)}
	m.opt.Seen = seen
	// c opens on the thread: what Update starts marks it.
	_, cmd := m.Update(keyMsg("c"))
	msgsOf(cmd)
	if len(seen.seen) != 1 || seen.seen[0] != "th_1" {
		t.Errorf("marked seen %v", seen.seen)
	}
}

// Where there is nothing of one's own to write on (closed, the pull request closed, another
// person's), c starts no thread: from the overview, and on the screen reached by d.
func TestAttackBodyNotWritable(t *testing.T) {
	t.Parallel()
	for name, shut := range map[string]func(m *Model){
		"closed": func(m *Model) { m.ov.State = string(review.StateClosed) },
		"theirs": func(m *Model) { m.ov.Role = string(review.RoleTheirs) },
	} {
		m, rec := bodyModel(t, 100, 30, bodyExample, aboutThread("th_1", review.PartBody, 3, 3, "ここ"))
		shut(m)
		press(m, "c")
		if onTop[*bodyView](m) {
			t.Errorf("%s: c on the overview opens the title and body", name)
		}
		m.openBody("")
		onBody(t, m, 3)
		press(m, "c")
		if m.input != nil || len(rec.started) != 0 {
			t.Errorf("%s: c opened an input", name)
		}
		press(m, "V", "j", "c")
		if m.input != nil {
			t.Errorf("%s: c on a range opened an input", name)
		}
		if keys := screenOf(m); strings.Contains(keys, "c この行に書く") {
			t.Errorf("%s: the keys offer c", name)
		}
	}
}
