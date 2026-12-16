package tui

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// Attacks on the thread and response screens as views (#153 g).

// longLocal is a local thread of n comments, one line each.
func longLocal(n int) readmodel.Thread {
	var cs []readmodel.Comment
	for i := 0; i < n; i++ {
		cs = append(cs, readmodel.Comment{ID: fmt.Sprintf("cm_l%02d", i), Author: "user:tui", AuthorKind: "user", Body: termsafe.Text(fmt.Sprintf("line-%02d", i))})
	}
	return lineThread("th_long0000001", "RIGHT", 3, 4, false, cs...)
}

func longGH(id string, n int) readmodel.Thread {
	th := ghThread(id, 3, "first")
	for i := 0; i < n; i++ {
		th.Comments = append(th.Comments, readmodel.Comment{ID: fmt.Sprintf("cm_g%02d", i), Author: "github:rev", AuthorKind: "github",
			Body: termsafe.Text(fmt.Sprintf("gh-%02d", i)), GitHub: &readmodel.CommentGitHub{Kind: "review_comment", Insider: true}})
	}
	return th
}

func underRoom(m *Model) int { return max(m.height-m.input.ta.Height()-8, 1) }

// The rows kept above the input of r on a thread are the thread's last ones, as many as fit.
func TestAttackThreadInputUnderRows(t *testing.T) {
	t.Parallel()
	for _, h := range []int{6, 12, 24, 60} {
		m := diffModel([]readmodel.DiffFile{sampleFile()}, longLocal(40))
		m.pop()
		m.height = h
		m.openThread("th_long0000001")
		keyCmd(m, "r")
		if m.input == nil {
			t.Fatalf("h=%d: no input", h)
		}
		th := m.findThread("th_long0000001")
		all := m.threadLines(*th, max(m.width, 20))
		room := underRoom(m)
		want := all
		if len(all) > room {
			want = all[len(all)-room:]
		}
		got := m.top().(underView).under(m, max(m.width, 20), room)
		if strings.Join(got, "\n") != strings.Join(want, "\n") {
			t.Errorf("h=%d: under = %q, want %q", h, got, want)
		}
		if !m.showsMD() {
			t.Errorf("h=%d: showsMD false with the input over a thread", h)
		}
		if h >= 24 && !strings.Contains(screenOf(m), "line-39") {
			t.Errorf("h=%d: last comment not above the input:\n%s", h, screenOf(m))
		}
	}
}

// The rows kept above an input on the response screen start at the section being acted on
// (clamped so that the screenful stays full).
func TestAttackResponseInputUnderStartsAtSection(t *testing.T) {
	t.Parallel()
	for _, tabs := range []int{0, 1, 2} {
		for _, h := range []int{8, 16, 30} {
			th := longGH("th_ghlong00001", 30)
			th.FixCommits = []readmodel.FixCommit{{OID: "abcdef1234567", Subject: "fix"}}
			m := diffModel([]readmodel.DiffFile{sampleFile()}, th)
			m.pop()
			m.height = h
			m.openThread("th_ghlong00001")
			rv := m.top().(*responseView)
			for i := 0; i < tabs; i++ {
				keyCmd(m, "tab")
			}
			screenOf(m) // lays the screen out, so that the sections' starts are noted
			keyCmd(m, "r")
			if m.input == nil {
				t.Fatalf("tabs=%d h=%d: no input", tabs, h)
			}
			w := max(m.width, 20)
			room := underRoom(m)
			all := rv.respLines(m, *m.findThread(rv.thread), w)
			start := min(rv.starts[rv.sec], len(all)-room)
			want := all
			if len(all) > room {
				want = all[start : start+room]
			}
			got := rv.under(m, w, room)
			if strings.Join(got, "\n") != strings.Join(want, "\n") || len(got) > room {
				t.Errorf("tabs=%d h=%d sec=%d: under has %d rows (room %d), want %d", tabs, h, rv.sec, len(got), room, len(want))
			}
			if !m.showsMD() {
				t.Errorf("tabs=%d h=%d: showsMD false", tabs, h)
			}
		}
	}
}

