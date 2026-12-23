package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// The title and body's screen (#253, openspec/changes/archive/2026-12-23-body-threads design-screens.md 1・2・7
// 章), on the design's own example.

const bodyExample = "## 背景\n\n今の一覧は期限の順に並びますが、期限のないタスクが先頭に来ます。\n" +
	"これは IsZero の時刻がいちばん古いものとして比べられるためで、\n利用者からも分かりにくいという声がありました。\n\n" +
	"## 確かめ方\n\ngo test ./... を回し、期限のないタスクを 2 つ足して一覧を開きます。"

// aboutThread is a thread of talk on part (the body's lines start..line) that the user began
// with body and an agent answered.
func aboutThread(id string, part review.BodyPart, start, line int, body string) readmodel.Thread {
	c := fakeComment("cm_"+id, me, body)
	c.Draft, c.At = false, canvasNow.Add(-6*60*1e9)
	th := fakeWholeThread(id, c)
	th.About = &readmodel.ThreadAbout{Part: string(part), StartLine: start, Line: line, Quote: "今の一覧は期限の順に並びますが、期限のないタスクが先頭に来ます。"}
	th.Talk = &readmodel.ThreadTalk{State: string(review.TalkOpen)}
	th.Role = string(review.RoleYou)
	return th
}

func resolvedThread(th readmodel.Thread) readmodel.Thread {
	th.State, th.Talk.State = "resolved", string(review.TalkResolved)
	return th
}

// bodyModel is the overview before the pull request, of a change whose body is body.
func bodyModel(t *testing.T, w, h int, body string, ths ...readmodel.Thread) (*Model, *talkRec) {
	t.Helper()
	m := canvasModel(t, w, h)
	rec := &talkRec{}
	m.opt.Review = rec
	setTexts(m, "期限のないタスクを最後に並べる", body)
	m.ov.Threads = ths
	m.ovGen++
	return m, rec
}

func setTexts(m *Model, title, body string) {
	m.ov.TextTitle, m.ov.TextBody = termsafe.TextOf(title), termsafe.TextOf(body)
	m.ov.TextBase = review.TextsDigest(review.BodyTexts{Title: title, Body: body})
	m.ovGen++
}

func theBody(t *testing.T, m *Model) *bodyView {
	t.Helper()
	b, ok := m.top().(*bodyView)
	if !ok {
		t.Fatalf("on %T, not the title and body", m.top())
	}
	b.build(m)
	return b
}

// onBody puts the cursor on line n of the body (0: the title).
func onBody(t *testing.T, m *Model, n int) {
	t.Helper()
	b := theBody(t, m)
	if b.cursor = b.find(rowID{kind: rowBody, new: n}); b.cursor < 0 {
		t.Fatalf("no line %d", n)
	}
}

func wantLines(t *testing.T, screen string, want ...string) {
	t.Helper()
	for _, s := range want {
		if !strings.Contains(screen, s) {
			t.Errorf("no %q in\n%s", s, screen)
		}
	}
}

func TestBodyScreenDrawn(t *testing.T) {
	t.Parallel()
	m, _ := bodyModel(t, 120, 40, bodyExample, aboutThread("th_K7W2QX", review.PartBody, 3, 5, "長すぎる。1 行にして。"))
	press(m, "c")
	out := screenOf(m)
	t.Logf("\n%s", out)
	wantLines(t, out, " 題    期限のないタスクを最後に並べる\n", " ── 本文 (原文) ───", "\n   1   ## 背景\n", "\n   5   利用者からも",
		"\n    ▌ ▾ th_K7W2QX ・ 本文 3〜5 行目", "\n     ╭─ ● あなた", "\n     │ 長すぎる。1 行にして。", "\n   7   ## 確かめ方\n",
		"題と本文 ─ feat/due-date → main ・ PR の前 ・ スレッド 未解決 1")

	narrow, _ := bodyModel(t, 80, 24, bodyExample, resolvedThread(aboutThread("th_K7W2QX", review.PartBody, 3, 3, "長すぎる。1 行にして。")))
	narrow.ov.Threads[0].About.Changed = true
	press(narrow, "c")
	onBody(t, narrow, 7)
	out = screenOf(narrow)
	t.Logf("\n%s", out)
	wantLines(t, out, "      ▸ th_K7W2QX ・ 書き換わった行", "\n ▌ 7   ## 確かめ方", "\n   9   go test", "\n       ", "未解決 0",
		" c この行に書く  V 範囲  } 次のスレッド  ? すべて")
	press(narrow, "{", "z")
	wantLines(t, screenOf(narrow), "\n      元の行: 今の一覧は期限の順に")
}

