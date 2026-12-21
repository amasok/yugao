package tui

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// askWrites records the requests and cancels (ask_agent.go); err is what Request returns.
type askWrites struct {
	Threads
	mu      sync.Mutex
	asked   []app.RequestInput
	by      []actor.Actor
	cancels []string
	err     error
	// notIgnored is what FixNotIgnored says.
	notIgnored bool
}

func (w *askWrites) FixNotIgnored(context.Context) bool { return w.notIgnored }

func (w *askWrites) Request(_ context.Context, by actor.Actor, in app.RequestInput) (review.Request, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.asked = append(w.asked, in)
	w.by = append(w.by, by)
	return review.Request{}, w.err
}

func (w *askWrites) Cancel(_ context.Context, by actor.Actor, id string) (review.Request, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.cancels = append(w.cancels, string(by)+" "+id)
	return review.Request{}, nil
}

// askGHThread is a GitHub thread of the fake change at a.go:line, started by who, with
// statuses st and the hold choice hold.
func askGHThread(id string, line int, who string, hold string, resolved bool, st ...string) readmodel.Thread {
	th := fakeLineThread(id, "a.go", "RIGHT", line, line, fakeComment(id+"_c", actor.Actor("github:"+who), "x"))
	th.Comments[0].Author = termsafe.TextOf(who)
	th.Origin = "github"
	th.GitHub = &readmodel.ThreadGitHub{Subject: "line", Resolved: resolved, Hold: hold}
	th.Status = st
	return th
}

// askModel is the fake change published as the user's PR #61 with four GitHub threads:
// one unreplied, one waiting, one held back from the agent, one resolved.
func askModel(t *testing.T, theirs bool) (*Model, *askWrites, *fakeChange) {
	t.Helper()
	w := &askWrites{}
	q, c := fakeFixture()
	c.ov.State, c.ov.PRNumber = string(review.StatePublished), 61
	if theirs {
		c.ov.Role, c.ov.State = string(review.RoleTheirs), string(review.StateOpen)
	}
	c.ov.Threads = []readmodel.Thread{
		askGHThread("th_unrep", 3, "bob", "auto", false, "unreplied"),
		askGHThread("th_wait", 4, "carol", "auto", false, "waiting"),
		askGHThread("th_held", 5, "eve", "hold", false, "unreplied"),
		askGHThread("th_done", 1, "dave", "auto", true, "resolved"),
	}
	opt := q.options()
	opt.Poll, opt.SyncPoll, opt.Review = -1, -1, w
	m := New(context.Background(), opt)
	m.width, m.height = 100, 30
	m.changeID = c.ov.ID
	ov, _ := q.Overview(context.Background(), me, c.ov.ID)
	m.ov = &ov
	m.pushView(m.oview)
	return m, w, c
}

// askRun runs cmd and the messages it brings back on m (batches too), up to a depth.
func askRun(m *Model, cmd tea.Cmd) {
	var run func(tea.Cmd, int)
	run = func(cmd tea.Cmd, depth int) {
		if cmd == nil || depth > 4 {
			return
		}
		msg := cmd()
		if b, ok := msg.(tea.BatchMsg); ok {
			for _, c := range b {
				run(c, depth+1)
			}
			return
		}
		if msg == nil {
			return
		}
		switch msg.(type) {
		case trackedMsg, askDoneMsg, doneMsg, askIgnoredMsg:
			_, next := m.update(msg)
			_ = next // the rereads are not followed
		}
	}
	run(cmd, 0)
}

// @r on one's own PR: the screen offers the replies, with the unreplied thread put in at
// first, the held and the resolved ones not offered; ctrl+s asks as the user with the
// threads picked and the note.
func TestAskReplyOnOwnPR(t *testing.T) {
	t.Parallel()
	m, w, _ := askModel(t, false)
	keyCmd(m, "@")
	if _, ok := m.top().(*askView); !ok {
		t.Fatalf("@ opened %T", m.top())
	}
	keyCmd(m, "r")
	s := screenOf(m)
	for _, want := range []string{"r 返信案を作る", "未返信 2 ・ 新しい返事 0", "[✓] a.go:3", "[ ] a.go:4", "agent は GitHub に送れません"} {
		if !strings.Contains(s, want) {
			t.Errorf("screen lacks %q:\n%s", want, s)
		}
	}
	for _, not := range []string{"a.go:5", "a.go:1 "} {
		if strings.Contains(s, not) {
			t.Errorf("screen offers %q (held or resolved):\n%s", not, s)
		}
	}
	// Put th_wait in, then write the note.
	keyCmd(m, "tab")
	keyCmd(m, "j")
	keyCmd(m, " ")
	keyCmd(m, "tab")
	for _, r := range "上限は 5 分" {
		keyCmd(m, string(r))
	}
	askRun(m, keyCmd(m, "ctrl+s"))
	if len(w.asked) != 1 {
		t.Fatalf("requests = %+v", w.asked)
	}
	got := w.asked[0]
	if w.by[0] != actor.UserTUI || got.Kind != "reply" || got.Change != m.changeID || got.Note != "上限は 5 分" ||
		strings.Join(got.Threads, ",") != "th_unrep,th_wait" {
		t.Errorf("request = %+v by %s", got, w.by[0])
	}
	if _, ok := m.top().(*askView); ok {
		t.Error("the screen stays open after the request was queued")
	}
}

