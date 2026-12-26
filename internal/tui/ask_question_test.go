package tui

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// @ opens the same window everywhere, and the question at its top goes where i's goes
// (openspec/changes/archive/2026-12-26-send-all design-entry.md 6 章).

// askWindow presses @ and gives the window it opened.
func askWindow(t *testing.T, m *Model) *askView {
	t.Helper()
	keyCmd(m, "@")
	v, ok := m.top().(*askView)
	if !ok {
		t.Fatalf("@ opened %T, status %q", m.top(), m.status)
	}
	return v
}

// askSay writes body in the window and presses ctrl+s, the write's answer given back.
func askSay(m *Model, v *askView, body string) {
	v.ta.SetValue(body)
	for _, msg := range msgsOf(keyCmd(m, "ctrl+s")) {
		m.update(msg)
	}
}

func windowOpen(m *Model) bool { return onTop[*askView](m) }

// On each of the four kinds of place the question goes to the talk of that place, with the
// window's text, and nothing is queued or drafted.
func TestAtAsksWhereTheCursorIs(t *testing.T) {
	t.Parallel()
	gh := hintGHThread("th_gh", false, false)
	local := hintThread("th_loc", 0)
	for _, tc := range []struct {
		name    string
		mine    bool
		threads []readmodel.Thread
		on      func(t *testing.T, m *Model)
		target  string // on the window's second line
		answer  string
		say     *app.SayInput
		start   *app.CommentInput
	}{
		{name: "a GitHub thread", threads: []readmodel.Thread{gh}, on: func(t *testing.T, m *Model) { onHeading(t, m, "th_gh") },
			target: "a.go:3 のスレッド", answer: "答えはこのスレッドに出ます", say: &app.SayInput{Change: "chg_x", Thread: "th_gh"}},
		{name: "a local thread", mine: true, threads: []readmodel.Thread{local}, on: func(t *testing.T, m *Model) { onHeading(t, m, "th_loc") },
			target: "a.go:3 のスレッド ・ あなた「見て」", answer: "答えはこのスレッドに出ます", say: &app.SayInput{Change: "chg_x", Thread: "th_loc"}},
		{name: "a line of another's", on: func(t *testing.T, m *Model) { onLine(t, m, "three") },
			target: "a.go:3 の行", answer: "答えはこの行のスレッドに出ます",
			start: &app.CommentInput{Change: "chg_x", Path: "a.go", Side: "RIGHT", StartLine: 3, Line: 3, HeadOID: fakeHeadOID}},
		{name: "a removed line of another's", on: func(t *testing.T, m *Model) { onLine(t, m, "3") },
			target: "a.go:3 の行", answer: "答えはこの行のスレッドに出ます",
			start: &app.CommentInput{Change: "chg_x", Path: "a.go", Side: "LEFT", StartLine: 3, Line: 3, HeadOID: fakeHeadOID}},
		{name: "a range of another's", on: func(t *testing.T, m *Model) { onLine(t, m, "three"); keyCmd(m, "V"); keyCmd(m, "j") },
			target: "a.go:3-4 の行", answer: "答えはこの行のスレッドに出ます",
			start: &app.CommentInput{Change: "chg_x", Path: "a.go", Side: "RIGHT", StartLine: 3, Line: 4, HeadOID: fakeHeadOID}},
		{name: "a line of one's own", mine: true, on: func(t *testing.T, m *Model) { onLine(t, m, "three") },
			target: "a.go:3 の行 (変更全体の会話)", answer: "答えは agent のタブ (5) に出ます",
			say: &app.SayInput{Change: "chg_x", Path: "a.go", Line: 3}},
	} {
		m, rec := theirsDiff(i18n.Ja, 100, tc.mine, tc.threads...)
		for _, th := range tc.threads {
			m.dview.setOpen(m, th.ID, true)
		}
		tc.on(t, m)
		v := askWindow(t, m)
		if v.kind != askQuestion || v.field != askNote || !v.ta.Focused() {
			t.Errorf("%s: kind %q, field %d, focused %v", tc.name, v.kind, v.field, v.ta.Focused())
		}
		lines := strings.Split(screenOf(m), "\n")
		s := strings.Join(lines, "\n")
		if !strings.Contains(s, "対象  "+tc.target) || !strings.Contains(s, "(●) i 質問する") || !strings.Contains(s, tc.answer) ||
			!strings.Contains(s, "GitHub には送りません。") || !strings.Contains(s, "ctrl+s 聞く") {
			t.Errorf("%s: the window:\n%s", tc.name, s)
		}
		askSay(m, v, "なぜ?")
		if windowOpen(m) || m.status != tConvSaid.In(m.lang) {
			t.Errorf("%s: top %T, status %q", tc.name, m.top(), m.status)
		}
		switch {
		case tc.say != nil:
			want := *tc.say
			want.Body = "なぜ?"
			if len(rec.says) != 1 || rec.says[0] != want || len(rec.started) != 0 {
				t.Errorf("%s: says %+v, started %+v, want %+v", tc.name, rec.says, rec.started, want)
			}
		default:
			want := *tc.start
			want.Body = "なぜ?"
			if len(rec.started) != 1 || rec.started[0] != want || len(rec.says) != 0 {
				t.Errorf("%s: started %+v, says %+v, want %+v", tc.name, rec.started, rec.says, want)
			}
			if m.dview.made != "th_new" {
				t.Errorf("%s: made %q", tc.name, m.dview.made)
			}
		}
		if len(rec.drafted) != 0 {
			t.Errorf("%s: drafted %+v", tc.name, rec.drafted)
		}
	}
}

