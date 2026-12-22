package app

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/anchor"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// The line drafts of the review of another person's pull request, once sent
// (openspec/changes/archive/2026-12-23-review-parity design.md 3.2, tasks 2.1・2.6): hidden from the user once
// their comments were copied back, and only then.

const sentToken = "AAAAAAAAAAAAAAAAAAAAAA"

// sentView is a view of another person's pull request with the local thread "th_line" whose
// draft "直して" was sent and copied back as "gh_line".
func sentView() *changeView {
	now := time.Date(2026, 12, 23, 9, 0, 0, 0, time.UTC)
	c := review.Change{ID: "chg_1", Role: review.RoleTheirs, State: review.StateOpen, PRNumber: 2}
	line := review.Thread{ID: "th_line", ChangeID: c.ID, State: review.ThreadResolved, Anchor: &anchor.Anchor{Path: "b.go", Line: 1, StartLine: 1}}
	gh := review.Thread{ID: "gh_line", ChangeID: c.ID, Origin: review.OriginGitHub, State: review.ThreadOpen, Anchor: line.Anchor, GH: review.GHThread{NodeID: "PRRT_1", Subject: review.SubjectLine}}
	return &changeView{change: c, viewer: "me", threads: []review.Thread{line, gh},
		comments: map[review.ThreadID][]review.Comment{"gh_line": {readBack("cm_1", "me", outbox.WithMarker("直して", sentToken), now)}},
		links:    map[review.ThreadID][]review.FixLink{}, replies: map[review.ThreadID]*review.GHReply{},
		posted: map[review.ThreadID]*review.GHReply{"th_line": {ThreadID: "th_line", Body: "直して", State: review.ReplyPosted}},
		talks:  map[review.ThreadID]review.ThreadTalk{}, plans: map[review.ThreadID]review.ThreadPlan{}}
}

func readBack(id, login, body string, at time.Time) review.Comment {
	return review.Comment{ID: review.CommentID(id), Author: review.GitHubActor(login), Body: body, CreatedAt: at, Origin: review.OriginGitHub, GH: review.GHComment{NodeID: id}}
}

// hides reports whether v hides "th_line" from the user, the texts read back worked out.
func (v *changeView) hides() bool {
	var rps []review.GHReply
	for _, r := range v.posted {
		rps = append(rps, *r)
	}
	ops := []outbox.Op{{Kind: outbox.KindSubmitReview, Marker: sentToken}}
	v.arrived = arrivedLines(v.change, v.threads, v.comments, rps, ops, v.viewer)
	for _, th := range v.visible(pubUser) {
		if th.ID == "th_line" {
			return false
		}
	}
	return true
}

