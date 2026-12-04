package anchor

import "testing"

// mk is a hunk from its first old and new line and its lines' kinds: ' ' a context line,
// '-' a removed line, '+' an added line.
func mk(oldStart, newStart int, kinds string) Hunk {
	h := Hunk{OldStart: oldStart, NewStart: newStart}
	o, n := oldStart, newStart
	for _, k := range kinds {
		switch k {
		case ' ':
			h.Lines = append(h.Lines, Line{Kind: Context, Old: o, New: n})
			o, n = o+1, n+1
			h.OldLines, h.NewLines = h.OldLines+1, h.NewLines+1
		case '-':
			h.Lines = append(h.Lines, Line{Kind: Del, Old: o})
			o++
			h.OldLines++
		case '+':
			h.Lines = append(h.Lines, Line{Kind: Add, New: n})
			n++
			h.NewLines++
		}
	}
	return h
}

func TestMap(t *testing.T) {
	one := func(l int) Anchor { return Anchor{Path: "a.go", Side: Right, StartLine: l, Line: l, CommitOID: "c"} }
	span := func(s, e int) Anchor { return Anchor{Path: "a.go", Side: Right, StartLine: s, Line: e, CommitOID: "c"} }
	for _, tc := range []struct {
		name       string
		a          Anchor
		hunks      []Hunk
		start, end int
		outdated   bool
	}{
		{"no hunks", one(42), nil, 42, 42, false},
		// spec: 上に行を足すとずれて付き直る (3 lines put after line 9).
		{"3 lines added above", one(42), []Hunk{mk(7, 7, "   +++   ")}, 45, 45, false},
		{"3 lines added above, no context", one(42), []Hunk{mk(9, 10, "+++")}, 45, 45, false},
		// spec: 指していた行を書き換える.
		{"the line is changed", one(42), []Hunk{mk(39, 39, "   -+   ")}, 42, 42, true},
		{"the line is removed", one(42), []Hunk{mk(39, 39, "   -   ")}, 42, 42, true},
		{"lines removed above", one(42), []Hunk{mk(10, 10, " -- ")}, 40, 40, false},
		{"lines changed below", one(42), []Hunk{mk(50, 50, " -++ ")}, 42, 42, false},
		{"context line of a hunk", one(40), []Hunk{mk(38, 38, "  ++ ")}, 42, 42, false},
		{"several hunks above", one(42), []Hunk{mk(5, 5, " - "), mk(20, 19, " +++ "), mk(30, 32, " -+ ")}, 44, 44, false},
		{"lines put at the top of the file", one(1), []Hunk{mk(0, 1, "++")}, 3, 3, false},
		// The ends of a range.
		{"first line of the range changed", span(40, 44), []Hunk{mk(37, 37, "   -+   ")}, 40, 44, true},
		{"last line of the range changed", span(40, 44), []Hunk{mk(41, 41, "   -+   ")}, 40, 44, true},
		{"line just before the range changed", span(40, 44), []Hunk{mk(36, 36, "   -+")}, 40, 44, false},
		{"line just after the range changed", span(40, 44), []Hunk{mk(45, 45, "-+   ")}, 40, 44, false},
		{"line just before the range removed", span(40, 44), []Hunk{mk(36, 36, "   -")}, 39, 43, false},
		{"lines put inside the range", span(40, 44), []Hunk{mk(39, 39, "   +   ")}, 40, 44, true},
		{"lines put just before the range", span(40, 44), []Hunk{mk(37, 37, "   ++   ")}, 42, 46, false},
		{"lines put just after the range", span(40, 44), []Hunk{mk(42, 42, "   ++   ")}, 40, 44, false},
		// The ends of a hunk: the line is the hunk's first or last old line.
		{"hunk starts at the line", one(42), []Hunk{mk(42, 42, "-+   ")}, 42, 42, true},
		{"hunk ends at the line", one(42), []Hunk{mk(39, 39, "   -+")}, 42, 42, true},
		{"hunk ends just above", one(42), []Hunk{mk(38, 38, "   -")}, 41, 41, false},
		// Hunks whose lines are not known: any old line in them is changed.
		{"ranges only, inside", one(42), []Hunk{{OldStart: 40, OldLines: 5, NewStart: 40, NewLines: 6}}, 42, 42, true},
		{"ranges only, above", one(50), []Hunk{{OldStart: 40, OldLines: 5, NewStart: 40, NewLines: 7}}, 52, 52, false},
		{"ranges only, insertion inside", span(40, 44), []Hunk{{OldStart: 41, OldLines: 0, NewStart: 42, NewLines: 2}}, 40, 44, true},
		{"bad range", span(5, 4), nil, 5, 4, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, outdated := Map(tc.a, tc.hunks)
			if outdated != tc.outdated {
				t.Fatalf("outdated = %v, want %v", outdated, tc.outdated)
			}
			if outdated {
				return
			}
			if got.StartLine != tc.start || got.Line != tc.end || got.Path != tc.a.Path || got.CommitOID != tc.a.CommitOID || got.Side != tc.a.Side {
				t.Errorf("Map = %+v, want lines %d-%d", got, tc.start, tc.end)
			}
		})
	}
}

