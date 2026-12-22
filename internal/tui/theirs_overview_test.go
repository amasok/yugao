package tui

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// The overview of another person's pull request after its review was sent
// (openspec/changes/archive/2026-12-23-review-parity design.md 3.2〜3.4).

var theirsNow = time.Date(2026, 12, 23, 9, 0, 0, 0, time.UTC)

// viewerThread is a line thread of the viewer's on GitHub with the marks status.
func viewerThread(id, path string, line int, body string, status ...string) readmodel.Thread {
	return readmodel.Thread{ID: id, Origin: "github", State: "open", Status: status,
		Anchor: &readmodel.Anchor{Path: termsafe.PathText(path), Side: "RIGHT", StartLine: line, Line: line,
			Current: &readmodel.Position{Path: termsafe.PathText(path), StartLine: line, Line: line}},
		GitHub: &readmodel.ThreadGitHub{Subject: "line", Theirs: true, Held: true},
		Comments: []readmodel.Comment{{ID: "cm_" + id, Author: "github:you", AuthorKind: "github", Body: termsafe.TextOf(body),
			CreatedAt: theirsNow.Format(time.RFC3339), GitHub: &readmodel.CommentGitHub{AuthorType: "User", Mine: true}}}}
}

// theirsModel is the overview of pull request #42 of octocat's with the threads ths, its
// description desc.
func theirsModel(w, h int, desc string, ths ...readmodel.Thread) *Model {
	m := New(context.Background(), Options{Poll: -1, Review: noWrites{}, Sync: &app.Sync{}, Publish: &app.Publish{}, Now: func() time.Time { return theirsNow }})
	m.width, m.height, m.changeID = w, h, "chg_a"
	ov := readmodel.Overview{BoardItem: readmodel.BoardItem{ChangeSummary: readmodel.ChangeSummary{ID: "chg_a", Repo: "acme/tasknote",
		Head: "octocat:ignore-case", Base: "main", Title: "絞り込みで大文字と小文字を区別しない", State: "open", Turn: "user", Role: "theirs", PRNumber: 42}}}
	ov.PR = &readmodel.PRState{Number: 42, State: "OPEN", URL: "https://github.com/acme/tasknote/pull/42", ViewerLogin: "you",
		Title: "絞り込みで大文字と小文字を区別しない", Body: termsafe.TextOf(desc), External: true,
		Author: &readmodel.PRAuthor{Login: "octocat"}}
	ov.Threads = ths
	m.ov = &ov
	m.commits = []readmodel.Commit{{OID: "67e61e0aaaa", Subject: "main: take the word from the arguments", At: theirsNow.Add(-time.Hour)},
		{OID: "7564191aaaa", Subject: "filter: ignore case", At: theirsNow.Add(-2 * time.Hour)}}
	m.diff = &readmodel.Diff{Files: []readmodel.DiffFile{{Path: "filter.go", Status: "modified"}, {Path: "main.go", Status: "modified"}}}
	m.stack = []view{&listView{}, m.newTabs(tabOverview)}
	return m
}

func sentThreads() []readmodel.Thread {
	return []readmodel.Thread{
		viewerThread("th_A", "filter.go", 9, "題だけを小文字にしているので、何も出ません。", "waiting"),
		viewerThread("th_B", "main.go", 6, "引数がないと panic します。", "waiting"),
		viewerThread("th_C", "filter.go", 9, "é や ß の入った題でも同じ結果になりますか?", "waiting"),
	}
}

