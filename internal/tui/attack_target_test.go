package tui

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
	"github.com/amasok/yugao/internal/testsupport/testenv"
	"github.com/amasok/yugao/internal/wire"
)

func lines(n int, f func(i int) string) string {
	var b strings.Builder
	for i := 1; i <= n; i++ {
		b.WriteString(f(i))
		b.WriteByte('\n')
	}
	return b.String()
}

// realModel is a model on the diff screen with what the use cases read for the change.
func realModel(t *testing.T, f *fixture) *Model {
	t.Helper()
	ctx := context.Background()
	m := New(ctx, Options{Poll: -1, Review: f.tui.Review, Query: f.tui.Query})
	m.width, m.height = 100, 40
	m.changeID = f.change
	ov, err := f.tui.Query.Overview(ctx, me, f.change)
	if err != nil {
		t.Fatal(err)
	}
	m.ov = &ov
	d, err := f.tui.Query.Diff(ctx, f.change, "")
	if err != nil {
		t.Fatal(err)
	}
	m.diff = &d
	m.pushView(m.oview)
	m.pushView(m.dview)
	m.dview.clamp(m)
	return m
}

// cursorTo puts the cursor on the line of code with text (by the keys j and k).
func cursorTo(m *Model, text string) {
	press(m, "g", "g")
	for i := 0; i < 100; i++ {
		d := m.dview
		if r := d.rows[d.cursor]; r.kind == rowLine && string(r.line.Text) == text {
			return
		}
		press(m, "j")
	}
	panic("no line " + text)
}

func (m *Model) reread(t *testing.T) {
	t.Helper()
	ov, err := m.opt.Query.Overview(m.ctx, me, m.changeID)
	if err != nil {
		t.Fatal(err)
	}
	m.ov = &ov
	m.ovGen++
	m.dview.clamp(m)
}

// Every line of every kind of file, alone or in a range, makes a position the use case
// accepts: a deleted file, a renamed file with changes, a file without a final newline,
// several hunks, a new file, an empty file, a big file (opened).
func TestEveryTargetIsAccepted(t *testing.T) {
	t.Parallel()
	r := gitfixture.New(t)
	r.Write("mod.go", lines(60, func(i int) string { return fmt.Sprint("m", i) }))
	r.Write("gone.txt", lines(5, func(i int) string { return fmt.Sprint("g", i) }))
	r.Write("old.txt", lines(30, func(i int) string { return fmt.Sprint("o", i) }))
	r.Write("nonl.txt", "a\nb")
	r.Write("allchanged.txt", "x\ny\n")
	r.Commit("base")
	r.Branch("feat/x")
	mod := lines(60, func(i int) string {
		if i == 3 || i == 4 || i == 50 {
			return "CHANGED"
		}
		if i == 30 {
			return "" // a line deleted
		}
		return fmt.Sprint("m", i)
	})
	mod = strings.Replace(mod, "\n\n", "\n", 1)
	r.Write("mod.go", mod)
	r.Git("rm", "-q", "gone.txt")
	r.Git("mv", "old.txt", "new.txt")
	r.Write("new.txt", lines(30, func(i int) string {
		if i == 10 {
			return "changed"
		}
		return fmt.Sprint("o", i)
	}))
	r.Write("nonl.txt", "a\nc")
	r.Write("allchanged.txt", "p\nq\nr\n")
	r.Write("brand.new", "n1\nn2\n")
	r.Write("empty.txt", "")
	r.Write("big.txt", lines(5001, func(i int) string { return "b" }))
	r.Write("bin.dat", "a\x00b\x00\x01\x02")
	r.Commit("many")
	f := openFixture(t, r)
	ctx := context.Background()
	m := realModel(t, f)
	if len(m.diff.Files) < 8 {
		t.Fatalf("files = %d", len(m.diff.Files))
	}
	n := 0
	for fi := range m.diff.Files {
		m.gotoFile(fi)
		file := m.diff.Files[fi]
		if m.dview.rows != nil && len(m.dview.rows) > 0 && m.dview.rows[0].kind == rowLarge {
			press(m, "G")
			if _, _, _, _, bad := m.lineTarget(); bad == "" {
				t.Errorf("%s: a line target on the folded file", file.Path)
			}
			press(m, "g", "g", "enter")
		}
		rows := m.dview.rows
		for i := range rows {
			if rows[i].kind != rowLine {
				continue
			}
			// A single line.
			m.dview.cursor, m.dview.anchor = i, -1
			check := func(what string) {
				path, side, start, line, bad := m.lineTarget()
				if bad != "" {
					t.Errorf("%s %s: %s", file.Path, what, bad)
					return
				}
				n++
				if n%40 != 0 && file.Path == "big.txt" {
					return // the big file: every 40th is enough
				}
				_, err := f.tui.Review.AddComment(ctx, me, app.CommentInput{Change: f.change, Path: path, Side: side, StartLine: start, Line: line, Body: "x"})
				if err != nil {
					t.Errorf("%s %s: target %s %s %d-%d is refused: %v", file.Path, what, path, side, start, line, err)
				}
			}
			check("line " + fmt.Sprint(i))
			// A range from here to each later line of the same hunk (cut short for big files).
			if file.Path == "big.txt" {
				continue
			}
			for j := i + 1; j < len(rows) && rows[j].kind == rowLine && rows[j].hunk == rows[i].hunk; j++ {
				m.dview.anchor, m.dview.cursor = i, j
				check(fmt.Sprintf("range %d-%d", i, j))
			}
		}
	}
	if n < 100 {
		t.Fatalf("only %d targets tried", n)
	}
}

