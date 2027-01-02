package tui

import (
	"errors"
	"fmt"
	"math/rand"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/anchor"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// Attacks on the changes of spaces hidden (w, diff_space.go).

// randomSpaceFile is a file of a few hunks, many of them with nothing but spaces changed.
func randomSpaceFile(rng *rand.Rand) readmodel.DiffFile {
	f := spaceFile("a.go")
	for hi := range 1 + rng.Intn(4) {
		var lines []string
		only := rng.Intn(3) == 0
		for range 1 + rng.Intn(2) {
			lines = append(lines, " c")
			var dels, adds []string
			for range rng.Intn(5) {
				s := string(rune('a' + rng.Intn(3)))
				dels = append(dels, "-"+s)
				if only || rng.Intn(2) == 0 {
					adds = append(adds, "+\t"+s)
				}
			}
			for !only && rng.Intn(3) == 0 {
				adds = append(adds, "+"+string(rune('a'+rng.Intn(5))))
			}
			lines = append(append(lines, dels...), adds...)
		}
		lines = append(lines, " d")
		f.Hunks = append(f.Hunks, spaceHunkOf(100*hi+1, 100*hi+11, lines...))
	}
	return f
}

// Every line and every range that can be picked with spaces hidden, hunks folded or opened,
// is a place the diff as it is takes: the head's lines of the rows picked, or the base's
// for removed lines alone.
func TestDiffSpacesAttackCommentPlaces(t *testing.T) {
	t.Parallel()
	rng := rand.New(rand.NewSource(99))
	picked, folded := 0, 0
	for n := range 150 {
		f := randomSpaceFile(rng)
		m, _, _ := seenModel(120, 40, []readmodel.DiffFile{f})
		spacesHidden(m)
		d := m.dview
		d.build(m)
		if n%2 == 1 {
			for hi := range f.Hunks {
				if rng.Intn(2) == 0 {
					d.openHunk(m, hi)
				}
			}
		}
		for lo := range d.rows {
			if d.rows[lo].kind == rowSpace {
				folded++
			}
			if d.rows[lo].kind != rowLine {
				continue
			}
			for hi := lo; hi < len(d.rows); hi++ {
				if d.rows[hi].kind == rowHunk || d.rows[hi].kind == rowSpace {
					break
				}
				if d.rows[hi].kind != rowLine {
					continue
				}
				for _, ends := range [][2]int{{lo, hi}, {hi, lo}} {
					d.anchor, d.cursor = ends[0], ends[1]
					_, side, start, line, why := m.lineTarget()
					if why != "" {
						t.Fatalf("%d: rows %d-%d: %s", n, lo, hi, why)
					}
					var heads, olds []int
					pair, added := false, false
					for _, r := range d.rows[lo : hi+1] {
						if r.kind != rowLine {
							continue
						}
						pair = pair || isPair(r.line)
						added = added || r.line.Kind == "add"
						if r.line.Kind != "del" {
							heads = append(heads, r.line.New)
						}
						if r.line.Old > 0 {
							olds = append(olds, r.line.Old)
						}
					}
					want, nums := "RIGHT", heads
					if !added && len(olds) > 0 && len(heads) < hi-lo+1 {
						want, nums = "LEFT", olds
					}
					if pair && side != "RIGHT" {
						t.Fatalf("%d: a range with ~ is on %s", n, side)
					}
					from, to := nums[0], nums[0]
					for _, v := range nums {
						from, to = min(from, v), max(to, v)
					}
					if side != want || start != from || line != to {
						t.Fatalf("%d: rows %d-%d: %s %d-%d, want %s %d-%d\n%s", n, lo, hi, side, start, line, want, from, to, screenOf(m))
					}
					a := anchor.Anchor{Path: "a.go", Side: anchor.Side(side), StartLine: start, Line: line, CommitOID: "h"}
					if err := anchor.Validate(a, anchorFiles(m.diff.Files)); err != nil {
						t.Fatalf("%d: %+v: %v", n, a, err)
					}
					picked++
				}
			}
		}
	}
	if picked < 1000 || folded == 0 {
		t.Fatalf("picked %d, folded %d", picked, folded)
	}
}

// A range started in a hunk does not leave it over the hunks folded beside it.
func TestDiffSpacesAttackRangeStaysInItsHunk(t *testing.T) {
	t.Parallel()
	alone := func(at int) readmodel.DiffHunk { return spaceHunkOf(at, at, "-q", "+\tq") }
	f := spaceFile("a.go", spaceHunkOf(1, 1, " a", "+b", " c"), alone(20), alone(30),
		spaceHunkOf(40, 41, " d", "+e", " f"), alone(60))
	m, _, _ := seenModel(120, 40, []readmodel.DiffFile{f})
	seenKeys(m, "w")
	for _, tc := range []struct {
		from, key string
		hunk      int
	}{{"a", "G", 0}, {"f", "home", 3}, {"d", "G", 3}} {
		onLine(t, m, tc.from)
		seenKeys(m, "V", tc.key)
		d := m.dview
		if r := d.rows[d.cursor]; r.kind != rowLine || r.hunk != tc.hunk {
			t.Errorf("from %q by %s: on %+v", tc.from, tc.key, r)
		}
		for range 20 {
			seenKeys(m, "j")
		}
		if r := d.rows[d.cursor]; r.kind != rowLine || r.hunk != tc.hunk {
			t.Errorf("from %q by j: on %+v", tc.from, r)
		}
		seenKeys(m, "V")
	}
}

// w pressed again and again while the spaces are told reads once, and the answer follows
// what w says by then.
func TestDiffSpacesAttackPressedWhileReading(t *testing.T) {
	t.Parallel()
	m, _, c := seenModel(120, 40, spaceFiles())
	_, first := m.Update(keyMsg("w"))
	_, off := m.Update(keyMsg("w"))
	_, on := m.Update(keyMsg("w"))
	m.Update(keyMsg("w"))
	pumpUpdate(m, off)
	pumpUpdate(m, on)
	pumpUpdate(m, first)
	if c.spaceReads != 1 || m.dview.space.on || m.dview.space.busy != "" || m.hidesLines() {
		t.Errorf("%d reads, %+v", c.spaceReads, m.dview.space)
	}
	wantStatus(t, m, "空白だけの変更も全部出しました")
	wantKinds(t, "off by the answer", m, spaceShown)
	seenKeys(m, "w")
	wantKinds(t, "on again", m, spaceHidden)
	if c.spaceReads != 1 {
		t.Errorf("%d reads", c.spaceReads)
	}
}

// The failure of a change left does not turn w off on the one opened since, nor is its
// answer put on it.
func TestDiffSpacesAttackFailureOfAChangeLeft(t *testing.T) {
	t.Parallel()
	for _, failed := range []error{nil, errors.New("offline")} {
		m, q, c := seenModel(120, 40, spaceFiles())
		other := newFakeChange("chg_seen0000002", "feat/y", "別", "", nil, spaceFiles()[1:], nil)
		q.changes = append(q.changes, other)
		c.spaceErr = failed
		_, late := m.Update(keyMsg("w"))
		pumpUpdate(m, m.enter(other.ov.ID))
		m.dview.clamp(m)
		_, now := m.Update(keyMsg("w"))
		if now == nil {
			t.Fatal("not read for the change opened")
		}
		pumpUpdate(m, late)
		if !m.dview.space.on || m.isErr || !m.hidesLines() || len(m.dview.space.got) != 0 {
			t.Errorf("%v: %+v, %q", failed, m.dview.space, m.status)
		}
		wantKinds(t, "still being read", m, "@ -+ ")
		pumpUpdate(m, now)
		wantKinds(t, "its own", m, "f")
	}
}

// A search goes into hunks of spaces alone of other files, stops once on every match, and
// from the row of a hunk folded at a file's end does not pass over the match above it.
func TestDiffSpacesAttackSearchAroundFolds(t *testing.T) {
	t.Parallel()
	m, _, _ := seenModel(120, 40, []readmodel.DiffFile{
		spaceFile("a.go", spaceHunkOf(1, 1, " x", "+key", " y"), spaceHunkOf(20, 21, "-q", "+\tq")),
		spaceFile("b.go", spaceHunkOf(1, 1, "-q", "+\tq"), spaceHunkOf(9, 9, "-key", "+\tkey"), spaceHunkOf(20, 20, "-q", "+\tq")),
	})
	seenKeys(m, "w")
	onRow(t, m, func(r row) bool { return r.kind == rowSpace })
	m.dview.search = diffSearch{term: "key", at: -1}
	m.dview.searchStep(m, -1)
	if r := m.dview.rows[m.dview.cursor]; m.dview.file != 0 || r.line.Text != "key" {
		t.Errorf("back from the fold: file %d, %+v", m.dview.file, r)
	}
	m.dview.searchStep(m, 1)
	if r := m.dview.rows[m.dview.cursor]; m.dview.file != 1 || !isPair(r.line) || r.line.New != 9 {
		t.Errorf("into the other file: file %d, %+v", m.dview.file, r)
	}
	wantKinds(t, "only the hunk with the match is open", m, "f@~f")
}

// Hostile names and lines, CR, wide characters and long lines, with threads on the removed
// lines of pairs: nothing is wider than the screen and no control character gets to it.
func TestDiffSpacesAttackScreens(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("全角の長い行", 40) + "\x1b[31m\x07\u202e"
	block := func(path string) anchor.File {
		h := anchor.Hunk{OldStart: 123456, OldLines: 3, NewStart: 123456, NewLines: 3}
		texts := []string{long, "a\t\tb\rc", "\x1b]0;題\x07"}
		for i, s := range texts {
			h.Lines = append(h.Lines, anchor.Line{Kind: anchor.Del, Old: 123456 + i, Text: s})
		}
		for i, s := range texts {
			h.Lines = append(h.Lines, anchor.Line{Kind: anchor.Add, New: 123456 + i, Text: "\t\t" + s + "\r"})
		}
		return anchor.File{Path: path, Status: anchor.Modified, OldMode: "100644", NewMode: "100644", Hunks: []anchor.Hunk{h}}
	}
	name := "深い/とても長い名前のフォルダ/" + strings.Repeat("あ", 50)
	files := readmodel.FromDiff([]anchor.File{block(name + "\x1b.go"), block(name + ".py"), block("b.go")})
	th := fakeLineThread("th_SP", files[0].Path.String(), "LEFT", 123456, 123457, fakeComment("cm_SP", me, long))
	for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
		for _, w := range []int{60, 80, 120} {
			m, q, c := seenModel(w, 30, files)
			m.lang = l
			q.write(c.ov.ID, func(c *fakeChange) { c.ov.Threads = []readmodel.Thread{th} })
			pumpUpdate(m, m.reload())
			check := func(what string) {
				t.Helper()
				s := screenOf(m)
				notWider(t, s, w)
				if i := strings.IndexAny(s, "\x1b\x07\r\t\u202e"); i >= 0 {
					t.Errorf("%v %d, %s: %q on the screen", l, w, what, s[i:min(i+8, len(s))])
				}
			}
			seenKeys(m, "w")
			check("hidden with a thread")
			seenKeys(m, "z")
			check("the first thread row")
			seenKeys(m, "}", "z")
			check("the thread folded or opened")
			seenKeys(m, "n")
			check("kept")
			seenKeys(m, "n")
			check("folded")
			seenKeys(m, "v")
			check("seen")
			seenKeys(m, "h")
			check("tree")
			m.pushView(&filesView{})
			check("files")
		}
	}
}

// A big diff of many files and hunks, every line's indent changed, is hidden whole, and the
// matches in it are the pairs, each once.
func TestDiffSpacesAttackManyFiles(t *testing.T) {
	t.Parallel()
	var files []readmodel.DiffFile
	for i := range 30 {
		var hunks []readmodel.DiffHunk
		for h := range 20 {
			var dels, adds []string
			for l := range 25 {
				dels = append(dels, fmt.Sprintf("-v%d", l))
				adds = append(adds, fmt.Sprintf("+\tv%d", l))
			}
			hunks = append(hunks, spaceHunkOf(100*h+1, 100*h+1, append(dels, adds...)...))
		}
		files = append(files, spaceFile(fmt.Sprintf("f%02d.go", i), hunks...))
	}
	sp := readmodel.FromSpaces(anchor.Spaces(anchorFiles(files)))
	if sp.Hidden != 30*20*25 {
		t.Fatalf("%d hidden", sp.Hidden)
	}
	hits, _, more := findShown(&readmodel.Diff{Files: files}, &sp, "v24")
	if len(hits) != 30*20 || more {
		t.Errorf("%d matches, more %v", len(hits), more)
	}
}
