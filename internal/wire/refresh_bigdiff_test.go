package wire

import (
	"strings"
	"testing"
)

// A head whose diff grew past the diff's limit (#53) does not stop the refresh for good:
// the line threads it cannot place become outdated, and the change moves on.
func TestRefreshOutdatesWhenTheDiffIsTooLarge(t *testing.T) {
	t.Parallel()
	r, s, c, th := setup60(t)
	r.Write("big.txt", strings.Repeat("x\n", 200_001))
	r.Commit("a huge file")
	if _, err := s.Review.Refresh(ctx, user, string(c.ID)); err != nil {
		t.Fatalf("refresh: %v", err)
	}
	if a := oneThread(t, s, string(th.ID)).Anchor; !a.Outdated {
		t.Fatalf("anchor = %+v", a)
	}
}