// Every width, both languages and the ASCII glyphs: no line is wider than the screen, the
// whole of a long line is there, and a body of 200 lines keeps its columns.
func TestBodyScreenFits(t *testing.T) {
	bodyFits(t)
	useASCIIGlyphs(true)
	defer useASCIIGlyphs(false)
	bodyFits(t)
}

func bodyFits(t *testing.T) {
	t.Helper()
	long := strings.Repeat("a long line\t", 30)
	many := strings.TrimSuffix(strings.Repeat("line\n", 200), "\n")
	two := []readmodel.Thread{aboutThread("th_1", review.PartBody, 1, 1, "一つ目"), aboutThread("th_2", review.PartBody, 1, 1, "二つ目"),
		aboutThread("th_3", review.PartTitle, 0, 0, "題に")}
	for _, body := range []string{"", long, many, bodyExample, "a\r\nb"} {
		for _, w := range []int{120, 80, 59, 50, 20} {
			for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
				m, _ := bodyModel(t, w, 30, body, two...)
				m.lang = l
				press(m, "c")
				b := theBody(t, m)
				for i := range b.rows {
					for _, cursor := range []bool{false, true} {
						if s := b.draw(m, i, cursor, cursor, cursor, w); cellWidth(s) > w || strings.Contains(s, "\n") {
							t.Fatalf("%d cells of %d: %q", cellWidth(s), w, ansi.Strip(s))
						}
					}
				}
				text := ""
				for _, r := range b.rows {
					if r.kind == rowBody && r.line.New > 0 {
						text += r.text
					}
				}
				if want := strings.NewReplacer("\r", "", "\n", "").Replace(body); body != long && text != want {
					t.Errorf("w %d: the body drawn is %q", w, text)
				} else if body == long && strings.Count(text, "a long line") < 28 && w > 50 {
					t.Errorf("w %d: a long line is cut: %q", w, text)
				}
			}
		}
	}
}

// An empty body says so and has no line to be on; the title still takes a thread. A thread
// of a body with no line left is under the title.
func TestBodyScreenEmpty(t *testing.T) {
	t.Parallel()
	th := aboutThread("th_1", review.PartBody, 0, 0, "消えた行")
	th.About.Changed = true
	m, rec := bodyModel(t, 80, 24, "", th)
	press(m, "c")
	wantLines(t, screenOf(m), "(本文はありません)", "書き換わった行")
	press(m, "G")
	if r, _ := theBody(t, m).at(); !r.inThread() {
		t.Fatalf("G is on %+v", r)
	}
	press(m, "g", "g", "c")
	saveInput(t, m, "題を短く")
	if len(rec.started) != 1 || rec.started[0].About != review.PartTitle || rec.started[0].Line != 0 {
		t.Fatalf("started %+v", rec.started)
	}
}

