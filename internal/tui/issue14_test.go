package tui

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/readmodel"
)

// Issue #14: the user hands a comment off with s, the agent marks the thread addressed and
// asks for a review. The status no longer says it was handed off, and the overview counts
// the thread as addressed, as the CLI does, not as unresolved.
func TestHandOffAddressedAndRequested(t *testing.T) {
	t.Parallel()
	q, c := fakeFixture()
	ctx := context.Background()
	th, err := q.writes().AddComment(ctx, me, app.CommentInput{Change: c.ov.ID, Body: "全体に一言"})
	if err != nil {
		t.Fatal(err)
	}
	opt := q.writeOptions()
	board := &boardTurns{Reads: opt.Query}
	opt.Query = board
	r := start(t, opt)
	r.waitFor("● あなたの番")
	r.key("enter")
	r.waitFor("スレッド (")
	r.key("s")
	r.waitFor("を渡します。よろしいですか (y/N)")
	r.key("y")
	r.waitFor("エージェントに渡しました")
	// The agent asks once the TUI's list has seen the agent's turn (the TUI tells of the
	// turn coming back, from its list): on the fakes the agent's writes come right after
	// the hand-off, before the list's next read, which no agent is fast enough to do.
	r.waitUntil("the list on the agent's turn", screenWait, func(string) bool { return board.agent.Load() })

	if err := q.markAddressed(string(th.ID), "直しました"); err != nil {
		t.Fatal(err)
	}
	q.requestReview(c.ov.ID, "見てください")
	r.waitFor("エージェントがレビューを頼みました")
	r.waitFor("スレッド (未解決 0・対応済み 1 / 全 1)")
	if s := r.screen(); strings.Contains(s, "エージェントに渡しました") {
		t.Errorf("the status still says it was handed off:\n%s", s)
	}
}

// boardTurns notes that the list was read with a change on the agent's turn.
type boardTurns struct {
	Reads
	agent atomic.Bool
}

func (b *boardTurns) Board(ctx context.Context, viewer actor.Actor) ([]readmodel.BoardItem, error) {
	items, err := b.Reads.Board(ctx, viewer)
	for _, it := range items {
		if it.Turn == "agent" {
			b.agent.Store(true)
		}
	}
	return items, err
}

// An error in the status stays when the agent asks for a review: the user has not seen it.
func TestRequestKeepsError(t *testing.T) {
	t.Parallel()
	m := &Model{lastTurn: map[string]string{"c1": "agent"}, tookBack: map[string]bool{}}
	m.setStatus("エージェントに渡しました")
	m.handedOff = m.status // as the hand-off's write puts it
	m.gotBoard([]readmodel.BoardItem{{ChangeSummary: readmodel.ChangeSummary{ID: "c1", Turn: "user", State: "open"}}})
	if m.status != "" || m.banner == "" {
		t.Errorf("status %q, banner %q", m.status, m.banner)
	}
	m.lastTurn["c1"] = "agent"
	m.status, m.isErr = "書けませんでした", true
	m.gotBoard([]readmodel.BoardItem{{ChangeSummary: readmodel.ChangeSummary{ID: "c1", Turn: "user", State: "open"}}})
	if m.status != "書けませんでした" {
		t.Errorf("the error went: %q", m.status)
	}
	// Other news (another change's pull request) stays too.
	m.lastTurn["c1"] = "agent"
	m.setStatus("PR #3 を作りました")
	m.gotBoard([]readmodel.BoardItem{{ChangeSummary: readmodel.ChangeSummary{ID: "c1", Turn: "user", State: "open"}}})
	if m.status != "PR #3 を作りました" {
		t.Errorf("other news went: %q", m.status)
	}
	// Told by value, not by its words: the same words put by anything but the hand-off's
	// write stay (#46 stage 11.3).
	m.lastTurn["c1"] = "agent"
	m.setStatus(tHandedOff.In(m.lang))
	m.gotBoard([]readmodel.BoardItem{{ChangeSummary: readmodel.ChangeSummary{ID: "c1", Turn: "user", State: "open"}}})
	if m.status != tHandedOff.In(m.lang) {
		t.Errorf("a status of the same words, not the hand-off's, went: %q", m.status)
	}
}

// The progress of the outbox says each thing once: a message that is what the progress line
// already says, or that two operations share, is not repeated under it.
func TestOutboxNotesOnce(t *testing.T) {
	t.Parallel()
	m := &Model{ov: &readmodel.Overview{Outbox: []readmodel.PublishOp{
		{Kind: "push_branch", State: "failed", Message: "GitHub につながりません"},
		{Kind: "create_pr", State: "pending", Verify: true, Message: "送れたか分からないので確かめています", Warning: "w"},
		{Kind: "create_pr", State: "failed", Message: "GitHub につながりません", Warning: "w"},
	}}}
	s := strings.Join(m.overviewOutbox(200), "\n")
	for _, want := range []string{"送れたか分からないので確かめています", "GitHub につながりません", "⚠ w"} {
		if n := strings.Count(s, want); n != 1 {
			t.Errorf("%q %d times:\n%s", want, n, s)
		}
	}
}
