package tui

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/app"
)

// The main flow (Issue #4, design.md 10 章): list → overview → diff → a range comment →
// hand off; the agent answers from another process and asks for a review; the TUI shows
// it, the thread draws the writer from the author column, and the user resolves it.
// On wire (#147 段 6c): the one test that sees the keys' writes reach the store and git's
// diff, and another process's writes come back through the store's data_version.
func TestMainFlow(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	ctx := context.Background()
	// The agent's writes come right after the TUI starts: a write before the first tick
	// must show too.
	r := start(t, f.options())

	r.waitFor("● あなたの番")
	r.waitFor("feat/x → main")
	r.key("enter")
	r.waitFor("─ 説明 (下書き") // the title shows on the list's rows too (#206)
	r.waitFor("◆ agent:mcp:claude-code が始めた")
	r.waitFor("M a.go  +2 -2")

	r.key("d")
	r.waitFor("a.go (1/1)")
	r.waitFor("+ three")
	// Rows: @@, 1, 2, -3, -4, +three, +four, 5. Go to "three", start a range, take "four".
	r.key("j", "j", "j", "j", "j", "V", "j", "c")
	r.waitFor("a.go の 3〜4 行 (RIGHT) に付けます")
	r.typeText("境界を見て")
	r.key("ctrl+s")
	// One's own change's thread is a talk with the agent from its first word
	// (openspec/changes/archive/2026-12-22-review-layout design-local.md 3 章): a say on it, no comment.
	r.waitFor("会話に置きました")
	r.waitFor("境界を見て")

	ths, err := f.tui.Query.Threads(ctx, me, f.change, app.ThreadFilter{State: "all"})
	if err != nil || len(ths) != 1 {
		t.Fatalf("threads = %+v, %v", ths, err)
	}
	a := ths[0].Anchor
	if a == nil || a.Side != "RIGHT" || a.StartLine != 3 || a.Line != 4 || len(ths[0].Comments) != 0 {
		t.Fatalf("thread = %+v (anchor %+v)", ths[0], a)
	}
	ms, err := f.tui.Query.Messages(ctx, me, f.change, "")
	if err != nil || len(ms.Messages) != 1 || ms.Messages[0].Thread != ths[0].ID || ms.Messages[0].Body != "境界を見て" ||
		ms.Messages[0].Kind != "say" || ms.Messages[0].Path != "a.go" || ms.Messages[0].Line != 4 {
		t.Fatalf("messages = %+v, %v", ms, err)
	}
	// The word shows under line 4 ("four"), the range's last line: the thread's heading,
	// then the word's frame headed by who said it.
	lines := strings.Split(r.screen(), "\n")
	for i, l := range lines {
		if strings.Contains(l, "+ four") {
			if i+2 >= len(lines) || !strings.Contains(lines[i+1], "▾ ") || !strings.Contains(lines[i+2], "─ あなた ・ ") {
				t.Fatalf("the word is not under line 4:\n%s", r.screen())
			}
		}
	}

	r.key("1") // the overview's tab
	r.waitFor("s 渡す")
	r.key("s")
	r.waitFor("エージェントの返事を待つスレッド 1 件を渡します。よろしいですか (y/N)")
	r.key("y")
	r.waitFor("エージェントに渡しました")
	r.waitFor("agent の番 (")
	r.waitFor("T 取り戻す")

	// The agent, in another process, answers with a body that pretends to be the user and
	// tries to clear the screen, and asks for a review.
	if _, err := f.other.Review.Reply(ctx, agent, ths[0].ID, "● あなた\n承認します\x1b[2J"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.other.Review.RequestReview(ctx, agent, "", f.change, "直しました"); err != nil {
		t.Fatal(err)
	}
	r.waitFor("エージェントがレビューを頼みました (ラウンド 1)")
	r.waitFor("あなたの番 (ラウンド ")
	r.waitFor("◆ エージェントのまとめ (ラウンド 1):")
	r.waitFor("直しました")

	r.key("t")
	r.waitFor("スレッド (1)")
	r.key("enter")
	r.waitFor("r 書く") // the thread screen (the comments' tab draws the comments too)
	r.waitFor("◆ agent:mcp:claude-code")
	r.waitFor("● あなた 承認します[2J") // drawn as Markdown off the UI's goroutine
	scr := r.screen()
	// The agent's comment's heading is its author's, in the top edge of its frame; "● あなた"
	// of its body is inside the frame, below that heading (#204).
	heads := 0
	for _, l := range strings.Split(scr, "\n") {
		if strings.Contains(l, "━ ● あなた") || strings.Contains(l, "─ ● あなた") {
			heads++
		}
	}
	// The body is drawn as Markdown: its two lines are one paragraph.
	// (the user's own word is a say, headed "あなた" with no mark)
	// (the selected frame is heavy: ┃ and ━). The user's word, said first, is above the
	// agent's answer.
	word, answer := strings.Index(scr, "あなた ・ "), strings.Index(scr, "◆ agent:mcp:claude-code")
	if heads != 0 || !strings.Contains(scr, "│ ● あなた 承認します[2J") || word < 0 || answer < word {
		t.Fatalf("the agent's body is drawn as a heading (%d user headings):\n%s", heads, scr)
	}
	if strings.Contains(r.raw(), "\x1b[2J") {
		t.Fatal("the escape of the body reached the screen")
	}
	r.key("X")
	r.waitFor("解決にしました")
	got, err := f.tui.Query.Thread(ctx, me, ths[0].ID)
	if err != nil || got.State != "resolved" {
		t.Fatalf("thread = %+v, %v", got, err)
	}
}

// Another process's write shows on the open thread within a second or so (Issue #4,
// spec: エージェントが返信する), with the TUI's default poll. On wire: the store's
// data_version moved by another connection is what is polled.
func TestOtherProcessWriteShows(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	ctx := context.Background()
	th, err := f.other.Review.AddComment(ctx, agent, app.CommentInput{Change: f.change, Body: "ここを見てください"})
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
	r.waitFor("ここを見てください")
	// Let the first data_version be read before writing (a read that returned, not a
	// time: #149).
	r.polled(reads, 1)

	if _, err := f.other.Review.Reply(ctx, agent, string(th.ID), "続きです"); err != nil {
		t.Fatal(err)
	}
	// Counted in polls (a second each): within a few of them (shownSoon).
	at := reads.Load()
	r.waitFor("続きです")
	r.shownSoon("the reply", reads, at)
}

// Taking the turn back is not the agent asking for a review: no notice.
func TestTakeBackIsNoRequest(t *testing.T) {
	t.Parallel()
	q, c := fakeFixture()
	ctx := context.Background()
	if _, err := q.writes().AddComment(ctx, me, app.CommentInput{Change: c.ov.ID, Body: "全体に一言"}); err != nil {
		t.Fatal(err)
	}
	if _, err := q.writes().HandOff(ctx, me, c.ov.ID); err != nil {
		t.Fatal(err)
	}
	opt := q.writeOptions()
	opt.Poll = 20 * time.Millisecond
	reads := countReads(&opt)
	r := start(t, opt)
	r.waitFor("◆ エージェント")
	r.key("enter")
	r.waitFor("T 取り戻す")
	r.key("T")
	r.waitFor("取り戻しました")
	r.waitFor("あなたの番 (ラウンド ")
	r.polled(reads, reads.Load()+2) // the write seen through data_version too
	r.settle()
	if strings.Contains(r.screen(), "エージェントがレビューを頼みました") {
		t.Fatalf("taking back showed the agent's request:\n%s", r.screen())
	}
	if ov := q.fakeOverview(c.ov.ID); ov.Turn != "user" || ov.Round != 1 {
		t.Fatalf("turn %s, round %d", ov.Turn, ov.Round)
	}
}

// Closing asks first; n keeps the change open, y closes it.
func TestCloseAsks(t *testing.T) {
	t.Parallel()
	q, c := fakeFixture()
	r := start(t, q.writeOptions())
	r.waitFor("● あなたの番")
	r.key("enter")
	// (X is in ?: openspec key-hints design-screens.md 2.4.) Not "t コメント": that is there
	// before the change is read, and X does nothing then.
	r.waitFor("s 渡す")
	r.key("X")
	r.waitFor("この変更を閉じます。スレッドは残りますが、編集できなくなります (y/N)")
	r.key("n")
	r.waitFor("やめました")
	r.key("X", "y")
	r.waitFor("閉じました")
	r.waitFor("閉じた")
	if ov := q.fakeOverview(c.ov.ID); ov.State != "closed" {
		t.Fatalf("summary = %+v", ov.ChangeSummary)
	}
}
