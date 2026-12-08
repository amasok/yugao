//go:build unix

package agentask

import (
	"strings"
	"testing"
	"unicode"
)

// fuzzBS is one backslash. The escapes below are built from it (bs + "u002f"), not
// written as one literal.
const fuzzBS = `\`

// credURLRefSlash is the escape reading of the earlier hasCredentialURL (before #83's
// rewrite for speed), a strings.NewReplacer, with the escape of "@" that #93 added.
var credURLRefSlash = strings.NewReplacer(
	fuzzBS+"/", "/",
	fuzzBS+"u002f", "/",
	fuzzBS+"u002F", "/",
	fuzzBS+"u0040", "@",
	fuzzBS+fuzzBS, fuzzBS,
)

// credURLRef is the earlier hasCredentialURL: strings.NewReplacer for the escapes and
// strings.FieldsFunc for the runs. hasCredentialURL must give the same answer.
func credURLRef(v string) bool {
	for range 4 {
		if !strings.Contains(v, fuzzBS) {
			break
		}
		r := credURLRefSlash.Replace(v)
		if r == v {
			break
		}
		v = r
	}
	runs := strings.FieldsFunc(v, func(r rune) bool {
		return unicode.IsSpace(r) || r == '"' || r == '\'' || r == '`' || r == '<' || r == '>'
	})
	for _, run := range runs {
		lastAt := strings.LastIndexByte(run, '@')
		if lastAt < 0 {
			continue
		}
		colon, sep, at := -1, -1, -1
		for i := len(run) - 1; i >= 0; i-- {
			switch run[i] {
			case ':':
				colon = i
			case '/', '?', '#':
				sep = i
			case '@':
				at = i
			}
			if i < 3 || run[i-3:i] != "://" {
				continue
			}
			if colon >= 0 && colon < lastAt && (sep < 0 || colon < sep) {
				return true
			}
			if at >= 0 && (sep < 0 || at < sep) {
				return true
			}
		}
	}
	return false
}

// FuzzHasCredentialURL compares hasCredentialURL with the earlier implementation.
func FuzzHasCredentialURL(f *testing.F) {
	bs := fuzzBS
	sl, sl2, sl4 := bs+"/", bs+bs+"/", bs+bs+bs+bs+"/"
	u2f, u2F := bs+"u002f", bs+"u002F"
	ideo := string(rune(0x3000))
	for _, s := range []string{
		"", "plain", "https://example.com/a@b", "postgres://u:pa/ss@h", "a https://h:8080/x@y b",
		"https:" + sl + sl + "tok@h",                                   // https:\/\/tok@h
		"https:" + sl2 + sl2 + "tok@h", "https:" + sl4 + sl4 + "tok@h", // escaped twice, four times
		"https:" + u2f + u2F + "tok@h", "https:" + bs + u2f + bs + u2f + "tok@h",
		`{"u":"https:` + sl + sl + `tok@h"}`, bs, bs + bs + bs, bs + "u002", bs + "u00",
		"x" + ideo + "https://tok@h" + ideo + "y", "https://tok" + ideo + "@h", ideo + "https:" + ideo + "//u:p@h",
		"https://tok@h\xff", "\xff\xfehttps://u:p@h", "https://\xc3@h", "https:/\xe3\x80/u@h",
		`"https://tok@h"`, "<https://u:p@h>", "'https://h'@x",
		"https:" + sl + sl + "tok" + bs + "u0040h", "https://u:p" + bs + bs + "u0040h", bs + "u004", "https://tok%40h",
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, v string) {
		if got, want := hasCredentialURL(v), credURLRef(v); got != want {
			t.Errorf("hasCredentialURL(%+q) = %v, earlier implementation %v", v, got, want)
		}
	})
}
