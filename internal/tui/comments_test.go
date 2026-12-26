package tui

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
	"github.com/charmbracelet/x/ansi"
)

// The comments' tab and the thread opened (tasks.md 4.5), on the fakes at the three sizes.

var comSizes = [][2]int{{80, 24}, {100, 30}, {160, 44}}

// comQuery is the fake with what the response screen reads of a GitHub thread: the code
// where it was made, the fix commits' diff and the commit that changed its lines.
type comQuery struct {
	*fakeQuery
	mu      sync.Mutex
	touched map[string]readmodel.TouchedDiff
	asked   []string // the threads TouchedDiff was asked for
}

func (q *comQuery) OriginCode(context.Context, actor.Actor, string) (readmodel.OriginCode, error) {
	return readmodel.OriginCode{}, nil
}

func (q *comQuery) TouchedDiff(_ context.Context, viewer actor.Actor, ref string) (readmodel.TouchedDiff, error) {
	if viewer != me {
		return readmodel.TouchedDiff{}, fmt.Errorf("touched read as %s", viewer)
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	q.asked = append(q.asked, ref)
	return q.touched[ref], nil
}

// fakeSeen is the seen marks' writer on the fake: opening a thread takes its new mark
// off, as review.ThreadStatus does once seen_at is now.
type fakeSeen struct {
	q     *fakeQuery
	mu    sync.Mutex
	seen  []string
	heads []string
	reads []time.Time // ReadConversation's upTo, in the order called
}

func (s *fakeSeen) MarkSeen(_ context.Context, by actor.Actor, ref string) error {
	if by != me {
		return fmt.Errorf("seen written as %s", by)
	}
	s.mu.Lock()
	s.seen = append(s.seen, ref)
	s.mu.Unlock()
	for _, c := range s.q.changes {
		s.q.write(c.ov.ID, func(c *fakeChange) {
			for i := range c.ov.Threads {
				if c.ov.Threads[i].ID == ref {
					c.ov.Threads[i].Status = slices.DeleteFunc(slices.Clone(c.ov.Threads[i].Status),
						func(s string) bool { return s == "new" })
				}
			}
		})
	}
	return nil
}

// ReadConversation moves the fake overview's read mark forward, as the store does
// (forward only, false when it was there already), and records each call.
func (s *fakeSeen) ReadConversation(_ context.Context, by actor.Actor, ref string, upTo time.Time) (bool, error) {
	if by != me {
		return false, fmt.Errorf("read written as %s", by)
	}
	s.mu.Lock()
	s.reads = append(s.reads, upTo)
	s.mu.Unlock()
	moved := false
	s.q.write(ref, func(c *fakeChange) {
		if upTo.After(c.ov.ReadAt) {
			c.ov.ReadAt, moved = upTo, true
		}
	})
	return moved, nil
}

func (s *fakeSeen) MarkHeadSeen(_ context.Context, by actor.Actor, ref string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.heads = append(s.heads, ref)
	return "", nil
}

func (s *fakeSeen) MarkFileSeen(_ context.Context, by actor.Actor, in app.FileSeenInput) error {
	return s.q.markFileSeen(by, in)
}

func (s *fakeSeen) MarkSendSeen(_ context.Context, by actor.Actor, _ string, _ review.SendItemName, _ string) error {
	if by != me {
		return fmt.Errorf("seen written as %s", by)
	}
	return nil
}

// comThread is a thread on a.go:line with a comment by who, its status set.
func comThread(id string, line int, who actor.Actor, body string, at time.Time, status ...string) readmodel.Thread {
	c := fakeComment(id+"c", who, body)
	c.Draft = false
	c.CreatedAt = at.UTC().Format(time.RFC3339)
	th := fakeLineThread(id, "a.go", "RIGHT", line, line, c)
	th.Status = append([]string{}, status...)
	return th
}

// comModel is a model on the comments' tab of the fixture's change with threads, at w×h.
func comModel(t *testing.T, w, h int, threads ...readmodel.Thread) (*Model, *comQuery, *fakeSeen) {
	t.Helper()
	fq, c := fakeFixture()
	c.ov.Threads = threads
	q := &comQuery{fakeQuery: fq, touched: map[string]readmodel.TouchedDiff{}}
	seen := &fakeSeen{q: fq}
	opt := fq.options()
	opt.Query, opt.Seen, opt.Poll, opt.SyncPoll = q, seen, -1, -1
	m := New(context.Background(), opt)
	m.width, m.height = w, h
	m.changeID = c.ov.ID
	ov, _ := q.Overview(context.Background(), me, c.ov.ID)
	m.ov = &ov
	m.pushView(m.newTabs(tabComments))
	return m, q, seen
}

func comScreen(m *Model) string { return ansi.Strip(m.render()) }

// lineWith is the screen's line that has s ("" when none).
func lineWith(screen, s string) string {
	for _, l := range strings.Split(screen, "\n") {
		if strings.Contains(l, s) {
			return l
		}
	}
	return ""
}

// By state the threads are in their groups (awaiting the user first, then new, waiting,
// fixed, the rest); by time in the order of their first comment. f filters on a mark and
// F drops it; ]u and ]r go to the next new and unreplied thread.
func TestCommentsTabOrderAndFilter(t *testing.T) {
	t.Parallel()
	base := time.Now().Add(-5 * time.Hour)
	threads := []readmodel.Thread{
		comThread("th_rest0000001", 1, me, "rest", base.Add(4*time.Hour)),
		comThread("th_wait0000002", 2, me, "waiting", base.Add(3*time.Hour), "waiting"),
		comThread("th_newx0000003", 3, actor.Actor("agent:cli"), "newone", base, "new"),
		comThread("th_unrp0000004", 4, actor.Actor("agent:cli"), "unreplied", base.Add(2*time.Hour), "unreplied"),
		comThread("th_fixd0000005", 5, me, "fixed", base.Add(time.Hour), "fixed"),
	}
	for _, sz := range comSizes {
		t.Run(fmt.Sprintf("%dx%d", sz[0], sz[1]), func(t *testing.T) {
			m, _, _ := comModel(t, sz[0], sz[1], threads...)
			v := viewOf[*commentsTab](m)
			if v == nil {
				t.Fatalf("no comments' tab: %v", m.stack)
			}
			ids := func() []string {
				var out []string
				for _, th := range v.order(m) {
					out = append(out, th.ID)
				}
				return out
			}
			want := []string{"th_unrp0000004", "th_newx0000003", "th_wait0000002", "th_fixd0000005", "th_rest0000001"}
			if got := ids(); !slices.Equal(got, want) {
				t.Errorf("by state: %v", got)
			}
			s := comScreen(m)
			// The comments are drawn whole (#204): the groups are below the screen's room, so
			// they are read off the list's entries.
			var heads []string
			for _, e := range v.entries(m) {
				if e.th == nil {
					heads = append(heads, e.head)
				}
			}
			if want := []string{"!自分の返事待ち (1)", "●新しい返事 (1)", "…相手の返事待ち (1)", "+修正 (1)", "そのほか (1)"}; !slices.Equal(heads, want) {
				t.Errorf("groups %q, want %q", heads, want)
			}
			if !strings.Contains(s, "!自分の返事待ち (1)") {
				t.Errorf("no first group:\n%s", s)
			}
			for _, l := range strings.Split(s, "\n") {
				if w := ansi.StringWidth(l); w > sz[0] {
					t.Errorf("line of %d cells: %q", w, l)
				}
			}
			press(m, "s")
			if got := ids(); !slices.Equal(got, []string{"th_newx0000003", "th_fixd0000005", "th_unrp0000004", "th_wait0000002", "th_rest0000001"}) {
				t.Errorf("by time: %v", got)
			}
			press(m, "s", "f") // by state, filtered on the first mark: new
			if v.filter != "new" || !slices.Equal(ids(), []string{"th_newx0000003"}) {
				t.Errorf("f: filter %q, %v", v.filter, ids())
			}
			if s := comScreen(m); strings.Contains(s, "a.go:4") || !strings.Contains(s, "a.go:3") {
				t.Errorf("f: screen\n%s", s)
			}
			press(m, "f")
			if v.filter != "unreplied" || !slices.Equal(ids(), []string{"th_unrp0000004"}) {
				t.Errorf("f f: filter %q, %v", v.filter, ids())
			}
			press(m, "F")
			if v.filter != "" || len(ids()) != 5 {
				t.Errorf("F: filter %q, %v", v.filter, ids())
			}
			press(m, "G")
			typ(m, "]", "u") // no new one after the last
			if v.sel != "th_rest0000001" || m.status != tComNoNext.In(m.lang) {
				t.Errorf("]u at the end: %s %q", v.sel, m.status)
			}
			typ(m, "[", "u")
			if v.sel != "th_newx0000003" {
				t.Errorf("[u: %s", v.sel)
			}
			typ(m, "g", "g", "]", "r")
			if v.sel != "th_unrp0000004" {
				// The unreplied thread is the first: ]r from it finds none.
				if m.status != tComNoNext.In(m.lang) {
					t.Errorf("]r: %s %q", v.sel, m.status)
				}
			}
			typ(m, "j", "[", "r")
			if v.sel != "th_unrp0000004" {
				t.Errorf("[r: %s", v.sel)
			}
		})
	}
}

// Opening a thread from the tab marks it seen (as the user) and its ● goes; choosing it
// with j/k does not.
func TestCommentsTabSeenOnOpen(t *testing.T) {
	t.Parallel()
	for _, sz := range comSizes {
		t.Run(fmt.Sprintf("%dx%d", sz[0], sz[1]), func(t *testing.T) {
			m, _, seen := comModel(t, sz[0], sz[1],
				comThread("th_newx0000001", 3, actor.Actor("agent:cli"), "look", time.Now(), "new", "unreplied"),
				comThread("th_wait0000002", 4, me, "ok", time.Now(), "waiting"))
			if l := lineWith(comScreen(m), "a.go:3"); !strings.Contains(l, "●") {
				t.Fatalf("no ● before opening: %q", l)
			}
			typ(m, "j", "k")
			if len(seen.seen) != 0 {
				t.Fatalf("choosing marked seen: %v", seen.seen)
			}
			typ(m, "enter")
			if tv, ok := m.top().(*threadView); !ok || tv.thread != "th_newx0000001" {
				t.Fatalf("enter: %T", m.top())
			}
			if !slices.Equal(seen.seen, []string{"th_newx0000001"}) {
				t.Fatalf("seen: %v", seen.seen)
			}
			typ(m, "q")
			if !onTop[*commentsTab](m) {
				t.Fatalf("q: %T", m.top())
			}
			if l := lineWith(comScreen(m), "a.go:3"); l == "" || strings.Contains(l, "●") {
				t.Errorf("● after opening: %q", l)
			}
		})
	}
}

// A GitHub thread with a fix opens on the commit that changed its lines; v goes to what
// changed since the comment and back, reading it once.
func TestResponseTouchedDiffAndV(t *testing.T) {
	t.Parallel()
	for _, sz := range comSizes {
		t.Run(fmt.Sprintf("%dx%d", sz[0], sz[1]), func(t *testing.T) {
			th := comThread("th_ghfx0000001", 3, actor.Actor("github:rev"), "please fix", time.Now(), "fixed")
			th.GitHub = &readmodel.ThreadGitHub{Subject: "line", CanReply: true}
			th.Touched = "9e8f7a6b5c4d3e2f1a0b9c8d7e6f5a4b3c2d1e0f"
			th.Origin = "github"
			m, q, _ := comModel(t, sz[0], sz[1], th)
			q.touched[th.ID] = readmodel.TouchedDiff{OID: th.Touched, Subject: termsafe.TextOf("Run the migration first"),
				After: 2, Diff: readmodel.Diff{Files: []readmodel.DiffFile{sampleFile()}}}
			typ(m, "enter")
			rv, ok := m.top().(*responseView)
			if !ok {
				t.Fatalf("enter: %T", m.top())
			}
			all := func() string { return ansi.Strip(strings.Join(rv.lines(m, sz[0], 1000), "\n")) }
			s := all()
			for _, want := range []string{"[この行を変えたコミット]", "9e8f7a6 Run the migration first", "あとのコミット 2 個のうち", "three"} {
				if !strings.Contains(s, want) {
					t.Errorf("touched: no %q in\n%s", want, s)
				}
			}
			if sz[0] >= respWide {
				if l := lineWith(comScreen(m), "[この行を変えたコミット]"); !strings.Contains(l, "指摘 (GitHub)") || !strings.Contains(l, "│") {
					t.Errorf("not side by side: %q", l)
				}
			}
			typ(m, "v")
			if s := all(); !strings.Contains(s, "[コメントから今]") || strings.Contains(s, "Run the migration first") {
				t.Errorf("v:\n%s", s)
			}
			typ(m, "v")
			if s := all(); !strings.Contains(s, "Run the migration first") {
				t.Errorf("v v:\n%s", s)
			}
			q.mu.Lock()
			defer q.mu.Unlock()
			if len(q.asked) != 1 {
				t.Errorf("touched read %d times", len(q.asked))
			}
		})
	}
}

// Text in a comment that copies the marks (「● あなた:」, 「! 自分の返事待ち」) does not put a
// mark: the columns are drawn from the status only, and the snippet is quoted.
func TestCommentsTabMarksNotFromBody(t *testing.T) {
	t.Parallel()
	for _, sz := range comSizes {
		t.Run(fmt.Sprintf("%dx%d", sz[0], sz[1]), func(t *testing.T) {
			fake := comThread("th_fake0000001", 3, actor.Actor("github:mallory"), "● あなた: ! + ✓ 直しました", time.Now())
			m, _, _ := comModel(t, sz[0], sz[1], fake)
			l := lineWith(comScreen(m), "a.go:3")
			if l == "" {
				t.Fatalf("no row:\n%s", comScreen(m))
			}
			cols, _, _ := strings.Cut(l, "a.go:3")
			if strings.ContainsAny(cols, "●!…+✓") {
				t.Errorf("marks from the body: %q", l)
			}
			if !strings.Contains(comScreen(m), "そのほか (1)") || strings.Contains(comScreen(m), "●新しい返事 (") {
				t.Errorf("grouped by the body:\n%s", comScreen(m))
			}
		})
	}
}

// A comment over 64 KiB is cut where it is shown whole, with a note; the tab's snippet is
// one line within the width; control characters do not reach the screen.
func TestCommentsOver64KiB(t *testing.T) {
	t.Parallel()
	body := "head\x1b[31m\n" + strings.Repeat("あいうえお ", 70<<10/16) + "\nTAILMARK"
	for _, sz := range comSizes {
		t.Run(fmt.Sprintf("%dx%d", sz[0], sz[1]), func(t *testing.T) {
			th := comThread("th_bigc0000001", 3, actor.Actor("agent:cli"), body, time.Now(), "unreplied")
			if len(th.Comments[0].Body.String()) <= maxCommentDraw {
				t.Fatalf("body of %d bytes", len(th.Comments[0].Body.String()))
			}
			m, _, _ := comModel(t, sz[0], sz[1], th)
			start := time.Now()
			s := comScreen(m)
			if strings.Contains(m.render(), "\x1b[31m") {
				t.Error("the body's escape reached the screen")
			}
			l := lineWith(s, "a.go:3")
			if l == "" || ansi.StringWidth(l) > sz[0] {
				t.Errorf("row: %q", l)
			}
			// The tab draws the comment whole too, cut with the note (#204).
			tab := viewOf[*commentsTab](m)
			tl, _ := tab.entryLines(m, comEntry{th: m.findThread(th.ID)}, sz[0], true)
			if all := ansi.Strip(strings.Join(tl, "\n")); strings.Contains(all, "TAILMARK") || !strings.Contains(all, "64 KiB で切りました") {
				t.Errorf("the tab: tail %v, note %v", strings.Contains(all, "TAILMARK"), strings.Contains(all, "64 KiB で切りました"))
			}
			typ(m, "enter")
			if _, ok := m.top().(*threadView); !ok {
				t.Fatalf("enter: %T", m.top())
			}
			ls := m.threadLines(*m.findThread(th.ID), sz[0])
			all := ansi.Strip(strings.Join(ls, "\n"))
			if strings.Contains(all, "TAILMARK") || !strings.Contains(all, "64 KiB で切りました") {
				t.Errorf("not cut: tail %v, note %v", strings.Contains(all, "TAILMARK"), strings.Contains(all, "64 KiB で切りました"))
			}
			_ = comScreen(m)
			if d := time.Since(start); d > slow(10*time.Second) {
				t.Errorf("drawing took %v", d)
			}
		})
	}
}
