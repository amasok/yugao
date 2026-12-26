package anchor

import (
	"path"
	"strings"
)

// The changes of spaces alone (#432, openspec/changes/archive/2026-12-26-diff-reading design-space.md): the
// removed and the added lines of a diff that are the same but for spaces are paired, for a
// screen to show each pair as one line. The diff is not read again another way (git diff -w):
// its hunks, its lines and their numbers stay as they are, and so does where a comment goes.

const (
	// spaceBlockMax and spaceDiffMax are the most pairs of a removed and an added line looked
	// at in one block of changed lines and in a diff, once the lines the same at its two ends
	// are paired: past them, the lines left are not paired.
	spaceBlockMax = 4_000_000
	spaceDiffMax  = 40_000_000
)

// symlinkMode is the mode of a symbolic link, whose line is the path it points at.
const symlinkMode = "120000"

// spaceFree are the ends of the names of the files whose spaces say nothing: how a line is
// put in, and how many spaces are between its words. Of any other file (Python, YAML, a
// Makefile, Markdown, a name with no end...) only the CR at the end of a line is passed over.
var spaceFree = map[string]bool{
	".go": true, ".js": true, ".mjs": true, ".jsx": true, ".ts": true, ".tsx": true,
	".java": true, ".kt": true, ".c": true, ".h": true, ".cc": true, ".cpp": true,
	".cs": true, ".rs": true, ".swift": true, ".php": true, ".css": true, ".scss": true,
	".json": true, ".sql": true, ".tf": true, ".proto": true,
}

// SpacePair is a removed line and the added line that is the same but for spaces, by their
// numbers in the hunk's lines.
type SpacePair struct{ Del, Add int }

// HunkSpaces are the pairs of a hunk, in the order of its lines on both sides.
type HunkSpaces struct {
	Pairs []SpacePair
	Only  bool // every changed line of the hunk is in a pair
}

// SpaceView is what changed in a file in spaces only.
type SpaceView struct {
	Hunks  []HunkSpaces // one for each of the file's
	Hidden int          // the pairs
	// Kept is how many more pairs there would be if spaces said nothing in this file: they
	// are not paired, for its spaces may say something.
	Kept  int
	Large bool // some lines were too many to be looked at
	Only  bool // nothing but spaces changed in the file
}

// Spaces are the changes of spaces alone in files, a diff in its order.
func Spaces(files []File) []SpaceView {
	left := spaceDiffMax
	out := make([]SpaceView, len(files))
	for i := range files {
		out[i] = spacesOf(&files[i], &left)
	}
	return out
}

// spacesOf is the SpaceView of f, what is looked at taken from left.
func spacesOf(f *File, left *int) SpaceView {
	v := SpaceView{Hunks: make([]HunkSpaces, len(f.Hunks))}
	if f.Binary || f.OldMode == symlinkMode || f.NewMode == symlinkMode {
		return v
	}
	free := spaceFree[path.Ext(f.Path)] && (f.OldPath == "" || spaceFree[path.Ext(f.OldPath)])
	key := noCR
	if free {
		key = freeKey
	}
	v.Only = len(f.Hunks) > 0 && f.OldMode == f.NewMode
	for hi := range f.Hunks {
		lines := f.Hunks[hi].Lines
		h := &v.Hunks[hi]
		changed := 0
		for from := 0; from < len(lines); {
			if lines[from].Kind == Context {
				from++
				continue
			}
			to := from
			for to < len(lines) && lines[to].Kind != Context {
				to++
			}
			changed += to - from
			pairs, large := pairLines(lines, from, to, key, left)
			h.Pairs = append(h.Pairs, pairs...)
			v.Large = v.Large || large
			if !free {
				loose, large := pairLines(lines, from, to, spaceKey, left)
				v.Kept += max(len(loose)-len(pairs), 0)
				v.Large = v.Large || large
			}
			from = to
		}
		h.Only = changed > 0 && changed == 2*len(h.Pairs)
		v.Hidden += len(h.Pairs)
		v.Only = v.Only && h.Only
	}
	return v
}

// lineKey is a line as it is held against another: its text by a rule, and whether a line
// break ends it.
type lineKey struct {
	text  string
	noEOL bool
}