func TestSentLineHiddenOnlyWithAllOfIt(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 23, 9, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name string
		do   func(v *changeView)
		want bool
	}{
		{"as sent and read back", func(*changeView) {}, true},
		{"line ends and white space differ", func(v *changeView) {
			v.posted["th_line"].Body = "直して\n二行目  \n"
			v.comments["gh_line"][0].Body = outbox.WithMarker("直して\r\n二行目", sentToken)
		}, true},
		{"the draft was an agent's proposal accepted", func(v *changeView) {
			v.talks["th_line"] = review.ThreadTalk{ProposedAt: now}
		}, true},
		{"one's own change", func(v *changeView) { v.change.Role = review.RoleMine }, false},
		{"opened again", func(v *changeView) { v.threads[0].State = review.ThreadOpen }, false},
		{"a comment on it", func(v *changeView) {
			v.comments["th_line"] = []review.Comment{{ID: "cm_2", Author: pubUser, Body: "x"}}
		}, false},
		{"another draft on it", func(v *changeView) {
			v.replies["th_line"] = &review.GHReply{ThreadID: "th_line", Body: "y", State: review.ReplyDraft}
		}, false},
		{"nothing sent", func(v *changeView) { delete(v.posted, "th_line") }, false},
		{"stacked, not submitted", func(v *changeView) { v.posted["th_line"].OnPending = review.StackedPending }, false},
		{"gone with the pending review", func(v *changeView) { v.posted["th_line"].OnPending = review.GonePending }, false},
		{"a plan", func(v *changeView) { v.plans["th_line"] = review.ThreadPlan{} }, false},
		{"a fix commit", func(v *changeView) { v.links["th_line"] = []review.FixLink{{}} }, false},
		{"the user's say", func(v *changeView) { v.talks["th_line"] = review.ThreadTalk{UserSays: 1} }, false},
		{"the agent's say", func(v *changeView) { v.talks["th_line"] = review.ThreadTalk{AgentSays: 1} }, false},
		{"a request", func(v *changeView) { v.talks["th_line"] = review.ThreadTalk{Requested: true} }, false},
		{"a request taken", func(v *changeView) { v.talks["th_line"] = review.ThreadTalk{Taken: true} }, false},
		{"a request ended", func(v *changeView) { v.talks["th_line"] = review.ThreadTalk{FinishedAt: now} }, false},
		{"not read back", func(v *changeView) { v.threads = v.threads[:1] }, false},
		{"gone on GitHub", func(v *changeView) { v.threads[1].GH.Gone = true }, false},
		{"another's comment", func(v *changeView) { v.comments["gh_line"][0].Author = review.GitHubActor("eve") }, false},
		{"written in the browser", func(v *changeView) { v.comments["gh_line"][0].Body = "直して" }, false},
		{"sent from elsewhere", func(v *changeView) {
			v.comments["gh_line"][0].Body = outbox.WithMarker("直して", "BBBBBBBBBBBBBBBBBBBBBB")
		}, false},
		{"another text", func(v *changeView) { v.comments["gh_line"][0].Body = outbox.WithMarker("直した", sentToken) }, false},
		{"only the reply says it", func(v *changeView) {
			v.comments["gh_line"] = []review.Comment{readBack("cm_0", "octocat", "どう?", now.Add(-time.Hour)), v.comments["gh_line"][0]}
		}, false},
		{"in the conversation", func(v *changeView) { v.threads[1].GH.Subject = review.SubjectConversation }, false},
		{"the viewer not known", func(v *changeView) { v.viewer = "" }, false},
	} {
		v := sentView()
		tc.do(v)
		if got := v.hides(); got != tc.want {
			t.Errorf("%s: hidden %v, want %v", tc.name, got, tc.want)
		}
	}
}

// The same text on two lines: neither is hidden until both came back.
func TestSentLineSameTextTwice(t *testing.T) {
	t.Parallel()
	v := sentView()
	two := v.threads[0]
	two.ID = "th_two"
	v.threads = append(v.threads, two)
	v.posted["th_two"] = &review.GHReply{ThreadID: "th_two", Body: "直して", State: review.ReplyPosted}
	if v.hides() {
		t.Error("hidden with one of the two read back")
	}
	gh := v.threads[1]
	gh.ID = "gh_two"
	v.threads = append(v.threads, gh)
	v.comments["gh_two"] = []review.Comment{readBack("cm_9", "me", outbox.WithMarker("直して", sentToken), time.Now())}
	if !v.hides() {
		t.Error("shown with both read back")
	}
}

func (w *theirsFix) syncReview(t *testing.T, id string) {
	t.Helper()
	if _, err := w.sync.SyncPR(context.Background(), pubUser, id, SyncOptions{Force: true}); err != nil {
		t.Fatal(err)
	}
}

func (w *theirsFix) overview(t *testing.T, id string) readmodel.Overview {
	t.Helper()
	ov, err := w.query.Overview(context.Background(), pubUser, id)
	if err != nil {
		t.Fatal(err)
	}
	return ov
}

func threadIn(ths []readmodel.Thread, id string) *readmodel.Thread {
	for i := range ths {
		if ths[i].ID == id {
			return &ths[i]
		}
	}
	return nil
}