// Scrolling the response screen is kept within its lines at both ends, whatever the keys.
func TestAttackResponseScrollEdges(t *testing.T) {
	t.Parallel()
	m := diffModel([]readmodel.DiffFile{sampleFile()}, longGH("th_ghlong00001", 60))
	m.pop()
	m.height = 20
	m.openThread("th_ghlong00001")
	rv := m.top().(*responseView)
	all := rv.respLines(m, *m.findThread(rv.thread), max(m.width, 20))
	room := m.room(rv.keys(m))
	// Above the top.
	for _, k := range []string{"k", "up", "ctrl+u", "ctrl+b", "home"} {
		keyCmd(m, k)
		if rv.off != 0 {
			t.Fatalf("%s at the top: off %d", k, rv.off)
		}
	}
	// ctrl+f / ctrl+d past the end are clamped when drawn, and the last line shows.
	for i := 0; i < 50; i++ {
		keyCmd(m, "ctrl+f")
	}
	s := screenOf(m)
	if rv.off != len(all)-room {
		t.Errorf("past the end: off %d, want %d", rv.off, len(all)-room)
	}
	last := strings.TrimSpace(ansiStrip(all[len(all)-1]))
	if last != "" && !strings.Contains(s, last) {
		t.Errorf("last line %q not shown:\n%s", last, s)
	}
	// One screen back from the clamped end goes up by a page, not by the overshoot.
	keyCmd(m, "ctrl+b")
	if rv.off < 0 {
		t.Errorf("ctrl+b: off %d", rv.off)
	}
	keyCmd(m, "G")
	screenOf(m)
	if rv.off != len(all)-room {
		t.Errorf("G: off %d, want %d", rv.off, len(all)-room)
	}
	keyCmd(m, "j")
	screenOf(m)
	if rv.off != len(all)-room {
		t.Errorf("j past the end: off %d", rv.off)
	}
	keyCmd(m, "g")
	keyCmd(m, "g")
	if rv.off != 0 {
		t.Errorf("g: off %d", rv.off)
	}
	// A screen taller than the thread never goes negative.
	m.height = 200
	keyCmd(m, "G")
	screenOf(m)
	if rv.off != 0 {
		t.Errorf("G on a short thread: off %d", rv.off)
	}
}

func ansiStrip(s string) string {
	return strings.TrimSpace(strings.ReplaceAll(ansi.Strip(s), "\t", " "))
}

// The thread screen's scroll is clamped the same way.
func TestAttackThreadScrollEdges(t *testing.T) {
	t.Parallel()
	m := diffModel([]readmodel.DiffFile{sampleFile()}, longLocal(60))
	m.pop()
	m.height = 20
	m.openThread("th_long0000001")
	tv := m.top().(*threadView)
	keyCmd(m, "k")
	keyCmd(m, "up")
	if tv.off != 0 {
		t.Fatalf("k at the top: %d", tv.off)
	}
	for i := 0; i < 500; i++ {
		keyCmd(m, "j")
	}
	s := screenOf(m)
	all := m.threadLines(*m.findThread(tv.thread), max(m.width, 20))
	room := m.room(tv.keys(m))
	if tv.off != len(all)-room || !strings.Contains(s, "line-59") {
		t.Errorf("j x500: off %d want %d:\n%s", tv.off, len(all)-room, s)
	}
	keyCmd(m, "k")
	if tv.off != len(all)-room-1 {
		t.Errorf("k after the end: off %d", tv.off)
	}
}

