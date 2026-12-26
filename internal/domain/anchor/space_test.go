package anchor

import (
	"fmt"
	"math/rand"
	"slices"
	"strings"
	"testing"
)

// changedFile is a file whose lines dels became adds, in one block.
func changedFile(path string, dels, adds []string) File {
	h := Hunk{OldStart: 1, OldLines: len(dels), NewStart: 1, NewLines: len(adds)}
	for i, s := range dels {
		h.Lines = append(h.Lines, Line{Kind: Del, Old: i + 1, Text: s})
	}
	for i, s := range adds {
		h.Lines = append(h.Lines, Line{Kind: Add, New: i + 1, Text: s})
	}
	return File{Path: path, Status: Modified, OldMode: "100644", NewMode: "100644", Hunks: []Hunk{h}}
}

// The table of design-space.md 2 章: what is passed over, by the file and the place.
func TestSpacesRules(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, old, new string
		free, other    bool // paired in a .go file, in a .py one
	}{
		{"CR", "a", "a\r", true, true},
		{"CR after a quote", `a "b"`, "a \"b\"\r", true, true},
		{"two CRs", "a", "a\r\r", false, false},
		{"CR inside", "a b", "a\rb", false, false},
		{"end", "a", "a \t", true, false},
		{"end of a line going on", `a \`, `a \ `, false, false},
		{"more spaces at the end of a line going on", `a \ `, `a \  `, false, false},
		{"start", "return", "\treturn", true, false},
		{"start of a line going on", `a \`, `  a \`, true, false},
		{"middle", "a  =\tb", "a = b", true, false},
		{"none or some", "a b", "ab", false, false},
		{"before a quote", `a   "b"`, `  a "b"`, true, false},
		{"in double quotes", `a "b  c"`, `a "b c"`, false, false},
		{"in single quotes", `a 'b  c'`, `a 'b c'`, false, false},
		{"in a raw string", "a `b  c`", "a `b c`", false, false},
		{"after quotes", `a "b"  + c`, `a "b" + c`, false, false},
		{"at the end after quotes", `a "b"`, `a "b" `, false, false},
		{"a space that breaks no line", "a b", "a\u00a0b", false, false},
		{"a wide space", "a b", "a\u3000b", false, false},
		{"not seen", "ab", "a\u200bb", false, false},
		{"form feed", "a", "\fa", false, false},
		{"an empty line with spaces", "", "  ", true, false},
	} {
		for path, want := range map[string]bool{"a.go": tc.free, "a.py": tc.other} {
			v := Spaces([]File{changedFile(path, []string{tc.old}, []string{tc.new})})[0]
			if got := v.Hidden == 1; got != want || v.Only != want || v.Hunks[0].Only != want {
				t.Errorf("%s in %s: hidden %d only %v, want %v", tc.name, path, v.Hidden, v.Only, want)
			}
		}
	}
}

// The files whose spaces are passed over, by the names on both sides.
func TestSpacesLanguages(t *testing.T) {
	t.Parallel()
	for path, want := range map[string]bool{"a.go": true, "d/b.tsx": true, "c.json": true, "x.proto": true,
		"a.py": false, "a.yaml": false, "Makefile": false, "README.md": false, "a.sh": false, "Dockerfile": false,
		"a.hs": false, "a": false, "go": false, "a.go.txt": false, "d.go/a": false} {
		if v := Spaces([]File{changedFile(path, []string{"a"}, []string{" a"})})[0]; (v.Hidden == 1) != want || (v.Kept == 1) == want {
			t.Errorf("%s: %+v", path, v)
		}
	}
	for _, tc := range []struct {
		old, new string
		want     bool
	}{{"a.js", "a.ts", true}, {"a.py", "a.go", false}, {"a.go", "a.py", false}} {
		f := changedFile(tc.new, []string{"a"}, []string{" a"})
		f.OldPath, f.Status = tc.old, Renamed
		if v := Spaces([]File{f})[0]; (v.Hidden == 1) != tc.want {
			t.Errorf("%s to %s: %+v", tc.old, tc.new, v)
		}
	}
}

// What says more than its lines: the last line's break, a symbolic link, the mode.
func TestSpacesFileKinds(t *testing.T) {
	t.Parallel()
	one := func(mod func(*File)) SpaceView {
		f := changedFile("a.go", []string{"a"}, []string{" a"})
		mod(&f)
		return Spaces([]File{f})[0]
	}
	if v := one(func(f *File) { f.Hunks[0].Lines[0].NoEOL = true }); v.Hidden != 0 {
		t.Errorf("a break put at the end of the file is hidden: %+v", v)
	}
	if v := one(func(f *File) { f.Hunks[0].Lines[0].NoEOL, f.Hunks[0].Lines[1].NoEOL = true, true }); v.Hidden != 1 {
		t.Errorf("no break on both sides: %+v", v)
	}
	if v := one(func(f *File) { f.OldMode, f.NewMode = "120000", "120000" }); v.Hidden != 0 || v.Only {
		t.Errorf("a link that points elsewhere is hidden: %+v", v)
	}
	if v := one(func(f *File) { f.NewMode = "100755" }); v.Hidden != 1 || v.Only {
		t.Errorf("a file whose mode changed is said to have changed in spaces only: %+v", v)
	}
	if v := one(func(f *File) { f.Binary, f.Hunks = true, nil }); v.Only || v.Hidden != 0 {
		t.Errorf("binary: %+v", v)
	}
	if v := one(func(f *File) { f.Hunks = nil }); v.Only {
		t.Errorf("no hunk: %+v", v)
	}
}

// A block put in one more step inside a new for, and an empty line of its own.
func TestSpacesPairsInOrder(t *testing.T) {
	t.Parallel()
	v := Spaces([]File{changedFile("a.go", []string{"a", "}", "b", "}"}, []string{"for {", "\ta", "\t}", "", "\tb", "\t}", "}"})})[0]
	want := []SpacePair{{0, 5}, {1, 6}, {2, 8}, {3, 10}}
	if !slices.Equal(v.Hunks[0].Pairs, want) || v.Hidden != 4 {
		t.Errorf("pairs %v", v.Hunks[0].Pairs)
	}
	if v.Hunks[0].Only || v.Only {
		t.Error("the new lines are said to be spaces")
	}
	// Of a file whose spaces may say something, how many are left as they are.
	v = Spaces([]File{changedFile("a.py", []string{`cmd = ["a"]`, "\treturn", "x"}, []string{`cmd = ["a"] `, "return", "x\r"})})[0]
	if v.Hidden != 1 || v.Kept != 2 {
		t.Errorf("a.py: %+v", v)
	}
}

// Of random edits: every pair is of a removed and a later added line of one block, in order
// on both sides, the same but for spaces; and there are as many as there can be.
func TestSpacesProperty(t *testing.T) {
	t.Parallel()
	rng := rand.New(rand.NewSource(11))
	word := func() string {
		return strings.Repeat(" ", rng.Intn(3)) + string(rune('a'+rng.Intn(4))) + strings.Repeat("\t", rng.Intn(2))
	}
	for range 3000 {
		h := Hunk{OldStart: 1, NewStart: 1}
		for range 1 + rng.Intn(3) {
			h.Lines = append(h.Lines, Line{Kind: Context, Text: "ctx"})
			for range rng.Intn(7) {
				h.Lines = append(h.Lines, Line{Kind: Del, Text: word()})
			}
			for range rng.Intn(7) {
				h.Lines = append(h.Lines, Line{Kind: Add, Text: word()})
			}
		}
		got := Spaces([]File{{Path: "a.go", Hunks: []Hunk{h}}})[0].Hunks[0]
		last := SpacePair{-1, -1}
		for _, p := range got.Pairs {
			if p.Del <= last.Del || p.Add <= last.Add || h.Lines[p.Del].Kind != Del || h.Lines[p.Add].Kind != Add {
				t.Fatalf("pair %v after %v of %+v", p, last, h.Lines)
			}
			for i := p.Del; i <= p.Add; i++ {
				if h.Lines[i].Kind == Context {
					t.Fatalf("pair %v goes over a line that did not change", p)
				}
			}
			if strings.TrimSpace(h.Lines[p.Del].Text) != strings.TrimSpace(h.Lines[p.Add].Text) {
				t.Fatalf("pair of %q and %q", h.Lines[p.Del].Text, h.Lines[p.Add].Text)
			}
			last = p
		}
		if want := mostPairs(h.Lines); len(got.Pairs) != want {
			t.Fatalf("%d pairs, %d can be, of %+v", len(got.Pairs), want, h.Lines)
		}
	}
}

// mostPairs is how many pairs the blocks of lines can have, counted the plain way.
func mostPairs(lines []Line) int {
	total := 0
	var a, b []string
	var most func(a, b []string) int
	most = func(a, b []string) int {
		if len(a) == 0 || len(b) == 0 {
			return 0
		}
		if a[0] == b[0] {
			return 1 + most(a[1:], b[1:])
		}
		return max(most(a[1:], b), most(a, b[1:]))
	}
	for _, l := range append(lines, Line{Kind: Context}) {
		switch l.Kind {
		case Del:
			a = append(a, strings.TrimSpace(l.Text))
		case Add:
			b = append(b, strings.TrimSpace(l.Text))
		default:
			total += most(a, b)
			a, b = nil, nil
		}
	}
	return total
}

// numbered is n lines, each its own, with put before each and end after it.
func numbered(n int, put, end string) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = put + fmt.Sprintf("line%d", i) + end
	}
	return out
}

// A whole file put in one more step, or its breaks changed to CRLF, is hidden whatever its
// size; a block too big to look at is left as it is, and said.
func TestSpacesLimits(t *testing.T) {
	t.Parallel()
	for name, f := range map[string]File{
		"put in": changedFile("a.go", numbered(3000, "", ""), numbered(3000, "\t", "")),
		"CRLF":   changedFile("a.py", numbered(90000, "", ""), numbered(90000, "", "\r")),
	} {
		if v := Spaces([]File{f})[0]; !v.Only || v.Hidden != len(f.Hunks[0].Lines)/2 || v.Large {
			t.Errorf("%s: hidden %d, only %v, large %v", name, v.Hidden, v.Only, v.Large)
		}
	}
	// The same lines the other way round: nothing at the ends, and too many in between.
	turned := func(n int) File {
		adds := numbered(n, " ", "")
		for i := range adds[:n/2] {
			adds[i], adds[n-1-i] = adds[n-1-i], adds[i]
		}
		return changedFile("a.go", numbered(n, "", ""), adds)
	}
	if v := Spaces([]File{turned(2001)})[0]; !v.Large || v.Hidden != 0 || v.Only {
		t.Errorf("past the most of a block: hidden %d, large %v", v.Hidden, v.Large)
	}
	if v := Spaces([]File{turned(2000)})[0]; v.Large || v.Hidden != 1 {
		t.Errorf("the most of a block: hidden %d, large %v", v.Hidden, v.Large)
	}
	var many []File
	for range 11 {
		many = append(many, turned(2000))
	}
	for i, v := range Spaces(many) {
		if v.Large != (i == 10) {
			t.Errorf("file %d of a diff with too many: large %v", i, v.Large)
		}
	}
}
