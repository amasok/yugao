package tui

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/testsupport/await"
)

// A write by another process right after the TUI starts (before its first read of
// data_version, between it and the board, or after) always shows, within a few polls (about
// a second each, counted: shownSoon). On wire: the store's data_version against the
// TUI's first read of it.
func TestWriteRightAfterStart(t *testing.T) {
	t.Parallel()
	// The rounds are apart (each its own repository and store): they run at once.
	for i := 0; i < 4; i++ {
		t.Run(fmt.Sprint("round", i), func(t *testing.T) {
			t.Parallel()
			f := newFixture(t)
			ctx := context.Background()
			o := f.options()
			// The first read of data_version stops before it reads (round 1) and once it has
			// read (round 2: the board is read after it) till the write is done. In round 0
			// nothing stops, and in round 3 the write comes once the board shows.
			reached, written := make(chan struct{}), make(chan struct{})
			release := sync.OnceFunc(func() { close(written) })
			dv, first := o.DataVersion, true
			o.DataVersion = func(ctx context.Context) (int64, error) { // (the reads are one after the other)
				stop := func(round int) {
					if first && i == round {
						close(reached)
						<-written
					}
				}
				stop(1)
				v, err := dv(ctx)
				stop(2)
				first = false
				return v, err
			}
			reads := countReads(&o)
			r := start(t, o)
			t.Cleanup(release) // (before start's, which waits for the read)
			switch i {
			case 1, 2:
				await.Closed(t, "the first read of data_version", reached)
			case 3:
				r.waitFor("feat/x → main")
			}
			if _, err := f.other.Review.AddComment(ctx, agent, app.CommentInput{Change: f.change, Body: "起動直後"}); err != nil {
				t.Fatal(err)
			}
			at := reads.Load()
			release()
			r.waitFor("未解決 1")
			r.shownSoon(fmt.Sprintf("round %d: the write", i), reads, at)
		})
	}
}

// Writes that go on (60, one after the other, over two polls) are all in the end: the screen
// shows the last one within a few polls of it (a second each, counted: shownSoon),
// with the TUI reading all the while. On wire: the store's writes and data_version from
// another connection while the TUI reads the same store.
func TestContinuousWrites(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	th, err := f.other.Review.AddComment(ctx, agent, app.CommentInput{Change: f.change, Body: "始まり"})
	if err != nil {
		t.Fatal(err)
	}
	o := f.options()
	reads := countReads(&o)
	r := start(t, o)
	r.waitFor("● あなたの番")
	r.key("enter")
	r.waitFor("スレッド (未解決 1 / 全 1)")
	r.key("t")
	r.waitFor("スレッド (1)")
	r.key("enter")
	r.waitFor("始まり")
	r.polled(reads, 1) // the first data_version read before the writes (#149)

	const n = 60
	wrote := make(chan struct{})
	go func() {
		defer close(wrote)
		for i := 1; i <= n; i++ {
			if _, err := f.other.Review.Reply(ctx, agent, string(th.ID), fmt.Sprintf("返信%03d", i)); err != nil {
				t.Error(err)
				return
			}
			if i%20 == 0 && i < n { // a poll that begins in the middle of the writes
				at := reads.Load()
				if !await.Poll(func() bool { return reads.Load() > at }) {
					t.Errorf("no poll after write %d", i)
				}
			}
			wrote <- struct{}{}
		}
	}()
	// While the writes go on (the next is on its way), the TUI keeps taking keys.
	for range wrote {
		r.key("j", "k")
	}
	// A terminal tall enough for the whole thread (61 comments): the last write shows
	// without scrolling. The test scrolled to it before, a burst of keys each time it
	// looked, and on a busy machine (-race, other tests) those keys' drawing took the
	// seconds the polls were counted in (#147 段 6c). (The j and k above, during the
	// writes, still scroll the thread on the terminal start gave.)
	r.tm.Send(tea.WindowSizeMsg{Width: 120, Height: 400})
	at := reads.Load()
	// The thread's end shows (on the tall terminal, without scrolling).
	r.waitFor("返信060")
	r.shownSoon("the last write", reads, at)
	ths, err := f.tui.Query.Thread(ctx, me, string(th.ID))
	if err != nil || len(ths.Comments) != n+1 {
		t.Fatalf("comments = %d, %v", len(ths.Comments), err)
	}
}

// The TUI's own write does not make it read twice for nothing, and a write by another
// process while the user's input is open does not close or change the input.
func TestOtherWriteWhileInputOpen(t *testing.T) {
	t.Parallel()
	// On the fakes: the other process's write moves the fake's data_version as the store's
	// does (the polls on wire: TestOtherProcessWriteShows, TestContinuousWrites).
	q, c := fakeFixture()
	opt := q.writeOptions()
	reads := countReads(&opt)
	r := start(t, opt)
	r.waitFor("● あなたの番")
	r.key("enter")
	r.waitFor("─ 説明 (下書き") // the title shows on the list's rows too (#206)
	r.key("C")
	r.waitFor("全体のコメント")
	r.typeText("書いている最中")
	r.waitFor("書いている最中")
	// The first data_version read before the write, and the overview read again after it,
	// not times (#149).
	r.polled(reads, 1)
	q.agentComment(c.ov.ID, "割り込み")
	r.readAfterNow()
	if !strings.Contains(r.screen(), "書いている最中") {
		t.Fatalf("the input lost its text:\n%s", r.screen())
	}
	r.key("ctrl+s")
	r.waitFor("会話に置きました") // (one's own change: a talk with the agent)
	r.key("esc")
	if ths := q.fakeThreads(c.ov.ID); len(ths) != 2 {
		t.Fatalf("threads = %d", len(ths))
	}
}

// The user has the turn back by the agent while the user is in the diff: the notice shows
// there too, and any key clears it.
func TestRequestShowsInDiffAndClears(t *testing.T) {
	t.Parallel()
	q, c := fakeFixture()
	ctx := context.Background()
	if _, err := q.writes().AddComment(ctx, me, app.CommentInput{Change: c.ov.ID, Body: "x"}); err != nil {
		t.Fatal(err)
	}
	if _, err := q.writes().HandOff(ctx, me, c.ov.ID); err != nil {
		t.Fatal(err)
	}
	opt := q.writeOptions()
	reads := countReads(&opt)
	r := start(t, opt)
	r.waitFor("◆ エージェント")
	r.key("enter")
	r.waitFor("T 取り戻す")
	r.key("d")
	r.waitFor("a.go (1/1)")
	r.polled(reads, 1) // the first data_version read before the write (#149)
	q.requestReview(c.ov.ID, "終わり")
	r.waitFor("エージェントがレビューを頼みました (ラウンド 1)")
	r.key("j")
	r.waitUntil("no notice", slow(2*time.Second), func(s string) bool {
		return !strings.Contains(s, "エージェントがレビューを頼みました")
	})
}
