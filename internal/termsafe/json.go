package termsafe

import (
	"bytes"
	"encoding/json"
	"fmt"
	"unicode/utf16"
	"unicode/utf8"
)

// JSON returns the JSON document b indented with indent, made safe for a terminal without
// changing its values: the characters String would drop are written as \uXXXX escapes
// (JSON allows DEL and the C1 controls raw inside strings), and invalid UTF-8 as the
// escape of U+FFFD. The result is still valid JSON, for a pipe to jq as well. ok is false
// when b is not valid JSON (the caller then shows it through String).
func JSON(b []byte, indent string) (out []byte, ok bool) {
	b = bytes.TrimSpace(b)
	if !json.Valid(b) {
		return nil, false
	}
	var ind bytes.Buffer
	if err := json.Indent(&ind, b, "", indent); err != nil {
		return nil, false
	}
	src := ind.Bytes()
	// Outside strings a valid, indented document has only ASCII tokens, spaces and \n:
	// whatever needs escaping is inside a string, where an escape keeps it valid.
	var buf bytes.Buffer
	buf.Grow(len(src))
	// prev is the character before r in the same string's value: none outside strings,
	// right after the opening quote, or after an escape (which unsafeRune then judges as
	// coming first; escaping one more is harmless).
	prev := noPrev
	inString, escaped, hex := false, false, 0
	for len(src) > 0 {
		r, w := utf8.DecodeRune(src)
		if !inString || escaped || hex > 0 || r == '\\' || r == '"' {
			switch {
			case !inString:
				inString = r == '"'
			case hex > 0: // the digits of \uXXXX
				hex--
			case escaped:
				escaped = false
				if r == 'u' {
					hex = 4
				}
			case r == '\\':
				escaped = true
			default: // the closing quote
				inString = false
			}
			buf.Write(src[:w])
			prev = noPrev
			src = src[w:]
			continue
		}
		switch {
		case r == utf8.RuneError && w == 1:
			fmt.Fprintf(&buf, `\u%04x`, utf8.RuneError)
		case unsafeRune(r, prev) && r > 0xffff:
			// Outside the BMP: JSON escapes it as its surrogate pair.
			r1, r2 := utf16.EncodeRune(r)
			fmt.Fprintf(&buf, `\u%04x\u%04x`, r1, r2)
		case unsafeRune(r, prev):
			fmt.Fprintf(&buf, `\u%04x`, r)
		default:
			buf.Write(src[:w])
		}
		prev = r
		src = src[w:]
	}
	return buf.Bytes(), true
}