// pairLines pairs the removed and the added lines among lines[from:to], a block with no
// other line in it, that are the same by key, in order: the most there can be. large is
// whether lines were left out for being too many.
func pairLines(lines []Line, from, to int, key func(string) string, left *int) (pairs []SpacePair, large bool) {
	ids := map[lineKey]int32{}
	var dels, adds []int // numbers in lines
	var a, b []int32     // what they say
	for i := from; i < to; i++ {
		k := lineKey{key(lines[i].Text), lines[i].NoEOL}
		id, ok := ids[k]
		if !ok {
			id = int32(len(ids))
			ids[k] = id
		}
		if lines[i].Kind == Del {
			dels, a = append(dels, i), append(a, id)
		} else {
			adds, b = append(adds, i), append(b, id)
		}
	}
	// The same lines at the two ends, whatever their number: a whole file put in one more
	// step ends here.
	n := 0
	for n < len(a) && n < len(b) && a[n] == b[n] {
		pairs = append(pairs, SpacePair{dels[n], adds[n]})
		n++
	}
	end := 0
	for end < len(a)-n && end < len(b)-n && a[len(a)-1-end] == b[len(b)-1-end] {
		end++
	}
	tailA, tailB := dels[len(a)-end:], adds[len(b)-end:]
	dels, a = common(dels[n:len(a)-end], a[n:len(a)-end], b[n:len(b)-end])
	adds, b = common(adds[n:len(b)-end], b[n:len(b)-end], a)
	switch size := len(a) * len(b); {
	case size == 0:
	case size > spaceBlockMax || size > *left:
		large = true
	default:
		*left -= size
		for _, p := range longest(a, b) {
			pairs = append(pairs, SpacePair{dels[p[0]], adds[p[1]]})
		}
	}
	for i := range tailA {
		pairs = append(pairs, SpacePair{tailA[i], tailB[i]})
	}
	return pairs, large
}

// common are the lines at (whose ids are a) that say what one of b does.
func common(at []int, a, b []int32) ([]int, []int32) {
	in := make(map[int32]bool, len(b))
	for _, id := range b {
		in[id] = true
	}
	var outAt []int
	var out []int32
	for i, id := range a {
		if in[id] {
			outAt, out = append(outAt, at[i]), append(out, id)
		}
	}
	return outAt, out
}

// longest is the longest common subsequence of a and b, as pairs of places in them. Their
// lengths' product is spaceBlockMax at most, so that a length of it fits in 16 bits.
func longest(a, b []int32) [][2]int {
	w := len(b) + 1
	most := make([]uint16, (len(a)+1)*w) // most[i*w+j]: of a[i:] and b[j:]
	for i := len(a) - 1; i >= 0; i-- {
		for j := len(b) - 1; j >= 0; j-- {
			if a[i] == b[j] {
				most[i*w+j] = most[(i+1)*w+j+1] + 1
			} else {
				most[i*w+j] = max(most[(i+1)*w+j], most[i*w+j+1])
			}
		}
	}
	var out [][2]int
	for i, j := 0, 0; i < len(a) && j < len(b); {
		switch {
		case a[i] == b[j]:
			out = append(out, [2]int{i, j})
			i, j = i+1, j+1
		case most[(i+1)*w+j] >= most[i*w+j+1]:
			i++
		default:
			j++
		}
	}
	return out
}

// blanks are the only characters passed over: a wide space, one that breaks no line and one
// that is not seen are none of them.
const blanks = " \t"

// noCR is s without the CR of its line break.
func noCR(s string) string { return strings.TrimSuffix(s, "\r") }

// freeKey is a line of a spaceFree file without what its spaces are: none at its start and
// at its end, one for any number between its words. From the first quote on, the text is as
// it is: it may be in a string. So are the spaces after a \ at the end, which keep the line
// from going on.
func freeKey(s string) string {
	s = noCR(s)
	if i := strings.IndexAny(s, "\"'`"); i >= 0 {
		return squeeze(strings.TrimLeft(s[:i], blanks)) + s[i:]
	}
	body := strings.TrimRight(s, blanks)
	tail := ""
	if strings.HasSuffix(body, `\`) {
		tail = s[len(body):]
	}
	return squeeze(strings.TrimLeft(body, blanks)) + tail
}

// spaceKey is a line without what its spaces are anywhere, to count the lines that changed
// in spaces only.
func spaceKey(s string) string { return squeeze(strings.Trim(noCR(s), blanks)) }

// squeeze is s with one space for each run of blanks.
func squeeze(s string) string {
	if !strings.Contains(s, "\t") && !strings.Contains(s, "  ") {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	in := false
	for i := 0; i < len(s); i++ {
		if c := s[i]; c != ' ' && c != '\t' {
			b.WriteByte(c)
			in = false
		} else if !in {
			b.WriteByte(' ')
			in = true
		}
	}
	return b.String()
}
