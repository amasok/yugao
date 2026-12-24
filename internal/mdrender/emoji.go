package mdrender

import (
	"unicode/utf8"

	"github.com/yuin/goldmark-emoji/definition"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/parser"
	gtext "github.com/yuin/goldmark/text"
)

// GitHub's names of emoji (:car:) drawn as the emoji (#313, openspec/changes/archive/2026-12-24-overview-reading
// design.md 5).

// maxEmojiName is longer than every name in the table: how far a name is looked for.
const maxEmojiName = 64

// kindEmoji is a :name: of the table, which makeSafe turns into text.
var kindEmoji = ast.NewNodeKind("YugaoEmoji")

type emojiNode struct {
	ast.BaseInline
	name string // without the colons
	text string // the emoji
}

func (*emojiNode) Kind() ast.NodeKind { return kindEmoji }

func (n *emojiNode) Dump(src []byte, level int) {
	ast.DumpHelper(n, src, level, map[string]string{"Name": n.name}, nil)
}

// raw is n as it was written.
func (n *emojiNode) raw() string { return ":" + n.name + ":" }

// emojiParser reads the names. Code, URLs and HTML are other nodes, which it never sees.
type emojiParser struct{}

func (emojiParser) Trigger() []byte { return []byte{':'} }

// Parse takes a name of the table with no ASCII letter or digit next to it: in
// "main.go:100: undefined" the 100 is a line, not the emoji of that name.
func (emojiParser) Parse(_ ast.Node, block gtext.Reader, _ parser.Context) ast.Node {
	if before := block.PrecendingCharacter(); before < utf8.RuneSelf && isAlnum(byte(before)) {
		return nil
	}
	line, _ := block.PeekLine()
	end := 1
	for end < len(line) && end <= maxEmojiName && isNameByte(line[end]) {
		end++
	}
	if end == 1 || end >= len(line) || line[end] != ':' {
		return nil
	}
	if end+1 < len(line) && isAlnum(line[end+1]) {
		return nil
	}
	name := string(line[1:end])
	text, ok := emojiText(name)
	if !ok {
		return nil
	}
	block.Advance(end + 1)
	return &emojiNode{name: name, text: text}
}

func isAlnum(b byte) bool {
	return b >= '0' && b <= '9' || b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z'
}

func isNameByte(b byte) bool { return isAlnum(b) || b == '_' || b == '+' || b == '-' }

// variation16 asks for the emoji's look of the glyph before it: some terminals make the
// glyph two cells wide for it, some do not.
const variation16 = '\ufe0f'

// emojiText is the emoji called name, when it is as wide on every terminal: one glyph,
// without its variation selector. The flags, the emoji joined of others and the keycaps are
// counted as one by some terminals and part by part by others, which would break the lines
// of the frames: ok is false for them, as for a name not in the table.
func emojiText(name string) (text string, ok bool) {
	e, found := definition.Github().Get(name)
	if !found || !e.IsUnicode() {
		return "", false
	}
	rs := e.Unicode
	if len(rs) == 2 && rs[1] == variation16 {
		rs = rs[:1]
	}
	if len(rs) != 1 {
		return "", false
	}
	return string(rs), true
}
