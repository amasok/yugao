package wire

import (
	"errors"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// The round trip after the pull request (openspec/changes/archive/2026-12-04-review-response design.md 4 章,
// tasks 2.1〜2.5): the user hands GitHub's review to the agent, the agent drafts replies,
// the user picks what to send. The rules of it are tested in app (reply_test.go,
// reply_attack_test.go, #136); here is the round trip through the real git, the real
// store and a fake GitHub, and the helpers other wire tests use.

func (f *pubFixture) lineThread(t *testing.T) readmodel.Thread {
	t.Helper()
	for _, th := range f.ghThreads(t) {
		if th.GitHub.Subject == string(review.SubjectLine) {
			return th
		}
	}
	t.Fatal("no line thread")
	return readmodel.Thread{}
}

func (f *pubFixture) agentThreads(t *testing.T, by actor.Actor, filter app.ThreadFilter) []readmodel.Thread {
	t.Helper()
	ths, err := f.s.Query.Threads(ctx, by, f.change, filter)
	if err != nil {
		t.Fatal(err)
	}
	return ths
}

// viewerNote is the viewer's first comment of the thread viewerStarts makes.
const viewerNote = "ここは two のままにしています"

// viewerStarts makes the viewer (me) the one who started the line thread of reviewed: a
// note of the viewer's comes first, rev's answer after it. Only then may the user resolve
// the thread (design.md 5.3).
func (f *pubFixture) viewerStarts() {
	f.pulls.EditReview(1, func(r *fakegithub.ReviewData) {
		mine := fakegithub.Comment{Author: "me", Association: "OWNER", Body: viewerNote,
			CreatedAt: r.Threads[0].Comments[0].CreatedAt.Add(-time.Minute)}
		r.Threads[0].Comments = append([]fakegithub.Comment{mine}, r.Threads[0].Comments...)
	})
}

// handed is a published change whose review was synced and handed to the agent.
func handedOff(t *testing.T) *pubFixture {
	t.Helper()
	return handOff(t, false)
}

// handedOffMine is handedOff with the line thread started by the viewer.
func handedOffMine(t *testing.T) *pubFixture {
	t.Helper()
	return handOff(t, true)
}

func handOff(t *testing.T, mine bool) *pubFixture {
	t.Helper()
	f := published(t)
	f.reviewed(t)
	if mine {
		f.viewerStarts()
	}
	f.sync(t)
	if _, err := f.s.Review.HandOff(ctx, user, f.change); err != nil {
		t.Fatalf("hand off: %v", err)
	}
	return f
}

// Nothing of GitHub's review reaches the agent before the hand-off; after it, the threads
// that wait for an answer do, and the agent drafts a reply the user picks.
func TestReplyRoundTrip(t *testing.T) {
	t.Parallel()
	f := published(t)
	f.reviewed(t)
	f.sync(t)
	line := f.lineThread(t)
	if !line.NeedsAgent {
		t.Fatalf("the member's thread does not wait for the agent: %+v", line)
	}
	if _, err := f.s.Review.DraftReply(ctx, agent, line.ID, "直しました"); err == nil {
		t.Fatal("an agent drafted a reply on a thread it was not handed")
	}
	if ths := f.agentThreads(t, agent, app.ThreadFilter{State: "all", Origin: "github"}); len(ths) != 0 {
		t.Fatalf("agent sees %d GitHub threads before the hand-off", len(ths))
	}
	if _, err := f.s.Review.HandOff(ctx, user, f.change); err != nil {
		t.Fatalf("hand off a published change: %v", err)
	}
	ths := f.agentThreads(t, agent, app.ThreadFilter{State: "all", Origin: "github"})
	var seen *readmodel.Thread
	for i := range ths {
		if ths[i].ID == line.ID {
			seen = &ths[i]
		}
		// The bot's conversation is not handed.
		if ths[i].GitHub != nil && ths[i].GitHub.Subject == string(review.SubjectConversation) {
			for _, c := range ths[i].Comments {
				if c.Author == "github:ci-bot" {
					t.Errorf("the bot's comment was handed: %+v", c)
				}
			}
		}
	}
	if seen == nil || !seen.NeedsAgent || len(seen.Comments) == 0 || !seen.Comments[0].External {
		t.Fatalf("agent's view of the line thread = %+v", seen)
	}
	// The local threads only: none of GitHub's.
	for _, th := range f.agentThreads(t, agent, app.ThreadFilter{State: "all", Origin: "local"}) {
		if th.GitHub != nil {
			t.Errorf("origin local gave %s", th.ID)
		}
	}
	if _, err := f.s.Review.DraftReply(ctx, mcp, line.ID, "2 にしました"); err != nil {
		t.Fatalf("draft reply: %v", err)
	}
	got, err := f.s.Query.Thread(ctx, user, line.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.ReplyDraft == nil || got.ReplyDraft.Body != "2 にしました" || got.ReplyDraft.AuthorKind != "agent" ||
		got.ReplyDraft.Picked || got.State != "addressed" || got.NeedsAgent {
		t.Fatalf("after the draft: %+v (%+v)", got, got.ReplyDraft)
	}
	// Only the user picks it; the agent cannot.
	if _, err := f.s.Review.PickReply(ctx, agent, line.ID, true); !errors.Is(err, actor.ErrUserOnly) {
		t.Errorf("agent picked: %v", err)
	}
	if _, err := f.s.Review.PickReply(ctx, user, line.ID, true); err != nil {
		t.Fatalf("pick: %v", err)
	}
	ov, err := f.s.Query.Overview(ctx, user, f.change)
	if err != nil {
		t.Fatal(err)
	}
	if ov.GH == nil || ov.GH.Picked != 1 {
		t.Errorf("board = %+v", ov.GH)
	}
	// Picked, it is accepted: the agent may no longer rewrite it (tui-redesign
	// design-agent.md 2 章).
	if _, err := f.s.Review.DraftReply(ctx, mcp, line.ID, "2 にしました (テストも)"); !errors.Is(err, review.ErrAcceptedReply) {
		t.Fatalf("rewrite of an accepted draft: %v", err)
	}
	if got, _ := f.s.Query.Thread(ctx, user, line.ID); got.ReplyDraft == nil || !got.ReplyDraft.Picked {
		t.Errorf("accepted draft: %+v", got.ReplyDraft)
	}
}