// c writes on the line, the range or the title, on the texts read; a range is of the body.
func TestBodyScreenWrites(t *testing.T) {
	t.Parallel()
	m, rec := bodyModel(t, 80, 30, bodyExample, aboutThread("th_1", review.PartBody, 3, 3, "ここ"))
	press(m, "c")
	base := m.ov.TextBase
	last := func(part review.BodyPart, start, line int) {
		t.Helper()
		in := rec.started[len(rec.started)-1]
		if in.About != part || in.StartLine != start || in.Line != line || in.Base != base || in.Change != m.ov.ID || in.Path != "" {
			t.Errorf("started %+v, want %s %d-%d", in, part, start, line)
		}
	}
	onBody(t, m, 4)
	press(m, "c")
	wantLines(t, screenOf(m), "本文の 4 行目に付けます")
	saveInput(t, m, "4 行目")
	last(review.PartBody, 4, 4)
	// Down over the thread under line 3, backwards too.
	onBody(t, m, 5)
	press(m, "V", "k", "k")
	wantLines(t, screenOf(m), " j/k 広げる  c 範囲に書く  esc やめる")
	press(m, "c")
	saveInput(t, m, "3 から 5")
	last(review.PartBody, 3, 5)
	// Not over the title.
	onBody(t, m, 1)
	press(m, "V", "k", "k", "c")
	saveInput(t, m, "1 だけ")
	last(review.PartBody, 1, 1)
	onBody(t, m, 0)
	press(m, "V")
	if b := theBody(t, m); b.anchor >= 0 || m.status != tBodyVOnLine.In(m.lang) {
		t.Errorf("V on the title: %d, %q", b.anchor, m.status)
	}
	press(m, "c")
	saveInput(t, m, "題")
	last(review.PartTitle, 0, 0)
}

// Another text while a range is picked drops it; one while the input is open leaves the
// base read, so that the save is refused, and the refused words stay in the input.
func TestBodyScreenTextsMove(t *testing.T) {
	t.Parallel()
	m, rec := bodyModel(t, 80, 30, bodyExample)
	press(m, "c")
	onBody(t, m, 3)
	press(m, "V", "j")
	setTexts(m, "題", "前に足した行\n"+bodyExample)
	if b := theBody(t, m); b.anchor >= 0 || m.status != tBodyRangeDropped.In(m.lang) {
		t.Errorf("the range stays: %d, %q", b.anchor, m.status)
	}
	old := m.ov.TextBase
	press(m, "c")
	setTexts(m, "題", "ほかの本文")
	m.input.ta.SetValue("書いた文")
	cmd := keyCmd(m, "ctrl+s")
	for _, msg := range msgsOf(cmd) {
		if d, ok := msg.(doneMsg); ok {
			d.err = review.ErrBodyMoved // (what app answers, body_threads_test.go)
			msg = d
		}
		m.Update(msg)
	}
	if len(rec.started) != 1 || rec.started[0].Base != old {
		t.Errorf("started %+v, want the base read", rec.started)
	}
	if m.input == nil || m.input.body() != "書いた文" || !m.isErr {
		t.Errorf("the input is %+v (error %v)", m.input, m.isErr)
	}
}

// The body rewritten while it is read: the cursor stays on its line, and is said to be on
// another text when that line itself was rewritten.
func TestBodyScreenCursorFollowsItsLine(t *testing.T) {
	t.Parallel()
	m, rec := bodyModel(t, 80, 30, bodyExample)
	press(m, "c")
	onBody(t, m, 7)
	setTexts(m, "期限のないタスクを最後に並べる", "前に足した行\n二行目\n"+bodyExample)
	b := theBody(t, m)
	if r, _ := b.at(); r.line.New != 9 || r.text != "## 確かめ方" || m.status == tBodyLineRewritten.In(m.lang) {
		t.Errorf("the cursor is on line %d %q, %q", r.line.New, r.text, m.status)
	}
	press(m, "c")
	saveInput(t, m, "ここ")
	if len(rec.started) != 1 || rec.started[0].Line != 9 || rec.started[0].Base != m.ov.TextBase {
		t.Errorf("started %+v", rec.started)
	}
	onBody(t, m, 9)
	setTexts(m, "期限のないタスクを最後に並べる", strings.Replace(m.ov.TextBody.String(), "## 確かめ方", "## 試し方", 1))
	if r, _ := theBody(t, m).at(); r.line.New != 9 || m.status != tBodyLineRewritten.In(m.lang) {
		t.Errorf("rewritten under the cursor: line %d, %q", r.line.New, m.status)
	}
	m.status = ""
	onBody(t, m, 0)
	setTexts(m, "別の題", m.ov.TextBody.String())
	if r, _ := theBody(t, m).at(); r.line.New != 0 || m.status != tBodyLineRewritten.In(m.lang) {
		t.Errorf("another title: line %d, %q", r.line.New, m.status)
	}
}