// With a question not resolved on the same line, @ goes on with it, as i does.
func TestAtGoesOnWithTheLinesQuestion(t *testing.T) {
	t.Parallel()
	m, rec := theirsDiff(i18n.Ja, 100, false, lineQuestion("th_a", "RIGHT", 3, 3, review.TalkOpen, time.Time{}))
	onLine(t, m, "three")
	askSay(m, askWindow(t, m), "続き")
	if len(rec.started) != 0 || len(rec.says) != 1 || rec.says[0].Thread != "th_a" {
		t.Errorf("started %+v, says %+v", rec.started, rec.says)
	}
}

// The lines asked on are the file's own numbers while the changes of spaces are hidden.
func TestAtLineWithSpacesHidden(t *testing.T) {
	t.Parallel()
	for _, mine := range []bool{false, true} {
		for _, tc := range []struct {
			text string
			line int
		}{{"\treq := build()", 19}, {"\tres := send(req)", 20}, {"}", 21}} {
			m, rec := theirsDiff(i18n.Ja, 100, mine)
			m.diff.Files = spaceFiles()
			m.dview.built = ""
			spacesHidden(m)
			onLine(t, m, tc.text)
			askSay(m, askWindow(t, m), "なぜ?")
			got := 0
			switch {
			case mine && len(rec.says) == 1:
				got = rec.says[0].Line
			case !mine && len(rec.started) == 1:
				got = rec.started[0].Line
			}
			if got != tc.line {
				t.Errorf("mine %v, %q: asked on %d, want %d (%+v %+v)", mine, tc.text, got, tc.line, rec.says, rec.started)
			}
		}
	}
}

// Off the threads and the lines the window opens as on the overview: the question is there
// and not picked, and goes to the change's talk.
func TestAtOffThreadsAndLines(t *testing.T) {
	t.Parallel()
	for name, on := range map[string]func(t *testing.T, m *Model){
		"a hunk's heading": func(t *testing.T, m *Model) { onRow(t, m, func(r row) bool { return r.kind == rowHunk }) },
		"the file tree":    func(t *testing.T, m *Model) { m.width = 120; screenOf(m); m.dview.treeFocus = true },
		"the file list":    func(t *testing.T, m *Model) { m.pushView(&filesView{}) },
		"the overview":     func(t *testing.T, m *Model) { m.pushView(m.oview) },
		"the fixes' diff": func(t *testing.T, m *Model) {
			m.dview.rng.mode, m.dview.rng.diff = app.RangeThread, m.diff
			onLine(t, m, "three")
		},
	} {
		m, rec := theirsDiff(i18n.Ja, 100, false)
		m.ov.PRNumber = 9
		on(t, m)
		v := askWindow(t, m)
		if v.kind != review.RequestReview || v.field != askKinds {
			t.Errorf("%s: kind %q, field %d", name, v.kind, v.field)
		}
		s := screenOf(m)
		if i, j := strings.Index(s, "( ) i 質問する"), strings.Index(s, "(●) v PR 全体のレビュー"); i < 0 || j < i || strings.Contains(s, "対象  ") {
			t.Errorf("%s:\n%s", name, s)
		}
		keyCmd(m, "i")
		if s := screenOf(m); !strings.Contains(s, "対象  変更全体の会話") {
			t.Errorf("%s: i shows\n%s", name, s)
		}
		askSay(m, v, "全体は?")
		if len(rec.started) != 0 || len(rec.says) != 1 || rec.says[0] != (app.SayInput{Change: "chg_x", Body: "全体は?"}) {
			t.Errorf("%s: says %+v, started %+v", name, rec.says, rec.started)
		}
	}
}

