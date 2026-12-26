package main

import (
	"context"
	"slices"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
	"github.com/amasok/yugao/internal/wire"
)

// seenList is the list of what change head sends, with all of it recorded as seen.
func seenList(t *testing.T, s *wire.Services, head string) readmodel.SendList {
	t.Helper()
	ctx := context.Background()
	board, err := s.Query.Board(ctx, actor.UserTUI)
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(board, func(c readmodel.BoardItem) bool { return c.Head.String() == head })
	if i < 0 {
		t.Fatalf("no %s in %+v", head, board)
	}
	l, err := s.Publish.SendList(ctx, actor.UserTUI, board[i].ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range l.Rows {
		if r.Item != "" {
			if err := s.Review.MarkSendSeen(ctx, actor.UserTUI, board[i].ID, r.Item, r.Digest); err != nil {
				t.Fatal(err)
			}
		}
	}
	if l, err = s.Publish.SendList(ctx, actor.UserTUI, board[i].ID); err != nil {
		t.Fatal(err)
	}
	return l
}

// One pull request put on top of a stack of GitHub's from the list of what to send, with the
// real services under the TUI (openspec/changes/archive/2026-12-26-stack-add-one design.md 2.1): what the row
// says is what GitHub is asked for, and the stack refused, y asks for that alone again.
func TestStackOneEndToEnd(t *testing.T) {
	x := newE2E(t)
	t.Setenv("YUGAO_LANG", "ja")
	i18n.SetDefaultForTests(t, i18n.Ja)
	ctx := context.Background()
	hub := x.fake.ServeStackMakes(x.pulls)
	s := x.open(t, false)

	// feat/x is #1, on top of a stack with #40; feat/y goes on it.
	x.cli(t, "review", "start", "--title", "Spell two", "--body", "Line 2 of a.go")
	if _, err := s.Publish.ApproveAll(ctx, actor.UserTUI, app.SendSelection{Screens: seenList(t, s, "feat/x").Screens()}); err != nil {
		t.Fatal(err)
	}
	if res, err := s.Publish.Send(ctx); err != nil || res.PRNumber != 1 {
		t.Fatalf("send = %+v, %v", res, err)
	}
	x.pulls.Add(fakegithub.PR{Number: 40, Head: "low", Base: "main", Title: "low"})
	x.pulls.SetStack(40, &fakegithub.Stack{Number: 9, Size: 2, Position: 1, Base: "main"})
	x.pulls.SetStack(1, &fakegithub.Stack{Number: 9, Size: 2, Position: 2, Base: "main"})
	x.pulls.EditReview(1, func(d *fakegithub.ReviewData) { d.HeadOID = x.repo.OID("feat/x") })
	x.repo.Git("checkout", "-q", "-b", "feat/y", "feat/x")
	x.repo.Write("b.go", "1\n")
	head := x.repo.Commit("add b.go")
	x.cli(t, "review", "start", "--base", "feat/x", "--title", "Add b", "--body", "b.go")
	x.pulls.EditReview(3, func(d *fakegithub.ReviewData) { d.HeadOID = head })
	hub.Next(fakegithub.StackFault{Status: 422, Message: "refused by the test"})
	seenList(t, s, "feat/y")

	r := x.startTUI(t, s, i18n.Ja)
	r.waitFor("feat/y → feat/x")
	r.key("enter")
	r.waitFor("P PR を出す")
	r.key("P")
	r.waitFor("[✓] stack      #1 の stack に足す (3 枚)")
	r.waitFor("全部見ました")
	r.keyUntil("y", "✗ 失敗: PR は出しました。") // (not in the first second)
	r.waitFor("#1 の stack に足す")
	if asks := hub.Asks(); len(asks) != 1 || asks[0].AddTo != 9 || !slices.Equal(asks[0].Pulls, []int{3}) {
		t.Fatalf("asked %+v", asks)
	}
	r.waitFor("y もう一度 (PR は作り直しません)")
	r.keyUntil("y", "GitHub の stack に入れました")
	if asks := hub.Asks(); len(asks) != 2 || asks[1].AddTo != 9 || !slices.Equal(asks[1].Pulls, []int{3}) || len(x.pulls.Creates()) != 2 {
		t.Errorf("asked %+v, made %+v", asks, x.pulls.Creates())
	}
}