// The input on a line broken into rows opens under its last one.
func TestBodyScreenInputUnderTheWholeLine(t *testing.T) {
	t.Parallel()
	m, _ := bodyModel(t, 50, 40, bodyExample)
	press(m, "c")
	onBody(t, m, 3)
	press(m, "c")
	out := screenOf(m)
	if rest, in := strings.Index(out, "クが先頭に来ます。"), strings.Index(out, "本文の 3 行目に付けます"); rest < 0 || in < rest {
		t.Errorf("the input is in the middle of the line:\n%s", out)
	}
}

// The unread words of a thread about the body are said to be there.
func TestOverviewUnreadOnTheBody(t *testing.T) {
	t.Parallel()
	m, _ := bodyModel(t, 100, 40, bodyExample, aboutThread("th_1", review.PartBody, 3, 3, "ここ"))
	m.ov.Unread, m.ov.UnreadAt, m.ov.Threads[0].Unread = 1, readmodel.DashPlace{Kind: review.PlaceWhole}, 1
	if got := strings.Join(m.unreadStatus(100, canvasNow), "\n"); !strings.Contains(got, "本文 3 行目") {
		t.Errorf("unread: %q", got)
	}
	m.ov.Unread = 2 // (one of them on the whole change)
	if got := strings.Join(m.unreadStatus(100, canvasNow), "\n"); !strings.Contains(got, "変更全体") {
		t.Errorf("unread elsewhere too: %q", got)
	}
}

// The table of design-screens.md 2 章: what each key does on a line and on a thread.
func TestBodyScreenKeys(t *testing.T) {
	t.Parallel()
	open := func(onThread bool) *Model {
		m, _ := bodyModel(t, 100, 40, bodyExample, aboutThread("th_1", review.PartBody, 3, 3, "ここ"), aboutThread("th_2", review.PartBody, 5, 5, "次"))
		press(m, "c")
		if !onThread {
			onBody(t, m, 4)
		}
		return m
	}
	for _, k := range []string{"r", "i", "a", "e", "x", "X", "enter", "z"} {
		for _, line := range []int{0, 4} {
			m := open(false)
			onBody(t, m, line)
			press(m, k)
			if m.status != tThreadKeysOn.In(m.lang) || m.input != nil {
				t.Errorf("%s on line %d: %q", k, line, m.status)
			}
			theBody(t, m)
		}
	}
	for _, k := range []string{"c", "V"} {
		m := open(true)
		press(m, k)
		if m.status != tBodyOnLine.In(m.lang) || m.input != nil {
			t.Errorf("%s on a thread: %q", k, m.status)
		}
	}
	for _, k := range []string{"r", "i"} {
		m := open(true)
		press(m, k)
		if m.input == nil || m.input.say.Thread != "th_1" {
			t.Fatalf("%s on a thread: %+v", k, m.input)
		}
		out := screenOf(m)
		if at := strings.Index(out, "th_1 で agent と話す"); at < strings.Index(out, "ここ") || at > strings.Index(out, "   4   ") {
			t.Errorf("%s: the input is not under the thread:\n%s", k, out)
		}
	}
	m := open(true)
	press(m, "enter")
	if _, ok := m.top().(*threadView); !ok {
		t.Errorf("enter opens %T", m.top())
	}
	m = open(true)
	b := theBody(t, m)
	at := func() string { r, _ := b.at(); return r.thread }
	press(m, "}")
	if at() != "th_2" {
		t.Errorf("} is on %q", at())
	}
	press(m, "}")
	if at() != "th_2" || m.status != tDiffNoMoreThreads.In(m.lang) {
		t.Errorf("} past the last: %q, %q", at(), m.status)
	}
	press(m, "{", "z")
	if at() != "th_1" || m.dview.threadOpen(m, m.ov.Threads[0]) || !m.dview.threadOpen(m, m.ov.Threads[1]) {
		t.Errorf("z folds another than the first, on %q", at())
	}
	wantLines(t, screenOf(m), " z 開く")
	press(m, "Z")
	if m.dview.threadOpen(m, m.ov.Threads[1]) {
		t.Error("Z with one open does not fold all")
	}
	press(m, "Z")
	if !m.dview.threadOpen(m, m.ov.Threads[0]) || !m.dview.threadOpen(m, m.ov.Threads[1]) {
		t.Error("Z with none open does not open all")
	}
	raw := m.raw
	press(m, "m")
	if m.status != tBodyRawOnly.In(m.lang) || m.raw != raw {
		t.Errorf("m: %q, raw %v", m.status, m.raw)
	}
	press(m, "G")
	if r, _ := b.at(); r.line.New != 9 {
		t.Errorf("G is on %+v", r)
	}
	press(m, "g", "g")
	if r, _ := b.at(); r.kind != rowBody || r.line.New != 0 {
		t.Errorf("gg is on %+v", r)
	}
	// The body's heading is passed over.
	press(m, "j")
	if r, _ := b.at(); r.line.New != 1 {
		t.Errorf("j from the title is on %+v", r)
	}
	press(m, "ctrl+d", "ctrl+u")
	if r, _ := b.at(); r.line.New != 0 {
		t.Errorf("ctrl+d, ctrl+u end on %+v", r)
	}
	for _, k := range []string{"esc", "q"} {
		m := open(false)
		press(m, "V", "esc")
		if theBody(t, m).anchor >= 0 {
			t.Error("esc keeps the range")
		}
		press(m, k)
		if !onTop[*overviewView](m) {
			t.Errorf("%s goes to %T", k, m.top())
		}
	}
}