// A removed line of one's own change can not be pointed at: the whole talk, as i says.
func TestAtRemovedLineOfOnesOwn(t *testing.T) {
	t.Parallel()
	m, _ := theirsDiff(i18n.Ja, 100, true)
	onLine(t, m, "3")
	if v := askWindow(t, m); v.kind == askQuestion || m.status != tConvLeftSide.In(m.lang) {
		t.Errorf("kind %q, status %q", v.kind, m.status)
	}
}

// Every screen of a change opens the window, on its thread where it has one.
func TestAtOnEveryScreen(t *testing.T) {
	t.Parallel()
	gh := hintGHThread("th_gh", false, false)
	gh.Messages = 1 // (on the agent's tab)
	body := hintThread("th_body", 0)
	body.Anchor, body.About = nil, &readmodel.ThreadAbout{Part: string(review.PartTitle)}
	for _, tc := range []struct {
		name   string
		open   func(m *Model)
		thread string
	}{
		{"thread", func(m *Model) { m.pushView(&threadView{thread: "th_gh"}) }, "th_gh"},
		{"response", func(m *Model) { m.pushView(&responseView{thread: "th_gh"}) }, "th_gh"},
		{"response, side by side", func(m *Model) { m.width = 140; m.pushView(&responseView{thread: "th_gh", sec: secFix}) }, "th_gh"},
		{"comments", func(m *Model) { m.pushView(m.newTabs(tabComments)) }, "th_gh"},
		{"agent", func(m *Model) { tabs := m.newTabs(tabAgent); tabs.agent.sel = "th_gh"; m.pushView(tabs) }, "th_gh"},
		{"agent, the whole talk", func(m *Model) { tabs := m.newTabs(tabAgent); tabs.agent.sel = agentWholeID; m.pushView(tabs) }, ""},
		{"preview", func(m *Model) { m.pview.path, m.pview.thread = "a.md", "th_gh"; m.pushView(m.pview) }, "th_gh"},
		{"artifacts", func(m *Model) { m.pushView(&artifactsView{}) }, ""},
		{"artifact", func(m *Model) { m.pushView(&artifactView{number: 1}) }, ""},
		{"openspec", func(m *Model) { m.pushView(m.newTabs(tabSpec)) }, ""},
		{"files", func(m *Model) { m.pushView(&filesView{}) }, ""},
	} {
		m, _ := theirsDiff(i18n.Ja, 100, false, gh)
		m.conv = convState{key: "k", change: m.changeID}
		tc.open(m)
		under := m.top()
		v := askWindow(t, m)
		if v.spot.thread != tc.thread || (v.kind == askQuestion) != (tc.thread != "") {
			t.Errorf("%s: on %q, kind %q, want %q", tc.name, v.spot.thread, v.kind, tc.thread)
		}
		keyCmd(m, "esc")
		if m.top() != under {
			t.Errorf("%s: esc went to %T", tc.name, m.top())
		}
	}
	m, _ := theirsDiff(i18n.Ja, 100, true, body)
	b := &bodyView{rowList: rowList{anchor: -1}}
	m.pushView(b)
	b.build(m)
	b.cursor = slices.IndexFunc(b.rows, func(r row) bool { return r.kind == rowThread })
	if b.cursor < 0 {
		t.Fatal("no thread on the title and body's screen")
	}
	if v := askWindow(t, m); v.spot.thread != "th_body" {
		t.Errorf("title and body: on %q", v.spot.thread)
	}
}

// Another kind picked keeps the text, and asks about the thread it was opened on alone.
func TestAtKeepsTheTextOverKinds(t *testing.T) {
	t.Parallel()
	m, w, _ := askModel(t, false)
	m.pushView(&responseView{thread: "th_wait"})
	v := askWindow(t, m)
	v.ta.SetValue("設定にする?")
	keyCmd(m, "tab")
	for _, k := range []string{"f", "a", "i", "r"} {
		keyCmd(m, k)
		if v.ta.Value() != "設定にする?" {
			t.Fatalf("%s: the text is %q", k, v.ta.Value())
		}
	}
	if s := screenOf(m); !strings.Contains(s, "[✓] a.go:4") || !strings.Contains(s, "[ ] a.go:3") || strings.Contains(s, "対象  ") {
		t.Errorf("the threads:\n%s", s)
	}
	askRun(m, keyCmd(m, "ctrl+s"))
	if len(w.asked) != 1 || w.asked[0].Note != "設定にする?" || !slices.Equal(w.asked[0].Threads, []string{"th_wait"}) || w.asked[0].Kind != "reply" {
		t.Errorf("asked %+v", w.asked)
	}
}