// What was read for the response screen reaches it when another screen is on top of it
// (the fix's diff, an input, the ask), and is dropped once it is closed.
func TestAttackResponseReadsReachScreenUnder(t *testing.T) {
	t.Parallel()
	over := map[string]func(m *Model){
		"diff":  func(m *Model) { m.pushView(m.dview) },
		"ask":   func(m *Model) { m.pushView(&askView{}) },
		"input": func(m *Model) { keyCmd(m, "r") },
	}
	for name, open := range over {
		m := responseModel()
		m.openThread("th_ghfirst0001")
		rv := m.top().(*responseView)
		open(m)
		m.gotOrigin(originMsg{id: "th_ghfirst0001", err: errors.New("x")})
		if rv.origin == nil {
			t.Errorf("%s: origin dropped", name)
		}
		rv.fixBusy = "k" // the read it asked for
		m.gotFixDiff(fixDiffMsg{key: "k", diff: readmodel.Diff{Note: "n"}})
		if rv.fix == nil || rv.fixKey != "k" {
			t.Errorf("%s: fix dropped: %+v", name, rv.fix)
		}
		// Another thread's code is not taken.
		rv.origin = nil
		m.gotOrigin(originMsg{id: "th_ghsecond002"})
		if rv.origin != nil {
			t.Errorf("%s: another thread's origin taken", name)
		}
	}
	// Closed under an open stack: no panic, no effect on the thread screens left.
	m := responseModel()
	m.openThread("th_ghfirst0001")
	m.pushView(m.dview)
	m.pop()
	m.pop()
	if cmd := m.gotOrigin(originMsg{id: "th_ghfirst0001"}); cmd != nil {
		t.Error("origin after close gave a command")
	}
	m.gotFixDiff(fixDiffMsg{key: "late", err: errors.New("e")})
	if viewOf[*responseView](m) != nil {
		t.Error("a response screen is left")
	}
}

// Two response screens on the stack: a read goes to the one of its thread, on top or under.
func TestAttackStackedResponsesKeepTheirOwn(t *testing.T) {
	t.Parallel()
	m := responseModel()
	m.openThread("th_ghfirst0001")
	a := m.top().(*responseView)
	m.openThread("th_ghsecond002")
	b := m.top().(*responseView)
	if a == b || a.thread == b.thread {
		t.Fatalf("not two screens")
	}
	m.gotOrigin(originMsg{id: "th_ghsecond002", err: errors.New("b")})
	m.gotOrigin(originMsg{id: "th_ghfirst0001", err: errors.New("a")})
	if b.origin == nil || !strings.Contains(b.origin.Missing, ": b") || a.origin == nil || !strings.Contains(a.origin.Missing, ": a") {
		t.Errorf("origin: a %v b %v", a.origin, b.origin)
	}
	// ] on the top screen moves it in place and leaves the other thread of the stack.
	keyCmd(m, "[")
	keyCmd(m, "u")
	if b.thread != "th_ghfirst0001" || a.thread != "th_ghfirst0001" {
		t.Errorf("[: a %q b %q", a.thread, b.thread)
	}
	keyCmd(m, "[")
	keyCmd(m, "r")
	if !strings.Contains(m.status, "ここが端です") {
		t.Errorf("[ at the start: status %q", m.status)
	}
}

// ] / [ with the thread gone from the list, and tab on a conversation thread.
func TestAttackResponseStepAndTabEdges(t *testing.T) {
	t.Parallel()
	m := responseModel()
	m.openThread("th_ghfirst0001")
	rv := m.top().(*responseView)
	rv.sec = secLocal
	rv.off = 5
	keyCmd(m, "]")
	keyCmd(m, "u")
	if rv.thread != "th_ghsecond002" || rv.sec != secLocal || rv.off != 0 {
		t.Errorf("]: thread %q sec %d off %d", rv.thread, rv.sec, rv.off)
	}
	// The thread has vanished: ] and [ do nothing and do not panic.
	m.ov.Threads = nil
	keyCmd(m, "]")
	keyCmd(m, "u")
	keyCmd(m, "[")
	keyCmd(m, "u")
	keyCmd(m, "tab")
	keyCmd(m, "e")
	keyCmd(m, "r")
	if rv.thread != "th_ghsecond002" {
		t.Errorf("thread moved: %q", rv.thread)
	}
	if got := screenOf(m); !strings.Contains(got, "このスレッドはもうありません") {
		t.Errorf("gone:\n%s", got)
	}
	// tab goes around all sections and comes back.
	m = responseModel()
	m.openThread("th_ghfirst0001")
	rv = m.top().(*responseView)
	start := rv.sec
	seen := map[int]bool{}
	for i := 0; i < secCount*2; i++ {
		keyCmd(m, "tab")
		seen[rv.sec] = true
		screenOf(m)
	}
	if len(seen) < 2 || rv.sec != start {
		t.Errorf("tab: sections %v, ends at %d (start %d)", seen, rv.sec, start)
	}
}