// The lists tell whose turn a thread is by its marks, the viewer's alone; the heading counts
// them, and the empty conversation is not listed.
func TestTheirsOverviewLists(t *testing.T) {
	t.Parallel()
	answered := viewerThread("th_D", "a.go", 3, "答えて", "unreplied", "new")
	others := viewerThread("th_E", "e.go", 5, "ほかの人の指摘", "others")
	others.Comments[0].Author, others.Comments[0].GitHub.Mine = "github:eve", false
	done := viewerThread("th_F", "f.go", 7, "済んだ", "resolved")
	done.State, done.GitHub.Resolved = "resolved", true
	held := viewerThread("th_G", "g.go", 8, "渡さないもの", "waiting")
	held.GitHub.Hold = "hold"
	empty := readmodel.Thread{ID: "th_conv", Origin: "github", State: "open", GitHub: &readmodel.ThreadGitHub{Subject: "conversation", Theirs: true}}
	m := theirsModel(120, 60, "説明", append(sentThreads(), answered, others, done, held, empty)...)
	s := comScreen(m)
	for _, w := range []string{"GitHub のスレッド (返事あり 1 / 相手の返事待ち 4 / 新 0 / 解決 1)", "ローカルのスレッド (未解決 0)"} {
		if !strings.Contains(s, w) {
			t.Errorf("no %q:\n%s", w, s)
		}
	}
	for part, want := range map[string]string{"a.go:3": "返事あり", "main.go:6": "相手の返事待ち", "f.go:7": "解決", "g.go:8": "渡さない ・ 相手の返事待ち"} {
		if r := lineWith(s, part); !strings.Contains(r, want) {
			t.Errorf("%s: %q has no %q", part, r, want)
		}
	}
	if r := lineWith(s, "e.go:5"); r == "" || strings.Contains(r, "返事") || strings.Contains(r, "渡") {
		t.Errorf("another reviewer's: %q", r)
	}
	if r := lineWith(s, "main.go:6"); strings.Contains(r, "渡さない") {
		t.Errorf("kept from the agent by itself: %q", r)
	}
	if strings.Contains(s, "会話") || len(m.selectable()) != 7 {
		t.Errorf("the empty conversation is listed (%d):\n%s", len(m.selectable()), s)
	}
	// With a draft on it, it is.
	empty.ReplyDraft = &readmodel.ReplyDraft{ID: "rd_1", Body: "全体に", State: "draft", AuthorKind: "user"}
	if m := theirsModel(120, 60, "説明", empty); len(m.selectable()) != 1 {
		t.Error("the conversation with a draft is not listed")
	}
	// Closed, the overview is as it was.
	m = theirsModel(120, 60, "説明", sentThreads()...)
	m.ov.State = "closed"
	if s := comScreen(m); strings.Contains(s, "GitHub のスレッド") || m.selectable() != nil {
		t.Errorf("closed:\n%s", s)
	}
}

// j reads a long description first: the keys of the lists work only on a row on the screen.
func TestTheirsOverviewSelection(t *testing.T) {
	t.Parallel()
	m := theirsModel(120, 24, strings.Repeat("説明の行\n\n", 60), sentThreads()...)
	o := m.oview
	m.render()
	if o.selOn {
		t.Fatal("selected off the screen")
	}
	press(m, "enter")
	press(m, "n") // (noWrites panics)
	if len(m.stack) != 2 {
		t.Fatal("enter opened a thread not on the screen")
	}
	n := 0
	for ; !o.selOn && n < 400; n++ {
		off := o.off
		press(m, "j")
		m.render()
		if !o.selOn && o.off != off+1 {
			t.Fatalf("j %d: off %d → %d", n, off, o.off)
		}
	}
	if !o.selOn || o.sel != 0 || !o.onScreen(0) {
		t.Fatalf("after %d j: on %v sel %d", n, o.selOn, o.sel)
	}
	press(m, "j")
	m.render()
	if o.sel != 1 || !o.selOn {
		t.Errorf("the next j: sel %d on %v", o.sel, o.selOn)
	}
	press(m, "enter")
	if th, ok := m.top().(*responseView); !ok || th.thread != "th_B" {
		t.Errorf("enter opened %T", m.top())
	}
	m.pop()
	// Scrolled away, enter does nothing; from the end, k takes the last row on the screen.
	press(m, "g", "g")
	m.render()
	press(m, "enter")
	if o.selOn || len(m.stack) != 2 {
		t.Errorf("scrolled away: on %v, %d screens", o.selOn, len(m.stack))
	}
	press(m, "G")
	m.render()
	press(m, "k")
	m.render()
	last := -1
	for i := range o.rowAt {
		if o.onScreen(i) {
			last = i
		}
	}
	if !o.selOn || o.sel != last {
		t.Errorf("k from the end: sel %d on %v, last %d", o.sel, o.selOn, last)
	}
}