// The questions before a word on a thread are i's, once, after ctrl+s: no is not said and
// keeps the text.
func TestAtConfirmsAsI(t *testing.T) {
	t.Parallel()
	unread := hintGHThread("th_un", false, false)
	unread.Reached = false
	held := hintGHThread("th_held", false, false)
	held.Reached, held.GitHub.Hold = false, string(review.HoldHold)
	drafts := talkThread("th_dr", string(review.TalkOpen), fakeComment("cm_1", me, "下書き"))
	for _, tc := range []struct {
		th   readmodel.Thread
		want string
	}{
		{unread, tConvAskThread.In(i18n.Ja)},
		{held, tConvAskThreadHold.In(i18n.Ja)},
		{drafts, tConvGiveFirst.N(i18n.Ja, 1, 1)},
	} {
		m, rec := talkModel(tc.th)
		m.pushView(&threadView{thread: tc.th.ID})
		keyCmd(m, "i")
		if m.confirm == nil || m.confirm.text != tc.want {
			t.Fatalf("%s: i asks %+v", tc.th.ID, m.confirm)
		}
		keyCmd(m, "n")
		v := askWindow(t, m)
		if m.confirm != nil {
			t.Fatalf("%s: asked before it was written", tc.th.ID)
		}
		askSay(m, v, "なぜ?")
		if m.confirm == nil || m.confirm.text != tc.want || len(rec.says) != 0 {
			t.Fatalf("%s: @ asks %+v, said %+v", tc.th.ID, m.confirm, rec.says)
		}
		keyCmd(m, "n")
		if !windowOpen(m) || v.ta.Value() != "なぜ?" || len(rec.says) != 0 {
			t.Fatalf("%s: no: top %T, text %q, said %+v", tc.th.ID, m.top(), v.ta.Value(), rec.says)
		}
		keyCmd(m, "ctrl+s")
		for _, msg := range msgsOf(keyCmd(m, "y")) {
			m.update(msg)
		}
		if len(rec.says) != 1 || rec.says[0].Thread != tc.th.ID || !rec.says[0].Show || rec.says[0].Body != "なぜ?" || windowOpen(m) {
			t.Errorf("%s: yes: said %+v, top %T", tc.th.ID, rec.says, m.top())
		}
	}
}

// Where i refuses, the question is there and cannot be picked, with i's reason.
func TestAtRefusesAsI(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		mod  func(m *Model)
		want i18n.Text
	}{
		"another head":            {func(m *Model) { m.diff.HeadOID = fakeBaseOID }, tPrevWait},
		"a name not shown as is":  {func(m *Model) { m.diff.Files[0].PathAltered = true }, tDiffNoCommentName},
		"not open (not closed)":   {func(m *Model) { m.ov.State = "published" }, tInputNotOpen},
		"a range off the diff's":  {func(m *Model) { m.dview.anchor = m.dview.cursor }, i18n.Text{}},
		"a line, nothing refused": {func(*Model) {}, i18n.Text{}},
	} {
		m, rec := theirsDiff(i18n.Ja, 120, false)
		onLine(t, m, "three")
		tc.mod(m)
		why := tc.want.In(m.lang)
		v := askWindow(t, m)
		if v.spot.refuse != why || (v.kind == askQuestion) != (why == "") {
			t.Errorf("%s: refused %q, kind %q", name, v.spot.refuse, v.kind)
			continue
		}
		if why == "" {
			continue
		}
		if s := screenOf(m); !strings.Contains(s, "i 質問する") || !strings.Contains(s, why) {
			t.Errorf("%s:\n%s", name, s)
		}
		keyCmd(m, "i")
		if v.kind == askQuestion || m.status != why {
			t.Errorf("%s: i picked %q, status %q", name, v.kind, m.status)
		}
		if len(rec.says)+len(rec.started) != 0 {
			t.Errorf("%s: wrote", name)
		}
	}
}

