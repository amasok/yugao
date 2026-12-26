package tui

import (
	"errors"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// The question on the screen of asking, pressed twice, left while it is on its way, over
// the limits and drawn narrow.

// ctrl+s again while the question is on its way says it once, on a thread and on a line.
func TestAtSaysOnce(t *testing.T) {
	t.Parallel()
	unread := hintGHThread("th_gh", false, false)
	unread.Reached = false
	for _, tc := range []struct {
		name    string
		threads []readmodel.Thread
		yes     bool
	}{
		{"a line", nil, false},
		{"a thread", []readmodel.Thread{hintGHThread("th_gh", false, false)}, false},
		{"a thread after y/N", []readmodel.Thread{unread}, true},
	} {
		m, rec := theirsDiff(i18n.Ja, 100, false, tc.threads...)
		if tc.threads == nil {
			onLine(t, m, "three")
		} else {
			m.pushView(&threadView{thread: "th_gh"})
		}
		v := askWindow(t, m)
		v.ta.SetValue("なぜ?")
		cmd := keyCmd(m, "ctrl+s")
		if tc.yes {
			cmd = keyCmd(m, "y")
		}
		again := keyCmd(m, "ctrl+s")
		if tc.yes && m.confirm != nil {
			again = keyCmd(m, "y")
		}
		for _, msg := range append(msgsOf(cmd), msgsOf(again)...) {
			m.update(msg)
		}
		if n := len(rec.says) + len(rec.started); n != 1 || windowOpen(m) {
			t.Errorf("%s: written %d times, top %T", tc.name, n, m.top())
		}
	}
}

// While the question is on its way no key is taken: one refused leaves what was written,
// one said closes the window alone.
func TestAtKeysWhileSending(t *testing.T) {
	t.Parallel()
	m, rec := theirsDiff(i18n.Ja, 100, false)
	onLine(t, m, "three")
	depth := len(m.stack)
	v := askWindow(t, m)
	v.ta.SetValue("なぜ?")
	cmd := keyCmd(m, "ctrl+s")
	keyCmd(m, "esc")
	keyCmd(m, "x")
	if !windowOpen(m) || m.confirm != nil || v.ta.Value() != "なぜ?" {
		t.Fatalf("top %T, asked %v, text %q", m.top(), m.confirm != nil, v.ta.Value())
	}
	m.update(askSaidMsg{v: v, err: errors.New("refused")})
	if !windowOpen(m) || v.ta.Value() != "なぜ?" || v.busy {
		t.Fatalf("refused: top %T, text %q, busy %v", m.top(), v.ta.Value(), v.busy)
	}
	v.busy = true
	for _, msg := range msgsOf(cmd) {
		m.update(msg)
	}
	if len(rec.started) != 1 || len(m.stack) != depth || windowOpen(m) {
		t.Errorf("started %+v, depth %d want %d, top %T", rec.started, len(m.stack), depth, m.top())
	}
}

// What was written is not dropped without a question, by esc, by q and by ctrl+c.
func TestAtLeavingAsksFirst(t *testing.T) {
	t.Parallel()
	quits := func(cmd tea.Cmd) bool {
		return slices.ContainsFunc(msgsOf(cmd), func(msg tea.Msg) bool { _, ok := msg.(tea.QuitMsg); return ok })
	}
	for _, key := range []string{"esc", "q", "ctrl+c"} {
		m, _ := theirsDiff(i18n.Ja, 100, false)
		onLine(t, m, "three")
		v := askWindow(t, m)
		v.ta.SetValue("なぜ?")
		if key == "q" {
			keyCmd(m, "tab") // (a letter in the text)
		}
		if cmd := keyCmd(m, key); quits(cmd) || m.confirm == nil || !windowOpen(m) || !strings.Contains(screenOf(m), "書きかけを捨て") {
			t.Fatalf("%s: not asked:\n%s", key, screenOf(m))
		}
		keyCmd(m, "n")
		if m.confirm != nil || !windowOpen(m) || v.ta.Value() != "なぜ?" {
			t.Fatalf("%s, n: top %T, text %q", key, m.top(), v.ta.Value())
		}
		keyCmd(m, key)
		cmd := keyCmd(m, "y")
		if key == "ctrl+c" {
			if !quits(cmd) {
				t.Error("ctrl+c, y: it goes on")
			}
		} else if windowOpen(m) {
			t.Errorf("%s, y: still open", key)
		}
		// Nothing written: at once.
		m, _ = theirsDiff(i18n.Ja, 100, false)
		onLine(t, m, "three")
		askWindow(t, m)
		if key == "q" {
			keyCmd(m, "tab")
		}
		cmd = keyCmd(m, key)
		if m.confirm != nil || key == "ctrl+c" && !quits(cmd) || key != "ctrl+c" && windowOpen(m) {
			t.Errorf("%s with nothing written: top %T, asked %v", key, m.top(), m.confirm != nil)
		}
	}
}

// Over the limit, not UTF-8, or on a change closed or switched since, nothing is said and
// the text stays.
func TestAtNotSaidAndKept(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		body string
		mod  func(m *Model)
	}{
		{"too long", strings.Repeat("a", review.MaxCommentBytes+1), func(*Model) {}},
		{"closed", "なぜ?", func(m *Model) { ov := *m.ov; ov.State = string(review.StateClosed); m.ov = &ov }},
		{"another change", "なぜ?", func(m *Model) { ov := *m.ov; ov.ID = "chg_other"; m.ov = &ov }},
		{"not read", "なぜ?", func(m *Model) { m.ov = nil }},
	} {
		m, rec := theirsDiff(i18n.Ja, 100, false)
		onLine(t, m, "three")
		v := askWindow(t, m)
		v.ta.SetValue(tc.body)
		tc.mod(m)
		for _, msg := range msgsOf(keyCmd(m, "ctrl+s")) {
			m.update(msg)
		}
		if len(rec.says)+len(rec.started) != 0 || !windowOpen(m) || v.ta.Value() != tc.body || v.busy {
			t.Errorf("%s: says %d, started %d, top %T, busy %v, status %q", tc.name, len(rec.says), len(rec.started), m.top(), v.busy, m.status)
		}
	}
}

