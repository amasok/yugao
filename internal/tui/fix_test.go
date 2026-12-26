package tui

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// A line comment written on an older diff is refused when the head moved before it was
// saved: the input stays open with what was written (review M2).
func TestLineCommentRefusedAfterHeadMoves(t *testing.T) {
	t.Parallel()
	q, c := fakeFixture()
	ctx := context.Background()
	r := start(t, q.writeOptions())
	r.waitFor("● あなたの番")
	r.key("enter")
	r.waitFor("M a.go  +2 -2")
	r.key("d")
	r.waitFor("+ three")
	r.key("j", "j", "j", "j", "j", "c")
	r.waitFor("a.go の 3 行 (RIGHT) に付けます")
	r.typeText("ここ")

	// The agent moves the head (a new commit and a review request) while the user writes.
	// (wire's refusal of the old head: TestAddCommentHeadOID, and the fakes' is wire's:
	// TestFakeWritesMatchWire.)
	if _, err := q.writes().AddComment(ctx, me, app.CommentInput{Change: c.ov.ID, Body: "全体"}); err != nil {
		t.Fatal(err)
	}
	if _, err := q.writes().HandOff(ctx, me, c.ov.ID); err != nil {
		t.Fatal(err)
	}
	moved := readmodel.DiffFile{Path: "a.go", Status: "modified", Hunks: []readmodel.DiffHunk{{
		OldStart: 1, OldLines: 5, NewStart: 1, NewLines: 6,
		Lines: []readmodel.DiffLine{
			{Kind: "add", New: 1, Text: "0"},
			{Kind: "context", Old: 1, New: 2, Text: "1"},
			{Kind: "context", Old: 2, New: 3, Text: "2"},
			{Kind: "del", Old: 3, Text: "3"},
			{Kind: "del", Old: 4, Text: "4"},
			{Kind: "add", New: 4, Text: "three"},
			{Kind: "add", New: 5, Text: "four"},
			{Kind: "context", Old: 5, New: 6, Text: "5"},
		}}}}
	q.moveHead(c.ov.ID, "3333333333333333333333333333333333333333", []readmodel.DiffFile{moved})
	q.requestReview(c.ov.ID, "直しました")
	r.key("ctrl+s")
	r.waitFor("差分が新しくなりました")
	if !strings.Contains(r.screen(), "┃ ここ") {
		t.Fatalf("the input closed:\n%s", r.screen())
	}
	ths := q.fakeThreads(c.ov.ID)
	for _, th := range ths {
		if th.Anchor != nil {
			t.Fatalf("a line thread was made on the moved head: %+v", th.Anchor)
		}
	}
}

// The use case refuses a line comment whose HeadOID is not the change's head.
func TestAddCommentHeadOID(t *testing.T) {
	t.Parallel()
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
	t.Parallel()
	m := New(context.Background(), Options{Poll: -1})
	newer := item("chg_1", "feat/x", "user", "open", time.Now())
	older := item("chg_1", "feat/x", "agent", "open", time.Now())
	m.Update(boardMsg{readSpan: readSpan{3, 4}, items: []readmodel.BoardItem{newer}})
	m.Update(boardMsg{readSpan: readSpan{1, 2}, items: []readmodel.BoardItem{older}})
	if m.board[0].Turn != "user" || m.banner != "" {
		t.Fatalf("the older read won: turn %s, banner %q", m.board[0].Turn, m.banner)
	}
	m.changeID = "chg_1"
	m.Update(overviewOf("chg_1", readSpan{7, 8}, readmodel.Overview{Body: "新しい"}))
	m.Update(overviewOf("chg_1", readSpan{5, 6}, readmodel.Overview{Body: "古い"}))
	if m.ov.Body != "新しい" {
		t.Fatalf("the older overview won: %q", m.ov.Body)
	}
}

// movingReads gives the store as it is at each read: read n has the text "n".
// The first read runs during, when there is one, before it reads.
type movingReads struct {
	Reads
	n      int
	during func()
}

func (q *movingReads) next() string {
	if f := q.during; f != nil {
		q.during = nil
		f()
	}
	q.n++
	return strconv.Itoa(q.n)
}

func (q *movingReads) Board(context.Context, actor.Actor) ([]readmodel.BoardItem, error) {
	return []readmodel.BoardItem{item("chg_1", q.next(), "user", "open", time.Now())}, nil
}

func (q *movingReads) Overview(context.Context, actor.Actor, string) (readmodel.Overview, error) {
	return readmodel.Overview{Body: termsafe.TextOf(q.next())}, nil
}

func (q *movingReads) FileSeen(context.Context, actor.Actor, string) (map[[32]byte][32]byte, error) {
	return nil, nil
}

