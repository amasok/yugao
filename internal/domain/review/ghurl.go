package review

import (
	"regexp"
	"strconv"
	"strings"
)

// GitHub's URLs are not kept as GitHub gave them (openspec/changes/archive/2026-12-04-review-response
// design.md 2.3): a URL is taken apart, each part checked, and the URL yugao keeps is made
// again from the parts (the repository's names are the link's). A URL that is not of its
// form is not kept.

var (
	fragmentRE = regexp.MustCompile(`^(?:discussion_r[0-9]{1,20}|issuecomment-[0-9]{1,20}|pullrequestreview-[0-9]{1,20})$`)
	repoPartRE = regexp.MustCompile(`^[A-Za-z0-9._-]{1,100}$`)
)

// ValidRepoName reports whether s is "owner/name" of GitHub's form: a login, then a name of
// [A-Za-z0-9._-] that is not "." or "..".
func ValidRepoName(s string) bool {
	owner, name, ok := strings.Cut(s, "/")
	return ok && ValidLogin(owner) && repoPartRE.MatchString(name) && name != "." && name != ".."
}

// ForkHead is what a change keeps of its pull request's head repository (Change.HeadRepo):
// head ("owner/name", as GitHub gave it) when it is of GitHub's form and is not base (the
// pull request's repository, compared ignoring case), else "" (the same repository, a
// fork that is gone, or a name not of the form).
func ForkHead(head, base string) string {
	if !ValidRepoName(head) || strings.EqualFold(head, base) {
		return ""
	}
	return head
}

// HeadLabel is how c's head is shown: "owner:branch" for a pull request from a fork (as
// GitHub shows it), the branch otherwise. A HeadRepo not of GitHub's form, or of one's own
// change (whose head is always the repository's: written outside yugao), is not shown.
func (c Change) HeadLabel() string {
	if !c.IsTheirs() || !ValidRepoName(c.HeadRepo) {
		return c.HeadBranch
	}
	owner, _, _ := strings.Cut(c.HeadRepo, "/")
	return owner + ":" + c.HeadBranch
}

// ValidRepoPath reports whether p is a plain path of a git tree as GitHub gives one: not
// empty, relative, with no empty, "." or ".." part, no backslash and no control character
// (2.3).
func ValidRepoPath(p string) bool {
	if p == "" || strings.ContainsAny(p, "\\") {
		return false
	}
	for _, r := range p {
		if r < 0x20 || r == 0x7f {
			return false
		}
	}
	for _, part := range strings.Split(p, "/") {
		if part == "" || part == "." || part == ".." {
			return false
		}
	}
	return true
}

// PullURL is pull request number's page in owner/name ("" when the names are not of
// GitHub's form).
func PullURL(owner, name string, number int) string {
	if !ValidLogin(owner) || !repoPartRE.MatchString(name) || name == "." || name == ".." || number <= 0 {
		return ""
	}
	return "https://github.com/" + owner + "/" + name + "/pull/" + strconv.Itoa(number)
}

// pullPage takes u apart and reports whether it is exactly pull request number's page in
// owner/name (the names compared without case): https, the host github.com, nothing but the
// path /<owner>/<name>/pull/<number>. It returns
// the fragment.
func pullPage(u, owner, name string, number int) (string, bool) {
	if PullURL(owner, name, number) == "" {
		return "", false
	}
	// Taken apart by hand (the domain does not import net): anything but the exact form —
	// a user, a port, a query, an escape — is not of it.
	const prefix = "https://github.com/"
	if len(u) > 512 || !strings.HasPrefix(u, prefix) {
		return "", false
	}
	path, frag, _ := strings.Cut(u[len(prefix):], "#")
	parts := strings.Split(path, "/")
	if len(parts) != 4 || !strings.EqualFold(parts[0], owner) || !strings.EqualFold(parts[1], name) ||
		parts[2] != "pull" || parts[3] != strconv.Itoa(number) {
		return "", false
	}
	return frag, true
}

// CheckPullURL is u made again as pull request number's page in owner/name, when u is
// that page with no fragment ("" otherwise).
func CheckPullURL(u, owner, name string, number int) string {
	frag, ok := pullPage(u, owner, name, number)
	if !ok || frag != "" || strings.Contains(u, "#") {
		return ""
	}
	return PullURL(owner, name, number)
}

// CommentMark is the fragment of u when u is a comment's place on github.com (the store's
// URL of what was sent, openspec/changes/archive/2026-12-18-hub-feed design.md 1.2 の 3): at most 512 bytes,
// https://github.com/ before anything else, exactly one #, and after it a review comment's,
// a comment's or a review's mark whole ("" otherwise). The path is not looked at: the URL
// shown is made again from the registration and the change (CommentPlace).
func CommentMark(u string) string {
	const prefix = "https://github.com/"
	if len(u) > 512 || !strings.HasPrefix(u, prefix) || strings.Count(u, "#") != 1 {
		return ""
	}
	_, frag, _ := strings.Cut(u, "#")
	if !fragmentRE.MatchString(frag) {
		return ""
	}
	return frag
}

// CommentPlace is mark's place on pull request number's page in owner/name: "" when the
// names or the number are not of GitHub's form (PullURL) or mark is not a comment's.
func CommentPlace(owner, name string, number int, mark string) string {
	page := PullURL(owner, name, number)
	if page == "" || !fragmentRE.MatchString(mark) {
		return ""
	}
	return page + "#" + mark
}

// CheckCommentURL is u made again as a comment's place on pull request number's page in
// owner/name: the page, and a fragment that is a review comment's, a comment's or a
// review's ("" otherwise).
func CheckCommentURL(u, owner, name string, number int) string {
	frag, ok := pullPage(u, owner, name, number)
	if !ok || !fragmentRE.MatchString(frag) {
		return ""
	}
	return PullURL(owner, name, number) + "#" + frag
}
