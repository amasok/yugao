package mdrender

import (
	"context"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// The colors of a ```diff block (openspec/changes/archive/2026-12-23-pr-followup design-respond.md 3.3) on
// bodies made to break them.

var anySGR = regexp.MustCompile("\x1b\\[([0-9;]*)m")

// foregrounds are, for each visible rune of s in order, the foreground in force at it ("" the
// default), and the foreground left set at the end of each line.
func foregrounds(s string) (at []struct {
	r  rune
	fg string
}, ends []string) {
	fg := ""
	apply := func(params string) {
		p := strings.Split(params, ";")
		for i := 0; i < len(p); i++ {
			n, _ := strconv.Atoi(p[i])
			switch {
			case n == 0, n == 39:
				fg = ""
			case (n == 38 || n == 48) && i+1 < len(p):
				k := 3
				if p[i+1] == "2" {
					k = 5
				}
				if n == 38 {
					fg = strings.Join(p[i:min(i+k, len(p))], ";")
				}
				i += k - 1
			case n >= 30 && n <= 37, n >= 90 && n <= 97:
				fg = p[i]
			}
		}
	}
	for _, line := range strings.Split(s, "\n") {
		rest := line
		for rest != "" {
			loc := anySGR.FindStringSubmatchIndex(rest)
			text := rest
			if loc != nil {
				text = rest[:loc[0]]
			}
			for _, r := range text {
				at = append(at, struct {
					r  rune
					fg string
				}{r, fg})
			}
			if loc == nil {
				break
			}
			apply(rest[loc[2]:loc[3]])
			rest = rest[loc[1]:]
		}
		ends = append(ends, fg)
	}
	return at, ends
}

// The runes of the lines added (Q) and removed (Z) have the block's two colors, and no other
// rune of the text (k kept, p prose) has either, however the block is nested and ended.
func TestDiffColorsDoNotLeak(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("Q", 300)
	for name, body := range map[string]string{
		"plain":      "ppp\n\n```diff\n+QQ\nk-k\n-ZZ\n k+k\n```\n\nppp",
		"crlf":       "ppp\r\n\r\n```diff\r\n+QQ\r\nkk\r\n-ZZ\r\nkk\r\n```\r\n\r\nppp",
		"unclosed":   "```diff\n+QQ\nkk\n-ZZ",
		"unclosed+":  "```diff\nkk\n+QQ",
		"empty":      "```diff\n+\n\n-\n\n+QQ\n\nkk\n-ZZ\n```\nppp",
		"list":       "- ppp\n\n  ```diff\n  +QQ\n  kk\n  -ZZ\n  ```\n- ppp",
		"quote":      "> ```diff\n> +QQ\n> kk\n> -ZZ\n> ```\n\nppp",
		"quote list": "> - ppp\n>\n>   ```diff\n>   +QQ\n>   kk\n>   -ZZ\n>   ```\n\nppp",
		"tabs":       "- ppp\n\n\t```diff\n\t+QQ\tQQ\n\tkk\n\t-ZZ\n\t```\n\nppp",
		"long":       "```diff\n+" + long + "\nkk\n-" + strings.Repeat("Z", 300) + "\nkk\n```",
		"two":        "```diff\n+QQ\n```\n\nppp\n\n```diff\n-ZZ\n```\n\n```go\nkk\n```",
		"escapes":    "```diff\n+QQ \x1b[31m Q\n-ZZ \x1b]0;x\x07 Z\nkk \x9b31m\n```",
		"tildes":     "~~~diff extra words\n+QQ\nkk\n-ZZ\n~~~",
	} {
		for _, theme := range []Theme{Dark, Light, Dark.WithASCII(true)} {
			for _, w := range []int{20, 40, 80} {
				res := cpuRenderer(t, defaultWait, nil).Render(context.Background(), body, w, theme)
				if res.Raw() {
					t.Fatalf("%s w%d: raw: %v", name, w, res.Reason)
				}
				assertTerminalSafe(t, res.Text)
				at, ends := foregrounds(res.Text)
				var add, del string
				for _, c := range at {
					if c.r == 'Q' && add == "" {
						add = c.fg
					}
					if c.r == 'Z' && del == "" {
						del = c.fg
					}
				}
				for _, c := range at {
					switch c.r {
					case 'k', 'p':
						if (add != "" && c.fg == add) || (del != "" && c.fg == del) {
							t.Errorf("%s theme %v w%d: %q of a kept line has the color %q:\n%q", name, theme, w, c.r, c.fg, res.Text)
						}
					case 'Q':
						if c.fg != add {
							t.Errorf("%s theme %v w%d: an added line in two colors %q, %q", name, theme, w, add, c.fg)
						}
					case 'Z':
						if c.fg != del {
							t.Errorf("%s theme %v w%d: a removed line in two colors %q, %q", name, theme, w, del, c.fg)
						}
					}
				}
				for i, fg := range ends {
					if fg != "" && (fg == add || fg == del) {
						t.Errorf("%s theme %v w%d: line %d ends with the color %q set", name, theme, w, i, fg)
					}
				}
				if t.Failed() {
					return
				}
			}
		}
	}
}

// A very big diff block is drawn or shown raw, never a panic, and stays safe.
func TestDiffColorsHugeBlock(t *testing.T) {
	t.Parallel()
	for name, body := range map[string]string{
		"many lines": "```diff\n" + strings.Repeat("+a\n-b\n", 500) + "```",
		"one line":   "```diff\n+" + strings.Repeat("a", 64<<10-20) + "\n```",
		"only signs": "```diff\n" + strings.Repeat("+\n", 20000) + "```",
	} {
		res := cpuRenderer(t, defaultWait, nil).Render(context.Background(), body, 80, Dark)
		if !res.Raw() {
			assertTerminalSafe(t, res.Text)
		}
		t.Logf("%s: raw %v %v, %d bytes", name, res.Raw(), res.Reason, len(res.Text))
	}
}