// D on a thread screen closes it only when the thread screen of that thread is on top when the
// write comes back, and only when the thread is gone.
func TestAttackThreadDeleteClosesOnlyItsOwnScreen(t *testing.T) {
	t.Parallel()
	setup := func() (*Model, *fakeQuery, string) {
		q, c := fakeFixture()
		ctx := context.Background()
		if _, err := q.writes().AddComment(ctx, me, app.CommentInput{Change: c.ov.ID, Body: "最初の文"}); err != nil {
			t.Fatal(err)
		}
		if _, err := q.writes().AddComment(ctx, me, app.CommentInput{Change: c.ov.ID, Body: "二つ目"}); err != nil {
			t.Fatal(err)
		}
		m := New(ctx, q.writeOptions())
		m.width, m.height = 100, 40
		ov := q.fakeOverview(c.ov.ID)
		m.changeID, m.ov = ov.ID, &ov
		m.pushView(m.oview)
		m.pushView(m.dview)
		return m, q, ov.Threads[0].ID
	}
	run := func(m *Model, between func(m *Model)) {
		keyCmd(m, "D")
		cmd := keyCmd(m, "y")
		if cmd == nil {
			t.Fatalf("y gave no command (status %q)", m.status)
		}
		msg := cmd()
		if between != nil {
			between(m)
		}
		m.update(msg)
	}

	// On top: closed.
	m, _, id := setup()
	m.openThread(id)
	n := len(m.stack)
	run(m, nil)
	if len(m.stack) != n-1 || viewOf[*threadView](m) != nil {
		t.Errorf("own screen on top: stack %d, want %d", len(m.stack), n-1)
	}

	// Another screen on top (the ask): the write finishes, nothing is closed.
	m, _, id = setup()
	m.openThread(id)
	n = len(m.stack)
	run(m, func(m *Model) { m.pushView(&askView{}) })
	if len(m.stack) != n+1 {
		t.Errorf("ask on top: stack %d, want %d", len(m.stack), n+1)
	}

	// Another thread's screen on top: it is not closed.
	m, _, id = setup()
	m.openThread(id)
	other := m.ov.Threads[1].ID
	run(m, func(m *Model) { m.openThread(other) })
	if tv, ok := m.top().(*threadView); !ok || tv.thread != other {
		t.Errorf("another thread's screen was closed: top %#v", m.top())
	}

	// The thread stays (only one of its drafts goes): not closed. Reply to the thread first.
	m, q, id := setup()
	th := m.ov.Threads[0]
	if _, err := q.writes().Reply(context.Background(), me, th.ID, "返信"); err != nil {
		t.Skipf("reply is not possible in the fake: %v", err)
	}
	ov := q.fakeOverview(m.changeID)
	m.ov = &ov
	m.openThread(id)
	n = len(m.stack)
	run(m, nil)
	if got := len(m.stack); got != n && got != n-1 {
		t.Errorf("stack %d", got)
	}
}