// Inside a hunk, rows of threads between two lines do not break the range, and the range
// is on the same hunk only.
func TestRangeAcrossThreadRows(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	ctx := context.Background()
	if _, err := f.other.Review.AddComment(ctx, agent, app.CommentInput{Change: f.change, Path: "a.go", Side: "RIGHT", StartLine: 3, Line: 3, Body: "間"}); err != nil {
		t.Fatal(err)
	}
	m := realModel(t, f)
	// rows: @@, 1, 2, -3, -4, +three, [thread], +four, 5
	cursorTo(m, "three")
	press(m, "V", "j") // across the thread to +four
	path, side, start, line, bad := m.lineTarget()
	if bad != "" || path != "a.go" || side != "RIGHT" || start != 3 || line != 4 {
		t.Fatalf("target = %s %s %d-%d %q", path, side, start, line, bad)
	}
	if _, err := f.tui.Review.AddComment(ctx, me, app.CommentInput{Change: f.change, Path: path, Side: side, StartLine: start, Line: line, Body: "x"}); err != nil {
		t.Fatal(err)
	}
}

// The cursor stays on the same line of code when another process's thread makes rows
// above it (a read again after data_version changed).
func TestCursorStaysOnLineWhenRowsAppearAbove(t *testing.T) {
	t.Parallel()
	q, c := fakeFixture()
	m := fakeModel(q, c)
	cursorTo(m, "four")
	before := m.dview.rows[m.dview.cursor].line
	if before.Text != "four" {
		t.Fatalf("on %+v", before)
	}
	// Another process's thread on line 1 (TestFakeMatchesWire).
	q.write(c.ov.ID, func(c *fakeChange) {
		c.ov.Threads = append(c.ov.Threads, fakeLineThread("th_1", "a.go", "RIGHT", 1, 1, fakeComment("cm_1", agent, "上に\nできる\n行")))
	})
	m.reread(t)
	d := m.dview
	if r := d.rows[d.cursor]; r.kind != rowLine || r.line.Text != "four" {
		t.Fatalf("the cursor moved off \"four\" to %+v when rows came above it; a comment would go on another line", r)
	}
}

