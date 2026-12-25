package anchor

import (
	"strings"
	"testing"
)

// textFile is a modified text file with one hunk.
func textFile() File {
	return File{Path: "a.go", Status: Modified, OldMode: "100644", NewMode: "100644", OldOID: "o1", NewOID: "n1",
		Additions: 1, Deletions: 1, Hunks: []Hunk{{OldStart: 9, OldLines: 3, NewStart: 9, NewLines: 3, Header: "func a()", Lines: []Line{
			{Kind: Context, Old: 9, New: 9, Text: "before"},
			{Kind: Del, Old: 10, Text: "old"},
			{Kind: Add, New: 10, Text: "new"},
			{Kind: Context, Old: 11, New: 11, Text: "after"},
		}}}}
}

// The digest does not move with where the lines are, what git writes after the @@ and, of a
// text file, the object ids (design-seen.md 1 章).
func TestFileDigestStays(t *testing.T) {
	t.Parallel()
	want := FileDigest(textFile())
	for name, change := range map[string]func(*File){
		"line numbers": func(f *File) {
			h := &f.Hunks[0]
			h.OldStart, h.NewStart = 109, 110
			for i := range h.Lines {
				h.Lines[i].Old += 100
				h.Lines[i].New += 101
			}
		},
		"function's name": func(f *File) { f.Hunks[0].Header = "func b()" },
		"ids of a text":   func(f *File) { f.OldOID, f.NewOID = "o2", "n2" },
	} {
		f := textFile()
		change(&f)
		if FileDigest(f) != want {
			t.Errorf("%s: another digest", name)
		}
	}
}

func TestFileDigestChanges(t *testing.T) {
	t.Parallel()
	seen := map[[32]byte]string{FileDigest(textFile()): "as it is"}
	add := func(name string, d [32]byte) {
		t.Helper()
		if was, ok := seen[d]; ok {
			t.Errorf("%s has the digest of %s", name, was)
		}
		seen[d] = name
	}
	for name, change := range map[string]func(*File){
		"an added line":      func(f *File) { f.Hunks[0].Lines[2].Text = "new " },
		"a line around":      func(f *File) { f.Hunks[0].Lines[0].Text = "Before" },
		"an invisible rune":  func(f *File) { f.Hunks[0].Lines[2].Text = "new\u202e" },
		"another invisible":  func(f *File) { f.Hunks[0].Lines[2].Text = "new\u202d" },
		"bytes not UTF-8":    func(f *File) { f.Hunks[0].Lines[2].Text = "new\xff" },
		"other such bytes":   func(f *File) { f.Hunks[0].Lines[2].Text = "new\xfe" },
		"a line's kind":      func(f *File) { f.Hunks[0].Lines[2].Kind = Context },
		"no line break":      func(f *File) { f.Hunks[0].Lines[3].NoEOL = true },
		"no line break, add": func(f *File) { f.Hunks[0].Lines[2].NoEOL = true },
		"the new mode":       func(f *File) { f.NewMode = "100755" },
		"the old mode":       func(f *File) { f.OldMode = "100755" },
		"the status":         func(f *File) { f.Status = Added },
		"the path":           func(f *File) { f.Path = "b.go" },
		"the old path":       func(f *File) { f.OldPath = "b.go" },
		"two hunks": func(f *File) {
			ls := f.Hunks[0].Lines
			f.Hunks = []Hunk{{Lines: ls[:2]}, {Lines: ls[2:]}}
		},
		// The text of one line running into the next.
		"lines cut elsewhere": func(f *File) { f.Hunks[0].Lines[1].Text, f.Hunks[0].Lines[2].Text = "ol", "dnew" },
	} {
		f := textFile()
		change(&f)
		add(name, FileDigest(f))
	}
	add("the file twice", FileDigest(textFile(), textFile()))
	a, b := File{Path: "ab", OldPath: "c"}, File{Path: "a", OldPath: "bc"}
	add("a path", FileDigest(a))
	add("a path cut elsewhere", FileDigest(b))
}

// Of a file whose content the diff does not show, the object ids tell.
func TestFileDigestByIDs(t *testing.T) {
	t.Parallel()
	sub := textFile()
	sub.OldMode, sub.NewMode = gitlinkMode, gitlinkMode
	for name, f := range map[string]File{
		"binary":    {Path: "a.png", Status: Modified, Binary: true, OldOID: "1", NewOID: "2"},
		"no hunks":  {Path: "empty", Status: Added, OldOID: "1", NewOID: "2"},
		"submodule": sub,
	} {
		o, n := f, f
		o.OldOID, n.NewOID = "x", "x"
		if d := FileDigest(f); d == FileDigest(o) || d == FileDigest(n) {
			t.Errorf("%s: the ids are not in the digest", name)
		}
	}
}

func TestPathKey(t *testing.T) {
	t.Parallel()
	if PathKey("a") == PathKey("b") || PathKey("a\xff") == PathKey("a\xfe") || PathKey("a") != PathKey("a") {
		t.Error("the keys do not tell the paths apart")
	}
}

// The largest diff read (16 MiB): some tens of milliseconds (design-seen.md 6 章).
func BenchmarkFileDigest(b *testing.B) {
	f := textFile()
	line := Line{Kind: Add, Text: strings.Repeat("x", 60)}
	f.Hunks[0].Lines = nil
	for range 16 << 20 / 61 {
		f.Hunks[0].Lines = append(f.Hunks[0].Lines, line)
	}
	b.ResetTimer()
	for range b.N {
		FileDigest(f)
	}
}