// Sent and not read back, the thread is there as sent; read back (even by a reading that is
// never complete), GitHub's one is there alone. The agent's view does not change and no
// row goes.
func TestSentLineEndToEnd(t *testing.T) {
	t.Parallel()
	for _, incomplete := range []bool{false, true} {
		w, id, line := drafted(t)
		w.approveLine(t, id, "")
		res := w.send(t)
		if res.Review == nil || *res.Review != (readmodel.ReviewSent{Event: readmodel.ReviewComment, Lines: 1}) {
			t.Errorf("review sent = %+v", res.Review)
		}
		ov := w.overview(t, id)
		if th := threadIn(ov.Threads, line); th == nil || !th.Sent || len(th.Status) != 0 || th.ReplyDraft == nil || len(ov.SentLines) != 0 {
			t.Fatalf("before the sync: %+v, sent lines %d", th, len(ov.SentLines))
		}
		agentHas := func() *readmodel.Thread {
			ths, err := w.query.Threads(context.Background(), pubAgent, id, ThreadFilter{State: "all"})
			if err != nil {
				t.Fatal(err)
			}
			return threadIn(ths, line)
		}
		before := agentHas()
		if before == nil || before.Sent {
			t.Fatalf("the agent's thread = %+v", before)
		}
		w.hub.setIncomplete(incomplete)
		w.syncReview(t, id)
		ov = w.overview(t, id)
		if threadIn(ov.Threads, line) != nil || len(ov.Threads) == 0 || len(ov.SentLines) != 1 || ov.SentLines[0].ID != line {
			t.Errorf("incomplete %v: after the sync: %d threads, sent lines %+v", incomplete, len(ov.Threads), ov.SentLines)
		}
		if after := agentHas(); !reflect.DeepEqual(before, after) {
			t.Errorf("the agent's thread changed:\n%+v\n%+v", before, after)
		}
		aov, err := w.query.Overview(context.Background(), pubAgent, id)
		if err != nil || threadIn(aov.Threads, line) == nil || len(aov.SentLines) != 0 {
			t.Errorf("the agent's overview: %v, sent lines %d", err, len(aov.SentLines))
		}
		if n := w.countRows(t, "SELECT COUNT(*) FROM threads WHERE id = ?", line); n != 1 {
			t.Errorf("rows = %d", n)
		}
	}
}

// Stacked on the pending review the thread stays, as a draft not submitted; submitted on
// GitHub and read back, it goes; deleted there, it comes back open.
func TestSentLineStacked(t *testing.T) {
	t.Parallel()
	w, id, line := drafted(t)
	w.approveLine(t, id, readmodel.SendPending)
	if res := w.send(t); res.Review == nil || !res.Review.Stacked || res.Review.Lines != 1 || res.Review.Event != "" {
		t.Errorf("review sent = %+v", res.Review)
	}
	w.syncReview(t, id)
	if th := threadIn(w.overview(t, id).Threads, line); th == nil || th.Sent {
		t.Fatalf("stacked: %+v", th)
	}
	w.hub.submitPending(2)
	w.syncReview(t, id)
	if th := threadIn(w.overview(t, id).Threads, line); th != nil {
		t.Errorf("submitted and read back: %+v", th)
	}

	w, id, line = drafted(t)
	w.approveLine(t, id, readmodel.SendPending)
	w.send(t)
	w.syncReview(t, id)
	w.hub.deletePending(2)
	w.syncReview(t, id)
	if th := threadIn(w.overview(t, id).Threads, line); th == nil || th.Sent || th.State != "open" {
		t.Errorf("deleted on GitHub: %+v", th)
	}
}

// The file renamed by a later push does not bring the thread back: its place is not
// compared.
func TestSentLineAfterARename(t *testing.T) {
	t.Parallel()
	w, id, line := drafted(t)
	w.approveLine(t, id, "")
	w.send(t)
	w.hub.edit(2, func(p *hubPR) {
		for _, th := range p.threads {
			th.path, th.outdated = "c.go", true
		}
	})
	w.syncReview(t, id)
	if th := threadIn(w.overview(t, id).Threads, line); th != nil {
		t.Errorf("shown twice: %+v", th)
	}
}
