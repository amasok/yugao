// Package codelex tells the words of a file's code apart: which bytes of each line are a
// keyword, a string, a number, a comment or a name (openspec/changes/archive/2026-12-26-diff-reading
// design-color.md). It gives places and kinds only, never text nor colours: what is drawn is
// the caller's own line, so nothing in the code can add to it or take from it.
//
// chroma does the reading, and is imported nowhere else. Of it only the lexers are used, and
// only those of the table here (lexerOf), chosen by the file's name.
//
// The text is anyone's. Its size and its lines are limited (MaxText, MaxLine), a panic of a
// lexer is an error, and ctx is looked at before each word. One word may still take long (a
// regular expression that goes back over itself): the caller waits no longer than it wants
// to, in a goroutine of its own.
package codelex

import (
	"context"
	"errors"
	"path"
	"strings"
	"unicode/utf8"

	"github.com/alecthomas/chroma/v2"
	"github.com/alecthomas/chroma/v2/lexers"
)

// Kind is what a piece of a line is.
type Kind uint8

// The kinds told apart. What is none of them has no Span.
const (
	Keyword Kind = iota + 1
	String
	Number
	Comment
	Name // a function's or a type's
)

// Span is the bytes From to To (not included) of a line, of one kind.
type Span struct {
	From, To int
	Kind     Kind
}

const (
	// MaxText is the most bytes of a text Lines reads.
	MaxText = 512 << 10
	// MaxLine is the most bytes of one of its lines.
	MaxLine = 2000
)

// Why Lines gives nothing. They are not shown: the code is then drawn with no colours.
var (
	ErrNoLanguage = errors.New("codelex: no language for the file's name")
	ErrTooLarge   = errors.New("codelex: the text or a line of it is too long")
	ErrLexer      = errors.New("codelex: the lexer failed")
)

// byExt are chroma's names of the languages by a file's extension, byName by its whole name.
// Only a lexer that gives its words one at a time may be here (a chroma.RegexLexer): one that
// hands the text on to another (PHP, Svelte, templates of HTML) reads all of it at once and
// cannot be stopped. TestLanguages keeps this.
var (
	byExt = map[string]string{
		".go": "Go",
		".js": "JavaScript", ".mjs": "JavaScript", ".cjs": "JavaScript", ".jsx": "react",
		".ts": "TypeScript", ".mts": "TypeScript", ".cts": "TypeScript", ".tsx": "TypeScript",
		".py": "Python", ".pyi": "Python", ".pyw": "Python",
		".rb": "Ruby", ".rake": "Ruby", ".gemspec": "Ruby",
		".rs": "Rust", ".java": "Java", ".kt": "Kotlin", ".kts": "Kotlin",
		".c": "C", ".h": "C",
		".cc": "C++", ".cpp": "C++", ".cxx": "C++", ".hh": "C++", ".hpp": "C++", ".hxx": "C++",
		".cs": "C#", ".swift": "Swift",
		".sh": "Bash", ".bash": "Bash", ".zsh": "Bash", ".ksh": "Bash",
		".yaml": "YAML", ".yml": "YAML", ".toml": "TOML", ".json": "JSON", ".css": "CSS", ".sql": "SQL",
		".hcl": "HCL", ".tf": "Terraform", ".tfvars": "Terraform",
		".mk": "Makefile", ".dockerfile": "Docker", ".proto": "Protocol Buffer",
	}
	byName = map[string]string{
		"makefile": "Makefile", "gnumakefile": "Makefile", "dockerfile": "Docker", "containerfile": "Docker",
		"rakefile": "Ruby", "gemfile": "Ruby",
		".bashrc": "Bash", ".bash_profile": "Bash", ".profile": "Bash", ".zshrc": "Bash", ".zprofile": "Bash",
	}
)

// lexerOf is the lexer of the file name ("" or a path), nil when it has none.
func lexerOf(name string) chroma.Lexer {
	base := strings.ToLower(path.Base(name))
	lang := byName[base]
	if lang == "" && strings.HasPrefix(base, "dockerfile.") {
		lang = "Docker"
	}
	if lang == "" {
		lang = byExt[path.Ext(base)]
	}
	if lang == "" {
		return nil
	}
	// (By its name only: Get would try the name as a file's too, over every lexer.)
	if l, ok := lexers.Get(lang).(*chroma.RegexLexer); ok {
		return l
	}
	return nil
}

// Knows reports whether the file name is of a language Lines reads.
func Knows(name string) bool { return lexerOf(name) != nil }

// Fits reports whether Lines reads a text as long as this one.
func Fits(text string) bool {
	if len(text) > MaxText {
		return false
	}
	for line := range strings.SplitSeq(text, "\n") {
		if len(line) > MaxLine {
			return false
		}
	}
	return true
}

// Lines are the spans of each line of text (split at "\n"), in order and apart from each
// other, read as the code of the file name. A line whose words put together are not the line
// itself has none. It stops with ctx's error between two words.
func Lines(ctx context.Context, name, text string) ([][]Span, error) {
	l := lexerOf(name)
	if l == nil {
		return nil, ErrNoLanguage
	}
	if !Fits(text) {
		return nil, ErrTooLarge
	}
	return lines(ctx, l, text)
}

func lines(ctx context.Context, l chroma.Lexer, text string) (out [][]Span, err error) {
	defer func() {
		if recover() != nil {
			out, err = nil, ErrLexer
		}
	}()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	// (Not EnsureLF: a "\r" is a byte of the line as any other.)
	next, err := l.Tokenise(&chroma.TokeniseOptions{State: "root"}, text)
	if err != nil {
		return nil, ErrLexer
	}
	want := strings.Split(text, "\n")
	out = make([][]Span, len(want))
	// at is the line the words are on, pos the place in it; same: its words are its own so far.
	at, pos, same := 0, 0, true
	var spans []Span
	end := func() {
		if at < len(want) && same && pos == len(want[at]) {
			out[at] = spans
		}
		at, pos, same, spans = at+1, 0, true, nil
	}
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		tok := next()
		if tok == chroma.EOF {
			break
		}
		kind := kindOf(tok.Type)
		for i, piece := range strings.Split(tok.Value, "\n") {
			if i > 0 {
				end()
			}
			if piece == "" || !same || at >= len(want) {
				continue
			}
			if !strings.HasPrefix(want[at][pos:], piece) || !utf8.ValidString(piece) {
				same = false
				continue
			}
			from := pos
			pos += len(piece)
			if kind == 0 {
				continue
			}
			if n := len(spans); n > 0 && spans[n-1].Kind == kind && spans[n-1].To == from {
				spans[n-1].To = pos
				continue
			}
			spans = append(spans, Span{From: from, To: pos, Kind: kind})
		}
	}
	end()
	return out, nil
}

// kindOf is the kind of chroma's type t (0: none).
func kindOf(t chroma.TokenType) Kind {
	switch t {
	case chroma.CommentPreproc:
		return Keyword // #include, #define, Rust's attributes
	case chroma.CommentPreprocFile:
		return String
	case chroma.KeywordType, chroma.NameFunction, chroma.NameFunctionMagic, chroma.NameClass, chroma.NameException,
		chroma.NameBuiltin, chroma.NameDecorator:
		return Name
	case chroma.OperatorWord: // and, or, not, in
		return Keyword
	}
	switch {
	case t.InCategory(chroma.Comment):
		return Comment
	case t.InCategory(chroma.Keyword):
		return Keyword
	case t.InSubCategory(chroma.LiteralString):
		return String
	case t.InSubCategory(chroma.LiteralNumber):
		return Number
	}
	return 0
}
