package review

import (
	"reflect"
	"strings"
	"testing"
)

// Within a thread handed off, a bot's or an outsider's comment is shown only when the user
// gave the thread (#18 の 3、design.md 4.3).
func TestHandedComments(t *testing.T) {
	bot := func(g *GHComment) { g.AuthorType, g.Insider = "Bot", false }
	outsider := func(g *GHComment) { g.Insider = false }
	insiderBot := func(g *GHComment) { g.AuthorType = "Bot" }
	cs := []Comment{ghc("rev", 1, nil), ghc("me", 2, outsider), ghc("stranger", 3, outsider), ghc("ci", 4, bot),
		ghc("app", 5, insiderBot)}
	seen := ghc("old", 6, outsider)
	seen.AgentVisible = true
	local := Comment{ID: "cm_local", Author: "user:tui", Origin: OriginLocal}
	cs = append(cs, seen, local)
	th := ghThread()
	if got := HandedComments(th, cs, "ME"); !reflect.DeepEqual(got, []CommentID{"cm_rev", "cm_me"}) {
		t.Errorf("auto: %v", got)
	}
	th.Hold = HoldGive
	if got := HandedComments(th, cs, "me"); !reflect.DeepEqual(got, []CommentID{"cm_rev", "cm_me", "cm_stranger", "cm_ci", "cm_app"}) {
		t.Errorf("given: %v", got)
	}
}

func TestHiddenParts(t *testing.T) {
	for _, tc := range []struct {
		body string
		want []string
	}{
		{"ふつうの返信 [link](https://example.com)", nil},
		{"a <!-- x --> b <!-- y -->", []string{"HTML のコメント 2"}},
		{"a\n[//]: # (secret)\n", []string{"リンクの参照の定義 1"}},
		{"a\n   [x]: https://example.com\n[y]: z", []string{"リンクの参照の定義 2"}},
		{"<DETAILS><summary>s</summary>x</details>", []string{"<details> 1"}},
		{"![a](https://evil.example/p?q=secret)", []string{"github.com でない画像・URL 1"}},
		{`<img src="http://evil.example/x">`, []string{"github.com でない画像・URL 1"}},
		{"![a][r]\n\n[r]: https://evil.example/x", []string{"リンクの参照の定義 1", "github.com でない画像・URL 1"}},
		{"![a](docs/a.png)\n[//]: # (note)", []string{"リンクの参照の定義 1"}},
		{"![a](https://user-images.githubusercontent.com/1.png) ![b](docs/a.png) ![c](https://github.com/o/r/raw/x.png)", nil},
	} {
		if got := HiddenParts(tc.body); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%q: %v, want %v", tc.body, got, tc.want)
		}
	}
}

// What only looks like GitHub is another host.
func TestGitHubImage(t *testing.T) {
	for raw, want := range map[string]bool{
		"https://github.com/a.png": true, "https://avatars.githubusercontent.com/u/1": true,
		"HTTPS://GITHUB.COM/a.png": true, "https://github.com:443/a.png": true, "a/b.png": true, "/a.png": true,
		"https://github.com.evil.example/a": false, "https://evilgithub.com/a": false,
		"https://github.com@evil.example/a": false, "//evil.example/a": false, `\\evil.example\a`: false,
		"javascript:alert(1)": false, "data:image/png;base64,AAAA": false, "ftp://github.com/a": false,
		"https://evil.example/github.com": false, "https:evil.example": false,
	} {
		if got := githubImage(raw); got != want {
			t.Errorf("githubImage(%q) = %v, want %v", raw, got, want)
		}
	}
	if got := ExternalImages("![x](https://evil.example/a) ![x](https://evil.example/b) ![x](https://evil.example/a)"); len(got) != 2 {
		t.Errorf("external = %v", got)
	}
	// Another host's link in a body with an image counts too; without an image, none does.
	if got := ExternalImages("![x](docs/a.png) [見て](https://evil.example/?q=secret)"); len(got) != 1 {
		t.Errorf("link with an image = %v", got)
	}
	if got := ExternalImages(strings.Repeat("[見て](https://evil.example/) ", 2)); len(got) != 0 {
		t.Errorf("links only = %v", got)
	}
}
