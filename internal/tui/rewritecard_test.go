package tui

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// The rewrites of the title and body an agent proposes (#253, openspec/changes/archive/2026-12-23-body-threads
// design-screens.md 1・2・6・7 章), on the design's own example.

const bodyShorter = "## 背景\n\n期限のないタスクが一覧の先頭に来るのを直します。\n\n" +
	"## 確かめ方\n\ngo test ./... を回し、期限のないタスクを 2 つ足して一覧を開きます。"

// rewriteRec records what is accepted; err is what every write answers.
type rewriteRec struct {
	talkRec
	calls []string
	seen  []review.RewriteSeen
	err   error
}

func (r *rewriteRec) AcceptRewrite(_ context.Context, by actor.Actor, lane review.Lane, th string, seen review.RewriteSeen) (review.ThreadPlan, error) {
	r.calls, r.seen = append(r.calls, fmt.Sprintf("accept %s %s %s", by, lane, th)), append(r.seen, seen)
	return review.ThreadPlan{}, r.err
}

func (r *rewriteRec) EditRewrite(_ context.Context, by actor.Actor, lane review.Lane, th string, seen review.RewriteSeen, title, body string) (review.ThreadPlan, error) {
	r.calls, r.seen = append(r.calls, fmt.Sprintf("edit %s %s %s|%s|%s", by, lane, th, title, body)), append(r.seen, seen)
	return review.ThreadPlan{}, r.err
}

func (r *rewriteRec) DiscardPlan(_ context.Context, by actor.Actor, th string, v int) error {
	r.calls = append(r.calls, fmt.Sprintf("discard %s %s v%d", by, th, v))
	return r.err
}

// act presses keys and runs what each starts.
func act(m *Model, keys ...string) {
	for _, k := range keys {
		for _, msg := range msgsOf(keyCmd(m, k)) {
			m.Update(msg)
		}
	}
}

// withRewrite is th with an agent's rewrite of the texts of now (nil: that one stays).
func withRewrite(m *Model, th readmodel.Thread, version int, note string, title, body *string) readmodel.Thread {
	rw := readmodel.PlanRewriteOf(review.Rewrite{Title: title, Body: body, Base: m.ov.TextBase})
	th.Plan = &readmodel.Plan{Body: termsafe.TextOf(note), WrittenBy: "agent:mcp:claude", AuthorKind: "agent", State: "waiting",
		Version: version, Rewrite: rw, At: canvasNow.Add(-time.Minute)}
	th.Talk.State = string(review.TalkPlanWaiting)
	th.Stage = string(review.TalkPlanWaiting)
	return th
}

// rewriteModel is the title and body's screen on a thread with a rewrite of the body to body
// (and the title to title, when it is not nil).
func rewriteModel(t *testing.T, w, h int, from string, title, body *string) (*Model, *rewriteRec) {
	t.Helper()
	m, _ := bodyModel(t, w, h, from)
	rec := &rewriteRec{}
	m.opt.Review, m.opt.Lane = rec, "work"
	m.ov.Threads = []readmodel.Thread{withRewrite(m, aboutThread("th_K7W2QX", review.PartBody, 3, 5, "長すぎる。1 行にして。"), 2,
		"背景を 1 行にまとめました。ほかの段は変えていません。", title, body)}
	m.ovGen++
	press(m, "c")
	return m, rec
}