// a never accepts a proposal not shown whole on this screen: it is judged on its rows.
func TestBodyScreenReadsBeforeAccept(t *testing.T) {
	t.Parallel()
	th := aboutThread("th_1", review.PartBody, 3, 3, "直して")
	th.Plan = planOf("waiting", 1, strings.Repeat("一行\n\n", 40)+"おわり")
	th.Talk.State = string(review.TalkPlanWaiting)
	m, _ := bodyModel(t, 100, 30, bodyExample, th)
	press(m, "c")
	if keyCmd(m, "a") != nil || m.status != tPropOpened.In(m.lang) || m.inflight != 0 {
		t.Fatalf("the first a: %q, %d writes", m.status, m.inflight)
	}
	if keys := ansi.Strip(m.top().keys(m)); !strings.Contains(keys, "a 受け入れる") || !strings.Contains(keys, "x 案を捨てる") {
		t.Errorf("the keys of a proposal are not shown: %q", keys)
	}
	press(m, "z")
	if keyCmd(m, "a") != nil || m.status != tThreadUnfolded.In(m.lang) || m.inflight != 0 {
		t.Fatalf("a on a folded one: %q", m.status)
	}
}

// c on the overview: the title and body before the pull request, on the first thread not
// resolved, else on the title; the line to paste after it, or how to get there without one.
func TestOverviewC(t *testing.T) {
	t.Parallel()
	done := resolvedThread(aboutThread("th_done", review.PartBody, 1, 1, "済み"))
	m, _ := bodyModel(t, 120, 40, bodyExample, done, aboutThread("th_b", review.PartBody, 5, 5, "下"), aboutThread("th_a", review.PartBody, 3, 3, "上"))
	press(m, "c")
	if r, _ := theBody(t, m).at(); r.thread != "th_a" {
		t.Errorf("c is on %+v", r)
	}
	m, _ = bodyModel(t, 120, 40, bodyExample, done)
	press(m, "c")
	if r, _ := theBody(t, m).at(); r.kind != rowBody || r.line.New != 0 {
		t.Errorf("c with none unresolved is on %+v", r)
	}
	// H goes back, L comes again.
	press(m, "j", "H")
	if !onTop[*overviewView](m) {
		t.Fatalf("H goes to %T", m.top())
	}
	press(m, "L")
	if r, _ := theBody(t, m).at(); r.line.New != 1 {
		t.Errorf("L is on %+v", r)
	}

	m, _ = bodyModel(t, 120, 40, bodyExample)
	m.ov.State, m.ov.PRNumber = "published", 7
	press(m, "c")
	if m.status != tBodyFromE.In(m.lang) || !onTop[*overviewView](m) {
		t.Errorf("published with nothing to paste: %q on %T", m.status, m.top())
	}
	m.status, m.ov.GH = "", &readmodel.GHBoard{State: "MERGED"}
	press(m, "c")
	if m.status == tBodyFromE.In(m.lang) {
		t.Error("a merged pull request's title and body are said to be opened from E")
	}
	m.ov.GH = nil
	m.paste = map[string]string{m.ov.ID: "貼る 1 行"}
	if cmd := keyCmd(m, "c"); cmd == nil || m.status != tGhCopied.In(m.lang) {
		t.Errorf("published: %q", m.status)
	}
}