// All of it on the screen, the first row is selected at once, as on one's own.
func TestTheirsOverviewSelectedAtFirst(t *testing.T) {
	t.Parallel()
	m := theirsModel(120, 60, "説明", sentThreads()...)
	m.render()
	if !m.oview.selOn || m.oview.sel != 0 {
		t.Fatalf("on %v sel %d", m.oview.selOn, m.oview.sel)
	}
	press(m, "enter")
	if th, ok := m.top().(*responseView); !ok || th.thread != "th_A" {
		t.Errorf("enter opened %T", m.top())
	}
}

// One's own overview keeps its headings and words.
func TestOwnOverviewListsUnchanged(t *testing.T) {
	t.Parallel()
	th := viewerThread("th_A", "a.go", 3, "x", "waiting")
	th.GitHub.Theirs, th.GitHub.Held, th.GitHub.Awaiting = false, false, true
	m := theirsModel(120, 60, "説明", th)
	m.ov.Role, m.ov.State = "mine", "published"
	s := comScreen(m)
	if !strings.Contains(s, "GitHub のスレッド (未対応 0 / 送る 0 / 対応済み 0 / 渡さない 0 / 新 0 / 解決 0)") || !strings.Contains(lineWith(s, "a.go:3"), "返事がまだ") {
		t.Errorf("own:\n%s", s)
	}
}

// A line comment sent and not read back is told as sent, with its text, not as resolved.
func TestSentLineShown(t *testing.T) {
	t.Parallel()
	th := readmodel.Thread{ID: "th_L", Origin: "local", State: "resolved", Sent: true, Status: []string{"resolved"},
		Anchor:     &readmodel.Anchor{Path: "b.go", Side: "RIGHT", StartLine: 1, Line: 1, Current: &readmodel.Position{Path: "b.go", StartLine: 1, Line: 1}},
		ReplyDraft: &readmodel.ReplyDraft{ID: "rd_1", Body: "名前が分かりにくい", State: "posted", AuthorKind: "user"}}
	m := theirsModel(120, 60, "説明", th)
	if r := lineWith(comScreen(m), "b.go:1"); !strings.Contains(r, "✓") || !strings.Contains(r, "名前が") || !strings.Contains(r, "送った") || strings.Contains(r, "解決") {
		t.Errorf("row = %q", r)
	}
	if got := stateWord(i18n.En, th); got != "sent" {
		t.Errorf("en = %q", got)
	}
	if n := commentCount(th); n != 1 || len(m.commentBlocks(th)) != n || tabCommentCount(th) != n {
		t.Errorf("blocks = %d", n)
	}
	m.openThread("th_L")
	if s := comScreen(m); !strings.Contains(s, "送った行のコメント") || !strings.Contains(s, "名前が分かりにくい") {
		t.Errorf("thread:\n%s", s)
	}
	// Read back it is in no list, but its screen still finds it.
	m.ov.Threads, m.ov.SentLines = nil, []readmodel.Thread{th}
	if m.findThread("th_L") == nil {
		t.Error("the thread open is not found any more")
	}
}

