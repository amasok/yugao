package tui

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/readmodel"
)

// A line comment written on an older diff is refused when the head moved before it was
// saved: the input stays open with what was written (review M2).
func TestLineCommentRefusedAfterHeadMoves(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	r := start(t, f.options())
	r.waitFor("● あなたの番")
	r.key("enter")
	r.waitFor("M a.go  +2 -2")
	r.key("d")
	r.waitFor("+ three")
	r.key("j", "j", "j", "j", "j", "c")
	r.waitFor("a.go の 3 行 (RIGHT) に付けます")
	r.typeText("ここ")

	// The agent moves the head (a new commit and a review request) while the user writes.
	if _, err := f.tui.Review.AddComment(ctx, me, app.CommentInput{Change: f.change, Body: "全体"}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.tui.Review.HandOff(ctx, me, f.change); err != nil {
		t.Fatal(err)
	}
	f.repo.Write("a.go", "0\n1\n2\nthree\nfour\n5\n")
	f.repo.Commit("one more line on top")
	if _, err := f.other.Review.RequestReview(ctx, agent, f.change, "直しました"); err != nil {
		t.Fatal(err)
	}
	r.key("ctrl+s")
	r.waitFor("差分が新しくなりました")
	if !strings.Contains(r.screen(), "┃ ここ") {
		t.Fatalf("the input closed:\n%s", r.screen())
	}
	ths, err := f.tui.Query.Threads(ctx, me, f.change, app.ThreadFilter{State: "all"})
	if err != nil {
		t.Fatal(err)
	}
	for _, th := range ths {
		if th.Anchor != nil {
			t.Fatalf("a line thread was made on the moved head: %+v", th.Anchor)
		}
	}
}

// The use case refuses a line comment whose HeadOID is not the change's head.
func TestAddCommentHeadOID(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	in := app.CommentInput{Change: f.change, Body: "x", Path: "a.go", Line: 3, HeadOID: strings.Repeat("0", 40)}
	if _, err := f.tui.Review.AddComment(ctx, me, in); !errors.Is(err, app.ErrDiffMoved) {
		t.Fatalf("err = %v", err)
	}
	in.HeadOID = f.repo.OID("feat/x")
	if _, err := f.tui.Review.AddComment(ctx, me, in); err != nil {
		t.Fatal(err)
	}
}

// An older read that ends after a newer one does not put the screen back (review M3).
func TestOlderReadIsDropped(t *testing.T) {
	m := New(context.Background(), Options{Poll: -1})
	newer := item("chg_1", "feat/x", "user", "open", time.Now())
	older := item("chg_1", "feat/x", "agent", "open", time.Now())
	m.Update(boardMsg{seq: 2, items: []readmodel.BoardItem{newer}})
	m.Update(boardMsg{seq: 1, items: []readmodel.BoardItem{older}})
	if m.board[0].Turn != "user" || m.banner != "" {
		t.Fatalf("the older read won: turn %s, banner %q", m.board[0].Turn, m.banner)
	}
	m.changeID = "chg_1"
	m.Update(overviewMsg{seq: 4, id: "chg_1", ov: readmodel.Overview{Body: "新しい"}})
	m.Update(overviewMsg{seq: 3, id: "chg_1", ov: readmodel.Overview{Body: "古い"}})
	if m.ov.Body != "新しい" {
		t.Fatalf("the older overview won: %q", m.ov.Body)
	}
}

// Tabs written in the editor or in a draft stay in the body; opening a draft with tabs
// and leaving it as it is asks nothing (review M4).
func TestTabsStay(t *testing.T) {
	m := diffModel([]readmodel.DiffFile{sampleFile()})
	m.openInput(inputState{kind: inEdit, comment: "cm_x", initial: "func f() {\n\treturn\n}"})
	if got := m.input.body(); got != "func f() {\n\treturn\n}" {
		t.Fatalf("body = %q", got)
	}
	m.Update(keyMsg("esc"))
	if m.input != nil {
		t.Fatal("esc on an unchanged draft with tabs asked")
	}
	m.Update(keyMsg("C"))
	m.input.setText("a\tb")
	if m.input.body() != "a\tb" {
		t.Fatalf("body = %q", m.input.body())
	}
	m.Update(keyMsg("x"))
	if b := m.input.body(); !strings.HasSuffix(b, "x") {
		t.Fatalf("typing is lost: %q", b)
	}
}

// ctrl+c with something written asks first.
func TestCtrlCAsksWithInput(t *testing.T) {
	m := diffModel([]readmodel.DiffFile{sampleFile()})
	m.Update(keyMsg("C"))
	m.Update(keyMsg("a"))
	if _, cmd := m.Update(keyMsg("ctrl+c")); cmd != nil || !strings.Contains(screenOf(m), "書きかけを捨てて終わりますか (y/N)") {
		t.Fatalf("ctrl+c did not ask:\n%s", screenOf(m))
	}
	m.Update(keyMsg("n"))
	if m.input == nil || m.input.body() != "a" {
		t.Fatal("n dropped the input")
	}
}

// The list keeps the cursor on its change when the order changes.
func TestListCursorFollowsChange(t *testing.T) {
	now := time.Now()
	m := New(context.Background(), Options{Poll: -1})
	m.gotBoard([]readmodel.BoardItem{item("chg_a", "a", "user", "open", now), item("chg_b", "b", "user", "open", now.Add(-time.Hour))})
	press(m, "j")
	m.gotBoard([]readmodel.BoardItem{item("chg_a", "a", "user", "open", now.Add(-2*time.Hour)), item("chg_b", "b", "user", "open", now.Add(-time.Hour))})
	if rows := m.list.rows(m); rows[m.list.cursor].item.ID != "chg_b" {
		t.Fatalf("cursor on %s", rows[m.list.cursor].item.ID)
	}
}