// Of two reads on their way, the one asked for first may read the store last (its command
// started late on a busy machine): what it read is the newer, and the other one coming back
// after it does not put the screen back. s right after a sync said there was nothing to
// hand (TestSendPendingFromSettings on macOS).
func TestReadStartedLateIsNewer(t *testing.T) {
	t.Parallel()
	m := New(context.Background(), Options{Poll: -1, SyncPoll: -1, Query: &movingReads{}})
	first, second := m.loadBoard(), m.loadBoard()
	old := second()
	m.Update(first())
	m.Update(old)
	if got := string(m.board[0].Head); got != "2" {
		t.Errorf("the list shows read %s, want 2", got)
	}

	m.opt.Query, m.changeID = &movingReads{}, "chg_1"
	first, second = m.loadOverview(), m.loadOverview()
	old = second()
	m.Update(first())
	m.Update(old)
	if m.ov.Body != "2" {
		t.Errorf("the overview shows read %s, want 2", m.ov.Body)
	}
}

// A read that begins after another and reads the store before it (the other waited for a
// connection), coming back last, does not put the screen back either: the store is read
// again, and that read is shown.
func TestReadsAtOnceAreReadAgain(t *testing.T) {
	t.Parallel()
	q := &movingReads{}
	m := New(context.Background(), Options{Poll: -1, SyncPoll: -1, Query: q})
	var old tea.Msg
	q.during = func() { old = m.loadBoard()() }
	m.Update(m.loadBoard()())
	_, again := m.update(old)
	if got := string(m.board[0].Head); got != "2" || again == nil {
		t.Fatalf("the list shows read %s, want 2 (read again: %v)", got, again != nil)
	}
	m.Update(again())
	if got := string(m.board[0].Head); got != "3" {
		t.Errorf("the list shows read %s, want the one read again", got)
	}

	q = &movingReads{}
	m.opt.Query, m.changeID = q, "chg_1"
	q.during = func() { old = m.loadOverview()() }
	m.Update(m.loadOverview()())
	_, again = m.update(old)
	if m.ov.Body != "2" || again == nil {
		t.Fatalf("the overview shows read %s, want 2 (read again: %v)", m.ov.Body, again != nil)
	}
	m.Update(again())
	if m.ov.Body != "3" {
		t.Errorf("the overview shows read %s, want the one read again", m.ov.Body)
	}
}

// Tabs written in the editor or in a draft stay in the body; opening a draft with tabs
// and leaving it as it is asks nothing (review M4).
func TestTabsStay(t *testing.T) {
	t.Parallel()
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
	t.Parallel()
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

// A new diff with a file added before the one on the screen keeps the screen on the same
// file and drops the range (its lines are another diff's).
func TestNewDiffKeepsFileDropsRange(t *testing.T) {
	t.Parallel()
	m := diffModel([]readmodel.DiffFile{sampleFile()})
	m.ov.BaseOID, m.ov.HeadOID = "b1", "h1"
	press(m, "j", "j", "j", "j", "j", "V", "j")
	if m.dview.anchor < 0 {
		t.Fatal("no range")
	}
	other := sampleFile()
	other.Path = "0.go"
	m.ov.HeadOID = "h2"
	m.Update(readFor("b1..h2", gitRead{diff: readmodel.Diff{BaseOID: "b1", HeadOID: "h2", Files: []readmodel.DiffFile{other, sampleFile()}}}))
	if f := m.diffFile(); f == nil || f.Path != "a.go" {
		t.Fatalf("the screen moved to %+v", f)
	}
	if m.dview.anchor != -1 || !strings.Contains(m.status, "範囲をやめました") {
		t.Fatalf("anchor %d, status %q", m.dview.anchor, m.status)
	}
	// A file that is gone: the screen shows another file, without the range.
	m.dview.anchor = -1
	press(m, "j", "V")
	m.ov.HeadOID = "h3"
	m.Update(readFor("b1..h3", gitRead{diff: readmodel.Diff{BaseOID: "b1", HeadOID: "h3", Files: []readmodel.DiffFile{other}}}))
	if m.dview.anchor != -1 {
		t.Fatalf("the range stayed on another file: %d", m.dview.anchor)
	}
}

// The list keeps the cursor on its change when the order changes.
func TestListCursorFollowsChange(t *testing.T) {
	t.Parallel()
	now := time.Now()
	m := New(context.Background(), Options{Poll: -1})
	m.gotBoard([]readmodel.BoardItem{item("chg_a", "a", "user", "open", now), item("chg_b", "b", "user", "open", now.Add(-time.Hour))})
	press(m, "j")
	m.gotBoard([]readmodel.BoardItem{item("chg_a", "a", "user", "open", now.Add(-2*time.Hour)), item("chg_b", "b", "user", "open", now.Add(-time.Hour))})
	if rows := m.theList().rows(m); rows[m.theList().cursor].item.ID != "chg_b" {
		t.Fatalf("cursor on %s", rows[m.theList().cursor].item.ID)
	}
}