// Diverged from GitHub's and opened on a thread: the question is picked with an empty text,
// a puts the request to stack again in, i takes it out again; the user's words stay.
func TestAtOnAThreadWhenTheHeadsAreApart(t *testing.T) {
	t.Parallel()
	m, _ := touchModel(t)
	m.opt.FastForward = &fakeForward{}
	m.ov.HeadOID, m.ov.PR = oidHere, &readmodel.PRState{GitHubHeadOID: oidGitHub}
	m.gh.head = &app.HeadRelation{Known: true, GitHubOID: oidGitHub, LocalOID: oidHere, BehindUnknown: true}
	m.gh.headKey = m.headWant()
	m.gotHeads([]string{m.ov.ID}, []app.HeadFollowed{stayed(app.StayDiverged)})
	m.opt.Review = &fakeReview{}
	if !m.headApart() {
		t.Fatal("not apart")
	}
	th := hintGHThread("th_gh", false, false)
	ov := *m.ov
	ov.Threads = []readmodel.Thread{th}
	m.ov = &ov
	m.openAskOn("", spotOn(&th))
	v := m.top().(*askView)
	if v.kind != askQuestion || v.ta.Value() != "" {
		t.Fatalf("@ = %s %q", v.kind, v.ta.Value())
	}
	v.pick(m, review.RequestAsk)
	if !strings.Contains(v.ta.Value(), "載せ直してください") {
		t.Errorf("a: %q", v.ta.Value())
	}
	v.pick(m, askQuestion)
	if v.ta.Value() != "" {
		t.Errorf("i: %q", v.ta.Value())
	}
	v.ta.SetValue("mine")
	v.pick(m, review.RequestAsk)
	v.pick(m, askQuestion)
	if v.ta.Value() != "mine" {
		t.Errorf("the user's words: %q", v.ta.Value())
	}
}

// No line of the window is wider than the screen, with a long comment and path, and at 24
// lines the text being typed is on it.
func TestAtDrawnNarrow(t *testing.T) {
	t.Parallel()
	long := hintGHThread("th_gh", false, false)
	long.Comments[0].Body = termsafe.TextOf(strings.Repeat("とても長いコメントの本文です", 20) + "\nsecond")
	for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
		for _, w := range []int{60, 80, 120} {
			for _, mine := range []bool{true, false} {
				m, _ := theirsDiff(l, w, mine, long)
				m.height, m.ov.PRNumber = 24, 7
				m.dview.setOpen(m, long.ID, true)
				onHeading(t, m, long.ID)
				v := askWindow(t, m)
				v.ta.SetValue("XYZ")
				s := screenOf(m)
				for _, line := range strings.Split(s, "\n") {
					if cellWidth(line) > w {
						t.Errorf("%v %d %v: wider %q", l, w, mine, line)
					}
				}
				if !strings.Contains(s, "XYZ") {
					t.Errorf("%v %d %v: the text is not on the screen:\n%s", l, w, mine, s)
				}
			}
		}
	}
}
