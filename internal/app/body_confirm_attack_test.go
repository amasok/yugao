package app

import (
	"context"
	"fmt"
	"testing"

	"github.com/amasok/yugao/internal/domain/review"
)

// What counts as a thread about the title or the body not resolved (#253): the title's and
// the lines' alike, one only addressed, one reopened; not one resolved, not one on the diff.
func TestBodyThreadsCountedByState(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newSendFix(t)
	count := func(want int, when string) {
		t.Helper()
		if n := f.prepare(t).BodyThreads; n != want {
			t.Errorf("%s: %d, want %d", when, n, want)
		}
	}
	if _, _, err := f.review.StartThread(ctx, pubUser, CommentInput{Change: f.change, Body: "差分の話", Path: "a.go", Line: 2}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.review.StartThread(ctx, pubUser, CommentInput{Change: f.change, Body: "全体の話"}); err != nil {
		t.Fatal(err)
	}
	count(0, "threads not about the title or the body")
	title := f.about(t, review.PartTitle, 0, 0)
	count(1, "the title's")
	line := f.aboutBody(t, 0, 1)
	count(2, "and a line's")
	if _, err := f.review.MarkAddressed(ctx, pubAgent, line, nil, "直しました"); err != nil {
		t.Fatal(err)
	}
	count(2, "one addressed")
	for _, id := range []string{title, line} {
		if _, err := f.review.Resolve(ctx, pubUser, id); err != nil {
			t.Fatal(err)
		}
	}
	count(0, "both resolved")
	if _, err := f.review.Reopen(ctx, pubUser, title); err != nil {
		t.Fatal(err)
	}
	count(1, "one reopened")
}

// The screen to publish read before a thread about the body was begun still approves: the
// count is no part of the approval.
func TestBodyThreadsNotInThePublishFingerprint(t *testing.T) {
	t.Parallel()
	f := newSendFix(t)
	before := f.prepare(t)
	f.aboutBody(t, 0, 1)
	f.about(t, review.PartTitle, 0, 0)
	after := f.prepare(t)
	if after.BodyThreads != 2 {
		t.Errorf("%d threads", after.BodyThreads)
	}
	if a, b := fmt.Sprintf("%+v", pubApproveInput(before)), fmt.Sprintf("%+v", pubApproveInput(after)); a != b {
		t.Errorf("what is approved moved with the threads:\n%s\n%s", a, b)
	}
	if _, err := f.publish.Approve(context.Background(), pubUser, pubApproveInput(before)); err != nil {
		t.Fatalf("the screen read before the threads was not approved: %v", err)
	}
}