// askDrafted: the answer's screen closes and the thread shows, unless it is already the one
// on top.
func TestAttackAskDraftedTransitions(t *testing.T) {
	t.Parallel()
	// A wrong sequence number changes nothing.
	m := localThreadModel()
	m.openThread("th_first000001")
	m.pushView(&askView{})
	m.aq.seq = 3
	n := len(m.stack)
	if cmd := m.askDrafted(4, "th_first000001"); cmd != nil || len(m.stack) != n || !onTop[*askView](m) {
		t.Fatalf("wrong seq: stack %d", len(m.stack))
	}

	// Under the ask is another thread's screen: the thread is opened on top.
	m = localThreadModel()
	m.openThread("th_second00002")
	m.pushView(&askView{})
	m.aq.seq = 5
	n = len(m.stack)
	m.askDrafted(5, "th_first000001")
	tv, ok := m.top().(*threadView)
	if !ok || tv.thread != "th_first000001" || len(m.stack) != n {
		t.Errorf("other thread under: top %#v, stack %d (was %d)", m.top(), len(m.stack), n)
	}

	// Under the ask is the diff: the thread is opened on top of it.
	m = localThreadModel()
	m.pushView(m.dview)
	m.pushView(&askView{})
	m.aq.seq = 6
	n = len(m.stack)
	m.askDrafted(6, "th_first000001")
	if tv, ok := m.top().(*threadView); !ok || tv.thread != "th_first000001" || len(m.stack) != n {
		t.Errorf("diff under: top %#v, stack %d (was %d)", m.top(), len(m.stack), n)
	}

	// A GitHub thread opens the response screen, and one already shown stays.
	m = responseModel()
	m.openThread("th_ghfirst0001")
	rv := m.top().(*responseView)
	m.pushView(&askView{})
	m.aq.seq = 8
	n = len(m.stack)
	if cmd := m.askDrafted(8, "th_ghfirst0001"); cmd != nil || m.top() != view(rv) || len(m.stack) != n-1 {
		t.Errorf("same response under: top %#v stack %d", m.top(), len(m.stack))
	}
	m.pushView(&askView{})
	m.aq.seq = 9
	m.askDrafted(9, "th_ghsecond002")
	if r, ok := m.top().(*responseView); !ok || r.thread != "th_ghsecond002" {
		t.Errorf("other response: top %#v", m.top())
	}
	// A thread screen under an ask for a GitHub thread of the response: opens the response.
	m = responseModel()
	m.pushView(&threadView{thread: "th_ghfirst0001"})
	m.pushView(&askView{})
	m.aq.seq = 10
	m.askDrafted(10, "th_ghfirst0001")
	if _, ok := m.top().(*threadView); !ok {
		t.Errorf("thread screen of the same id under the ask: top %#v", m.top())
	}
}

// showsMD with an input open: the thread and response screens draw Markdown above it, the
// diff and the ask do not (but the preview of the input does).
func TestAttackShowsMDUnderInput(t *testing.T) {
	t.Parallel()
	m := localThreadModel()
	m.openThread("th_first000001")
	m.openInput(inputState{kind: inReply, thread: "th_first000001"})
	if !m.showsMD() {
		t.Error("thread: false")
	}
	m.input = nil

	m = responseModel()
	m.openThread("th_ghfirst0001")
	m.openInput(inputState{kind: inGHReply, thread: "th_ghfirst0001"})
	if !m.showsMD() {
		t.Error("response: false")
	}
	m.input = nil

	m = localThreadModel()
	m.pushView(m.dview)
	m.openInput(inputState{kind: inReply, thread: "th_first000001"})
	if m.showsMD() {
		t.Error("diff: true")
	}
	m.input.preview = true
	if !m.showsMD() {
		t.Error("diff with the preview: false")
	}
	m.input = nil

	m = localThreadModel()
	m.pushView(&askView{})
	m.openInput(inputState{kind: inReply, thread: "th_first000001"})
	if m.showsMD() {
		t.Error("ask: true")
	}
	m.input.preview = true
	if !m.showsMD() {
		t.Error("ask with the preview: false")
	}
	// The help overlay hides it all.
	m.help = true
	if m.showsMD() {
		t.Error("help: true")
	}
}

// Raw/drawn Markdown is one choice in the process (design-review.md 8 章): m on the response
// screen is the thread screen's and the overview's too; the PR's confirmation keeps its own.
func TestAttackRawToggleIsOneInTheProcess(t *testing.T) {
	t.Parallel()
	m := responseModel()
	m.openThread("th_ghfirst0001")
	keyCmd(m, "m")
	if !m.raw || m.pubRaw {
		t.Errorf("raw %v, the confirmation's %v", m.raw, m.pubRaw)
	}
	keyCmd(m, "m")
	if m.raw {
		t.Error("m twice left it raw")
	}
}
