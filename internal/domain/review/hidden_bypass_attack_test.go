package review

import "testing"

// Spellings that Markdown or HTML read as an image of another host, but the marker misses.
func TestAttackExternalImageBypasses(t *testing.T) {
	for name, body := range map[string]string{
		"nested brackets in alt": "![a [b]](https://evil.com/x.png)",
		"gt in alt attribute":    `<img alt="a>b" src="https://evil.com/x.png">`,
		"shortcut ref image":     "![a]\n\n[a]: https://evil.com/x.png",
		"entity in scheme":       `<img src="&#104;ttps://evil.com/x.png">`,
		"srcset":                 `<img srcset="https://evil.com/x.png 1x">`,
		"picture source":         `<picture><source srcset="https://evil.com/x.png"></picture>`,
		"escaped bracket in alt": `![a\]b](https://evil.com/x.png)`,
	} {
		t.Run(name, func(t *testing.T) {
			if len(ExternalImages(body)) == 0 {
				t.Errorf("not marked: %q", body)
			}
		})
	}
}