func TestFollow(t *testing.T) {
	a := Anchor{Path: "a.go", Side: Right, StartLine: 20, Line: 20, CommitOID: "c"}
	for _, tc := range []struct {
		name     string
		files    []File
		path     string
		line     int
		outdated bool
	}{
		{"not in the diff", []File{{Path: "b.go", Status: Modified, Hunks: []Hunk{mk(1, 1, "+")}}}, "a.go", 20, false},
		{"changed above", []File{{Path: "a.go", Status: Modified, Hunks: []Hunk{mk(1, 1, "++")}}}, "a.go", 22, false},
		{"renamed", []File{{Path: "b.go", OldPath: "a.go", Status: Renamed}}, "b.go", 20, false},
		{"renamed and changed above", []File{{Path: "b.go", OldPath: "a.go", Status: Renamed, Hunks: []Hunk{mk(3, 3, "-")}}}, "b.go", 19, false},
		{"renamed and the line changed", []File{{Path: "b.go", OldPath: "a.go", Status: Renamed, Hunks: []Hunk{mk(20, 20, "-+")}}}, "", 0, true},
		{"renamed away, another file added under the name", []File{
			{Path: "a.go", Status: Added, Hunks: []Hunk{mk(0, 1, "+")}},
			{Path: "b.go", OldPath: "a.go", Status: Renamed}}, "b.go", 20, false},
		{"copied (the old file stays)", []File{{Path: "c.go", OldPath: "a.go", Status: Copied, Hunks: []Hunk{mk(1, 1, "++")}}}, "a.go", 20, false},
		{"deleted", []File{{Path: "a.go", Status: Deleted, Hunks: []Hunk{mk(1, 0, "--")}}}, "", 0, true},
		{"binary now", []File{{Path: "a.go", Status: Modified, Binary: true}}, "", 0, true},
		{"type changed", []File{{Path: "a.go", Status: TypeChanged}}, "", 0, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, outdated := Follow(a, tc.files)
			if outdated != tc.outdated {
				t.Fatalf("outdated = %v, want %v", outdated, tc.outdated)
			}
			if !outdated && (got.Path != tc.path || got.Line != tc.line || got.StartLine != tc.line) {
				t.Errorf("Follow = %+v, want %s:%d", got, tc.path, tc.line)
			}
		})
	}
}

func TestOldPath(t *testing.T) {
	files := []File{{Path: "b.go", OldPath: "a.go", Status: Renamed}, {Path: "c.go", Status: Modified}}
	if p := OldPath("b.go", files); p != "a.go" {
		t.Errorf("OldPath(b.go) = %q", p)
	}
	if p := OldPath("c.go", files); p != "c.go" {
		t.Errorf("OldPath(c.go) = %q", p)
	}
	if p := OldPath("z.go", files); p != "z.go" {
		t.Errorf("OldPath(z.go) = %q", p)
	}
}
