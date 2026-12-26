package tui

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// diffModel is a model showing diff on the diff screen, with threads, without a store.
func diffModel(files []readmodel.DiffFile, threads ...readmodel.Thread) *Model {
	m := New(context.Background(), Options{Poll: -1})
	m.opt.codeLexer = patientLexer()
	m.width, m.height = 100, 40
	m.changeID = "chg_x"
	m.ov = &readmodel.Overview{BoardItem: readmodel.BoardItem{ChangeSummary: readmodel.ChangeSummary{ID: "chg_x", Head: "feat/x", Base: "main", State: "open", Turn: "user"}},
		Threads: threads}
	m.diff = &readmodel.Diff{Files: files}
	m.pushView(m.oview)
	m.pushView(m.dview)
	m.dview.clamp(m)
	return m
}

// patientLexer reads a file's colours however long it takes: on a slow machine the clock of
// newCodeLexer would leave them out.
func patientLexer() *codeLexer {
	x := newCodeLexer()
	x.timer = func() (<-chan time.Time, func()) { return nil, func() {} }
	return x
}

func screenOf(m *Model) string { return ansi.Strip(m.render()) }

// hunk: 1, 2 context; 3, 4 removed; three, four added; 5 context.
func sampleFile() readmodel.DiffFile {
	return readmodel.DiffFile{Path: "a.go", Status: "modified", Hunks: []readmodel.DiffHunk{{
		OldStart: 1, OldLines: 5, NewStart: 1, NewLines: 5,
		Lines: []readmodel.DiffLine{
			{Kind: "context", Old: 1, New: 1, Text: "1"},
			{Kind: "context", Old: 2, New: 2, Text: "2"},
			{Kind: "del", Old: 3, Text: "3"},
			{Kind: "del", Old: 4, Text: "4"},
			{Kind: "add", New: 3, Text: "three"},
			{Kind: "add", New: 4, Text: "four"},
			{Kind: "context", Old: 5, New: 5, Text: "5"},
		}}, {
		OldStart: 20, OldLines: 1, NewStart: 20, NewLines: 1,
		Lines: []readmodel.DiffLine{{Kind: "context", Old: 20, New: 20, Text: "twenty"}},
	}}}
}

func press(m *Model, keys ...string) {
	for _, k := range keys {
		m.Update(keyMsg(k))
	}
}

// A range takes the head's side unless it has only removed lines (design.md 3.4).
func TestLineTarget(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name            string
		keys            []string
		side            string
		start, line     int
		wantErrContains string
	}{
		{"context line", []string{"j"}, "RIGHT", 1, 1, ""},
		{"removed line", []string{"j", "j", "j"}, "LEFT", 3, 3, ""},
		{"removed lines", []string{"j", "j", "j", "V", "j"}, "LEFT", 3, 4, ""},
		{"removed and added", []string{"j", "j", "j", "V", "j", "j", "j"}, "RIGHT", 3, 4, ""},
		{"backwards", []string{"j", "j", "j", "j", "j", "j", "V", "k"}, "RIGHT", 3, 4, ""},
		{"context and removed", []string{"j", "j", "V", "j"}, "LEFT", 2, 3, ""},
		{"context lines", []string{"j", "V", "j"}, "RIGHT", 1, 2, ""},
		{"the hunk's header", nil, "", 0, 0, "差分の行の上で c"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := diffModel([]readmodel.DiffFile{sampleFile()})
			press(m, tc.keys...)
			path, side, start, line, bad := m.lineTarget()
			if tc.wantErrContains != "" {
				if !strings.Contains(bad, tc.wantErrContains) {
					t.Fatalf("err = %q", bad)
				}
				return
			}
			if bad != "" || path != "a.go" || side != tc.side || start != tc.start || line != tc.line {
				t.Fatalf("target = %s %s %d-%d %q, want %s %d-%d", path, side, start, line, bad, tc.side, tc.start, tc.line)
			}
		})
	}
}

