package app

import (
	"context"
	"slices"
	"testing"
)

// An approval that only pushed is told apart from one that also replied (#329).
func TestRespondPushOnlyIsTold(t *testing.T) {
	t.Parallel()
	for _, only := range []bool{true, false} {
		f, _, _ := fixed(t)
		pv := f.prepareRespond(t)
		if !pv.Push {
			t.Fatalf("nothing to push: %+v", pv)
		}
		if only {
			for i := range pv.Replies {
				pv.Replies[i].Selected = false
			}
			for i := range pv.Reviewers {
				pv.Reviewers[i].Selected = false
			}
		}
		if _, err := f.publish.ApproveRespond(context.Background(), pubUser, pv); err != nil {
			t.Fatalf("approve: %v", err)
		}
		res := f.send(t)
		if !slices.Equal(res.Responded, []string{f.change}) || slices.Contains(res.PushOnly, f.change) != only {
			t.Errorf("only the push %v: responded %v, push only %v (%s)", only, res.Responded, res.PushOnly, f.states(t))
		}
	}
}