// The frame of a rewrite: what it tells, the lines it changes with two around them, the
// others counted; a accepts just what is drawn, and folds the thread.
func TestRewriteDrawnAndAccepted(t *testing.T) {
	t.Parallel()
	for _, w := range []int{120, 80} {
		m, rec := rewriteModel(t, w, 44, bodyExample, nil, strPtr(bodyShorter))
		out := screenOf(m)
		t.Logf("\n%s", out)
		wantLines(t, out, "◆ 案が受け入れ待ち", "┏━ ◆ 書き換え案 v2 ・ ◆ agent:mcp:claude ・ 受け入れ待ち ━", "背景を 1 行にまとめました。",
			"── 題 変えない ・ 本文 +1 −3 行 ──", "┃   ## 背景", "┃ − 今の一覧は期限の順に", "┃ − これは IsZero", "┃ − 利用者からも",
			"┃ + 期限のないタスクが一覧の先頭に来るのを直します。", "┃   ## 確かめ方", "┃   … 変わらない 2 行",
			"\n a 受け入れる  e 直す  x 案を捨てる  r 書く  X 解決  ? すべて")
		act(m, "a")
		if len(rec.calls) != 1 || rec.calls[0] != "accept user:tui work th_K7W2QX" {
			t.Fatalf("w %d: a wrote %q (%q)", w, rec.calls, m.status)
		}
		s := rec.seen[0]
		if s.Version != 2 || s.Note != m.ov.Threads[0].Plan.Body.String() || s.Rewrite.Title != nil || *s.Rewrite.Body != bodyShorter || s.Rewrite.Base != m.ov.TextBase {
			t.Errorf("seen %+v", s)
		}
		if m.dview.threadOpen(m, m.ov.Threads[0]) || m.status != "受け入れました。本文を書き換えました (続きは r)" {
			t.Errorf("w %d: open %v, %q", w, m.dview.threadOpen(m, m.ov.Threads[0]), m.status)
		}
		// As the store has it then.
		th := resolvedThread(m.ov.Threads[0])
		at := canvasNow
		p := *th.Plan
		p.State, p.AcceptedAt = "accepted", &at
		th.Plan, th.About.StartLine, th.About.Line, th.About.Changed = &p, 3, 3, true
		m.ov.Threads = []readmodel.Thread{th}
		setTexts(m, "期限のないタスクを最後に並べる", bodyShorter)
		out = screenOf(m)
		t.Logf("\n%s", out)
		wantLines(t, out, "  3   期限のないタスクが一覧の先頭に来るのを直します。", "▸ th_K7W2QX ・ 書き換わった行", "未解決 0")
		press(m, "z")
		out = screenOf(m)
		wantLines(t, out, "◆ 書き換え案 v2 ・ ✓ 受け入れた", "── 題 変えない ・ 本文 書き換えた ──", " r 書く  X 開き直す")
		if strings.Contains(out, "x 案を捨てる") || strings.Contains(out, "見張っていません") {
			t.Errorf("an accepted rewrite:\n%s", out)
		}
		act(m, "x", "a", "e")
		if len(rec.calls) != 1 || m.input != nil {
			t.Errorf("on an accepted one: %q", rec.calls)
		}
		act(m, "x")
		if m.status != tRewriteIsIn.In(m.lang) || m.confirm != nil {
			t.Errorf("x on an accepted one: %q", m.status)
		}
	}
}

// The title and the body both, in what is drawn and what a says; after the pull request
// nothing is said to be sent.
func TestRewriteOfTheTitle(t *testing.T) {
	t.Parallel()
	m, rec := rewriteModel(t, 100, 44, bodyExample, strPtr("期限なしを最後に"), nil)
	out := screenOf(m)
	wantLines(t, out, "── 題 変える ・ 本文 変えない ──", "┃ 題 − 期限のないタスクを最後に並べる", "┃ 題 + 期限なしを最後に")
	act(m, "a")
	if len(rec.calls) != 1 || rec.seen[0].Rewrite.Body != nil || m.status != tRewriteOKTitle.In(m.lang) {
		t.Errorf("%q, %q", rec.calls, m.status)
	}
	m, _ = rewriteModel(t, 100, 44, bodyExample, strPtr("期限なしを最後に"), strPtr(bodyShorter))
	m.ov.State, m.ov.PRNumber = "published", 13
	act(m, "a")
	if m.status != "受け入れました。まだ送っていません (E で確かめて承認)" {
		t.Errorf("after the pull request: %q", m.status)
	}
}

// A rewrite made on other texts: told, with no lines of it, a and e refused; x still throws
// it away. The store's mark and the texts on the screen each tell it.
func TestRewriteStale(t *testing.T) {
	t.Parallel()
	for name, move := range map[string]func(*Model){
		"marked": func(m *Model) { m.ov.Threads[0].Plan.Rewrite.Stale = true },
		"shown": func(m *Model) {
			setTexts(m, "期限のないタスクを最後に並べる", bodyExample+"\n足した行")
		},
		"whether": func(m *Model) { setTexts(m, "別の題", bodyExample) },
	} {
		w := 80
		if name == "marked" {
			w = 120
		}
		m, rec := rewriteModel(t, w, 44, bodyExample, nil, strPtr(bodyShorter))
		move(m)
		m.ovGen++
		out := screenOf(m)
		t.Logf("%s\n%s", name, out)
		wantLines(t, out, "◆ 書き換え案 v2 ・ ◆ agent:mcp:claude ・ もとの本文が変わりました", "⚠ この案は受け入れられません。",
			"\n x 案を捨てる  r 書く  X 解決  z 畳む・開く  ? すべて")
		if strings.Contains(out, "先頭に来るのを直します") {
			t.Errorf("%s: its lines are drawn:\n%s", name, out)
		}
		act(m, "a", "a", "e")
		if len(rec.calls) != 0 || m.input != nil || m.status != tRewriteCannot.In(m.lang) {
			t.Errorf("%s: a wrote %q, %q", name, rec.calls, m.status)
		}
		act(m, "x")
		if len(rec.calls) != 1 || rec.calls[0] != "discard user:tui th_K7W2QX v2" {
			t.Errorf("%s: x wrote %q", name, rec.calls)
		}
	}
}