// @f on one's own PR asks for a fix with the threads picked; the screen says to put
// .worktrees/ in .gitignore when it is not there.
func TestAskFixOnOwnPR(t *testing.T) {
	t.Parallel()
	m, w, _ := askModel(t, false)
	w.notIgnored = true
	keyCmd(m, "@")
	askRun(m, keyCmd(m, "f"))
	s := screenOf(m)
	for _, want := range []string{"(●) f 指摘を直す", "( ) r 返信案を作る", "[✓] a.go:3", ".worktrees/ を .gitignore に足してください"} {
		if !strings.Contains(s, want) {
			t.Errorf("screen lacks %q:\n%s", want, s)
		}
	}
	askRun(m, keyCmd(m, "ctrl+s"))
	if len(w.asked) != 1 || w.asked[0].Kind != "fix" || strings.Join(w.asked[0].Threads, ",") != "th_unrep" {
		t.Fatalf("requests = %+v", w.asked)
	}
	// Back to the replies: r.
	m2, w2, _ := askModel(t, false)
	keyCmd(m2, "@")
	askRun(m2, keyCmd(m2, "f"))
	keyCmd(m2, "r")
	if s := screenOf(m2); strings.Contains(s, ".gitignore") || !strings.Contains(s, "(●) r 返信案を作る") {
		t.Errorf("screen after r:\n%s", s)
	}
	askRun(m2, keyCmd(m2, "ctrl+s"))
	if len(w2.asked) != 1 || w2.asked[0].Kind != "reply" {
		t.Fatalf("requests = %+v", w2.asked)
	}
}

// @v on another person's PR asks for the review of the whole: no threads.
func TestAskReviewOnTheirs(t *testing.T) {
	t.Parallel()
	m, w, _ := askModel(t, true)
	keyCmd(m, "@")
	keyCmd(m, "v")
	s := screenOf(m)
	if !strings.Contains(s, "v PR 全体のレビュー") || strings.Contains(s, "対象のスレッド") {
		t.Errorf("screen:\n%s", s)
	}
	askRun(m, keyCmd(m, "ctrl+s"))
	if len(w.asked) != 1 || w.asked[0].Kind != "review" || len(w.asked[0].Threads) != 0 {
		t.Fatalf("requests = %+v", w.asked)
	}
}

