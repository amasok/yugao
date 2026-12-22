package app

// OriginCode and HeadCode on a real repository (openspec/changes/archive/2026-12-22-review-layout
// design-diff.md 2.5・2.6): the lines a thread was made on, and the head's lines of a thread
// outside the diff, read through the same checks.

import (
	"context"
	"strconv"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/gitrepo"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/testsupport/testenv"
)

// codeThread is where the line thread of x is set to point (columns of threads) and the
// change's head.
type codeThread struct {
	side              string
	path              string
	start, line       int
	commit, base      string
	curPath           string
	curStart, curLine int
	outdated          bool
	head              string
}

// setCode points x's line thread and change as th says and makes the Query on x's
// repository.
func (x *realTouch) setCode(th codeThread) {
	x.t.Helper()
	db := x.f.db(x.t)
	out := 0
	if th.outdated {
		out = 1
	}
	var cur, curStart, curLine any // NULL: no place now
	if th.curPath != "" {
		cur, curStart, curLine = th.curPath, th.curStart, th.curLine
	}
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{`UPDATE threads SET side = ?, path = ?, start_line = ?, line = ?, commit_oid = ?, base_oid = ?, cur_path = ?,
		  cur_start_line = ?, cur_line = ?, outdated = ? WHERE id = ?`,
			[]any{th.side, th.path, th.start, th.line, th.commit, th.base, cur, curStart, curLine, out, x.thread}},
		{`UPDATE changes SET head_oid = ?`, []any{th.head}},
	} {
		if _, err := db.Exec(q.sql, q.args...); err != nil {
			x.t.Fatalf("%s: %v", q.sql, err)
		}
	}
	g, err := gitrepo.Open(context.Background(), testenv.New(x.t), x.r.Dir)
	if err != nil {
		x.t.Fatal(err)
	}
	x.f.reopen(x.t)
	_, x.q = New(testStore{x.f.st}, g, x.f.clock, fakeLinks{})
}

func (x *realTouch) origin() readmodel.OriginCode {
	x.t.Helper()
	c, err := x.q.OriginCode(context.Background(), pubUser, x.thread)
	if err != nil {
		x.t.Fatal(err)
	}
	return c
}

func (x *realTouch) headCode() readmodel.OriginCode {
	x.t.Helper()
	c, err := x.q.HeadCode(context.Background(), pubUser, x.thread)
	if err != nil {
		x.t.Fatal(err)
	}
	return c
}

// codeText is c's lines as "n:text" ("*" before a target's), or its Missing.
func codeText(c readmodel.OriginCode) string {
	if c.Missing != "" {
		return "missing: " + c.Missing
	}
	var out []string
	for _, l := range c.Lines {
		s := strconv.Itoa(l.N) + ":" + string(l.Text)
		if l.Target {
			s = "*" + s
		}
		out = append(out, s)
	}
	return strings.Join(out, " ")
}

// A RIGHT thread's lines where it was made are its commit's (two before it), not the
// head's; the head's lines of its place now are the head's, the range's last 6.
func TestOriginAndHeadCodeRight(t *testing.T) {
	t.Parallel()
	x := newRealTouch(t)
	made := x.r.Head()
	x.r.Write("a.go", numbered(40, map[int]string{6: "HEAD SIX", 12: "HEAD TWELVE"}))
	head := x.r.Commit("head")
	x.setCode(codeThread{side: "RIGHT", path: "a.go", start: 5, line: 6, commit: made, curPath: "a.go", curStart: 12, curLine: 12, head: head})
	if got, want := codeText(x.origin()), "3:line 3 4:line 4 *5:line 5 *6:line 6"; got != want {
		t.Errorf("OriginCode = %q, want %q", got, want)
	}
	if got, want := codeText(x.headCode()), "*12:HEAD TWELVE"; got != want {
		t.Errorf("HeadCode = %q, want %q", got, want)
	}
	// A range of 10 lines: the last 6, up to its line.
	x.setCode(codeThread{side: "RIGHT", path: "a.go", start: 5, line: 6, commit: made, curPath: "a.go", curStart: 3, curLine: 12, head: head})
	if got, want := codeText(x.headCode()), "*7:line 7 *8:line 8 *9:line 9 *10:line 10 *11:line 11 *12:HEAD TWELVE"; got != want {
		t.Errorf("HeadCode of a range = %q, want %q", got, want)
	}
	// A range of 2 lines: both.
	x.setCode(codeThread{side: "RIGHT", path: "a.go", start: 5, line: 6, commit: made, curPath: "a.go", curStart: 5, curLine: 6, head: head})
	if got, want := codeText(x.headCode()), "*5:line 5 *6:HEAD SIX"; got != want {
		t.Errorf("HeadCode of 2 lines = %q, want %q", got, want)
	}
}

