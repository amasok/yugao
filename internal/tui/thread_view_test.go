package tui

import (
	"errors"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// The thread and response screens as views (#153 g).

func localThreadModel() *Model {
	says := func(body string) readmodel.Comment {
		return readmodel.Comment{ID: "cm_" + body, Author: "user:tui", AuthorKind: "user", Body: termsafe.Text(body)}
	}
	m := diffModel([]readmodel.DiffFile{sampleFile()},
		lineThread("th_first000001", "RIGHT", 3, 4, false, says("one"), says("two"), says("three")),
		lineThread("th_second00002", "RIGHT", 2, 2, false, says("four")))
	m.pop() // the overview
	return m
}

func TestThreadViewLines(t *testing.T) {
	t.Parallel()
	m := localThreadModel()
	if cmd := m.openThread("th_first000001"); cmd != nil {
		t.Fatalf("openThread gave a command")
	}
	v, ok := m.top().(*threadView)
	if !ok || v.thread != "th_first000001" || v.off != 0 {
		t.Fatalf("top = %#v", m.top())
	}
	var sv view = v
	var uv underView = v
	var mv mdView = v
	if got := sv.title(m); !strings.Contains(got, "a.go:3-4 (RIGHT)") {
		t.Errorf("title = %q", got)
	}
	if got := sv.keys(m); !strings.HasPrefix(got, "r 返信") || !strings.HasSuffix(got, "q 戻る") {
		t.Errorf("keys = %q", got)
	}
	all := m.threadLines(*m.findThread(v.thread), 80)
	if len(all) < 4 {
		t.Fatalf("thread lines: %q", all)
	}
	// lines keeps the last screenful full: an offset past the end is clamped.
	v.off = 1 << 20
	if ls := sv.lines(m, 80, 3); len(ls) != 3 || v.off != len(all)-3 || ls[2] != all[len(all)-1] {
		t.Errorf("lines past the end: off %d, %q", v.off, ls)
	}
	// under is the thread's last lines.
	if ls := uv.under(m, 80, 2); len(ls) != 2 || ls[0] != all[len(all)-2] || ls[1] != all[len(all)-1] {
		t.Errorf("under = %q", ls)
	}
	if ls := uv.under(m, 80, 1000); len(ls) != len(all) {
		t.Errorf("under with room: %d lines, want %d", len(ls), len(all))
	}
	if !mv.showsMD(m) {
		t.Error("the thread screen draws Markdown")
	}
	help := strings.Join(helpLines(m, v, "A 相談"), "\n")
	if !strings.Contains(help, " スレッド   r 返信") || !strings.Contains(help, " 相談       A 相談") {
		t.Errorf("help:\n%s", help)
	}

	// A thread gone: the lines say so, and nothing is left under an input.
	gone := &threadView{thread: "th_nothere0001"}
	if got := gone.title(m); got != short("th_nothere0001") {
		t.Errorf("gone title = %q", got)
	}
	if ls := gone.lines(m, 80, 3); len(ls) != 1 || ls[0] != " このスレッドはもうありません" {
		t.Errorf("gone lines = %q", ls)
	}
	if ls := gone.under(m, 80, 3); ls != nil {
		t.Errorf("gone under = %q", ls)
	}
	if got := gone.keys(m); got != "q 戻る" {
		t.Errorf("gone keys = %q", got)
	}
}

// Each thread screen keeps its own thread and scroll: one opened on top of another (enter on
// a thread of the diff opened by F) leaves the one under as it was.
func TestThreadViewsKeepTheirThread(t *testing.T) {
	t.Parallel()
	m := localThreadModel()
	m.openThread("th_first000001")
	first := m.top().(*threadView)
	keyCmd(m, "j")
	if first.off != 1 {
		t.Fatalf("j: off %d", first.off)
	}
	m.openThread("th_second00002")
	keyCmd(m, "j")
	keyCmd(m, "j")
	keyCmd(m, "q")
	if m.top() != view(first) || first.thread != "th_first000001" || first.off != 1 {
		t.Fatalf("back: top %#v", m.top())
	}
	if !strings.Contains(screenOf(m), "a.go:3-4") {
		t.Errorf("screen:\n%s", screenOf(m))
	}
	// The input of r keeps the thread in sight above it, drawn as Markdown.
	keyCmd(m, "r")
	if m.input == nil || !m.showsMD() {
		t.Fatalf("r: input %v, showsMD %v", m.input != nil, m.showsMD())
	}
	if s := screenOf(m); !strings.Contains(s, "three") {
		t.Errorf("under the input:\n%s", s)
	}
}

// A reply saved from the answer of a question goes back to the thread screen under it, not
// opening the same thread again.
func TestThreadViewAskDraftedKeepsTheScreen(t *testing.T) {
	t.Parallel()
	m := localThreadModel()
	m.openThread("th_first000001")
	tv := m.top().(*threadView)
	m.pushView(&askView{})
	m.aq.seq = 7
	if cmd := m.askDrafted(7, "th_first000001"); cmd != nil || m.top() != view(tv) {
		t.Fatalf("askDrafted on the same thread: top %#v", m.top())
	}
}

func ghThread(id string, line int, body string) readmodel.Thread {
	th := lineThread(id, "RIGHT", line, line, false, readmodel.Comment{ID: "cm_" + id, Author: "github:rev", AuthorKind: "github",
		Body: termsafe.Text(body), GitHub: &readmodel.CommentGitHub{Kind: "review_comment", Insider: true}})
	th.Origin = string(review.OriginGitHub)
	th.GitHub = &readmodel.ThreadGitHub{Subject: "line", CanReply: true}
	return th
}

func responseModel() *Model {
	m := diffModel([]readmodel.DiffFile{sampleFile()},
		ghThread("th_ghfirst0001", 3, "3 にしてください"),
		ghThread("th_ghsecond002", 4, "4 も"))
	m.pop() // the overview
	return m
}

func TestResponseViewLines(t *testing.T) {
	t.Parallel()
	m := responseModel()
	m.openThread("th_ghfirst0001")
	v, ok := m.top().(*responseView)
	if !ok || v.thread != "th_ghfirst0001" || v.sec != secReply {
		t.Fatalf("top = %#v", m.top())
	}
	var sv view = v
	var uv underView = v
	var mv mdView = v
	if got := sv.title(m); !strings.Contains(got, "a.go:3 (RIGHT)") || !strings.Contains(got, "1/2") {
		t.Errorf("title = %q", got)
	}
	if got := sv.keys(m); !strings.HasPrefix(got, "a 送るに入れる / 外す") || !strings.HasSuffix(got, "q 戻る") {
		t.Errorf("keys = %q", got)
	}
	ls := sv.lines(m, 80, 100)
	body := ansi.Strip(strings.Join(ls, "\n"))
	if !strings.Contains(body, "指摘 (GitHub)") || !strings.Contains(body, "3 にしてください") {
		t.Errorf("lines:\n%s", body)
	}
	// under starts at the section e acts on (the reply), marked ▶.
	if ls := uv.under(m, 80, 2); len(ls) != 2 || !strings.HasPrefix(ansi.Strip(ls[0]), "▶") {
		t.Errorf("under = %q", ls)
	}
	if !mv.showsMD(m) {
		t.Error("the response screen draws Markdown")
	}
	help := strings.Join(helpLines(m, v, "A 相談"), "\n")
	if !strings.Contains(help, " 対応の画面 a 送るに入れる") || !strings.Contains(help, " 相談       A 相談") {
		t.Errorf("help:\n%s", help)
	}

	// What is read comes to the response screen on the stack, for its thread only.
	m.gotOrigin(originMsg{id: "th_ghsecond002", err: errors.New("other")})
	if v.origin != nil {
		t.Errorf("another thread's code was kept: %+v", v.origin)
	}
	m.gotOrigin(originMsg{id: v.thread, err: errors.New("broken")})
	if v.origin == nil || !strings.Contains(v.origin.Missing, "broken") {
		t.Errorf("origin = %+v", v.origin)
	}
	v.fixBusy = "k1"
	m.gotFixDiff(fixDiffMsg{key: "k1", err: errors.New("no diff")})
	if v.fixBusy != "" || v.fixKey != "k1" || v.fixErr != "no diff" {
		t.Errorf("fix: busy %q key %q err %q", v.fixBusy, v.fixKey, v.fixErr)
	}

	// ] goes to the next thread in place, keeping the section and dropping what was read.
	keyCmd(m, "tab")
	sec := v.sec
	n := len(m.stack)
	keyCmd(m, "]")
	keyCmd(m, "u")
	if m.top() != view(v) || len(m.stack) != n || v.thread != "th_ghsecond002" || v.sec != sec || v.origin != nil || v.fixKey != "" {
		t.Fatalf("]: top %#v", m.top())
	}
	keyCmd(m, "]")
	keyCmd(m, "r")
	if v.thread != "th_ghsecond002" || !strings.Contains(m.status, "ここが端です") {
		t.Errorf("] at the end: thread %q status %q", v.thread, m.status)
	}

	// A thread gone.
	gone := &responseView{thread: "th_nothere0001"}
	if got := gone.title(m); got != short("th_nothere0001") {
		t.Errorf("gone title = %q", got)
	}
	if ls := gone.lines(m, 80, 3); len(ls) != 1 || ls[0] != " このスレッドはもうありません" {
		t.Errorf("gone lines = %q", ls)
	}
	if ls := gone.under(m, 80, 3); ls != nil {
		t.Errorf("gone under = %q", ls)
	}
}

// What is read for a response screen reaches that screen, even when another response screen
// was opened on top of it before it came in (F, then enter on another thread), in either
// order; the one on top keeps its own.
func TestResponseViewReadsReachTheScreenThatAsked(t *testing.T) {
	t.Parallel()
	for _, aFirst := range []bool{true, false} {
		m := responseModel()
		a := &responseView{thread: "th_ghfirst0001", sec: secReply, fixBusy: "kA"}
		b := &responseView{thread: "th_ghsecond002", sec: secReply, fixBusy: "kB"}
		m.pushView(a)
		m.pushView(m.dview)
		m.pushView(b)
		toA := func() {
			m.gotOrigin(originMsg{id: a.thread, err: errors.New("A's code")})
			m.gotFixDiff(fixDiffMsg{key: "kA", err: errors.New("A's diff")})
		}
		toB := func() { m.gotFixDiff(fixDiffMsg{key: "kB", err: errors.New("B's diff")}) }
		if aFirst {
			toA()
			toB()
		} else {
			toB()
			toA()
		}
		if a.origin == nil || !strings.Contains(a.origin.Missing, "A's code") || a.fixBusy != "" || a.fixKey != "kA" || a.fixErr != "A's diff" {
			t.Errorf("aFirst %v: A origin %+v busy %q key %q err %q", aFirst, a.origin, a.fixBusy, a.fixKey, a.fixErr)
		}
		if b.origin != nil || b.fixBusy != "" || b.fixKey != "kB" || b.fixErr != "B's diff" {
			t.Errorf("aFirst %v: B origin %+v busy %q key %q err %q", aFirst, b.origin, b.fixBusy, b.fixKey, b.fixErr)
		}
	}
	// A screen moved on by ] does not take the diff of the thread it left.
	m := responseModel()
	m.openThread("th_ghfirst0001")
	v := m.top().(*responseView)
	v.fixBusy = "kOld"
	keyCmd(m, "]")
	keyCmd(m, "u")
	m.gotFixDiff(fixDiffMsg{key: "kOld", err: errors.New("old")})
	if v.fixKey == "kOld" || v.fixErr != "" {
		t.Errorf("]: key %q err %q", v.fixKey, v.fixErr)
	}
}

// Nothing read reaches a response screen that is closed.
func TestResponseViewClosedDropsReads(t *testing.T) {
	t.Parallel()
	m := responseModel()
	m.openThread("th_ghfirst0001")
	keyCmd(m, "q")
	if viewOf[*responseView](m) != nil {
		t.Fatalf("q left the screen: %v", m.stack)
	}
	if cmd := m.gotOrigin(originMsg{id: "th_ghfirst0001"}); cmd != nil {
		t.Error("gotOrigin gave a command")
	}
	if cmd := m.gotFixDiff(fixDiffMsg{key: "k"}); cmd != nil {
		t.Error("gotFixDiff gave a command")
	}
}
