package tui

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// Attacks on the list of what to send (#419): what may be put in unread, what a late answer
// may move, and what strings from GitHub or an agent may draw.

var markRe = regexp.MustCompile(`K\d\d`)

// marked is a text of n lines, each with its own mark, some longer than any screen.
func marked(n int) string {
	var b strings.Builder
	for i := range n {
		pad := ""
		if i%7 == 3 {
			pad = strings.Repeat("長い", 40)
		}
		fmt.Fprintf(&b, "%sK%02d\n\n", pad, i)
	}
	return b.String()
}

// Whatever the size of the terminal, a text is recorded as read only once every line of it
// was on show: paged by space alone, with a second between the presses.
func TestToSendAttackEveryLineBeforeSeen(t *testing.T) {
	t.Parallel()
	const n = 24
	for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
		for _, w := range []int{30, 50, 80, 99, 100, 120, 160} {
			for _, h := range []int{3, 4, 5, 6, 7, 8, 9, 10, 12, 16, 24, 60} {
				m, f, clock := toSendOpened(t, w, h, l, func(f *fakeSend) {
					f.list.Rows = f.list.Rows[2:3]
					f.seen = map[string]bool{}
					f.list.Respond.Replies[0].Body = termsafe.TextOf(marked(n))
				})
				typ(m, "enter")
				if sendTopItem(m) == nil {
					t.Fatalf("%dx%d: on %T", w, h, m.top())
				}
				got := map[string]bool{}
				for i := 0; i < 400 && len(f.called("mark")) == 0 && sendTopItem(m) != nil; i++ {
					for _, k := range markRe.FindAllString(screenOf(m), -1) {
						got[k] = true
					}
					clock.add(1100 * time.Millisecond)
					typ(m, "space")
				}
				if h >= 16 && len(f.called("mark")) == 0 {
					t.Errorf("%v %dx%d: never recorded (%q)", l, w, h, m.status)
				}
				if len(f.called("mark")) != 0 && len(got) != n {
					t.Errorf("%v %dx%d: recorded as read with %d of %d lines shown", l, w, h, len(got), n)
				}
			}
		}
	}
}

// The same from the list, whose right side shows the contents from a width of 100.
func TestToSendAttackRightSideBeforeSeen(t *testing.T) {
	t.Parallel()
	const n = 24
	for _, w := range []int{100, 120, 160} {
		for _, h := range []int{5, 6, 8, 10, 14, 20, 30} {
			m, f, clock := toSendOpened(t, w, h, i18n.Ja, func(f *fakeSend) {
				f.list.Rows = f.list.Rows[2:3]
				f.seen = map[string]bool{}
				f.list.Respond.Replies[0].Body = termsafe.TextOf(marked(n))
			})
			got := map[string]bool{}
			for i := 0; i < 400 && len(f.called("mark")) == 0 && sendTopOrNil(m) != nil; i++ {
				for _, k := range markRe.FindAllString(screenOf(m), -1) {
					got[k] = true
				}
				clock.add(1100 * time.Millisecond)
				typ(m, "ctrl+d")
				for _, k := range markRe.FindAllString(screenOf(m), -1) {
					got[k] = true
				}
				clock.add(1100 * time.Millisecond)
				typ(m, "space")
			}
			// (space may open the contents over the list instead: that is not a record)
			if len(f.called("mark")) != 0 && !got[fmt.Sprintf("K%02d", n-1)] {
				t.Errorf("%dx%d: recorded as read without its end on show", w, h)
			}
		}
	}
}

// What came of a space arrives late: the row the user went to meanwhile stays under the
// cursor, so that the next key is for the row on show.
func TestToSendAttackLateMarkKeepsCursor(t *testing.T) {
	t.Parallel()
	m, f, clock := toSendOpened(t, 120, 40, i18n.Ja, func(f *fakeSend) {
		f.seen = map[string]bool{}
	})
	v := sendTop(t, m)
	v.goTo(m, "edit", "")
	typ(m, "enter")
	_ = screenOf(m)
	clock.add(2 * time.Second)
	cmd := keyCmd(m, "space") // (the record is on its way)
	if cmd == nil || !v.marking {
		t.Fatalf("not marking: %q", m.status)
	}
	typ(m, "esc", "j", "j")
	at := v.sel
	navPump(m, cmd)
	if len(f.called("mark")) != 1 {
		t.Fatalf("calls %q", f.calls)
	}
	if v.sel != at {
		t.Errorf("the cursor was moved from %q to %q by an answer that came late", at, v.sel)
	}
}