// Longer than its frame or than the screen: the first a only opens it, whole; put again by
// the agent meanwhile, the new one is to be read too.
func TestRewriteReadFirst(t *testing.T) {
	t.Parallel()
	from := strings.TrimSuffix(strings.Repeat("前の行\n", 30), "\n")
	to := strings.TrimSuffix(strings.Repeat("次の行\n", 30), "\n")
	m, rec := rewriteModel(t, 100, 100, from, nil, &to)
	if out := screenOf(m); !strings.Contains(out, "… 続き") || !strings.Contains(out, "本文 +30 −30 行") {
		t.Fatalf("not cut:\n%s", out)
	}
	act(m, "a")
	if len(rec.calls) != 0 || m.status != tPropOpened.In(m.lang) {
		t.Fatalf("the first a wrote %q, %q", rec.calls, m.status)
	}
	if out := screenOf(m); strings.Count(out, "┃ + 次の行") != 30 || strings.Count(out, "┃ − 前の行") != 30 {
		t.Errorf("not whole:\n%s", out)
	}
	to += "!"
	m.ov.Threads[0] = withRewrite(m, m.ov.Threads[0], 3, "直した", nil, &to)
	m.ovGen++
	act(m, "a")
	if len(rec.calls) != 0 {
		t.Fatalf("another version accepted unread: %q", rec.calls)
	}
	act(m, "a")
	if len(rec.calls) != 1 || rec.seen[0].Version != 3 || *rec.seen[0].Rewrite.Body != to {
		t.Errorf("the second a: %q", rec.calls)
	}

	// Short, but under the screen.
	m, rec = rewriteModel(t, 80, 14, bodyExample, nil, strPtr(bodyShorter))
	act(m, "a")
	if len(rec.calls) != 0 {
		t.Errorf("accepted with a part off the screen:\n%s", screenOf(m))
	}
	// The same version with another text under it is another to read.
	a := withRewrite(m, m.ov.Threads[0], 3, "x", nil, strPtr("a"))
	b := withRewrite(m, m.ov.Threads[0], 3, "x", nil, strPtr("b"))
	if propKey(planProposal(a)) == propKey(planProposal(b)) {
		t.Error("two texts, one key")
	}
}

// Unfolded while it was made on other texts, it was drawn without its lines: once the texts
// are back, a first opens it whole.
func TestRewriteStaleUnfoldedIsNotRead(t *testing.T) {
	t.Parallel()
	from := strings.TrimSuffix(strings.Repeat("前の行\n", 40), "\n")
	to := strings.TrimSuffix(strings.Repeat("次の行\n", 40), "\n")
	m, rec := rewriteModel(t, 100, 30, from, nil, &to)
	title := m.ov.TextTitle.String()
	press(m, "z") // folded
	setTexts(m, title, from+"\n足した行")
	m.ovGen++
	act(m, "a") // unfolds it
	if !m.dview.threadOpen(m, m.ov.Threads[0]) || len(rec.calls) != 0 {
		t.Fatalf("a on it folded: open %v, wrote %q", m.dview.threadOpen(m, m.ov.Threads[0]), rec.calls)
	}
	setTexts(m, title, from)
	m.ovGen++
	screenOf(m)
	act(m, "a")
	if len(rec.calls) != 0 || m.status != tPropOpened.In(m.lang) {
		t.Fatalf("accepted unread: %q, %q\n%s", rec.calls, m.status, screenOf(m))
	}
	act(m, "a")
	if len(rec.calls) != 1 {
		t.Errorf("the second a: %q, %q", rec.calls, m.status)
	}
}

