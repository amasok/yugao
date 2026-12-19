package app

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/store"
)

// The events written for the tools outside (#197, openspec/changes/archive/2026-12-17-external-tools design.md
// 2.1): in the transaction of the move they tell, kinds and counts only.

// events are the store's events, as "kind/approval/reason/request_kind/count/by" lines.
func (f *pubFix) events(t *testing.T) []string {
	t.Helper()
	var es []review.Event
	if err := f.st.View(context.Background(), func(tx *store.Tx) error {
		var err error
		es, _, err = tx.Events(0, store.MaxEventsRead)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range es {
		if string(e.ChangeID) != f.change {
			t.Errorf("event %+v of change %s, want %s", e, e.ChangeID, f.change)
		}
		out = append(out, fmt.Sprintf("%s/%s/%s/%s/%d/%s", e.Kind, e.Approval, e.Reason, e.RequestKind, e.Count, e.By))
	}
	return out
}

func wantEvents(t *testing.T, got []string, want ...string) {
	t.Helper()
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("events:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// The turn's moves: the user hands threads (counted), the agent asks for the review (the
// publishing's screen waits); taking the turn back and reading write none.
func TestEventsOfTheTurn(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newPubFix(t)
	for _, body := range []string{"直して", "ここも"} {
		if _, err := f.review.AddComment(ctx, pubUser, CommentInput{Change: f.change, Body: body}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := f.review.HandOff(ctx, pubUser, f.change); err != nil {
		t.Fatal(err)
	}
	wantEvents(t, f.events(t), "thread_handed////2/user")
	if err := f.review.TakeBack(ctx, pubUser, f.change); err != nil {
		t.Fatal(err)
	}
	if _, err := f.review.AddComment(ctx, pubUser, CommentInput{Change: f.change, Body: "もう一度"}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.review.HandOff(ctx, pubUser, f.change); err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.review.RequestReview(ctx, pubMCP, "", f.change, "読みました"); err != nil {
		t.Fatal(err)
	}
	// Reading writes nothing.
	if _, err := f.query.Overview(ctx, pubUser, f.change); err != nil {
		t.Fatal(err)
	}
	f.prepare(t)
	wantEvents(t, f.events(t), "thread_handed////2/user", "thread_handed////3/user", "approval_queued/publish_pr///0/agent")
}

// A hand-off refused (nothing to hand) leaves no event: the transaction rolled back.
func TestEventsNotKeptWhenRefused(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newPubFix(t)
	if _, err := f.review.HandOff(ctx, pubUser, f.change); err == nil {
		t.Fatal("handed nothing")
	}
	wantEvents(t, f.events(t))
}

// An approval sent: one approval_sent of its operations' count, by the user, however many
// times the sending runs.
func TestEventsOfSending(t *testing.T) {
	t.Parallel()
	f := newPubFix(t)
	f.approve(t)
	f.send(t)
	f.send(t)
	wantEvents(t, f.events(t), "approval_sent/publish_pr///2/user")
}

// A failed operation: one approval_failed; sent again and failing again, another; no
// approval_sent until it is.
func TestEventsOfFailing(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newPubFix(t)
	f.approve(t)
	refuse := func(outbox.Op) (outbox.Report, bool) {
		return outbox.Report{Outcome: outbox.Refused, Message: "既に PR #1 があります token=ghp_x /home/me/repo"}, true
	}
	f.remote.on("Create", refuse)
	f.send(t)
	f.send(t) // nothing to send: no second line
	wantEvents(t, f.events(t), "approval_failed/publish_pr/failed//0/user")
	if err := f.publish.Retry(ctx, pubUser, f.change); err != nil {
		t.Fatal(err)
	}
	f.send(t)
	wantEvents(t, f.events(t), "approval_failed/publish_pr/failed//0/user", "approval_failed/publish_pr/failed//0/user")
	// No column has the error's words.
	for _, w := range []string{"既に", "ghp_x", "/home/me"} {
		f.noText(t, w)
	}
	// Thrown away by the user: rejected once.
	if err := f.publish.Discard(ctx, pubUser, f.change); err != nil {
		t.Fatal(err)
	}
	wantEvents(t, f.events(t), "approval_failed/publish_pr/failed//0/user", "approval_failed/publish_pr/failed//0/user",
		"approval_rejected/publish_pr///0/user")
}

// noText fails when any column of any event has w.
func (f *pubFix) noText(t *testing.T, w string) {
	t.Helper()
	var es []review.Event
	if err := f.st.View(context.Background(), func(tx *store.Tx) error {
		var err error
		es, _, err = tx.Events(0, store.MaxEventsRead)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	for _, e := range es {
		if strings.Contains(fmt.Sprintf("%#v", e), w) {
			t.Errorf("an event has %q: %+v", w, e)
		}
	}
}

// A request: its id, kind and the threads' count; never the note.
func TestEventsOfARequest(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := publishedReviewed(t, false)
	line := f.lineThread(t)
	note := "上限は 5 分で入れた、と答えて"
	req, err := f.review.Request(ctx, pubUser, RequestInput{Change: f.change, Kind: "reply", Threads: []string{line.ID}, Note: note})
	if err != nil {
		t.Fatal(err)
	}
	got := f.events(t)
	if len(got) == 0 || got[len(got)-1] != "agent_request///reply/1/user" {
		t.Fatalf("events: %v", got)
	}
	var last review.Event
	if err := f.st.View(ctx, func(tx *store.Tx) error {
		es, _, err := tx.Events(0, store.MaxEventsRead)
		last = es[len(es)-1]
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if last.Request != req.ID {
		t.Errorf("request %q, want %q", last.Request, req.ID)
	}
	f.noText(t, "上限")
}

// The proposal of rewriting the pull request: put by the agent, an approval waits; the
// agent taking its own away writes none, the user's discarding does.
func TestEventsOfAnEditProposal(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := publishedReviewed(t, false)
	before := len(f.events(t))
	title := "新しい題"
	f.propose(t, pubMCP, &title, nil)
	if err := f.review.DiscardEdit(ctx, pubMCP, f.change); err != nil {
		t.Fatal(err)
	}
	f.propose(t, pubMCP, &title, nil)
	if err := f.review.DiscardEdit(ctx, pubUser, f.change); err != nil {
		t.Fatal(err)
	}
	wantEvents(t, f.events(t)[before:], "approval_queued/edit_pr///0/agent", "approval_queued/edit_pr///0/agent",
		"approval_rejected/edit_pr///0/user")
	f.noText(t, title)
}
