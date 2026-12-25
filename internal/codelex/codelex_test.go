package codelex

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/alecthomas/chroma/v2"
	"github.com/alecthomas/chroma/v2/lexers"
)

// words are the pieces of each line of text with their kinds ("k:const").
func words(t *testing.T, name, text string) [][]string {
	t.Helper()
	got, err := Lines(context.Background(), name, text)
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	lines := strings.Split(text, "\n")
	if len(got) != len(lines) {
		t.Fatalf("%s: %d lines of spans for %d lines", name, len(got), len(lines))
	}
	letters := map[Kind]string{Keyword: "k", String: "s", Number: "n", Comment: "c", Name: "f"}
	out := make([][]string, len(lines))
	for i, spans := range got {
		to := 0
		for _, s := range spans {
			if s.From < to || s.To <= s.From || s.To > len(lines[i]) || letters[s.Kind] == "" {
				t.Fatalf("%s: line %d: a bad span %+v in %q", name, i, s, lines[i])
			}
			to = s.To
			out[i] = append(out[i], letters[s.Kind]+":"+strings.TrimSpace(lines[i][s.From:s.To]))
		}
	}
	return out
}

func TestLinesGo(t *testing.T) {
	t.Parallel()
	text := "package retry\n\n/* Max は\n   回数 */\nconst Max = 3 // 何回\nfunc Wait(i int) string { return \"a\\\"b\" }\nvar s = `x\n\ty`"
	want := [][]string{
		{"k:package"}, nil, {"c:/* Max は"}, {"c:回数 */"},
		{"k:const", "n:3", "c:// 何回"},
		{"k:func", "f:Wait", "f:int", "f:string", "k:return", `s:"a\"b"`},
		{"k:var", "s:`x"}, {"s:y`"},
	}
	got := words(t, "a/b.go", text)
	for i := range want {
		if !slices.Equal(got[i], want[i]) {
			t.Errorf("line %d = %q, want %q", i+1, got[i], want[i])
		}
	}
}

// Every language of the table is one chroma has, and one that gives its words one at a time.
func TestLanguages(t *testing.T) {
	t.Parallel()
	for _, table := range []map[string]string{byExt, byName} {
		for name, lang := range table {
			l := lexers.Get(lang)
			if l == nil || !strings.EqualFold(l.Config().Name, lang) {
				t.Errorf("%s: chroma has no %q", name, lang)
				continue
			}
			if _, ok := l.(*chroma.RegexLexer); !ok {
				t.Errorf("%s: %s is a %T, which reads the text at once", name, lang, l)
			}
		}
	}
	for name, want := range map[string]bool{
		"x/Makefile": true, "Dockerfile": true, "Dockerfile.dev": true, "a.tsx": true, "A.GO": true, "ci.yml": true, ".bashrc": true,
		"a.svelte": false, "a.php": false, "a.md": false, "README": false, "a.html": false, "a.go.tmpl": false, "": false, "go": false, "x.go/": true,
	} {
		if got := Knows(name); got != want {
			t.Errorf("Knows(%q) = %v", name, got)
		}
	}
	if _, err := Lines(context.Background(), "a.svelte", "x"); !errors.Is(err, ErrNoLanguage) {
		t.Errorf("a.svelte: %v", err)
	}
}

// A sample of every language has some colour, and spans that are places in its lines.
func TestSamples(t *testing.T) {
	t.Parallel()
	for name, want := range map[string]string{
		"a.js": "k:const", "a.jsx": "k:const", "a.ts": "k:const", "a.tsx": "k:const", "a.java": "k:return", "a.kt": "k:return",
		"a.py": "k:return", "a.rb": "k:return", "a.rs": "k:return", "a.c": "k:return", "a.cpp": "k:return", "a.cs": "k:return",
		"a.swift": "k:return", "a.sh": "k:return", "a.proto": `s:"s"`, "a.css": `s:"s"`, "a.json": `s:"s"`, "a.toml": `s:"s"`,
		"a.yaml": `s:"s"`, "a.sql": "k:SELECT", "a.hcl": `s:"s"`, "a.tf": `s:"s"`,
	} {
		text := "const return SELECT 1\nx = \"s\"\n"
		if name == "a.json" {
			text = `{"k": "s"}`
		}
		if name == "a.css" {
			text = `a { content: "s" }`
		}
		if name == "a.yaml" {
			text = `k: "s"`
		}
		if got := slices.Concat(words(t, name, text)...); !slices.Contains(got, want) {
			t.Errorf("%s: no %s in %q", name, want, got)
		}
	}
	for name, text := range map[string]string{"Makefile": "# c\nall:\n\techo \"s\"\n", "Dockerfile": "# c\nFROM x\nRUN echo \"s\"\n"} {
		if got := slices.Concat(words(t, name, text)...); !slices.Contains(got, "c:# c") {
			t.Errorf("%s: %q", name, got)
		}
	}
}

