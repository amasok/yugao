package review

import (
	"strings"
	"testing"
)

// CommentMark and CommentPlace (openspec/changes/archive/2026-12-18-hub-feed design.md 1.2): only the mark of
// a github.com URL is taken, and the place is made from the given names alone.
func TestCommentMark(t *testing.T) {
	t.Parallel()
	digits20 := strings.Repeat("9", 20)
	under := "https://github.com/a/b/pull/1#discussion_r1"
	pad := strings.Repeat("x", 512-len(under))
	for _, tc := range []struct{ in, want string }{
		{"https://github.com/acme/api/pull/42#discussion_r1234567", "discussion_r1234567"},
		{"https://github.com/acme/api/pull/42#issuecomment-7654321", "issuecomment-7654321"},
		{"https://github.com/acme/api/pull/42#pullrequestreview-11", "pullrequestreview-11"},
		{"https://github.com/other/repo/pull/9#discussion_r5", "discussion_r5"}, // the path is not looked at
		{"https://github.com/a/b/pull/1#discussion_r" + digits20, "discussion_r" + digits20},
		{"https://github.com/a/b/pull/1#discussion_r" + digits20 + "9", ""},
		{"https://github.com/a/b/pull/1#discussion_r", ""},
		{"https://github.com/a/b/pull/1#discussion_r1#issuecomment-2", ""},
		{"https://github.com/a/b/pull/1##discussion_r1", ""},
		{"https://github.com/a/b/pull/1", ""},
		{"https://evil.example/a/b/pull/1#discussion_r1", ""},
		{"https://github.com.evil.example/a#discussion_r1", ""},
		{"http://github.com/a/b/pull/1#discussion_r1", ""},
		{"https://user@github.com/a/b/pull/1#discussion_r1", ""},
		{"https://github.com:443/a/b/pull/1#discussion_r1", ""},
		{"https://github.com/a/b/pull/1?x=1#discussion_r1x", ""},
		{"https://github.com/a/b/pull/1#discussion_r1x", ""},
		{"https://github.com/a/b/pull/1#discussion_r1 ", ""},
		{"https://github.com/a/b/pull/1#discussion_r1\n", ""},
		{"https://github.com/a/b/pull/1#Discussion_r1", ""},
		{"", ""},
		{"https://github.com/a/b/pull/1" + pad + "#discussion_r1", "discussion_r1"}, // 512 bytes
		{"https://github.com/a/b/pull/1" + pad + "x#discussion_r1", ""},             // 513
	} {
		if got := CommentMark(tc.in); got != tc.want {
			t.Errorf("CommentMark(%.80q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestCommentPlace(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		owner, name string
		number      int
		mark, want  string
	}{
		{"acme", "api", 42, "discussion_r1", "https://github.com/acme/api/pull/42#discussion_r1"},
		{"acme", "api", 42, "pullrequestreview-3", "https://github.com/acme/api/pull/42#pullrequestreview-3"},
		{"acme", "api", 0, "discussion_r1", ""},
		{"acme", "api", -1, "discussion_r1", ""},
		{"", "api", 42, "discussion_r1", ""},
		{"acme", "", 42, "discussion_r1", ""},
		{"acme", "..", 42, "discussion_r1", ""},
		{"ac/me", "api", 42, "discussion_r1", ""},
		{"acme", "api", 42, "", ""},
		{"acme", "api", 42, "discussion_r1#x", ""},
		{"acme", "api", 42, "evil", ""},
	} {
		if got := CommentPlace(tc.owner, tc.name, tc.number, tc.mark); got != tc.want {
			t.Errorf("CommentPlace(%q, %q, %d, %q) = %q, want %q", tc.owner, tc.name, tc.number, tc.mark, got, tc.want)
		}
	}
}
