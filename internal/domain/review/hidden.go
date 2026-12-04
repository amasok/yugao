package review

import (
	"regexp"
	"strconv"
	"strings"
)

// The parts of a reply GitHub does not show, and the images GitHub fetches from elsewhere
// (openspec/changes/review-response design.md 5.4, 8 章 の秘密の持ち出し): a reply an agent
// wrote after reading someone else's text may hide something there, or put it in an image's
// URL, which GitHub fetches. The screens show the raw text and mark these.

var (
	htmlCommentRE = regexp.MustCompile(`<!--`)
	// A link reference definition: "[label]: destination" at the start of a line (at most
	// three spaces in), which GitHub shows nothing of ("[//]: # (text)" among them).
	refDefRE  = regexp.MustCompile(`(?m)^ {0,3}\[[^\]\n]+\]:[ \t]*\S`)
	detailsRE = regexp.MustCompile(`(?i)<details\b`)
	// Images: Markdown's ![alt](url …) and HTML's <img … src=url>.
	mdImageRE   = regexp.MustCompile(`!\[[^\]\n]*\]\(\s*<?([^\s)>]+)`)
	htmlImageRE = regexp.MustCompile(`(?i)<img\b[^>]*?\bsrc\s*=\s*["']?([^"'\s>]+)`)
	// A reference-style image's definition: the URL of "[label]: url" (any of them may be
	// one an image uses).
	refURLRE = regexp.MustCompile(`(?m)^ {0,3}\[[^\]\n]+\]:[ \t]*<?([^\s>]+)`)
	refImgRE = regexp.MustCompile(`!\[[^\]\n]*\]\[[^\]\n]*\]`)
)

// HiddenParts are the parts of body GitHub does not show, and the images it would fetch
// from somewhere other than GitHub, in words with how many ("HTML のコメント 1").
func HiddenParts(body string) []string {
	var out []string
	add := func(what string, n int) {
		if n > 0 {
			out = append(out, what+" "+strconv.Itoa(n))
		}
	}
	add("HTML のコメント", len(htmlCommentRE.FindAllStringIndex(body, -1)))
	add("リンクの参照の定義", len(refDefRE.FindAllStringIndex(body, -1)))
	add("<details>", len(detailsRE.FindAllStringIndex(body, -1)))
	add("github.com でない画像", len(ExternalImages(body)))
	return out
}

// ExternalImages are the URLs of body's images that are not GitHub's (GitHub fetches them,
// so what the URL holds reaches that host).
func ExternalImages(body string) []string {
	var urls []string
	for _, m := range mdImageRE.FindAllStringSubmatch(body, -1) {
		urls = append(urls, m[1])
	}
	for _, m := range htmlImageRE.FindAllStringSubmatch(body, -1) {
		urls = append(urls, m[1])
	}
	if refImgRE.MatchString(body) {
		for _, m := range refURLRE.FindAllStringSubmatch(body, -1) {
			urls = append(urls, m[1])
		}
	}
	var out []string
	for _, u := range urls {
		if !githubImage(u) {
			out = append(out, u)
		}
	}
	return out
}

// githubImage reports whether u is GitHub's: on github.com or its user content, or a path
// GitHub resolves in the repository.
func githubImage(raw string) bool {
	s := strings.ToLower(strings.TrimSpace(raw))
	rest := ""
	switch m := schemeRE.FindStringSubmatch(s); {
	case strings.HasPrefix(s, "//"), strings.HasPrefix(s, `\\`), strings.HasPrefix(s, `/\`), strings.HasPrefix(s, `\/`):
		return false // another host, the scheme left out
	case m == nil:
		return true // relative: the repository's file
	case m[1] != "https" && m[1] != "http":
		return false
	default:
		rest = s[len(m[0]):]
	}
	if !strings.HasPrefix(rest, "//") {
		return false
	}
	h := rest[2:]
	if i := strings.IndexAny(h, `/?#\`); i >= 0 {
		h = h[:i]
	}
	if strings.Contains(h, "@") {
		return false // a user's name before the host: not to be told apart by eye
	}
	if i := strings.LastIndexByte(h, ':'); i >= 0 {
		h = h[:i]
	}
	return h == "github.com" || strings.HasSuffix(h, ".github.com") || strings.HasSuffix(h, ".githubusercontent.com")
}

// schemeRE is a URL's scheme.
var schemeRE = regexp.MustCompile(`^([a-z][a-z0-9+.-]*):`)