// e edits the title and the body it puts, whole; refused, what was written stays.
func TestRewriteEdited(t *testing.T) {
	t.Parallel()
	m, rec := rewriteModel(t, 100, 44, bodyExample, nil, strPtr(bodyShorter))
	press(m, "e")
	if m.input == nil || !m.input.describes() || m.input.body() != "期限のないタスクを最後に並べる\n\n"+bodyShorter {
		t.Fatalf("the input is %+v", m.input)
	}
	wantLines(t, screenOf(m), "保存して受け入れる")
	// (each within its limit, together more than a comment may have)
	title, long := strings.Repeat("題", review.MaxTitleRunes), strings.Repeat("長", review.MaxDescriptionBytes/3)
	rec.err = review.ErrBodyMoved
	saveInput(t, m, title+"\n\n"+long)
	if len(rec.calls) != 1 || rec.calls[0] != "edit user:tui work th_K7W2QX|"+title+"|"+long || rec.seen[0].Version != 2 {
		t.Fatalf("e wrote %.200q (%q)", rec.calls, m.status)
	}
	if m.input == nil || m.input.body() != title+"\n\n"+long || !m.isErr {
		t.Fatalf("refused: %v", m.input)
	}
	rec.err = nil
	saveInput(t, m, "短い題\n\n本文")
	if m.input != nil || len(rec.calls) != 2 || m.status != tRewriteOKBoth.In(m.lang) {
		t.Errorf("saved: %q, %q", rec.calls[1:], m.status)
	}
	press(m, "z", "e") // (its thread was folded)
	saveInput(t, m, "\n\n本文")
	if len(rec.calls) != 2 || m.input == nil {
		t.Errorf("an empty title: %q", rec.calls)
	}
}

// What GitHub would not show of the body it puts is counted on the frame's head.
func TestRewriteHiddenParts(t *testing.T) {
	t.Parallel()
	m, _ := rewriteModel(t, 100, 44, bodyExample, nil, strPtr(bodyShorter+"\n<!-- 見えない -->"))
	wantLines(t, screenOf(m), "⚠ GitHub では見えない部分・外の画像を含む (HTML のコメント 1)", "┃ + <!-- 見えない -->")
}

// Every width, both languages and the ASCII glyphs: nothing is wider than the screen and no
// changed cell is dropped.
func TestRewriteFits(t *testing.T) {
	rewriteFits(t)
	useASCIIGlyphs(true)
	defer useASCIIGlyphs(false)
	rewriteFits(t)
}

func rewriteFits(t *testing.T) {
	t.Helper()
	long := strings.Repeat("0123456789", 20)
	for _, w := range []int{120, 80, 50, 24} {
		for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
			m, _ := rewriteModel(t, w, 200, "a\tb\n"+bodyExample, strPtr("t"+long), strPtr(long+"\n\n\tend"))
			m.lang = l
			press(m, "z", "z", "a") // (whole)
			b := theBody(t, m)
			digits := 0
			for i := range b.rows {
				s := b.draw(m, i, false, false, false, w)
				if cellWidth(s) > w {
					t.Fatalf("%d cells of %d: %q", cellWidth(s), w, s)
				}
				if b.rows[i].block == "plan" {
					digits += strings.Count(s, "7")
				}
			}
			if digits < 40 {
				t.Errorf("w %d %s: %d of 40 cells drawn:\n%s", w, l, digits, screenOf(m))
			}
		}
	}
}

