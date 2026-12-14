package termsafe

import "unicode/utf8"

// Text is text that went through this package: it has nothing String drops (Issue #155,
// C14). A value of it is made only by the functions of this file (TextOf, VisibleText,
// PathText, TextsOf, ErrorText) and by the methods of Text that keep it safe (Clip,
// CutBytes); a conversion
// (termsafe.Text(s)), a constant other than "" or the address of one outside this package's
// production files is a back door, which internal/archtest/termsafe_text_test.go looks for.
//
// It is a string underneath, so that it is written to JSON as the same string it was before
// (the CLI's --json and the MCP results do not change). Decoding JSON into a struct that holds
// a Text (reflect writes it without a conversion) is not looked for: the production code
// decodes no readmodel shape, only the tests do (to read what the MCP server wrote, as it
// was written). Two Texts joined (a + b) are still
// safe: a Text never starts with what String would drop after anything (a lone U+FE0F is
// dropped at the start), and String drops nothing for what comes before it.
type Text string

// TextOf is String(s) as a Text.
func TextOf(s string) Text { return Text(String(s)) }

// VisibleText is Visible(s) as a Text: for code, names of branches and the like.
func VisibleText(s string) Text { return Text(Visible(s)) }

// PathText is Path(s) as a Text: for a file's path, on one line.
func PathText(s string) Text { return Text(Path(s)) }

// ErrorText is err's message (err.Error()) as a Text, "" for nil: the one way an error's
// text becomes a Text where no language is chosen (readmodel.MessageText words it in one).
func ErrorText(err error) Text {
	if err == nil {
		return ""
	}
	return TextOf(err.Error())
}

// TextsOf is TextOf of each of ss (nil for nil).
func TextsOf(ss []string) []Text {
	if ss == nil {
		return nil
	}
	out := make([]Text, len(ss))
	for i, s := range ss {
		out[i] = TextOf(s)
	}
	return out
}

// String is t as a plain string.
func (t Text) String() string { return string(t) }

// CutBytes is t cut to at most n bytes, never inside a character, and whether it was cut.
// What is left is whole characters String kept, so it is still safe.
func (t Text) CutBytes(n int) (Text, bool) {
	if len(t) <= n {
		return t, false
	}
	cut := max(n, 0)
	for cut > 0 && !utf8.RuneStart(t[cut]) {
		cut--
	}
	return t[:cut], true
}

// Clip is t cut to at most n characters (runes, never inside one), the last of them "…"
// when it was cut, as textfit.Clip does ("" for n below 1). Cutting at a character keeps
// the text safe: what is left is whole characters String kept.
func (t Text) Clip(n int) Text {
	if utf8.RuneCountInString(string(t)) <= n {
		return t
	}
	if n < 1 {
		return ""
	}
	return Text(string([]rune(string(t))[:n-1]) + "…")
}
