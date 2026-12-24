package mdrender

import (
	"strings"
	"testing"
)

// Text the drawing leaves out makes the body raw where all of it is shown (#315). Elsewhere it
// is drawn as it was.
func TestDroppedText(t *testing.T) {
	t.Parallel()
	const u = "https://a.example/"
	for name, body := range map[string]string{
		"link's title":               `[x](` + u + ` "secret")`,
		"title of punctuation":       `[x](` + u + ` "!!!")`,
		"title in Japanese":          `[x](` + u + ` "秘密")`,
		"title of an entity":         `[x](` + u + ` "&#33;")`,
		"image's title":              `![x](` + u + ` 'secret')`,
		"title in a heading":         `# [x](` + u + ` "secret")`,
		"title in a cell":            "| a |\n|---|\n| [x](" + u + ` "secret") |`,
		"title in a quote's list":    "> - [y](" + u + ` "secret")`,
		"used definition's title":    "[x]\n\n[x]: " + u + ` "secret"`,
		"title on the next line":     "[x]\n\n[x]: " + u + "\n  'secret\n  more'",
		"definition not used":        "a\n\n[x]: " + u,
		"comment by a definition":    "a\n\n[//]: # (secret)",
		"comment without a title":    "a\n\n[//]: # \"\"\n[secret]: #",
		"definition of punctuation":  "a\n\n[//]: #",
		"second definition":          "[x]\n\n[x]: " + u + "\n[X]: https://b.example/",
		"used in an alt only":        "![a [x] b](" + u + ")\n\n[x]: https://b.example/",
		"definition in a quote":      "a\n\n> [x]: " + u,
		"definition with a long URL": "[x]\n\n[x]: " + u + strings.Repeat("a", MaxURLRunes),
		"label of words":             "[x][read the secret]\n\n[read the secret]: " + u,
		"long label":                 "[x][" + strings.Repeat("a", maxNameBytes+1) + "]\n\n[" + strings.Repeat("a", maxNameBytes+1) + "]: " + u,
		"after the language":         "```go secret\nx\n```",
		"after the language, tildes": "~~~ go !!!\nx\n~~~",
		"long language":              "```" + strings.Repeat("a", maxNameBytes+1) + "\nx\n```",
		"language in Japanese":       "```秘密\nx\n```",
		"language with an entity":    "```&#33;\nx\n```",
		"language in a list":         "- a\n\n  ```go secret\n  x\n  ```",
		"cell too many":              "| a |\n|---|\n| b | secret |",
		"cell of punctuation":        "| a |\n|---|\n| b | !!! |",
		"cell with no last bar":      "a | b\n---|---\nc | d | secret",
		"cell past an empty one":     "| a | b |\n|---|---|\n| c | | secret |",
		"empty cell too many":        "| a |\n|---|\n| b | | secret |",
		"cell in a quote":            "> | a |\n> |---|\n> | b | secret |",
		"link in an alt":             "![a [x](https://b.example/secret) b](" + u + ")",
		"link to a mark in an alt":   "![a [x](#) b](" + u + ")",
		"image in an alt":            "![a ![x](https://b.example/secret) b](" + u + ")",
		"title in an alt":            `![a [x](<> "secret") b](` + u + ")",
	} {
		for _, th := range []Theme{Dark, Light.WithASCII(true).WithNoColor(true)} {
			if res := renderAs(t, body, 80, th.WithWhole(true)); res.Reason != Dropped || res.Text != body || res.Hidden != 0 {
				t.Errorf("%s: whole: reason %v, %q", name, res.Reason, res.Text)
			}
			if res := renderAs(t, body, 80, th); res.Raw() {
				t.Errorf("%s: raw where it is read, %v", name, res.Reason)
			}
		}
	}
}

// The definitions added to a block of a file are not text of the block: the block is drawn,
// with the links' URLs, and what the file has beside them is in the definitions' own block.
func TestDroppedTextOfBlocks(t *testing.T) {
	t.Parallel()
	const defs = "[a]: https://a.example/ \"title\"\n[b]: <https://b.example/x y>\n  'title\n  more'\n[c]: https://c.example/(c) (title)\n"
	d, err := NewDoc([]byte("[a] [b] [c]\n\n- [a]\n\n> [d]\n>\n> [d]: https://d.example/\n\n> [e]\n>\n> [e]: https://e.example/ \"secret\"\n\n" + defs))
	if err != nil {
		t.Fatal(err)
	}
	for i, want := range []string{
		"a ⟨https://a.example/⟩ b ⟨https://b.example/x%20y⟩ c ⟨https://c.example/(c)⟩", "• a ⟨https://a.example/⟩", "│ d ⟨https://d.example/⟩",
		"", strings.Join(strings.Fields(defs), " "),
	} {
		if want == "" {
			if res := renderAs(t, d.Source(i), 200, Dark.WithWhole(true)); res.Reason != Dropped {
				t.Errorf("block %d: %v", i, res.Reason)
			}
			continue
		}
		if got, _ := oneLineOf(t, d.Source(i), 200, Dark.WithWhole(true)); got != want {
			t.Errorf("block %d: %q, want %q", i, got, want)
		}
	}
}