// A LEFT thread's lines are the base's (a renamed file by its old name); it has no lines on
// the head.
func TestOriginAndHeadCodeLeftRenamed(t *testing.T) {
	t.Parallel()
	x := newRealTouch(t)
	x.r.Write("old.go", numbered(20, map[int]string{4: "OLD FOUR"}))
	base := x.r.Commit("old")
	x.r.Git("mv", "old.go", "new.go")
	x.r.Write("new.go", numbered(20, map[int]string{4: "NEW FOUR", 9: "NEW NINE"}))
	head := x.r.Commit("rename")
	x.setCode(codeThread{side: "LEFT", path: "new.go", start: 4, line: 4, commit: head, base: base, curPath: "new.go", curStart: 4, curLine: 4, head: head})
	if got, want := codeText(x.origin()), "2:line 2 3:line 3 *4:OLD FOUR"; got != want {
		t.Errorf("OriginCode of the LEFT line = %q, want %q", got, want)
	}
	if c := x.headCode(); len(c.Lines) != 0 || c.Missing != "" {
		t.Errorf("HeadCode of a LEFT thread = %q", codeText(c))
	}
	// RIGHT on the renamed file: the commit's new name, and the head's.
	x.setCode(codeThread{side: "RIGHT", path: "new.go", start: 9, line: 9, commit: head, curPath: "new.go", curStart: 9, curLine: 9, head: head})
	if got, want := codeText(x.origin()), "7:line 7 8:line 8 *9:NEW NINE"; got != want {
		t.Errorf("OriginCode of the renamed file = %q, want %q", got, want)
	}
	if got, want := codeText(x.headCode()), "*9:NEW NINE"; got != want {
		t.Errorf("HeadCode of the renamed file = %q, want %q", got, want)
	}
}

// What HeadCode does not read, and why: an outdated thread (no place on the head) has
// nothing; a head not here, a file not there, a line past the file's end, a binary file and
// one over 1 MiB say so; a path of the record that leaves the tree is not read.
func TestHeadCodeMissing(t *testing.T) {
	t.Parallel()
	x := newRealTouch(t)
	x.r.Write("bin.dat", "line 1\nline\x002\n")
	x.r.Write("big.go", strings.Repeat("x", maxOriginFile)+"\n")
	head := x.r.Commit("more")
	ja := func(tx i18n.Text) string { return "missing: " + tx.In(i18n.Default()) }
	for _, tc := range []struct {
		name string
		th   codeThread
		want string
	}{
		{"outdated", codeThread{side: "RIGHT", path: "a.go", start: 3, line: 3, commit: head, curPath: "a.go", curStart: 3, curLine: 3, outdated: true, head: head}, ""},
		{"no place now", codeThread{side: "RIGHT", path: "a.go", start: 3, line: 3, commit: head, head: head}, ""},
		{"head not here", codeThread{side: "RIGHT", path: "a.go", start: 3, line: 3, commit: head, curPath: "a.go", curStart: 3, curLine: 3,
			head: strings.Repeat("e", 40)}, ja(tHeadNoCommit)},
		{"no file", codeThread{side: "RIGHT", path: "a.go", start: 3, line: 3, commit: head, curPath: "gone.go", curStart: 3, curLine: 3, head: head}, ja(tHeadNoFile)},
		{"out of the tree", codeThread{side: "RIGHT", path: "a.go", start: 3, line: 3, commit: head, curPath: "../a.go", curStart: 3, curLine: 3, head: head}, ja(tHeadNoFile)},
		{"past the end", codeThread{side: "RIGHT", path: "a.go", start: 3, line: 3, commit: head, curPath: "a.go", curStart: 41, curLine: 41, head: head}, ja(tHeadNoLine)},
		{"line 0", codeThread{side: "RIGHT", path: "a.go", start: 3, line: 3, commit: head, curPath: "a.go", curStart: 0, curLine: 0, head: head}, ja(tHeadNoLine)},
		{"binary", codeThread{side: "RIGHT", path: "a.go", start: 3, line: 3, commit: head, curPath: "bin.dat", curStart: 1, curLine: 1, head: head}, ja(tOriginBinary)},
		{"too large", codeThread{side: "RIGHT", path: "a.go", start: 3, line: 3, commit: head, curPath: "big.go", curStart: 1, curLine: 1, head: head}, ja(tOriginTooLarge)},
	} {
		x.setCode(tc.th)
		if got := codeText(x.headCode()); got != tc.want {
			t.Errorf("%s: HeadCode = %q, want %q", tc.name, got, tc.want)
		}
	}
	// OriginCode says a binary file is one, too.
	x.setCode(codeThread{side: "RIGHT", path: "bin.dat", start: 1, line: 1, commit: head, head: head})
	if got, want := codeText(x.origin()), ja(tOriginBinary); got != want {
		t.Errorf("OriginCode of a binary file = %q, want %q", got, want)
	}
}

// The head's text is shown safe: a control character in the file is not given as it is.
func TestHeadCodeTermsafe(t *testing.T) {
	t.Parallel()
	x := newRealTouch(t)
	x.r.Write("a.go", "ok\nevil \x1b]0;title\x07 ‮ here\n")
	head := x.r.Commit("evil")
	x.setCode(codeThread{side: "RIGHT", path: "a.go", start: 2, line: 2, commit: head, curPath: "a.go", curStart: 2, curLine: 2, head: head})
	c := x.headCode()
	if len(c.Lines) != 1 || strings.ContainsAny(string(c.Lines[0].Text), "\x1b\x07‮") {
		t.Errorf("HeadCode gives the control characters: %q", codeText(c))
	}
}