// On the dashboard a rewrite's row and the preview have its note alone, or no room to
// scroll: a accepts none however often it is pressed there, it opens the agent tab.
func TestRewriteFromTheDashboard(t *testing.T) {
	t.Parallel()
	const note = "一行" // (whole on its row)
	put := func(ch *fakeChange) {
		rw := readmodel.PlanRewriteOf(review.Rewrite{Title: strPtr("別の題"),
			Base: review.TextsDigest(review.BodyTexts{Title: ch.ov.Title.String(), Body: ch.ov.Body.String()})})
		th := aboutThread("th_body", review.PartTitle, 0, 0, "短く")
		th.Stage = string(review.TalkPlanWaiting)
		th.Plan = &readmodel.Plan{Body: note, WrittenBy: "agent:mcp:claude", AuthorKind: "agent", State: "waiting", Version: 1, Rewrite: rw}
		ch.ov.Threads = append(ch.ov.Threads, th)
		ch.drafts = []readmodel.DraftItem{{Thread: "th_body", Kind: kindPlan, Body: note, WrittenBy: "agent:mcp:claude", AuthorKind: "agent",
			Proposal: "waiting", Request: resReqA, Version: 1, Rewrite: rw}}
	}
	hv, wr := hereResults(t, 160, 44, "user", put)
	c := hv.c
	if s := crossScreen(c); !strings.Contains(s, "書き換え案") || strings.Contains(s, "対応案") {
		t.Errorf("its row:\n%s", s)
	}
	for range 10 {
		if rows := c.dashRows(); rows[c.dash.cursor(rows)].Kind == readmodel.DashResult {
			break
		}
		press2(c, "j")
	}
	crossScreen(c)
	press2(c, "a") // (accepted, it would call the nil AcceptRewrite: a panic)
	if got := wr.got(); got != "" || c.inner == nil {
		t.Errorf("a on its row wrote %q, opened %v (%q)", got, c.inner != nil, c.status)
	} else if s := crossScreen(c); !strings.Contains(s, "◆ 書き換え案 v1") || !strings.Contains(s, "+ 別の題") {
		t.Errorf("opened without it:\n%s", s)
	}
	// The preview of a change's row.
	c, w, _ := peekDash(t, 120, 40, put)
	c.dash.tab = tabAgent
	peekPress(c, "k", "j")
	if s := crossScreen(c); !strings.Contains(s, "書き換え案") {
		t.Fatalf("the preview has no rewrite:\n%s", s)
	}
	for range 2 {
		peekPress(c, "a")
		if got := w.got(); got != "" || !strings.Contains(c.status, tPropOpened.In(c.lang)) && c.want.tab != tabAgent {
			t.Errorf("a on the preview wrote %q (%q, tab %v)", got, c.status, c.want.tab)
		}
	}
}

// The agent tab draws the same frame and takes the same keys, and names it a rewrite; the
// thread's own screen has the whole text, and those of the versions before.
func TestRewriteOnTheOtherScreens(t *testing.T) {
	t.Parallel()
	m, rec := rewriteModel(t, 140, 50, bodyExample, nil, strPtr(bodyShorter))
	m.conv = convState{key: m.convKey(), change: m.changeID, msgs: []readmodel.Message{{ID: "msg_1", Thread: "th_K7W2QX", Kind: "discarded",
		ProposalKind: kindPlan, ProposalVersion: 1, Author: "agent:mcp:claude", AuthorKind: "agent", Body: "前の説明", CreatedAt: canvasNow}}}
	m.versions = map[string][]readmodel.ProposalVersion{"th_K7W2QX": {{Kind: kindPlan, Version: 1, Body: "前の説明", WrittenBy: "agent:mcp:claude",
		AuthorKind: "agent", Rewrite: readmodel.PlanRewriteOf(review.Rewrite{Body: strPtr("前の案の全文")})}}}
	m.stack = append(m.stack, &threadView{thread: "th_K7W2QX"})
	out := screenOf(m)
	wantLines(t, out, "── 案の本文 (全文) ──", "go test ./... を回し", "前の版 書き換え案 v1", "✗ 捨てた書き換え案 v1")
	if strings.Contains(out, "+ 期限のない") {
		t.Errorf("the thread's screen has the lines changed:\n%s", out)
	}
	m.verOpen = map[string]bool{"th_K7W2QX\x00v:plan:1": true}
	wantLines(t, screenOf(m), "前の案の全文")

	m.stack[len(m.stack)-1] = m.newTabs(tabAgent)
	m.conv.key, m.conv.change = m.convKey(), m.changeID
	m.conv.drafts = []readmodel.DraftItem{planProposal(m.ov.Threads[0])}
	out = screenOf(m)
	t.Logf("\n%s", out)
	wantLines(t, out, "書き換え案 v2", "── 題 変えない ・ 本文 +1 −3 行 ──", "a 受け入れる  e 直す  x 案を捨てる")
	act(m, "a")
	if len(rec.calls) != 1 || !strings.HasPrefix(rec.calls[0], "accept user:tui work") {
		t.Errorf("a on the agent tab: %q, %q", rec.calls, m.status)
	}
	// Read by the conversation, not by the overview yet: on no screen, so not accepted.
	m.conv.drafts[0].Thread = "th_other"
	m.ov.Threads = nil
	m.ovGen++
	m.conv.key = m.convKey()
	act(m, "a", "a", "e")
	if len(rec.calls) != 1 || m.input != nil || m.status != tConvNotShown.In(m.lang) {
		t.Errorf("not drawn: %q, %q", rec.calls, m.status)
	}
}