// A range started before another process's thread appears above it stays on its lines.
func TestRangeSurvivesRowsAppearingAbove(t *testing.T) {
	t.Parallel()
	q, c := fakeFixture()
	m := fakeModel(q, c)
	cursorTo(m, "three")
	press(m, "V", "j") // +three..+four
	if _, _, s, l, bad := m.lineTarget(); bad != "" || s != 3 || l != 4 {
		t.Fatalf("before: %d-%d %q", s, l, bad)
	}
	// Another process's thread on line 1 (TestFakeMatchesWire).
	q.write(c.ov.ID, func(c *fakeChange) {
		c.ov.Threads = append(c.ov.Threads, fakeLineThread("th_1", "a.go", "RIGHT", 1, 1, fakeComment("cm_1", agent, "上に\nできる\n行")))
	})
	m.reread(t)
	if _, _, s, l, bad := m.lineTarget(); bad != "" || s != 3 || l != 4 {
		t.Fatalf("after rows came above the range: %d-%d %q", s, l, bad)
	}
}

// The diff on a head that moved: another process pushes a new commit, so the diff is
// read again; the cursor, the range and the screen do not panic or point past the end.
func TestDiffShrinksUnderCursor(t *testing.T) {
	t.Parallel()
	m := fakeModel(fakeFixture())
	press(m, "G", "V", "k")
	small := readmodel.Diff{Files: []readmodel.DiffFile{{Path: "a.go", Status: "modified", Hunks: []readmodel.DiffHunk{{OldStart: 1, OldLines: 1, NewStart: 1, NewLines: 1,
		Lines: []readmodel.DiffLine{{Kind: "context", Old: 1, New: 1, Text: "1"}}}}}}}
	m.Update(readFor(m.ov.BaseOID+".."+m.ov.HeadOID, gitRead{diff: small}))
	press(m, "j", "k", "j", "c")
	_ = screenOf(m)
	m.Update(readFor(m.ov.BaseOID+".."+m.ov.HeadOID, gitRead{diff: readmodel.Diff{}}))
	press(m, "j", "V", "c", "n", "N", "f", "enter")
	_ = screenOf(m)
}

// An empty diff (the head is the base) says so and takes no line comment, but takes a
// comment on the whole change.
func TestEmptyDiff(t *testing.T) {
	t.Parallel()
	r := gitfixture.New(t)
	r.Write("a.go", "1\n")
	r.Commit("base")
	r.Branch("feat/empty")
	r.Write("a.go", "2\n")
	r.Commit("change")
	r.Write("a.go", "1\n")
	r.Commit("revert")
	f := openEmpty(t, r, "feat/empty")
	rr := start(t, f.options())
	rr.waitFor("● あなたの番")
	rr.key("enter")
	rr.waitFor("コミット (2)")
	rr.key("d")
	rr.waitFor("差分がありません")
	rr.key("c")
	rr.waitFor("差分の行の上で c")
	rr.key("n", "N", "V", "j", "k", "G", "g", "g", "enter", "z", "}", "{", "f", "j", "k", "G", "g", "g", "enter", "q")
	rr.key("C")
	rr.waitFor("全体のコメント")
	rr.typeText("全体")
	rr.key("ctrl+s")
	rr.waitFor("会話に置きました") // (one's own change: a talk with the agent)
}

func openEmpty(t *testing.T, r *gitfixture.Repo, head string) *fixture {
	t.Helper()
	f := &fixture{repo: r, env: testenv.New(t)}
	ctx := context.Background()
	var err error
	if f.other, err = wire.Open(ctx, r.Dir, wire.WithEnv(f.env)); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.other.Close() })
	c, err := f.other.Review.StartReview(ctx, agent, app.StartInput{Head: head, Title: "空"})
	if err != nil {
		t.Fatal(err)
	}
	f.change = string(c.ID)
	if f.tui, err = wire.Open(ctx, r.Dir, wire.WithEnv(f.env)); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.tui.Close() })
	return f
}

// The head branch is deleted after the review started: the diff screen says git cannot
// be read, and the TUI keeps going.
func TestHeadBranchDeleted(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.repo.Switch("main")
	f.repo.Git("branch", "-D", "feat/x")
	r := start(t, f.options())
	r.waitFor("● あなたの番")
	r.key("enter")
	r.waitFor("─ 説明 (下書き") // the title shows on the list's rows too (#206)
	r.key("d")
	// The diff is read by oid, so a deleted branch name does not stop it.
	r.waitFor("a.go (1/1)")
	r.key("j", "V", "j", "esc", "1", "C") // 1: the overview's tab
	r.waitFor("全体のコメント")
}