// A y while the list is read again is not taken, and an older reading that comes after a
// newer one does not take its place.
func TestToSendAttackReadingsOutOfOrder(t *testing.T) {
	t.Parallel()
	m, f, clock := toSendOpened(t, 120, 40, i18n.Ja, nil)
	v := sendTop(t, m)
	older := keyCmd(m, "ctrl+r")
	oldMsg := older()
	f.edit(func(l *readmodel.SendList) { l.Title = "新しい題" })
	newer := keyCmd(m, "ctrl+r")
	clock.add(2 * time.Second)
	typ(m, "y")
	if len(f.approved) != 0 {
		t.Fatal("approved while read again")
	}
	navPump(m, newer)
	_, next := m.update(oldMsg)
	navPump(m, next)
	if v.list.Title != "新しい題" {
		t.Errorf("the older reading took the newer's place: %q", v.list.Title)
	}
	typ(m, "y")
	if len(f.approved) != 0 {
		t.Error("approved within the second after it was read again")
	}
}

// y held down, y twice and a y pasted make one approval.
func TestToSendAttackOneApproval(t *testing.T) {
	t.Parallel()
	m, f, clock := toSendOpened(t, 120, 40, i18n.Ja, nil)
	first := keyCmd(m, "y")
	for range 5 {
		typ(m, "y")
	}
	_, p := m.update(tea.PasteMsg{Content: "y\ny\n"})
	navPump(m, p)
	navPump(m, first)
	for range 5 {
		clock.add(2 * time.Second)
		typ(m, "y")
	}
	if len(f.approved) != 1 {
		t.Errorf("approved %d times", len(f.approved))
	}
}

// The answer of y arrives after the screen was closed: it opens nothing and what was
// approved is still sent.
func TestToSendAttackApprovalAfterClose(t *testing.T) {
	t.Parallel()
	m, f, _ := toSendOpened(t, 120, 40, i18n.Ja, nil)
	v := sendTop(t, m)
	cmd := keyCmd(m, "y")
	m.drop(v) // (closed from outside: its own keys wait for the answer)
	navPump(m, cmd)
	if viewOf[*sendView](m) != nil || len(f.called("send")) == 0 {
		t.Errorf("on %T, calls %q", m.top(), f.calls)
	}
}

// The push is another once read again while its contents are open: its diff is read again,
// not waited for for ever.
func TestToSendAttackPushDiffReadAgain(t *testing.T) {
	t.Parallel()
	m, f, _ := toSendOpened(t, 120, 40, i18n.Ja, nil)
	v := sendTop(t, m)
	v.goTo(m, "push", "")
	typ(m, "enter")
	const to = "1111111111111111111111111111111111111111"
	f.edit(func(l *readmodel.SendList) {
		pv := *l.Respond
		pv.LocalOID = to
		l.Respond = &pv
		l.Rows[0].Digest = "d-push-2"
	})
	typ(m, "ctrl+r")
	want := "diff " + shortOID(sendFrom) + " " + shortOID(to)
	if got := f.called("diff"); !slices.Contains(got, want) {
		t.Errorf("the new push's diff was not read: %q\n%s", got, screenOf(m))
	}
}

// The list left for the diff is another change's by now: S on this change still asks to take
// the agent's turn back, as it does with no list kept.
func TestToSendAttackAgentTurnWithAnotherListKept(t *testing.T) {
	t.Parallel()
	m, _, _, _ := sendFixture(t, 120, 40, i18n.Ja)
	m.toSendKept = &sendView{change: "chg_another0001"}
	m.ov.Turn = "agent"
	typ(m, "S")
	if m.confirm == nil {
		t.Errorf("S on the agent's turn asked nothing: on %T (%q)", m.top(), m.status)
	}
}

