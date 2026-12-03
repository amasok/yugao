package mdrender

import (
	"strings"

	"github.com/amasok/yugao/internal/termsafe"
)

// sgrOnly keeps the color and bold sequences of s (SGR: ESC [ digits ; : m) and drops every
// other escape sequence: OSC (8 hyperlinks, 52 clipboard), DCS, APC, cursor movement and the
// rest. The text between the sequences goes through termsafe, which drops the remaining
// control characters (C1 introducers among them).
func sgrOnly(s string) string {
	if !strings.ContainsRune(s, 0x1b) {
		return termsafe.String(s)
	}
	var b strings.Builder
	b.Grow(len(s))
	plain := 0
	for i := 0; i < len(s); {
		if s[i] != 0x1b {
			i++
			continue
		}
		b.WriteString(termsafe.String(s[plain:i]))
		n, keep := escape(s[i:])
		if keep {
			b.WriteString(s[i : i+n])
		}
		i += n
		plain = i
	}
	b.WriteString(termsafe.String(s[plain:]))
	return b.String()
}

// escape measures the escape sequence at the start of s (s[0] is ESC): its length, and
// whether it is an SGR sequence to keep. A sequence that is not well formed is dropped only
// as far as its introducer; the rest is then plain text.
func escape(s string) (n int, keep bool) {
	if len(s) < 2 {
		return 1, false
	}
	switch s[1] {
	case '[': // CSI: parameters 0x30–0x3F, intermediates 0x20–0x2F, final 0x40–0x7E
		sgr := true
		for j := 2; j < len(s); j++ {
			c := s[j]
			switch {
			case c >= 0x30 && c <= 0x3f:
				if (c < '0' || c > '9') && c != ';' && c != ':' {
					sgr = false
				}
			case c >= 0x20 && c <= 0x2f:
				sgr = false
			case c >= 0x40 && c <= 0x7e:
				return j + 1, sgr && c == 'm'
			default:
				return 2, false
			}
		}
		return 2, false
	case ']', 'P', 'X', '^', '_': // OSC, DCS, SOS, PM, APC: up to ST (or BEL for OSC)
		for j := 2; j < len(s); j++ {
			if s[j] == 0x07 && s[1] == ']' {
				return j + 1, false
			}
			if s[j] == 0x1b && j+1 < len(s) && s[j+1] == '\\' {
				return j + 2, false
			}
		}
		return 2, false
	}
	// Other escapes: intermediates 0x20–0x2F, then a final 0x30–0x7E.
	for j := 1; j < len(s); j++ {
		c := s[j]
		switch {
		case c >= 0x20 && c <= 0x2f:
		case c >= 0x30 && c <= 0x7e:
			return j + 1, false
		default:
			return 1, false
		}
	}
	return 1, false
}
