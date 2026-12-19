package app

import (
	"context"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/review"
)

// deadlineOthers keeps how long the reading of the others' pull requests was given.
type deadlineOthers struct{ left time.Duration }

func (o *deadlineOthers) Read(ctx context.Context, _ []string, _ bool) (review.OthersRead, review.GitHubRate, error) {
	if d, ok := ctx.Deadline(); ok {
		o.left = time.Until(d)
	}
	return review.OthersRead{}, review.GitHubRate{}, nil
}

// WithWaitsForTests makes the waits n times longer, the others' reading's included (#202);
// without it they are the program's.
func TestCrossWithWaitsForTests(t *testing.T) {
	t.Parallel()
	for _, n := range []int{0, 1, 3} {
		c, _, _, _, _ := crossFixture(1)
		o := &deadlineOthers{}
		c.others = o
		want := 1
		if n > 0 {
			c.WithWaitsForTests(n)
			want = n
		}
		if c.peekMax != crossPeekWait*time.Duration(want) || c.syncMax != crossSyncWait*time.Duration(want) {
			t.Errorf("n=%d: peekMax %v syncMax %v", n, c.peekMax, c.syncMax)
		}
		if _, err := c.Others(context.Background()); err != nil {
			t.Fatal(err)
		}
		bound := othersTimeout * time.Duration(want)
		if o.left > bound || o.left < bound-bound/4 {
			t.Errorf("n=%d: the others' reading was given %v, want about %v", n, o.left, bound)
		}
	}
}