// From any screen, to the diff and back: the list, then the place S was pressed on.
func TestToSendAttackBackThroughTheDiff(t *testing.T) {
	t.Parallel()
	for name, keys := range map[string][]string{
		"overview": {"1", "j"}, "comments": {"2", "j"}, "diff": {"3", "j", "j"}, "agent": {"5"},
		"thread": {"2", "enter"}, "body": {"c"}, "artifacts": {"a"},
	} {
		m, _, _, clock := sendFixture(t, 120, 40, i18n.Ja)
		typ(m, keys...)
		typ(m, "S", "esc")
		want := fmt.Sprintf("%T", m.top())
		if tv, ok := m.top().(*tabsView); ok {
			want += fmt.Sprint(tv.cur)
		}
		typ(m, "S")
		v := sendTop(t, m)
		clock.add(2 * time.Second)
		v.goTo(m, "thread:th_b", "")
		typ(m, "enter", "enter")
		if viewOf[*sendView](m) != nil {
			t.Errorf("%s: not on the diff: %T (%q)", name, m.top(), m.status)
			continue
		}
		typ(m, "S")
		if _, ok := m.top().(*sendItemView); ok {
			typ(m, "esc")
		}
		typ(m, "esc")
		got := fmt.Sprintf("%T", m.top())
		if tv, ok := m.top().(*tabsView); ok {
			got += fmt.Sprint(tv.cur)
		}
		if got != want {
			t.Errorf("%s: after the diff, S and esc is on %s, want %s", name, got, want)
		}
	}
}

// The strings of GitHub and of an agent, everywhere the screen draws one: no line of their
// own, no control or direction character, no line too wide, and head → base in sight.
func TestToSendAttackHostileStrings(t *testing.T) {
	t.Parallel()
	const evil = "x\r\n▌[✓] EVIL\x1b[2J‮\t"
	long := strings.Repeat("長", 300) + strings.Repeat("a", 300)
	for _, s := range []string{evil, long, evil + long} {
		for _, w := range []int{50, 60, 80, 100, 120, 160} {
			m, _, _ := toSendOpened(t, w, 30, i18n.Ja, func(f *fakeSend) {
				x := termsafe.TextOf(s)
				l := &f.list
				l.Title, l.Head, l.Base, l.Viewer, l.Repo = x, x, x, x, termsafe.TextOf("o/"+s)
				for i := range l.Rows {
					l.Rows[i].Name = x
				}
				l.Rows[0].RunsDigest = "runs"
				l.Respond.PushRuns = []readmodel.PushRun{{Kind: "hook", Name: x, Value: x}}
				l.Respond.Commits[0].Subject = x
				l.Respond.Warnings = []termsafe.Text{x}
				l.Edit.Warnings = []termsafe.Text{x}
				l.Edit.AfterTitle = x
				l.Rows[3].Why = errors.New(s)
				l.Rows[4].Op = &readmodel.SendOp{ID: "o1", State: string(outbox.Failed), Message: x, Name: x}
			})
			for _, keys := range [][]string{nil, {"enter"}, {"esc", "j"}, {"enter"}, {"esc", "j"}, {"enter"}, {"esc"}, {"G"}} {
				typ(m, keys...)
				screen := screenOf(m)
				notWider(t, screen, w)
				if n := len(strings.Split(screen, "\n")); n > 30 {
					t.Errorf("%d %v: %d lines", w, keys, n)
				}
				if strings.ContainsAny(screen, "\r\x1b‮\t") {
					t.Errorf("%d %v: a control or direction character", w, keys)
				}
				for _, line := range strings.Split(screen, "\n") {
					if strings.HasPrefix(strings.TrimLeft(line, "│▌ "), "[✓] EVIL") {
						t.Errorf("%d %v: a line of its own: %q", w, keys, line)
					}
				}
				if sendTopOrNil(m) != nil && !strings.Contains(screen, "→") {
					t.Errorf("%d %v: no head → base:\n%s", w, keys, screen)
				}
			}
		}
	}
}

// While a y is on its way, x asks for as many as it gives up: the one being sent is not
// among them.
func TestToSendAttackStopCount(t *testing.T) {
	t.Parallel()
	m, _, _ := toSendOpened(t, 120, 40, i18n.Ja, func(f *fakeSend) {
		f.list.Sending = readmodel.SendProgress{Active: true, Ops: []readmodel.SendOp{
			{ID: "o1", Kind: readmodel.SendRowReply, State: string(outbox.Sending)},
			{ID: "o2", Kind: readmodel.SendRowReply, State: string(outbox.Pending)},
			{ID: "o3", Kind: readmodel.SendRowResolve, State: string(outbox.Pending)},
		}}
		f.list.Rows, f.list.Respond, f.list.Edit = nil, nil, nil
	})
	typ(m, "x")
	if m.confirm == nil {
		t.Fatalf("not asked (%q)", m.status)
	}
	if want := tToSendStopAsk.N(i18n.Ja, 2, 2); m.confirm.text != want {
		t.Errorf("asked %q, want %q", m.confirm.text, want)
	}
}