func TestLinesLimits(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	line := strings.Repeat("x", MaxLine)
	if _, err := Lines(ctx, "a.go", line); err != nil {
		t.Errorf("a line of %d: %v", MaxLine, err)
	}
	if _, err := Lines(ctx, "a.go", "a\n"+line+"x"); !errors.Is(err, ErrTooLarge) {
		t.Errorf("a longer line: %v", err)
	}
	if _, err := Lines(ctx, "a.go", strings.Repeat("\n", MaxText+1)); !errors.Is(err, ErrTooLarge) {
		t.Errorf("a longer text: %v", err)
	}
	done, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := Lines(done, "a.go", "package x"); !errors.Is(err, context.Canceled) {
		t.Errorf("stopped: %v", err)
	}
}

// fakeLexer gives its words, whatever the text; step is called before each.
type fakeLexer struct {
	chroma.Lexer
	words []chroma.Token
	step  func(n int)
}

func (f *fakeLexer) Tokenise(*chroma.TokeniseOptions, string) (chroma.Iterator, error) {
	n := 0
	return func() chroma.Token {
		if f.step != nil {
			f.step(n)
		}
		if n == len(f.words) {
			return chroma.EOF
		}
		n++
		return f.words[n-1]
	}, nil
}

// A lexer that panics, stops at the caller's word, or gives other text than it was given.
func TestLinesOfABadLexer(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	key := func(s string) chroma.Token { return chroma.Token{Type: chroma.Keyword, Value: s} }
	if _, err := lines(ctx, &fakeLexer{step: func(int) { panic("x") }}, "a"); !errors.Is(err, ErrLexer) {
		t.Errorf("a panic: %v", err)
	}
	stop, cancel := context.WithCancel(ctx)
	defer cancel()
	last := 0
	_, err := lines(stop, &fakeLexer{words: []chroma.Token{key("a"), key("b"), key("c")}, step: func(n int) {
		if last = n; n == 1 {
			cancel()
		}
	}}, "abc")
	if !errors.Is(err, context.Canceled) || last != 1 {
		t.Errorf("stopped at word %d: %v", last, err)
	}
	for name, tc := range map[string]struct {
		words []chroma.Token
		text  string
		want  []int // the spans of each line
	}{
		"a word changed":   {[]chroma.Token{key("ab\nXd\nef")}, "ab\ncd\nef", []int{1, 0, 1}},
		"a word dropped":   {[]chroma.Token{key("a"), key("\ncd")}, "ab\ncd", []int{0, 1}},
		"a word added":     {[]chroma.Token{key("abc\ncd")}, "ab\ncd", []int{0, 1}},
		"a line added":     {[]chroma.Token{key("ab\ncd\nef\nab")}, "ab\ncd", []int{1, 1}},
		"a line dropped":   {[]chroma.Token{key("ab")}, "ab\ncd", []int{1, 0}},
		"half of a letter": {[]chroma.Token{key("\xe3"), key("\x81\x82")}, "あ", []int{0}},
	} {
		got, err := lines(ctx, &fakeLexer{words: tc.words}, tc.text)
		if err != nil || len(got) != len(tc.want) {
			t.Errorf("%s: %v %v", name, got, err)
			continue
		}
		for i, n := range tc.want {
			if len(got[i]) != n {
				t.Errorf("%s: line %d has %v", name, i, got[i])
			}
		}
	}
}
