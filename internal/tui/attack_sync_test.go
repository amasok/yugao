package tui

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/app"
)

// A write by another process right after the TUI starts (before its first read of
// data_version, between it and the board, or after) always shows, within a few polls (about
// a second each). The polls are counted, not the time: a busy machine stretches the time.
func TestWriteRightAfterStart(t *testing.T) {
	for i := 0; i < 4; i++ {
		f := newFixture(t)
		ctx := context.Background()
		o := f.options()
		reads := countReads(&o)
		r := start(t, o)
		if i%2 == 1 {
			time.Sleep(time.Duration(i) * 3 * time.Millisecond)
		}
		if _, err := f.other.Review.AddComment(ctx, agent, app.CommentInput{Change: f.change, Body: "起動直後"}); err != nil {
			t.Fatal(err)
		}
		at := reads.Load()
		r.waitFor("未解決 1")
		r.shownSoon(fmt.Sprintf("round %d: the write", i), reads, at)
	}
}

// Writes that go on (every 20 ms for a second and a half) are all in the end: the screen
// shows the last one within a few polls of it (about a second each; counted, not timed),
// with the TUI reading all the while.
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
	time.Sleep(1100 * time.Millisecond)

	const n = 60
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 1; i <= n; i++ {
			if _, err := f.other.Review.Reply(ctx, agent, th.ID, fmt.Sprintf("返信%03d", i)); err != nil {
				t.Error(err)
				return
			}
			time.Sleep(25 * time.Millisecond)
		}
	}()
	// While the writes go on, the TUI keeps taking keys.
	for i := 0; i < 20; i++ {
		r.key("j", "k")
		time.Sleep(50 * time.Millisecond)
	}
	wg.Wait()
	at := reads.Load()
	// The thread's end shows: the screen is long, so scroll to the end of it.
	// (the scroll is cut to the length of what was drawn, so press on while it shows.)
	r.waitUntil("返信060", screenWait, func(s string) bool {
		if strings.Contains(s, "返信060") {
			return true
		}
		r.key("j", "j", "j", "j", "j", "j", "j", "j")
		return false
	})
	r.shownSoon("the last write", reads, at)
	ths, err := f.tui.Query.Thread(ctx, me, th.ID)
	if err != nil || len(ths.Comments) != n+1 {
		t.Fatalf("comments = %d, %v", len(ths.Comments), err)
	}
}

// The TUI's own write does not make it read twice for nothing, and a write by another
// process while the user's input is open does not close or change the input.
func TestOtherWriteWhileInputOpen(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	r := start(t, f.options())
	r.waitFor("● あなたの番")
	r.key("enter")
	r.waitFor("三と四を英語に")
	r.key("C")
	r.waitFor("全体のコメント")
	r.typeText("書いている最中")
	time.Sleep(1200 * time.Millisecond)
	if _, err := f.other.Review.AddComment(ctx, agent, app.CommentInput{Change: f.change, Body: "割り込み"}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(1500 * time.Millisecond)
	if !strings.Contains(r.screen(), "書いている最中") {
		t.Fatalf("the input lost its text:\n%s", r.screen())
	}
	r.key("ctrl+s")
	r.waitFor("下書きを保存しました")
	r.key("esc")
	ths, err := f.tui.Query.Threads(ctx, me, f.change, app.ThreadFilter{State: "all"})
	if err != nil || len(ths) != 2 {
		t.Fatalf("threads = %d, %v", len(ths), err)
	}
}

// The user has the turn back by the agent while the user is in the diff: the notice shows
// there too, and any key clears it.
func TestRequestShowsInDiffAndClears(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	if _, err := f.tui.Review.AddComment(ctx, me, app.CommentInput{Change: f.change, Body: "x"}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.tui.Review.HandOff(ctx, me, f.change); err != nil {
		t.Fatal(err)
	}
	r := start(t, f.options())
	r.waitFor("◆ エージェント")
	r.key("enter")
	r.waitFor("T 取り戻す")
	r.key("d")
	r.waitFor("a.go (1/1)")
	time.Sleep(1200 * time.Millisecond)
	if _, _, err := f.other.Review.RequestReview(ctx, agent, f.change, "終わり"); err != nil {
		t.Fatal(err)
	}
	r.waitFor("エージェントがレビューを頼みました (ラウンド 1)")
	r.key("j")
	r.waitUntil("no notice", 2*time.Second, func(s string) bool {
		return !strings.Contains(s, "エージェントがレビューを頼みました")
	})
}
