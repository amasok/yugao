package anchor

import (
	"math/rand"
	"slices"
	"strings"
	"testing"
)

// Attacks on Spaces (#432): a change that says something is never hidden. The judge here is
// written another way than space.go's keys.

// sameButSpaces is whether a and b differ only as design-space.md 2 章 allows, of a file
// whose spaces say nothing (free) or of another.
func sameButSpaces(a, b string, free bool) bool {
	a, b = strings.TrimSuffix(a, "\r"), strings.TrimSuffix(b, "\r")
	if !free || a == b {
		return a == b
	}
	// From the first quote on, byte for byte.
	cut := func(s string) (string, string, bool) {
		for i := 0; i < len(s); i++ {
			if s[i] == '"' || s[i] == '\'' || s[i] == '`' {
				return s[:i], s[i:], true
			}
		}
		return s, "", false
	}
	pa, qa, ha := cut(a)
	pb, qb, hb := cut(b)
	if ha != hb || qa != qb {
		return false
	}
	words := func(s string) []string {
		return strings.FieldsFunc(s, func(r rune) bool { return r == ' ' || r == '\t' })
	}
	if !slices.Equal(words(pa), words(pb)) {
		return false
	}
	blankEnd := func(s string) bool { return strings.HasSuffix(s, " ") || strings.HasSuffix(s, "\t") }
	if ha {
		// A space before the quote is there or is not, unless the quote starts the line.
		return len(words(pa)) == 0 || blankEnd(pa) == blankEnd(pb)
	}
	// A line going on (\ at its end): what follows the \ is kept.
	tail := func(s string) string {
		t := strings.TrimRight(s, " \t")
		if strings.HasSuffix(t, `\`) {
			return s[len(t):]
		}
		return ""
	}
	return tail(pa) == tail(pb)
}

// spaceAlphabet is what tricks a line that compares spaces: quotes, a \, both blanks, a CR,
// blanks that are none (wide, not breaking, not seen) and a form feed.
var spaceAlphabet = []string{"a", "b", " ", " ", "\t", `"`, "'", "`", `\`, "\r", "\u00a0", "\u3000", "\u200b", "\f", "\v", "#", "/"}

func randomText(rng *rand.Rand) string {
	var b strings.Builder
	for range rng.Intn(8) {
		b.WriteString(spaceAlphabet[rng.Intn(len(spaceAlphabet))])
	}
	return b.String()
}

// mutate is s with a few characters put in, taken out or changed: near enough to be paired.
func mutate(rng *rand.Rand, s string) string {
	r := []rune(s)
	for range 1 + rng.Intn(2) {
		i := rng.Intn(len(r) + 1)
		c := []rune(spaceAlphabet[rng.Intn(len(spaceAlphabet))])
		switch op := rng.Intn(3); {
		case op == 0 || i == len(r):
			r = slices.Insert(r, i, c...)
		case op == 1:
			r = slices.Delete(r, i, i+1)
		default:
			r[i] = c[0]
		}
	}
	return string(r)
}

func checkPair(t *testing.T, a, b string) {
	t.Helper()
	for path, free := range map[string]bool{"a.go": true, "a.py": false} {
		got := Spaces([]File{changedFile(path, []string{a}, []string{b})})[0].Hidden == 1
		if want := sameButSpaces(a, b, free); got != want {
			t.Errorf("%s: %q to %q hidden %v, want %v", path, a, b, got, want)
		}
	}
}

func TestSpacesAttackNearLines(t *testing.T) {
	t.Parallel()
	rng := rand.New(rand.NewSource(432))
	for range 60000 {
		a := randomText(rng)
		checkPair(t, a, mutate(rng, a))
		if t.Failed() {
			return
		}
	}
}

func FuzzSpacesAttackLines(f *testing.F) {
	for _, s := range [][2]string{{"a b", "ab"}, {`x = "a  b"`, `x = "a b"`}, {`a \`, `a \ `}, {"a\r", "a"},
		{`"a"`, `  "a"`}, {`f("x")`, `f( "x")`}, {"a\u00a0", "a "}, {"'", " '"}, {"\t\\", "\\"}} {
		f.Add(s[0], s[1])
	}
	f.Fuzz(func(t *testing.T, a, b string) {
		if strings.ContainsAny(a, "\n") || strings.ContainsAny(b, "\n") {
			t.Skip("a line has no line break")
		}
		checkPair(t, a, b)
	})
}

// A hunk (and a file) said to be spaces alone is the same on both sides, block by block, by
// the judge: nothing but spaces is folded away, however often a line is in it.
func TestSpacesAttackOnlyMeansSame(t *testing.T) {
	t.Parallel()
	rng := rand.New(rand.NewSource(7))
	lines := []string{"x", " x", "\tx", "x y", "x  y", "xy", "}", "\t}", "", " ", `"x y"`, `"x  y"`, `x \`, `x \ `}
	only, folded := 0, 0
	for range 40000 {
		path := []string{"a.go", "a.py"}[rng.Intn(2)]
		var dels, adds []string
		for range 1 + rng.Intn(4) {
			l := lines[rng.Intn(len(lines))]
			dels = append(dels, l)
			if rng.Intn(3) > 0 {
				l = " \t"[rng.Intn(2):][:1] + l
			}
			if rng.Intn(5) == 0 {
				l = lines[rng.Intn(len(lines))]
			}
			adds = append(adds, l)
		}
		if rng.Intn(6) == 0 {
			slices.Reverse(adds)
		}
		f := changedFile(path, dels, adds)
		noEOL := rng.Intn(8) == 0
		if noEOL {
			f.Hunks[0].Lines[len(dels)-1].NoEOL = true
		}
		v := Spaces([]File{f})[0]
		for _, p := range v.Hunks[0].Pairs {
			a, b := f.Hunks[0].Lines[p.Del], f.Hunks[0].Lines[p.Add]
			if a.NoEOL != b.NoEOL || !sameButSpaces(a.Text, b.Text, path == "a.go") {
				t.Fatalf("%s: paired %q and %q (%v, %v)", path, a.Text, b.Text, a.NoEOL, b.NoEOL)
			}
		}
		if v.Hunks[0].Only || v.Only {
			only++
			if noEOL || !slices.EqualFunc(dels, adds, func(a, b string) bool { return sameButSpaces(a, b, path == "a.go") }) {
				t.Fatalf("%s: folded %q to %q (no break at the end: %v)", path, dels, adds, noEOL)
			}
		} else {
			folded++
		}
	}
	if only == 0 || folded == 0 {
		t.Fatalf("only %d, not %d: the test makes one kind", only, folded)
	}
}

// Lines added or removed alone are never paired, whatever they say, and a deleted and an
// added file of one path (a change of its kind) have nothing hidden.
func TestSpacesAttackOneSide(t *testing.T) {
	t.Parallel()
	del := changedFile("a.go", []string{"", " ", "x"}, nil)
	del.Status, del.NewMode = Deleted, ""
	add := changedFile("a.go", nil, []string{"", " ", "x"})
	add.Status, add.OldMode = Added, ""
	for _, v := range Spaces([]File{del, add}) {
		if v.Hidden != 0 || v.Kept != 0 || v.Only || v.Hunks[0].Only {
			t.Errorf("%+v", v)
		}
	}
}
