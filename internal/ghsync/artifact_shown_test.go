package ghsync

import (
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/github"
)

// The confirmation's reading takes "\r\n" for a line end, and nothing else for what it is
// not: the SHA-256 stays that of GitHub's own body.
func TestArtifactShownLineEnds(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		body, want string
		exact      bool
	}{
		"plain":            {"a\nb\n", "a\nb\n", true},
		"CRLF":             {"a\r\nb\r\n", "a\nb\n", true},
		"CRLF and escapes": {"a\r\n\x1b[2Jb", "", false},
		"too large":        {strings.Repeat("a\r\n", review.MaxArtifactBody/2), "", false},
	} {
		got := artifactShown(github.Artifact{Name: "n", Type: "generic", Body: tc.body})
		if got.BodyExact != tc.exact || (tc.exact && got.Body != tc.want) || got.BodySHA != review.ArtifactBodySHA(tc.body) {
			t.Errorf("%s: exact %v, %d bytes, sha %s", name, got.BodyExact, len(got.Body), got.BodySHA)
		}
	}
}