// Nothing is lost: what Markdown is written with, and what is drawn another way, does not make
// a body raw.
func TestNothingDropped(t *testing.T) {
	t.Parallel()
	const u = "https://a.example/"
	for name, body := range map[string]string{
		"used definition":           "[x] and [y][] and [z][1]\n\n[x]: " + u + "\n[y]: <https://b.example/b>\n[1]: https://c.example/?a=1&amp;b=2",
		"used twice":                "[x] [X] [t][x]\n\n[x]: " + u,
		"the same definition again": "[x]\n\n[x]: " + u + "\n[x]: " + u,
		"label of words, its text":  "see [Getting  Started]\n\n[getting started]: " + u,
		"marks in a label":          "[*x*][]\n\n[*x*]: " + u,
		"definition before its use": "[x]: " + u + "\n\n> [x]",
		"image by a definition":     "![x]\n\n[x]: " + u + "i.png",
		"empty title":               `[x](` + u + ` "")`,
		"image":                     "a ![alt text](" + u + "i.png) b\n\n![](" + u + "j.png)",
		"badge":                     "[![CI](" + u + "b.svg)](" + u + "actions)",
		"image's alt":               "![a **b** `c` :car: <b> <" + u + "> d](" + u + ")",
		"languages":                 "```go\nx\n```\n\n~~~ c++\ny\n~~~\n\n```objective-c\nz\n```\n\n```suggestion\nw\n```\n\n```\nv\n```",
		"indented code":             "    a\n    b",
		"code not closed":           "```sh\necho",
		"lists":                     "1. a\n2. b\n   10) c\n   11) d\n3. e\n\n- [ ] f\n- [x] g\n- [X] h\n  + i\n\n7. j\n7. k",
		"list numbers in a quote":   "> 12. a\n>\n>     b\n> 13. c",
		"empty items":               "1.\n2. a\n-\n- b",
		"headings":                  "# a #\n\nb\n===\n\nc\n---\n\n###### d",
		"rules":                     "a\n\n***\n\n- - -\n\n___",
		"tables":                    "| a | b |\n|:--|--:|\n| c | d |\n| e |\n| f | |\n| g\\|h | `i\\|j` |\n\nk | l\n--|--\nm | n",
		"table's tabs and blanks":   "|a|b|  \n|-|-|\t\n|c|d|  \n|  |  |\t",
		"escapes and entities":      `\*a\* &amp; &copy; &#x41; \\ C:\dir AT&T`,
		"marks":                     "**a** __b__ *c* _d_ ~~e~~ ~f~ `g` ``h ` i``",
		"bare links":                "https://a.example/x_y www.example.com <mailto:a@b.example> c@d.example",
		"emoji":                     ":car: :nosuch: :+1: 🎉 :jp:",
		"HTML":                      "<details>\n<summary>a</summary>\n\nb <br> <!-- c -->\n\n</details>\n\n<!-- d -->\n\n<script>\ne\n</script>",
		"line breaks":               "a  \nb\\\nc\nd",
		"wide glyphs":               "日本語の文と [リンク](" + u + "日本語) と e\u0301 と 👨\u200d👩\u200d👧。",
		"not a link":                "[a] [b][c] [d](e f) ![g] [h]:i",
		"a footnote":                "a[^1]\n\n[^1]: some words",
		"a byte order mark":         "\ufeff# a",
		"brackets in a URL":         "[x](" + u + "a_(b)) [y](<" + u + "c d>) [z](" + u + "\\(e\\))",
	} {
		for _, th := range []Theme{Dark, Dark.WithASCII(true)} {
			if res := renderAs(t, body, 120, th.WithWhole(true)); res.Raw() {
				t.Errorf("%s: raw, %v", name, res.Reason)
			}
		}
	}
	// The URL of a definition is there, and of an image.
	got, _ := oneLineOf(t, "[x] ![a](https://b.example/i.png)\n\n[x]: "+u, 80, Dark.WithWhole(true))
	if got != "x ⟨"+u+"⟩ [画像: a] ⟨https://b.example/i.png⟩" {
		t.Errorf("drawn: %q", got)
	}
}
