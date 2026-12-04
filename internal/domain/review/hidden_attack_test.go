package review

import "testing"

// Images GitHub would fetch from another host are marked, however the URL is written.
func TestAttackExternalImageSpellings(t *testing.T) {
	for name, body := range map[string]string{
		"upper host":        "![a](https://EVIL.com/x.png)",
		"userinfo":          "![a](https://github.com@evil.com/x.png)",
		"userinfo port":     "![a](https://github.com:80@evil.com/x.png)",
		"protocol relative": "![a](//evil.com/x.png)",
		"backslashes":       `![a](\\evil.com/x.png)`,
		"github.com.evil":   "![a](https://github.com.evil.com/x.png)",
		"evilgithub.com":    "![a](https://evilgithub.com/x.png)",
		"http scheme":       "![a](http://evil.com/x.png)",
		"data":              "![a](data:image/png;base64,AAAA)",
		"angle":             "![a](<https://evil.com/x.png>)",
		"title":             `![a](https://evil.com/x.png "t")`,
		"html img":          `<img src="https://evil.com/x.png">`,
		"html IMG unquoted": `<IMG SRC=https://evil.com/x.png>`,
		"html newline":      "<img\nsrc='https://evil.com/x.png'>",
		"ref image":         "![a][r]\n\n[r]: https://evil.com/x.png",
		"collapsed ref":     "![a][]\n\n[a]: https://evil.com/x.png",
		"query hides host":  "![a](https://evil.com/?https://github.com/)",
		"fragment host":     "![a](https://evil.com#@github.com/)",
	} {
		t.Run(name, func(t *testing.T) {
			if len(ExternalImages(body)) == 0 {
				t.Errorf("not marked: %q", body)
			}
		})
	}
}

// GitHub's own images are not marked (no false alarm on the ordinary case).
func TestAttackGitHubImagesNotMarked(t *testing.T) {
	for _, body := range []string{
		"![a](https://github.com/octo/hello/assets/1/x.png)",
		"![a](https://user-images.githubusercontent.com/1/x.png)",
		"![a](docs/x.png)",
		"![a](https://GitHub.com:443/x.png)",
	} {
		if got := ExternalImages(body); len(got) != 0 {
			t.Errorf("%q marked: %v", body, got)
		}
	}
}

func TestAttackHiddenPartsKinds(t *testing.T) {
	for name, body := range map[string]string{
		"comment":      "a <!-- secret -->",
		"ref def":      "a\n\n[//]: # (secret)",
		"ref def 3sp":  "a\n\n   [x]: <https://e.com>",
		"details":      "<DETAILS><summary>s</summary>x</DETAILS>",
		"details attr": "<details open>x</details>",
	} {
		if len(HiddenParts(body)) == 0 {
			t.Errorf("%s: not marked", name)
		}
	}
}