// The thread gone, or the line of another head by now, nothing is said and the text stays.
func TestAtKeepsTheTextWhenItsPlaceIsGone(t *testing.T) {
	t.Parallel()
	gone := func(m *Model) { ov := *m.ov; ov.Threads = nil; m.ov = &ov }
	moved := func(m *Model) { ov := *m.ov; ov.HeadOID = fakeBaseOID; m.ov = &ov }
	reached := hintGHThread("th_gh", false, false)
	unread := reached
	unread.Reached = false
	for _, tc := range []struct {
		name   string
		mine   bool
		thread *readmodel.Thread
		change func(m *Model)
		late   bool // it goes while the y/N is on show
		want   i18n.Text
	}{
		{"the thread", false, &reached, gone, false, tAskThreadGone},
		{"the thread, at the y/N", false, &unread, gone, true, tAskThreadGone},
		{"another's line", false, nil, moved, false, tAskLineMoved},
		{"one's own line", true, nil, moved, false, tAskLineMoved},
	} {
		var ths []readmodel.Thread
		if tc.thread != nil {
			ths = append(ths, *tc.thread)
		}
		m, rec := theirsDiff(i18n.Ja, 100, tc.mine, ths...)
		if tc.thread != nil {
			m.pushView(&threadView{thread: tc.thread.ID})
		} else {
			onLine(t, m, "three")
		}
		v := askWindow(t, m)
		if tc.late {
			askSay(m, v, "なぜ?")
			tc.change(m)
			for _, msg := range msgsOf(keyCmd(m, "y")) {
				m.update(msg)
			}
		} else {
			tc.change(m)
			askSay(m, v, "なぜ?")
		}
		if len(rec.says)+len(rec.started) != 0 || !windowOpen(m) || v.ta.Value() != "なぜ?" || m.status != tc.want.In(m.lang) {
			t.Errorf("%s: says %+v, started %+v, top %T, text %q, status %q", tc.name, rec.says, rec.started, m.top(), v.ta.Value(), m.status)
		}
		screenOf(m) // (its place gone, it is drawn)
	}
}

// Refused by the use case, the window stays with its text and asks again; empty is not said.
func TestAtRefusedByTheUseCase(t *testing.T) {
	t.Parallel()
	m, rec := talkModel(hintThread("th_l", 0))
	m.pushView(&threadView{thread: "th_l"})
	v := askWindow(t, m)
	askSay(m, v, "  \n")
	if len(rec.says) != 0 || !m.isErr || !windowOpen(m) {
		t.Fatalf("empty: says %+v, status %q", rec.says, m.status)
	}
	rec.sayErr = errors.New("no")
	askSay(m, v, "なぜ?")
	if !windowOpen(m) || v.busy || v.ta.Value() != "なぜ?" || !m.isErr {
		t.Fatalf("refused: top %T, busy %v, status %q", m.top(), v.busy, m.status)
	}
	rec.sayErr = nil
	askSay(m, v, "なぜ?")
	if len(rec.says) != 1 || windowOpen(m) {
		t.Errorf("again: says %+v, top %T", rec.says, m.top())
	}
}

// From @ to the agent's reading, on the real store: on a line of another person's pull
// request, then on the thread it made; GitHub gets nothing.
func TestAtThroughStore(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newPubFixture(t)
	id := theirsEmpty(t, f)
	r := start(t, f.syncOptions())
	r.waitFor("Fix parser")
	r.key("j")
	r.key("enter")
	r.waitFor("PR #2  作った人 octocat")
	r.key("d")
	r.waitFor("three")
	r.key("/")
	r.typeText("three")
	r.key("enter")
	r.waitFor("@ 質問だけ")
	r.key("esc")
	r.waitFor("c 送る下書き")
	r.key("@")
	r.waitFor("対象  a.go:3 の行")
	r.typeText("why")
	r.key("ctrl+s")
	r.waitFor("会話に置きました")
	// The cursor is on the heading of the thread made: @ asks on it.
	r.waitFor("r 書く")
	r.key("@")
	r.waitFor("対象  a.go:3 のスレッド")
	r.typeText("more")
	r.key("ctrl+s")
	r.waitUntil("the second word", 10*time.Second, func(string) bool {
		ms, err := f.tui.Query.Messages(ctx, actor.UserTUI, id, "")
		return err == nil && len(ms.Messages) == 2
	})
	ms, err := f.tui.Query.Messages(ctx, agent, id, "")
	if err != nil || len(ms.Messages) != 2 || ms.Messages[0].Thread == "" || ms.Messages[0].Thread != ms.Messages[1].Thread ||
		ms.Messages[0].Body != "why" || ms.Messages[1].Body != "more" || ms.Messages[0].Author != "user:tui" {
		t.Fatalf("the agent reads %+v, %v", ms, err)
	}
	if ds, err := f.tui.Query.Drafts(ctx, actor.UserTUI, id); err != nil || len(ds.Drafts) != 0 {
		t.Errorf("drafts = %+v, %v", ds, err)
	}
	if ws := f.pulls.Writes(); len(ws) != 0 {
		t.Errorf("GitHub got %+v", ws)
	}
}