// What cannot be asked is not: a change before its PR, @f (stage 11), a reply with no
// thread, a note over 2 KiB. A refusal of the use case keeps the screen with its words.
func TestAskRefusals(t *testing.T) {
	t.Parallel()
	t.Run("no PR", func(t *testing.T) {
		t.Parallel()
		m, w, _ := askModel(t, false)
		// Before its PR a change takes a request in one line only (#243): r is refused, and
		// an empty note is not sent.
		m.ov.PRNumber = 0
		keyCmd(m, "@")
		v, ok := m.top().(*askView)
		if !ok || v.kind != review.RequestAsk {
			t.Fatalf("top %T, status %q", m.top(), m.status)
		}
		keyCmd(m, "r")
		if v.kind != review.RequestAsk || !strings.Contains(m.status, "PR の前の変更には一言 (a) で頼みます") {
			t.Errorf("kind %q, status %q", v.kind, m.status)
		}
		askRun(m, keyCmd(m, "ctrl+s"))
		if len(w.asked) != 0 || !strings.Contains(m.status, "一言を書いてください") {
			t.Errorf("asked %+v, status %q", w.asked, m.status)
		}
	})
	t.Run("@f on another person's PR", func(t *testing.T) {
		t.Parallel()
		m, w, _ := askModel(t, true)
		keyCmd(m, "@")
		keyCmd(m, "f")
		if !strings.Contains(m.status, "ほかの人の PR") {
			t.Errorf("status %q", m.status)
		}
		askRun(m, keyCmd(m, "ctrl+s"))
		if len(w.asked) != 1 || w.asked[0].Kind != "review" {
			t.Errorf("asked %+v", w.asked)
		}
	})
	t.Run("no thread", func(t *testing.T) {
		t.Parallel()
		m, w, _ := askModel(t, false)
		keyCmd(m, "@")
		keyCmd(m, "tab")
		keyCmd(m, " ") // takes th_unrep out
		askRun(m, keyCmd(m, "ctrl+s"))
		if len(w.asked) != 0 || !strings.Contains(m.status, "1 つ以上") {
			t.Errorf("status %q, asked %+v", m.status, w.asked)
		}
	})
	t.Run("long note", func(t *testing.T) {
		t.Parallel()
		m, w, _ := askModel(t, false)
		keyCmd(m, "@")
		v := m.top().(*askView)
		v.ta.SetValue(strings.Repeat("a", review.MaxRequestNoteBytes+1))
		askRun(m, keyCmd(m, "ctrl+s"))
		if len(w.asked) != 0 || !strings.Contains(m.status, "2 KiB") {
			t.Errorf("status %q, asked %d", m.status, len(w.asked))
		}
	})
	t.Run("refused", func(t *testing.T) {
		t.Parallel()
		m, w, _ := askModel(t, false)
		w.err = review.ErrRequestKindOpen
		keyCmd(m, "@")
		askRun(m, keyCmd(m, "ctrl+s"))
		if _, ok := m.top().(*askView); !ok {
			t.Fatalf("the screen closed on a refusal: %T", m.top())
		}
		if !strings.Contains(m.status, "前に頼んだものが終わっていません") {
			t.Errorf("status %q", m.status)
		}
		// It can be sent again once the user changed it.
		w.err = nil
		askRun(m, keyCmd(m, "ctrl+s"))
		if len(w.asked) != 2 {
			t.Errorf("asked %d times, want 2", len(w.asked))
		}
	})
	t.Run("esc", func(t *testing.T) {
		t.Parallel()
		m, w, _ := askModel(t, false)
		keyCmd(m, "@")
		keyCmd(m, "esc")
		if _, ok := m.top().(*askView); ok || len(w.asked) != 0 {
			t.Errorf("top %T, asked %d", m.top(), len(w.asked))
		}
	})
}

// The overview's field of asking: the kind, the counts and the last request with its
// state, maybe stuck.
func TestAskBoxOnOverview(t *testing.T) {
	t.Parallel()
	m, _, c := askModel(t, false)
	now := time.Now()
	c.reqs = []readmodel.Request{{ID: "req_1", Kind: "reply", State: "taken", CreatedAt: now.Add(-40 * time.Minute), Stale: true}}
	m.conv = convState{change: m.changeID, reqs: c.reqs}
	s := screenOf(m)
	for _, want := range []string{"agent に頼む (@)", "@r 返信案を作る (未返信 2・新しい返事 0)", "返信案 → agent が作業中", "止まっているかもしれません"} {
		if !strings.Contains(s, want) {
			t.Errorf("overview lacks %q:\n%s", want, s)
		}
	}
	if !strings.Contains(s, "@a 一言で頼む") {
		t.Errorf("overview lacks @a:\n%s", s)
	}
	// Before its PR the field has the request in one line only (#243).
	m.ov.PRNumber = 0
	s = screenOf(m)
	if !strings.Contains(s, "@a 一言で頼む") || strings.Contains(s, "@r 返信案") || strings.Contains(s, "@f 指摘") {
		t.Errorf("a change before its PR:\n%s", s)
	}
}

// The screen fits 80x24, 100x30 and 160x44: no line wider than the terminal, the keys at
// the bottom.
func TestAskScreenSizes(t *testing.T) {
	t.Parallel()
	for _, sz := range [][2]int{{80, 24}, {100, 30}, {160, 44}} {
		m, _, _ := askModel(t, false)
		m.width, m.height = sz[0], sz[1]
		keyCmd(m, "@")
		lines := strings.Split(screenOf(m), "\n")
		if len(lines) > sz[1] {
			t.Errorf("%dx%d: %d lines", sz[0], sz[1], len(lines))
		}
		for _, l := range lines {
			if ansi.StringWidth(l) > sz[0] {
				t.Errorf("%dx%d: line of %d cells: %q", sz[0], sz[1], ansi.StringWidth(l), l)
			}
		}
		if !strings.Contains(lines[len(lines)-1]+lines[len(lines)-2], "ctrl+s 頼む") {
			t.Errorf("%dx%d: keys not at the bottom:\n%s", sz[0], sz[1], strings.Join(lines, "\n"))
		}
	}
}
