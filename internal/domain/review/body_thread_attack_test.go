package review

import (
	"math"
	"math/rand/v2"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/anchor"
)

func randomText(r *rand.Rand) string {
	ls := make([]string, r.IntN(12))
	for i := range ls {
		ls[i] = []string{"a", "b", "c", "", "  "}[r.IntN(5)]
	}
	s := strings.Join(ls, "\n")
	if r.IntN(3) == 0 {
		s += "\n"
	}
	return s
}

// Through many rewritings, one after another: the lines stay the body's own, a mark once
// set stays, and a thread not marked is on the very lines it was made on.
func TestBodyThreadFollowManyRewritings(t *testing.T) {
	t.Parallel()
	r := rand.New(rand.NewPCG(7, 8))
	for i := range 3000 {
		now := BodyTexts{Body: randomText(r)}
		n := BodyLines(now.Body)
		if n == 0 {
			continue
		}
		line := 1 + r.IntN(n)
		p, err := NewBodyPlace(now, PartBody, 1+r.IntN(line), line)
		if err != nil {
			t.Fatal(err)
		}
		for step := range 8 {
			next := BodyTexts{Body: randomText(r)}
			was := p
			p = FollowBody(p, anchor.TextHunks(now.Body, next.Body), next)
			now = next
			n := BodyLines(now.Body)
			switch {
			case n == 0:
				if p.StartLine != 0 || p.Line != 0 || !p.Changed {
					t.Fatalf("%d.%d: on an empty body %+v", i, step, p)
				}
			case p.StartLine < 1 || p.StartLine > p.Line || p.Line > n:
				t.Fatalf("%d.%d: %d-%d of %d lines (was %+v)", i, step, p.StartLine, p.Line, n, was)
			}
			if was.Changed && !p.Changed {
				t.Fatalf("%d.%d: the mark was lost", i, step)
			}
			if p.Quote != was.Quote || p.Part != PartBody {
				t.Fatalf("%d.%d: what it was made on changed: %+v", i, step, p)
			}
			if !p.Changed {
				if got := strings.Join(strings.Split(now.Body, "\n")[p.StartLine-1:p.Line], "\n"); got != p.Quote {
					t.Fatalf("%d.%d: not marked, on %q, made on %q (body %q)", i, step, got, p.Quote, now.Body)
				}
			}
		}
	}
}

// Places no use case writes (a store written by hand) are brought into the body, whatever
// they are, and nothing panics.
func TestBodyThreadFollowOfAPlaceWrittenByHand(t *testing.T) {
	t.Parallel()
	values := []int{math.MinInt, -5, -1, 0, 1, 2, 3, 100, math.MaxInt - 1, math.MaxInt}
	texts := []string{"", "a", "a\n", "a\nb\nc", "\n\n\n"}
	for _, start := range values {
		for _, line := range values {
			for _, from := range texts {
				for _, to := range texts {
					for _, part := range []BodyPart{PartBody, PartTitle} {
						p := FollowBody(BodyPlace{Part: part, StartLine: start, Line: line, Quote: "q"},
							anchor.TextHunks(from, to), BodyTexts{Title: "t", Body: to})
						n := BodyLines(to)
						if part == PartTitle || n == 0 {
							if p.Line != 0 || p.StartLine != 0 {
								t.Fatalf("%s %d-%d %q>%q: %+v", part, start, line, from, to, p)
							}
							continue
						}
						if p.StartLine < 1 || p.StartLine > p.Line || p.Line > n {
							t.Fatalf("%d-%d %q>%q: %+v of %d lines", start, line, from, to, p, n)
						}
					}
				}
			}
		}
	}
}

// The quote is cut at a character, within the store's bound; the ends of the body's lines
// are taken, and nothing past them.
func TestBodyThreadPlaceBounds(t *testing.T) {
	t.Parallel()
	body := strings.Repeat("あ", 2000) + "\n" + strings.Repeat("\n", 100) + "end\n"
	texts := BodyTexts{Title: "t", Body: body}
	n := BodyLines(body)
	p, err := NewBodyPlace(texts, PartBody, 1, n)
	if err != nil || len(p.Quote) > MaxQuoteBytes || len(p.Quote) != 4095 || !strings.HasPrefix(body, p.Quote) {
		t.Fatalf("%d bytes, %v", len(p.Quote), err)
	}
	if p, err := NewBodyPlace(texts, PartBody, 0, n); err != nil || p.Quote != "" || p.StartLine != n {
		t.Errorf("the empty line at the end: %+v, %v", p, err)
	}
	for _, c := range [][2]int{{0, n + 1}, {-1, 1}, {0, -1}, {math.MinInt, math.MaxInt}, {2, 1}} {
		if _, err := NewBodyPlace(texts, PartBody, c[0], c[1]); err == nil {
			t.Errorf("%v was taken", c)
		}
	}
	// The same bytes split between the title and the body are not the same texts.
	if TextsDigest(BodyTexts{Title: "ab", Body: "c"}) == TextsDigest(BodyTexts{Title: "a", Body: "bc"}) {
		t.Error("the digest does not part the title from the body")
	}
}