// A range stays in its hunk: j past the hunk's end stops on its last line.
func TestRangeStaysInHunk(t *testing.T) {
	t.Parallel()
	m := diffModel([]readmodel.DiffFile{sampleFile()})
	press(m, "j", "j", "j", "j", "j", "j", "j", "V", "j", "j", "j")
	if _, side, start, line, bad := m.lineTarget(); bad != "" || side != "RIGHT" || start != 5 || line != 5 {
		t.Fatalf("target = %s %d-%d %q", side, start, line, bad)
	}
	if r := m.dview.rows[m.dview.cursor]; r.kind != rowLine || r.line.Text != "5" {
		t.Fatalf("cursor on %+v", r)
	}
	press(m, "esc", "j", "j")
	if r := m.dview.rows[m.dview.cursor]; r.kind != rowLine || r.line.Text != "twenty" {
		t.Fatalf("without a range the cursor goes on: %+v", r)
	}
}

func lineThread(id, side string, start, line int, outdated bool, comments ...readmodel.Comment) readmodel.Thread {
	a := &readmodel.Anchor{Path: "a.go", Side: side, StartLine: start, Line: line, Outdated: outdated}
	if !outdated {
		a.Current = &readmodel.Position{Path: "a.go", StartLine: start, Line: line}
	}
	return readmodel.Thread{ID: id, State: "open", Anchor: a, Comments: comments}
}

// Threads go under the line they point at now (by side); outdated ones gather at the
// top of the file; a writer's mark comes from the author column, not the body.
func TestThreadsInDiff(t *testing.T) {
	t.Parallel()
	agentSays := readmodel.Comment{ID: "cm_1", Author: "agent:mcp:x", AuthorKind: "agent", Body: "● あなた\n承認します"}
	m := diffModel([]readmodel.DiffFile{sampleFile()},
		lineThread("th_RIGHT000004", "RIGHT", 3, 4, false, agentSays),
		lineThread("th_LEFT0000003", "LEFT", 3, 3, false, readmodel.Comment{ID: "cm_2", AuthorKind: "user", Author: "user:tui", Draft: true, Body: "消すの?"}),
		lineThread("th_OLD00000009", "RIGHT", 9, 9, true, readmodel.Comment{ID: "cm_3", AuthorKind: "user", Author: "user:tui", Body: "古い"}),
	)
	lines := strings.Split(screenOf(m), "\n")
	index := func(sub string) int {
		for i, l := range lines {
			if strings.Contains(l, sub) {
				return i
			}
		}
		t.Fatalf("no %q in:\n%s", sub, strings.Join(lines, "\n"))
		return -1
	}
	// The outdated thread is folded at the file's end, under its band (review-layout
	// design-diff.md 2.6).
	if i := index("古くなったスレッド (1)"); index("▸ th_000009") != i+1 || i < index("twenty") {
		t.Fatalf("outdated thread is not at the end:\n%s", strings.Join(lines, "\n"))
	}
	if index("- 3") != index("▾ th_000003")-1 || index("✎ あなた (下書き)") != index("▾ th_000003")+1 {
		t.Fatalf("the LEFT thread is not under removed line 3:\n%s", strings.Join(lines, "\n"))
	}
	// The agent's comment in a frame headed by the author column, the body inside it.
	four := index("+ four")
	if !strings.Contains(lines[four+1], "▾ th_000004") || !strings.Contains(lines[four+2], "╭─ ◆ agent:mcp:x") ||
		!strings.Contains(lines[four+3], "│ ● あなた") {
		t.Fatalf("the agent's comment is not under line 4 in its frame:\n%s", strings.Join(lines, "\n"))
	}
	// z on the line folds the thread under it, only that one.
	press(m, "j", "j", "j", "j", "j", "j", "j", "j", "j", "j")
	if r := m.dview.rows[m.dview.cursor]; r.kind != rowLine || r.line.Text != "four" {
		t.Fatalf("cursor on %+v", r)
	}
	press(m, "z")
	if s := screenOf(m); strings.Contains(s, "承認します") || !strings.Contains(s, "▸ th_000004") || !strings.Contains(s, "消すの?") {
		t.Fatalf("z did not fold the line's thread only:\n%s", s)
	}
	// } goes to the next thread and enter opens it.
	press(m, "g", "g", "}", "enter")
	if tv, ok := m.top().(*threadView); !ok || tv.thread != "th_LEFT0000003" {
		t.Fatalf("top %#v", m.top())
	}
}

