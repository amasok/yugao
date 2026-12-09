package review

import (
	"html"
	"regexp"
	"strconv"
	"strings"

	"github.com/amasok/yugao/internal/i18n"
)

// The parts of a reply GitHub does not show, and the images GitHub fetches from elsewhere
// (openspec/changes/archive/2026-12-04-review-response design.md 5.4, 8 章 の秘密の持ち出し): a reply an agent
// wrote after reading someone else's text may hide something there, or put it in an image's
// URL, which GitHub fetches. The screens show the raw text and mark these.

var (
	htmlCommentRE = regexp.MustCompile(`<!--`)
	// A link reference definition: "[label]: destination" at the start of a line (at most
	// three spaces in), which GitHub shows nothing of ("[//]: # (text)" among them).
	refDefRE  = regexp.MustCompile(`(?m)^ {0,3}\[[^\]\n]+\]:[ \t]*\S`)
	detailsRE = regexp.MustCompile(`(?i)<details\b`)
	// imageRE is anything that may make GitHub fetch an image: Markdown's "![", and the
	// HTML elements and attributes of images.
	imageRE = regexp.MustCompile(`(?i)!\[|<\s*(?:img|image|picture|source|video|audio|svg|input)\b|\b(?:src|srcset|poster|background)\s*=`)
	// urlRE is what a browser may read as a URL of a host: an http(s), ftp or ws(s) scheme
	// (with or without the slashes: "https:evil.example" is one), or "//" and its
	// backslashed spellings; and data: (not fetched, but not GitHub's either).
	urlRE = regexp.MustCompile(`(?i)(?:\b(?:https?|ftps?|wss?|data):|//|\\\\|/\\|\\/)[^\s"'<>()\[\]]+`)
	// mdEscapeRE is a Markdown backslash escape of punctuation.
	mdEscapeRE = regexp.MustCompile("\\\\([!-/:-@\\[-`{-~])")
)

// HiddenParts are the parts of body GitHub does not show, and the images it would fetch
// from somewhere other than GitHub, in words with how many ("HTML のコメント 1").
func HiddenParts(body string) []string { return HiddenPartsIn(i18n.Default(), body) }

// HiddenPartsIn is HiddenParts in l.
func HiddenPartsIn(l i18n.Lang, body string) []string {
	var out []string
	add := func(what string, n int) {
		if n > 0 {
			out = append(out, what)
		}
	}
	n := len(htmlCommentRE.FindAllStringIndex(body, -1))
	add(tHiddenHTMLComments.F(l, n), n)
	n = len(refDefRE.FindAllStringIndex(body, -1))
	add(tHiddenRefDefs.F(l, n), n)
	n = len(detailsRE.FindAllStringIndex(body, -1))
	add("<details> "+strconv.Itoa(n), n)
	n = len(ExternalImages(body))
	add(tHiddenExternalImages.F(l, n), n)
	return out
}

// ExternalImages are the URLs in body, when it has an image, that are not GitHub's (GitHub
// fetches an image, so what its URL holds reaches that host). Markdown and HTML have many
// ways to write an image and its URL (an alt with brackets, a reference, srcset, an
// entity or an escape in the URL), so the body is not parsed: with any image in it, every
// URL of another host is counted, links among them (the marks are for the user to look,
// and the raw text shows them all).
func ExternalImages(body string) []string {
	// Entities and escapes are read as GitHub reads them, twice over for one written in
	// another ("&amp;#104;").
	s := body
	for range 2 {
		s = mdEscapeRE.ReplaceAllString(html.UnescapeString(s), "$1")
	}
	if !imageRE.MatchString(s) && !imageRE.MatchString(body) {
		return nil
	}
	// The URLs of the decoded text, and those of the raw one that are not among them (raw
	// HTML is not unescaped as Markdown is).
	var out []string
	seen := map[string]bool{}
	for _, text := range []string{s, body} {
		for _, u := range urlRE.FindAllString(text, -1) {
			if !githubImage(u) && !seen[u] {
				seen[u] = true
				out = append(out, u)
			}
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
