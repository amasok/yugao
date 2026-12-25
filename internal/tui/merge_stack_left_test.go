package tui

import (
	"context"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/readmodel"
)

// A repository gone into is left while GitHub merges its stack: the result is still waited
// for, said with the repository's name, and its store closed only then.
func TestLeaveWhileGitHubMerges(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		res  readmodel.SendResult
		says string
		bad  bool
	}{
		"merged":      {bothIn, "octo/hello: #364 ・ #366 を merge しました", false},
		"failed":      {readmodel.SendResult{Stopped: "GitHub が断りました"}, "octo/hello: GitHub が断りました", true},
		"still at it": {atIt, "octo/hello: GitHub がまだ merge しています", false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := newHere(t, true)
			c := h.c
			rec := &stackRec{follows: []readmodel.SendResult{tc.res}}
			in := New(context.Background(), Options{Query: h.q, Review: noWrites{}, Publish: rec, Scope: "octo/hello", Poll: -1, SyncPoll: -1})
			closed, cancelled := 0, false
			c.inner, c.innerCancel, c.innerClose = in, func() { cancelled = true }, func() error { closed++; return nil }
			in.following = true
			cmd := c.backOut()
			if c.inner != nil || !cancelled || closed != 0 {
				t.Fatalf("inner %v, cancelled %v, closed %d", c.inner != nil, cancelled, closed)
			}
			runAll(c, cmd)
			if rec.waited != 1 || closed != 1 || !strings.HasPrefix(c.status, tc.says) || c.isErr != tc.bad {
				t.Errorf("waited %d times, closed %d, %q (an error: %v)", rec.waited, closed, c.status, c.isErr)
			}
		})
	}
}

// With no merge waited for, the store is closed at once and nothing is waited for.
func TestLeaveWithNothingToWaitFor(t *testing.T) {
	t.Parallel()
	h := newHere(t, true)
	c, rec, closed := h.c, &stackRec{}, 0
	c.inner = New(context.Background(), Options{Query: h.q, Review: noWrites{}, Publish: rec, Poll: -1, SyncPoll: -1})
	c.innerCancel, c.innerClose = func() {}, func() error { closed++; return nil }
	c.backOut()
	if closed != 1 || rec.waited != 0 {
		t.Errorf("closed %d, waited %d", closed, rec.waited)
	}
}
