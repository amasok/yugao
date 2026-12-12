package app

import (
	"context"
	"testing"

	"github.com/amasok/yugao/internal/domain/review"
)

// The viewer's login of the reading reaches the view, only of a login's form
// (openspec/changes/archive/2026-12-10-cross-organize/design-read.md 3 章).
func TestCrossOthersViewer(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ in, want string }{
		{"Alice-1", "Alice-1"},
		{"", ""},
		{"\x1b[2Jme", ""},
		{"-bad", ""},
	} {
		c, _, _, _, _ := crossFixture(1)
		c.others = funcOthers(func() (review.OthersRead, review.GitHubRate, error) {
			return review.OthersRead{Viewer: tc.in}, review.GitHubRate{}, nil
		})
		got, err := c.Others(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if got.Viewer != tc.want {
			t.Errorf("viewer of %q = %q, want %q", tc.in, got.Viewer, tc.want)
		}
	}
}
