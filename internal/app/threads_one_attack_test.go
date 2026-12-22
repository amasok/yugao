package app

import (
	"context"
	"testing"
)

// 届かないスレッドは無いスレッドと同じ答え (#259)。change が誤っていても、あることを
// 答えの違いで漏らさない。
func TestAttackThreadsOneNotReachedBadChange(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newSendFix(t)
	draft, err := f.review.AddComment(ctx, pubUser, CommentInput{Change: f.change, Body: "下書き", Path: "a.go", Line: 2})
	if err != nil {
		t.Fatal(err)
	}
	for _, change := range []string{"chg_01J0000000000000000000ZZZZ", "no-such-branch", "pr:999", "pr:x"} {
		_, want := f.query.Threads(ctx, pubMCP, change, ThreadFilter{Thread: "th_01J0000000000000000000ZZZZ"})
		_, got := f.query.Threads(ctx, pubMCP, change, ThreadFilter{Thread: string(draft.ID)})
		if want == nil || got == nil || got.Error() != want.Error() {
			t.Errorf("change %q: a draft's thread answers %q, one not there %q", change, got, want)
		}
	}
}
