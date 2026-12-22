package review

import (
	"errors"
	"math/rand/v2"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/amasok/yugao/internal/domain/anchor"
)

func numbered(n int) string {
	ls := make([]string, n)
	for i := range ls {
		ls[i] = "line " + strconv.Itoa(i+1)
	}
	return strings.Join(ls, "\n")
}

func TestNewBodyPlace(t *testing.T) {
	texts := BodyTexts{Title: "題", Body: "a\nb\nc"}
	for _, c := range []struct {
		part        BodyPart
		start, line int
		want        BodyPlace
		ok          bool
	}{
		{PartBody, 0, 2, BodyPlace{Part: PartBody, StartLine: 2, Line: 2, Quote: "b"}, true},
		{PartBody, 1, 3, BodyPlace{Part: PartBody, StartLine: 1, Line: 3, Quote: "a\nb\nc"}, true},
		{PartTitle, 0, 0, BodyPlace{Part: PartTitle, Quote: "題"}, true},
		{part: PartTitle, line: 1},
		{part: PartBody},
		{part: PartBody, line: 4},
		{part: PartBody, start: 3, line: 2},
		{part: PartBody, start: -1, line: 2},
		{part: "x", line: 1},
	} {
		got, err := NewBodyPlace(texts, c.part, c.start, c.line)
		if got != c.want || (err == nil) != c.ok || (!c.ok && !errors.Is(err, ErrBodyRange)) {
			t.Errorf("%s %d-%d = %+v, %v", c.part, c.start, c.line, got, err)
		}
	}
	if _, err := NewBodyPlace(BodyTexts{}, PartBody, 1, 1); !errors.Is(err, ErrBodyRange) {
		t.Errorf("a line of an empty body: %v", err)
	}
	p, err := NewBodyPlace(BodyTexts{Body: strings.Repeat("あ", 3000)}, PartBody, 1, 1)
	if err != nil || len(p.Quote) > MaxQuoteBytes || !utf8.ValidString(p.Quote) || p.Quote == "" {
		t.Errorf("a long line's quote is %d bytes, %v", len(p.Quote), err)
	}
}

func TestTextsDigest(t *testing.T) {
	d := TextsDigest(BodyTexts{Title: "ab", Body: "c"})
	if len(d) != 64 || d == TextsDigest(BodyTexts{Title: "a", Body: "bc"}) || d == TextsDigest(BodyTexts{Title: "ab"}) {
		t.Error("two texts have one digest")
	}
}

// Where the lines go as the body is rewritten (design.md 3.3).
func TestFollowBody(t *testing.T) {
	five := numbered(5)
	for _, c := range []struct {
		name          string
		before, after string
		start, line   int
		wantS, wantL  int
		changed       bool
	}{
		{"lines put above", five, "x\ny\n" + five, 2, 3, 4, 5, false},
		{"lines put below", five, five + "\nx", 2, 3, 2, 3, false},
		{"a line above removed", five, strings.TrimPrefix(five, "line 1\n"), 3, 4, 2, 3, false},
		{"the line rewritten", five, strings.Replace(five, "line 3", "三", 1), 3, 3, 3, 3, true},
		{"the line made two", five, strings.Replace(five, "line 3", "三\n参", 1), 3, 3, 4, 4, true},
		{"a line put inside the range", five, strings.Replace(five, "line 3", "line 3\nx", 1), 3, 4, 4, 4, true},
		{"a line put right above the range", five, strings.Replace(five, "line 3", "x\nline 3", 1), 3, 4, 4, 5, false},
		{"the line removed", five, strings.Replace(five, "line 3\n", "", 1), 3, 3, 2, 2, true},
		{"the first line removed", five, strings.TrimPrefix(five, "line 1\n"), 1, 1, 1, 1, true},
		{"the last lines removed", five, numbered(3), 4, 5, 3, 3, true},
		{"both ends of the range rewritten", five, "line 1\n二\nline 3\nline 4\n五", 2, 5, 5, 5, true},
		{"emptied", five, "", 2, 3, 0, 0, true},
		{"the same line many times", "a\na\na\na", "x\na\na\na\na", 3, 3, 4, 4, false},
		{"40 lines to 5", numbered(40), "1\n2\n3\n4\n5", 30, 35, 5, 5, true},
		{"only the title", five, five, 2, 3, 2, 3, false},
	} {
		p, err := NewBodyPlace(BodyTexts{Title: "題", Body: c.before}, PartBody, c.start, c.line)
		if err != nil {
			t.Fatal(err)
		}
		got := FollowBody(p, anchor.TextHunks(c.before, c.after), BodyTexts{Title: "新しい題", Body: c.after})
		want := BodyPlace{Part: PartBody, StartLine: c.wantS, Line: c.wantL, Quote: p.Quote, Changed: c.changed}
		if got != want {
			t.Errorf("%s: %+v, want %+v", c.name, got, want)
		}
		// Once stored, the mark stays: also when the text is as it was.
		if back := FollowBody(got, anchor.TextHunks(c.after, c.before), BodyTexts{Body: c.before}); back.Changed != c.changed {
			t.Errorf("%s, and back: %+v", c.name, back)
		}
	}
}

func TestFollowBodyTitle(t *testing.T) {
	p, err := NewBodyPlace(BodyTexts{Title: "題"}, PartTitle, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if got := FollowBody(p, anchor.TextHunks("a", "b"), BodyTexts{Title: "題", Body: "b"}); got != p {
		t.Errorf("the body rewritten: %+v", got)
	}
	got := FollowBody(p, nil, BodyTexts{Title: "別の題"})
	if !got.Changed || got.Quote != "題" || got.Line != 0 {
		t.Errorf("the title rewritten: %+v", got)
	}
	if got = FollowBody(got, nil, BodyTexts{Title: "題"}); !got.Changed {
		t.Error("the mark went")
	}
}

// Whatever the rewriting, also one too large to be compared line by line, the lines are the
// new body's own, and a place not marked shows the very text it was made on.
func TestFollowBodyInside(t *testing.T) {
	r := rand.New(rand.NewPCG(3, 4))
	text := func(n int) string {
		ls := make([]string, r.IntN(n)+1)
		for i := range ls {
			ls[i] = string(rune('a' + r.IntN(4)))
		}
		return strings.Join(ls, "\n")
	}
	check := func(before, after string, start, line int) {
		t.Helper()
		p, err := NewBodyPlace(BodyTexts{Body: before}, PartBody, start, line)
		if err != nil {
			t.Fatal(err)
		}
		got := FollowBody(p, anchor.TextHunks(before, after), BodyTexts{Body: after})
		n := BodyLines(after)
		if n == 0 {
			if got.Line != 0 || got.StartLine != 0 {
				t.Fatalf("an empty body: %+v", got)
			}
			return
		}
		if got.StartLine < 1 || got.Line < got.StartLine || got.Line > n {
			t.Fatalf("%q to %q, %d-%d: %+v", before, after, start, line, got)
		}
		if now, err := NewBodyPlace(BodyTexts{Body: after}, PartBody, got.StartLine, got.Line); !got.Changed && (err != nil || now.Quote != p.Quote) {
			t.Fatalf("%q to %q, %d-%d: at %+v without the mark", before, after, start, line, got)
		}
	}
	for range 2000 {
		before, after := text(12), text(12)
		if BodyLines(before) == 0 {
			continue
		}
		line := r.IntN(BodyLines(before)) + 1
		check(before, after, r.IntN(line)+1, line)
	}
	check(numbered(3000), strings.ReplaceAll(numbered(2000), "line", "行"), 2500, 2900)
}