// The review's operation on narrow lines: broken only after a separator in its brackets, so
// that the mark stays with the word before it.
func TestReviewOpKeepsItsMark(t *testing.T) {
	t.Parallel()
	for _, lang := range []i18n.Lang{i18n.Ja, i18n.En} {
		for state, mark := range map[string]string{"done": "✓", "failed": strings.TrimSpace(tOutboxFailed.In(lang)), "held": strings.TrimSpace(tOutboxHeld.In(lang))} {
			for w := 40; w <= 200; w++ {
				m := theirsModel(w, 40, "")
				m.lang = lang
				m.ov.Outbox = []readmodel.PublishOp{{Kind: "submit_review", State: state, Approval: "review_pr",
					Event: "REQUEST_CHANGES", HasBody: true, Lines: 3}}
				m.ov.OutboxFingerprint = strings.Repeat("3f9a", 16)
				out := ansi.Strip(strings.Join(m.overviewLines(m.oview, w), "\n"))
				if strings.Contains(out, nbsp) {
					t.Errorf("%s %d: nbsp left", state, w)
				}
				// Each part is whole on a line, the last with the mark.
				for _, s := range []string{"(" + tSentRequest.In(lang), tSentBodyN.F(lang, 1), tSentLines.N(lang, 3, 3) + ") " + mark} {
					if !strings.Contains(out, s) {
						t.Errorf("%s %d: %q is broken:\n%s", state, w, s, out)
					}
				}
			}
		}
	}
}

// What a review sent, in its operation and on the status line.
func TestReviewSentWords(t *testing.T) {
	t.Parallel()
	op := func(event string, body bool, lines int) readmodel.PublishOp {
		return readmodel.PublishOp{Kind: "submit_review", Event: event, HasBody: body, Lines: lines}
	}
	for _, tc := range []struct {
		o      readmodel.PublishOp
		ja, en string
	}{
		{op("REQUEST_CHANGES", true, 3), "レビュー (変更を求める ・ レビュー全体のコメント 1 ・ 行のコメント 3)", "review (request changes · 1 review comment · 3 line comments)"},
		{op("APPROVE", false, 0), "レビュー (承認)", "review (approve)"},
		{op("COMMENT", false, 1), "レビュー (コメント ・ 行のコメント 1)", "review (comment · 1 line comment)"},
		{op("", false, 0), "レビュー", "review"},
	} {
		if ja, en := opName(i18n.Ja, tc.o, 1, 1), opName(i18n.En, tc.o, 1, 1); ja != tc.ja || en != tc.en {
			t.Errorf("%+v: %q, %q", tc.o, ja, en)
		}
	}
	sent := func(r readmodel.ReviewSent) string {
		m := &Model{}
		m.gotSend(sendMsg{res: readmodel.SendResult{Sent: 1, Reviewed: []string{"c1"}, Stacked: r.Stacked, Review: &r}})
		return m.status
	}
	for _, tc := range []struct {
		r    readmodel.ReviewSent
		want string
	}{
		{readmodel.ReviewSent{Event: "REQUEST_CHANGES", Body: true, Lines: 2, Replies: 1, Resolves: 1},
			"レビューを送りました: 変更を求める ・ レビュー全体のコメント 1 ・ 行のコメント 2 ・ 返信 1 ・ 解決 1"},
		{readmodel.ReviewSent{Event: "APPROVE", Replies: 3, Resolves: 2}, "レビューを送りました: 承認 ・ 返信 3 ・ 解決 2"},
		{readmodel.ReviewSent{Stacked: true, Lines: 2}, "GitHub の下書きのレビューに積みました (行のコメント 2)。Submit は GitHub で"},
		{readmodel.ReviewSent{Stacked: true, Lines: 2, Resolves: 1}, "GitHub の下書きのレビューに積みました (行のコメント 2)。解決 1 は届いています。Submit は GitHub で"},
	} {
		if got := sent(tc.r); got != tc.want {
			t.Errorf("%+v:\n%q, want\n%q", tc.r, got, tc.want)
		}
	}
	// Two reviews in one send: no counts of the last one alone. Stopped: only why.
	m := &Model{}
	m.gotSend(sendMsg{res: readmodel.SendResult{Reviewed: []string{"c1", "c2"}, Review: &readmodel.ReviewSent{Event: "APPROVE"}}})
	if m.status != "レビューを送りました" {
		t.Errorf("two: %q", m.status)
	}
	m = &Model{}
	m.gotSend(sendMsg{res: readmodel.SendResult{Reviewed: []string{"c1"}, Stopped: "止めた", Review: &readmodel.ReviewSent{Event: "APPROVE"}}})
	if m.status != "止めた" || !m.isErr {
		t.Errorf("stopped: %q", m.status)
	}
}
