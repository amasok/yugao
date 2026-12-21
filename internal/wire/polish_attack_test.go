package wire

import (
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
)

// The linker of a trailer link is the agent that last wrote on the thread; with none, the
// agent that last wrote anywhere on the change (not the first thread's, not the user).
func TestAttackTrailerLinkedByLatestAgents(t *testing.T) {
	t.Parallel()
	r, s, c, th := setup60(t)
	other := actor.AgentMCP("other-client")
	if err := s.Review.TakeBack(ctx, user, string(c.ID)); err != nil {
		t.Fatal(err)
	}
	th2, err := s.Review.AddComment(ctx, user, app.CommentInput{Change: string(c.ID), Body: "二つ目", Path: "a.go", Line: 41})
	if err != nil {
		t.Fatal(err)
	}
	th3, err := s.Review.AddComment(ctx, user, app.CommentInput{Change: string(c.ID), Body: "三つ目", Path: "a.go", Line: 43})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Review.HandOff(ctx, user, string(c.ID)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Review.Reply(ctx, mcp, string(th.ID), "一つ目に答える"); err != nil {
		t.Fatal(err)
	}
	time.Sleep(1100 * time.Millisecond)
	if _, err := s.Review.Reply(ctx, other, string(th2.ID), "二つ目に答える"); err != nil {
		t.Fatal(err)
	}
	time.Sleep(1100 * time.Millisecond)
	if _, err := s.Review.Reply(ctx, mcp, string(th.ID), "また一つ目"); err != nil {
		t.Fatal(err)
	}
	r.Write("a.go", lines(60, with(map[int]string{50: "f50"})))
	f1 := r.Commit("fix 1\n\nYugao-Thread: " + string(th.ID))
	r.Write("a.go", lines(60, with(map[int]string{50: "f50", 52: "f52"})))
	f2 := r.Commit("fix 2\n\nYugao-Thread: " + string(th2.ID))
	r.Write("a.go", lines(60, with(map[int]string{50: "f50", 52: "f52", 54: "f54"})))
	f3 := r.Commit("fix 3\n\nYugao-Thread: " + string(th3.ID))
	if _, err := s.Review.Refresh(ctx, user, string(c.ID)); err != nil {
		t.Fatal(err)
	}
	if got := linkedBy(t, s, string(th.ID), f1); got != mcp {
		t.Errorf("thread 1 linked by %q, want %q", got, mcp)
	}
	if got := linkedBy(t, s, string(th2.ID), f2); got != other {
		t.Errorf("thread 2 linked by %q, want %q", got, other)
	}
	// th3 has no agent comment: the change's latest agent write is th's last reply.
	if got := linkedBy(t, s, string(th3.ID), f3); got != mcp {
		t.Errorf("thread 3 linked by %q, want %q (the change's latest)", got, mcp)
	}
}

// A user's refresh never links as the user when an agent wrote anywhere on the change,
// and the starter agent is used when none commented.
func TestAttackTrailerNeverLinkedByUserWhenAgentKnown(t *testing.T) {
	t.Parallel()
	r, s, c, th := setup60(t)
	r.Write("a.go", lines(60, with(map[int]string{50: "f50"})))
	f := r.Commit("fix\n\nYugao-Thread: " + string(th.ID))
	if _, err := s.Review.Refresh(ctx, user, string(c.ID)); err != nil {
		t.Fatal(err)
	}
	if got := linkedBy(t, s, string(th.ID), f); !got.IsAgent() {
		t.Errorf("linked by %q, want an agent", got)
	}
}

// The thread's diff with one fix commit is that commit's own (its parent to it); a merge
// commit named by a trailer is left out with a note; a path filter by the old path keeps a
// renamed file.
func TestAttackThreadDiffSingleMergeAndRename(t *testing.T) {
	t.Parallel()
	r, s, c, th := setup60(t)
	before := r.Head()
	r.Write("a.go", lines(60, with(map[int]string{50: "f50"})))
	fix := r.Commit("fix\n\nYugao-Thread: " + string(th.ID))
	request(t, s, c)
	d, err := s.Query.DiffRange(ctx, user, app.DiffInput{Range: app.RangeThread, Thread: string(th.ID)})
	if err != nil || d.BaseOID != before || d.HeadOID != fix || len(d.Files) != 1 || d.Note != "" {
		t.Fatalf("single fix diff = %+v, %v", d, err)
	}

	// A merge commit naming the thread: it is not a fix commit shown.
	feat := r.OID("HEAD")
	r.Branch("side")
	r.Write("b.go", "side\n")
	r.Commit("side work")
	r.Switch("feat/x")
	r.Git("merge", "--no-ff", "-q", "-m", "merge side\n\nYugao-Thread: "+string(th.ID), "side")
	_ = feat
	handBack(t, s, c, th)
	request(t, s, c)
	d, err = s.Query.DiffRange(ctx, user, app.DiffInput{Range: app.RangeThread, Thread: string(th.ID)})
	if err != nil || d.HeadOID != fix || d.BaseOID != before {
		t.Fatalf("diff with a merge named = %+v, %v", d, err)
	}

	// A rename after: the old path finds it.
	r.Git("mv", "a.go", "moved.go")
	r.Write("moved.go", lines(60, with(map[int]string{50: "f50", 57: "f57"})))
	fix2 := r.Commit("fix 2\n\nYugao-Thread: " + string(th.ID))
	handBack(t, s, c, th)
	request(t, s, c)
	for _, p := range []string{"a.go", "moved.go"} {
		d, err = s.Query.DiffRange(ctx, user, app.DiffInput{Range: app.RangeThread, Thread: string(th.ID), Path: p})
		if err != nil || d.HeadOID != fix2 || len(d.Files) != 1 {
			t.Errorf("path %q: diff = %+v, %v", p, d, err)
		}
	}
	d, err = s.Query.DiffRange(ctx, user, app.DiffInput{Range: app.RangeThread, Thread: string(th.ID), Path: "b.go"})
	// b.go came in between the fix commits (the merge): it is in the one diff, with a note.
	if err != nil || len(d.Files) != 1 || d.Files[0].Path != "b.go" || d.Note == "" {
		t.Errorf("path b.go (the merge's, in between): %+v, %v", d, err)
	}
}

// handBack gives the turn to the agent again: the user says something on thread th, then
// hands off. A fix linked to a local thread is the agent's move (openspec/changes/
// archive/2026-12-22-review-layout design-local.md 6.1), so the thread needs the user's word to be handed.
func handBack(t *testing.T, s *Services, c review.Change, th review.Thread) {
	t.Helper()
	if _, err := s.Review.Say(ctx, user, app.SayInput{Change: string(c.ID), Thread: string(th.ID), Body: "まだです"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Review.HandOff(ctx, user, string(c.ID)); err != nil {
		t.Fatal(err)
	}
}

// A thread whose fix commits are all unusable (none, or only lost) shows no files and a
// note, with the change's own base and head.
func TestAttackThreadDiffNoFixCommits(t *testing.T) {
	t.Parallel()
	_, s, c, th := setup60(t)
	d, err := s.Query.DiffRange(ctx, user, app.DiffInput{Range: app.RangeThread, Thread: string(th.ID)})
	if err != nil || len(d.Files) != 0 || d.Note == "" || d.BaseOID == "" || d.HeadOID == "" {
		t.Fatalf("no fix commits: %+v, %v", d, err)
	}
	_ = c
	if strings.Contains(d.Note.String(), "\x1b") {
		t.Errorf("note %q", d.Note)
	}
}