// The overview says c in the description's heading, and the threads on the title and body
// only while one is unresolved.
func TestOverviewBodyThreads(t *testing.T) {
	t.Parallel()
	for _, w := range []int{120, 80} {
		m, _ := bodyModel(t, w, 60, bodyExample, aboutThread("th_1", review.PartBody, 3, 3, "ここ"))
		out := screenOf(m)
		t.Logf("\n%s", out)
		wantLines(t, out, "説明 (下書き", " ・ c で書く ", "  スレッド 未解決 1 ", "本文 3 行目")
		m.ov.Threads[0] = resolvedThread(m.ov.Threads[0])
		if out := screenOf(m); strings.Contains(out, "スレッド 未解決") {
			t.Errorf("a resolved thread is counted:\n%s", out)
		}
	}
}

// Elsewhere (design-screens.md 6 章): their place in the lists, d to the title and body and
// esc back, none in the diff nor among the threads a fix is asked on.
func TestBodyThreadsElsewhere(t *testing.T) {
	t.Parallel()
	ths := []readmodel.Thread{aboutThread("th_1", review.PartBody, 3, 5, "ここ"), aboutThread("th_2", review.PartTitle, 0, 0, "題は"),
		aboutThread("th_3", review.PartBody, 1, 1, "これ")}
	ths[2].About.Changed = true
	for i := range ths {
		ths[i].Talk.Says, ths[i].Messages = 1, 1
	}
	for _, tab := range []string{"2", "5"} {
		m, _ := bodyModel(t, 120, 40, bodyExample, ths...)
		m.conv.drafts = nil // (the example's own threads are not there)
		press(m, tab)
		wantLines(t, screenOf(m), "本文 3〜5 行目", "題", "書き換わった行")
		under := m.top()
		press(m, "d")
		if r, _ := theBody(t, m).at(); r.kind != rowThread {
			t.Errorf("tab %s: d is on %+v", tab, r)
		}
		press(m, "esc")
		if m.top() != under {
			t.Errorf("tab %s: esc goes to %T", tab, m.top())
		}
	}
	m, _ := bodyModel(t, 120, 40, bodyExample, ths...)
	if got := m.askLocalThreads(); len(got) != 0 {
		t.Errorf("asked to fix %+v", got)
	}
	press(m, "3")
	if out := screenOf(m); strings.Contains(out, "コメントが 3") || strings.Contains(out, "th_1") {
		t.Errorf("the diff has them:\n%s", out)
	}
	if m.dview.rows[0].dim {
		t.Errorf("the diff counts them: %q", m.dview.rows[0].text)
	}
	if got := ansi.Strip(m.threadHeader(ths[0])); !strings.Contains(got, "本文 3〜5 行目") {
		t.Errorf("the thread's heading is %q", got)
	}
}
