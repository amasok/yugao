package wire

import (
	"errors"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// Sending the replies, resolves and review requests the user approved (openspec/changes/archive/
// 2026-12-04-review-response design.md 5.4, 6 章, tasks 3.1〜3.6), through the fake GitHub.

// fixed is a handed-off change whose agent made a fix commit for the line thread, drafted
// a reply to it and asked the user; the user put the reply in what to send and chose to
// resolve the thread (the viewer started it, rev answered). rev's latest review asked for
// changes. A copy of one built once (pubsnap_test.go).
func fixed(t *testing.T) (*pubFixture, readmodel.Thread, string) {
	t.Helper()
	f, x := pubFromWith(t, "fixed", buildFixed)
	return f, x.line, x.fix
}

// fixedExtra is what fixed gives besides the fixture.
type fixedExtra struct {
	line readmodel.Thread
	fix  string
}

// buildFixed builds what fixed copies.
func buildFixed(t *testing.T) (*pubFixture, fixedExtra) {
	t.Helper()
	f := handedOffMine(t)
	line := f.lineThread(t)
	f.repo.Write("a.go", "1\n2\n3\n")
	fix := f.repo.Commit("fix: two to 2\n\nYugao-Thread: " + line.ID)
	if _, err := f.s.Review.DraftReply(ctx, mcp, line.ID, "2 にしました"); err != nil {
		t.Fatalf("draft: %v", err)
	}
	if _, _, err := f.s.Review.RequestReview(ctx, mcp, "", f.change, "直しました"); err != nil {
		t.Fatalf("request: %v", err)
	}
	if err := pickNow(f.s, user, line.ID, true); err != nil {
		t.Fatalf("pick: %v", err)
	}
	if _, err := f.s.Review.SetResolveOnSend(ctx, user, line.ID, true); err != nil {
		t.Fatalf("resolve on send: %v", err)
	}
	f.pulls.EditReview(1, func(r *fakegithub.ReviewData) {
		r.Latest = []fakegithub.Review{{Author: "rev", Association: "MEMBER", State: "CHANGES_REQUESTED"}}
	})
	return f, fixedExtra{line: line, fix: fix}
}

func (f *pubFixture) prepareRespond(t *testing.T) readmodel.RespondPreview {
	t.Helper()
	pv, err := f.s.Publish.PrepareRespond(ctx, user, f.change, false)
	if err != nil {
		t.Fatalf("prepare respond: %v", err)
	}
	return pv
}

func writeOps(ws []fakegithub.Write) string {
	var s []string
	for _, w := range ws {
		s = append(s, w.Op)
	}
	return strings.Join(s, ",")
}

// The round trip: push, reply with the link to the fix, resolve, ask again, in that order;
// a second send sends nothing more.
func TestRespondRoundTrip(t *testing.T) {
	t.Parallel()
	f, line, fix := fixed(t)
	pv := f.prepareRespond(t)
	if !pv.Push || pv.LocalOID != fix || len(pv.Commits) != 1 {
		t.Fatalf("push = %v %s %+v", pv.Push, pv.LocalOID, pv.Commits)
	}
	if len(pv.Replies) != 1 || !pv.Replies[0].Selected || !pv.Replies[0].Resolve || pv.Replies[0].ThreadID != line.ID {
		t.Fatalf("replies = %+v", pv.Replies)
	}
	url := "https://github.com/octo/hello/pull/1/commits/" + fix
	if want := "2 にしました\n\n修正: [" + fix[:7] + "](" + url + ")"; pv.Replies[0].Body.String() != want {
		t.Fatalf("body = %q, want %q", pv.Replies[0].Body, want)
	}
	if len(pv.Reviewers) != 1 || pv.Reviewers[0].Login != "rev" || !pv.Reviewers[0].Selected {
		t.Fatalf("reviewers = %+v", pv.Reviewers)
	}
	if _, err := f.s.Publish.ApproveRespond(ctx, agent, pv); !errors.Is(err, actor.ErrUserOnly) {
		t.Fatalf("an agent approved: %v", err)
	}
	if _, err := f.s.Publish.ApproveRespond(ctx, user, pv); err != nil {
		t.Fatalf("approve: %v", err)
	}
	res := f.send(t)
	if len(res.Responded) == 0 || res.Stopped != "" {
		t.Fatalf("send = %+v (%s)", res, f.states(t))
	}
	if got, _ := f.remoteOID("feat/x"); got != fix {
		t.Errorf("remote = %s, want %s", got, fix)
	}
	ws := f.pulls.Writes()
	if got := writeOps(ws); got != "AddThreadReply,ResolveThread,RequestReviews" {
		t.Fatalf("writes = %s", got)
	}
	tok, ok := outbox.MarkerAtEnd(ws[0].Body)
	if !ok || !strings.HasPrefix(ws[0].Body, pv.Replies[0].Body.String()+"\n\n") || !outbox.ValidToken(tok) {
		t.Errorf("reply body = %q", ws[0].Body)
	}
	if len(ws[2].Users) != 1 || ws[2].Users[0] != "U_rev" {
		t.Errorf("requested = %v", ws[2].Users)
	}
	got, err := f.s.Query.Thread(ctx, user, line.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.State != "resolved" || got.ReplyDraft != nil {
		t.Errorf("after the send: %s %+v", got.State, got.ReplyDraft)
	}
	found := false
	for _, c := range got.Comments {
		if c.Author == "github:me" && strings.HasPrefix(string(c.Body), "2 にしました") {
			found = true
		}
	}
	if !found {
		t.Errorf("the reply sent is not in the thread: %+v", got.Comments)
	}
	if again := f.send(t); again.Sent != 0 || len(f.pulls.Writes()) != 3 {
		t.Errorf("a second send = %+v, writes %d", again, len(f.pulls.Writes()))
	}
	// The sync after it keeps the reply once.
	f.sync(t)
	got, _ = f.s.Query.Thread(ctx, user, line.ID)
	n := 0
	for _, c := range got.Comments {
		if c.Author == "github:me" && c.Body != viewerNote {
			n++
		}
	}
	if n != 1 {
		t.Errorf("the reply is in the thread %d times: %+v", n, got.Comments)
	}
}

func (f *pubFixture) approveRespond(t *testing.T, again bool) {
	t.Helper()
	pv, err := f.s.Publish.PrepareRespond(ctx, user, f.change, again)
	if err != nil {
		t.Fatalf("prepare respond: %v", err)
	}
	if _, err := f.s.Publish.ApproveRespond(ctx, user, pv); err != nil {
		t.Fatalf("approve respond: %v", err)
	}
}

func countWrites(f *pubFixture, op string) int {
	n := 0
	for _, w := range f.pulls.Writes() {
		if w.Op == op {
			n++
		}
	}
	return n
}
