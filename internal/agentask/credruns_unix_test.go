//go:build unix

package agentask

import (
	"slices"
	"strings"
	"testing"
	"unicode"
)

// jsonSlash reads as strings.NewReplacer with the same pairs would (the first that
// matches at each place, left to right).
func TestJSONSlashAsReplacer(t *testing.T) {
	bs := "\\"
	rep := strings.NewReplacer(bs+"/", "/", bs+"u002f", "/", bs+"u002F", "/", bs+"u0040", "@", bs+bs, bs)
	for _, v := range []string{
		"", "plain", bs, bs + bs, bs + bs + bs, bs + "/", bs + bs + "/", bs + bs + bs + "/",
		"https:" + bs + "/" + bs + "/tok@h", "https:" + bs + "u002f" + bs + "u002Ftok@h",
		bs + "u002", bs + "u002x", bs + "U002f", bs + "n" + bs + "t" + bs + "\"", "a" + bs + "u002f" + bs,
		"日本" + bs + "/語" + bs + bs + "u002f",
	} {
		got, changed := jsonSlash(v)
		if want := rep.Replace(v); got != want || changed != (want != v) {
			t.Errorf("jsonSlash(%q) = %q %v, want %q", v, got, changed, want)
		}
	}
}

// credRuns cuts a value as strings.FieldsFunc with white space and quotes did: the
// faster cut changes no run (non-ASCII spaces, invalid UTF-8, quotes at the ends).
func TestCredRunsAsFieldsFunc(t *testing.T) {
	nbsp, ideo, nel, lsep := string(rune(0xa0)), string(rune(0x3000)), string(rune(0x85)), string(rune(0x2028))
	for _, v := range []string{
		"", " ", "a", " a b  c ", "\"a\"'b'`c`<d>e", "http://u:p@h\tx\ny\rz\vw\fq",
		"a" + nbsp + "b" + ideo + "c" + nel + "d" + lsep + "e",
		"a\xffb \xc3 c\xe3\x80", "日本語 https://tok@h です", strings.Repeat("a ", 50),
	} {
		want := strings.FieldsFunc(v, func(r rune) bool {
			return unicode.IsSpace(r) || r == '"' || r == '\'' || r == '`' || r == '<' || r == '>'
		})
		got := slices.Collect(credRuns(v))
		if !slices.Equal(got, want) {
			t.Errorf("credRuns(%+q) = %+q, want %+q", v, got, want)
		}
	}
	// A user's break stops it.
	n := 0
	for range credRuns("a b c") {
		n++
		break
	}
	if n != 1 {
		t.Errorf("runs after break: %d", n)
	}
}
