package webui

import (
	"regexp"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// Attacks on the pages' word tables beyond assets_text_test.go: how many values a
// t() call gives against the holes of its word, calls whose key is not a literal, and the
// words the server's values (kinds, states, events, send modes) are looked up by.

var ternaryRE = regexp.MustCompile(`^[^"?]+\? "([A-Za-z0-9_]+)" : "([A-Za-z0-9_]+)"`)

// tCalls are the calls of t( in src: the key (when a literal) and how many values follow.
type tCall struct {
	key  string
	args int
	lit  bool
	at   string
}

func scanTCalls(src string) []tCall {
	var out []tCall
	for i := 0; i < len(src); i++ {
		if !strings.HasPrefix(src[i:], "t(") {
			continue
		}
		if i > 0 {
			c := src[i-1]
			if c == '_' || c == '.' || c == '$' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') {
				continue
			}
		}
		// A definition: function t(key).
		if i >= 9 && strings.HasSuffix(src[:i], "function ") {
			continue
		}
		depth, commas, j := 1, 0, i+2
		var quote byte
		for ; j < len(src) && depth > 0; j++ {
			c := src[j]
			if quote != 0 {
				if c == '\\' {
					j++
				} else if c == quote {
					quote = 0
				}
				continue
			}
			switch c {
			case '"', '\'', '`':
				quote = c
			case '(', '[', '{':
				depth++
			case ')', ']', '}':
				depth--
			case ',':
				if depth == 1 {
					commas++
				}
			}
		}
		body := src[i+2 : j-1]
		line := strings.Count(src[:i], "\n") + 1
		c := tCall{args: commas, at: strings.TrimSpace(body), lit: false}
		_ = line
		if strings.HasPrefix(body, `"`) {
			if e := strings.Index(body[1:], `"`); e >= 0 {
				c.key, c.lit = body[1:1+e], true
			}
		}
		if strings.TrimSpace(body) == "" {
			c.args = -1
		}
		out = append(out, c)
	}
	return out
}

// holesOf is how many values a word takes: its largest {n} plus one.
func holesOf(s string) int {
	n := 0
	for _, h := range holeRE.FindAllString(s, -1) {
		if v := int(h[1]-'0') + 1; v > n {
			n = v
		}
	}
	return n
}

func TestAttackPageTCallsFillTheirHoles(t *testing.T) {
	t.Parallel()
	for _, js := range []string{"app.js", "register.js"} {
		tab := readTable(t, js)
		calls := scanTCalls(code(tab.rest))
		if len(calls) < 10 {
			t.Fatalf("%s: only %d calls of t( found", js, len(calls))
		}
		for _, c := range calls {
			if !c.lit && ternaryRE.MatchString(c.at) {
				// t(cond ? "a" : "b", ...): both words are looked at.
				m := ternaryRE.FindStringSubmatch(c.at)
				for _, k := range m[1:3] {
					for _, lang := range []string{"ja", "en"} {
						w, ok := tab.words[lang][k]
						if !ok {
							t.Errorf("%s: t(%q) has no %s", js, k, lang)
						} else if want := holesOf(w); c.args < want {
							t.Errorf("%s: t(%q) gives %d values, %s has %d holes", js, k, c.args, lang, want)
						}
					}
				}
				continue
			}
			if !c.lit {
				// Only the definition of t and the attribute read of data-t may be non-literal.
				if c.at != "key" && c.at != `e.getAttribute("data-t")` {
					t.Errorf("%s: t(%s) has a key that is not a literal", js, c.at)
				}
				continue
			}
			for _, lang := range []string{"ja", "en"} {
				w, ok := tab.words[lang][c.key]
				if !ok {
					t.Errorf("%s: t(%q) has no %s", js, c.key, lang)
					continue
				}
				if want := holesOf(w); c.args < want {
					t.Errorf("%s: t(%q) gives %d values, %s has %d holes: %q", js, c.key, c.args, lang, want, w)
				}
			}
		}
	}
}

// A word with a hole that nothing fills is shown as "{0}"; a word with no hole given a
// value does no harm, but the holes of ja and en must be the same set (checked by
// assets_text_test.go). Here: no word has a hole of a number past 3, and none is written
// as a brace the replace does not read.
func TestAttackPageWordsHoleShapes(t *testing.T) {
	t.Parallel()
	for _, js := range []string{"app.js", "register.js"} {
		tab := readTable(t, js)
		for lang, ws := range tab.words {
			for k, w := range ws {
				if holesOf(w) > 5 {
					t.Errorf("%s %s.%s: a hole past 5: %q", js, lang, k, w)
				}
				if strings.Contains(w, "{}") || strings.Contains(w, "%s") || strings.Contains(w, "%d") {
					t.Errorf("%s %s.%s: a hole the page does not fill: %q", js, lang, k, w)
				}
			}
		}
	}
}

// word("kind_", v) falls back to v itself: every value the server sends has its word in
// both languages, or the English page shows the raw value (or, worse, nothing English).
func TestAttackPageWordsOfServerValues(t *testing.T) {
	t.Parallel()
	tab := readTable(t, "app.js")
	var want []string
	for _, k := range []string{readmodel.ScreenPublish, readmodel.ScreenRespond, readmodel.ScreenMerge,
		readmodel.ScreenReview, readmodel.ScreenEdit, readmodel.ScreenLink, readmodel.ScreenAlignBase} {
		want = append(want, "kind_"+k)
	}
	for _, s := range []review.GroupItemState{review.GroupWaiting, review.GroupExcluded, review.GroupChanged,
		review.GroupBlocked, review.GroupSending, review.GroupSent, review.GroupHeld, review.GroupFailed, review.GroupGone} {
		want = append(want, "st_"+string(s))
	}
	for _, e := range []string{readmodel.ReviewComment, readmodel.ReviewApprove, readmodel.ReviewRequestChanges} {
		want = append(want, "ev_"+e)
	}
	for _, m := range []string{readmodel.SendSubmit, readmodel.SendPending} {
		want = append(want, "mode_"+m)
	}
	for _, k := range want {
		for _, lang := range []string{"ja", "en"} {
			if tab.words[lang][k] == "" {
				t.Errorf("%s has no %s", lang, k)
			}
		}
	}
}