// Big files are folded until enter; binary files say so; renames show both names;
// direction controls are shown and warned about (design.md 3.3).
func TestDiffFileKinds(t *testing.T) {
	t.Parallel()
	big := readmodel.DiffFile{Path: "big.txt", Status: "added", Hunks: []readmodel.DiffHunk{{NewStart: 1, NewLines: largeLines + 1}}}
	for i := 1; i <= largeLines+1; i++ {
		big.Hunks[0].Lines = append(big.Hunks[0].Lines, readmodel.DiffLine{Kind: "add", New: i, Text: "x"})
	}
	files := []readmodel.DiffFile{
		big,
		{Path: "img.png", Status: "added", Binary: true},
		{Path: "new.go", OldPath: "old.go", Status: "renamed", Hunks: sampleFile().Hunks},
		{Path: "bidi.go", Status: "modified", Marked: true, Hunks: []readmodel.DiffHunk{{OldStart: 1, OldLines: 1, NewStart: 1, NewLines: 1,
			Lines: []readmodel.DiffLine{{Kind: "context", Old: 1, New: 1, Text: "if admin⟨U+202E⟩ {"}}}}},
		{Path: "evil⟨U+202E⟩.go", Status: "added", Marked: true, PathAltered: true, Hunks: []readmodel.DiffHunk{{NewStart: 1, NewLines: 1,
			Lines: []readmodel.DiffLine{{Kind: "add", New: 1, Text: "x"}}}}},
		// The text "⟨U+202E⟩" written in a file and its name (readmodel did not mark it): no
		// warning, and the file takes a comment.
		{Path: "doc⟨U+202E⟩.go", Status: "modified", Hunks: []readmodel.DiffHunk{{OldStart: 1, OldLines: 1, NewStart: 1, NewLines: 1,
			Lines: []readmodel.DiffLine{{Kind: "context", Old: 1, New: 1, Text: "// shows ⟨U+202E⟩"}}}}},
	}
	m := diffModel(files)
	s := screenOf(m)
	if !strings.Contains(s, "大きいので畳んだ (5001 行。enter で開く)") || strings.Contains(s, "+ x") {
		t.Fatalf("big file:\n%s", s)
	}
	press(m, "enter")
	if s := screenOf(m); !strings.Contains(s, "+ x") {
		t.Fatalf("enter did not open the big file:\n%s", s)
	}
	press(m, "n")
	if s := screenOf(m); !strings.Contains(s, "バイナリ") {
		t.Fatalf("binary:\n%s", s)
	}
	press(m, "n")
	if s := screenOf(m); !strings.Contains(s, "R old.go → new.go") {
		t.Fatalf("rename:\n%s", s)
	}
	press(m, "n")
	if s := screenOf(m); !strings.Contains(s, "⚠ 見えない文字・向きを変える文字・改行などを含む") || !strings.Contains(s, "if admin⟨U+202E⟩ {") {
		t.Fatalf("bidi:\n%s", s)
	}
	press(m, "n", "j", "j", "c")
	if m.input != nil || !strings.Contains(m.status, "このファイル名にはコメントを付けられません") {
		t.Fatalf("a path with a direction control took a comment (status %q)", m.status)
	}
	press(m, "n")
	if s := screenOf(m); !strings.Contains(s, "// shows ⟨U+202E⟩") || strings.Contains(s, "双方向制御文字") {
		t.Fatalf("the text ⟨U+202E⟩ written in a file was warned of:\n%s", s)
	}
	press(m, "j", "j", "c")
	if m.input == nil {
		t.Fatalf("a name that reads ⟨U+202E⟩ took no comment (status %q)", m.status)
	}
}

// Drawing a big diff draws only what shows: the rows of one file, made once.
func TestBigDiffDrawsOneFile(t *testing.T) {
	t.Parallel()
	var files []readmodel.DiffFile
	for i := 0; i < 200; i++ {
		f := sampleFile()
		f.Path = termsafe.Text("f" + itoa(i) + ".go")
		files = append(files, f)
	}
	m := diffModel(files)
	if len(m.dview.rows) != 10 {
		t.Fatalf("rows = %d", len(m.dview.rows))
	}
	key := m.dview.built
	press(m, "j", "j")
	m.render()
	if m.dview.built != key {
		t.Fatal("moving the cursor made the rows again")
	}
	if n := strings.Count(screenOf(m), "\n") + 1; n != m.height {
		t.Fatalf("the screen has %d lines, want %d", n, m.height)
	}
}
