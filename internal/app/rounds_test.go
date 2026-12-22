package app

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// The rounds of one's own pull request, the range since the last sending, and who resolved
// a thread and withdrew a request for changes (openspec/changes/pr-followup
// design-respond.md 4・6・7 章).

func (f *sendFix) overview(t *testing.T) readmodel.Overview {
	t.Helper()
	ov, err := f.query.Overview(context.Background(), pubUser, f.change)
	if err != nil {
		t.Fatal(err)
	}
	return ov
}

func (f *sendFix) rounds(t *testing.T) []readmodel.Round {
	t.Helper()
	rs, err := f.query.Rounds(context.Background(), f.change)
	if err != nil {
		t.Fatal(err)
	}
	return rs
}

func minuteAt(min int) time.Time { return planNow.Add(time.Duration(min) * time.Minute) }

// op is an operation of the approval id, ended at min.
func op(id string, ap outbox.ApprovalKind, kind outbox.Kind, st outbox.State, min int) outbox.Op {
	return outbox.Op{ApprovalID: id, ApprovalKind: ap, Kind: kind, State: st, UpdatedAt: minuteAt(min)}
}

func TestSendingsAreTheApprovalsAllDone(t *testing.T) {
	t.Parallel()
	pub, resp := outbox.ApprovalPublish, outbox.ApprovalRespond
	ops := []outbox.Op{
		op("a", pub, outbox.KindPush, outbox.Done, 1), op("a", pub, outbox.KindCreatePR, outbox.Done, 2),
		op("b", resp, outbox.KindReply, outbox.Done, 9), op("b", resp, outbox.KindRequest, outbox.Done, 8),
		op("c", resp, outbox.KindReply, outbox.Done, 10), op("c", resp, outbox.KindRequest, outbox.Discarded, 11),
		op("d", resp, outbox.KindReply, outbox.Failed, 12),
		op("e", outbox.ApprovalEdit, outbox.KindUpdatePR, outbox.Done, 13),
		op("f", outbox.ApprovalMerge, outbox.KindMerge, outbox.Done, 14),
	}
	got := sendingsOf(ops)
	if len(got) != 2 || !got[0].publish || !got[0].at.Equal(minuteAt(2)) || got[1].publish || !got[1].at.Equal(minuteAt(9)) || len(got[1].ops) != 2 {
		t.Fatalf("sendings = %+v", got)
	}
	if sendingsOf(nil) != nil {
		t.Error("no operation, but a sending")
	}
}

// What came between two sendings is counted in the later one's round, by this computer's
// clock; the viewer's own comments, reviews without words, and the local threads are not.
func TestPlanRounds(t *testing.T) {
	t.Parallel()
	gh := review.Thread{ID: "g", Origin: review.OriginGitHub, GH: review.GHThread{NodeID: "N"}}
	local := review.Thread{ID: "l"}
	cm := func(login, body string, imported, created int) review.Comment {
		c := review.Comment{Origin: review.OriginGitHub, Author: actor.Actor("github:" + login), Body: body, CreatedAt: minuteAt(created)}
		if imported >= 0 {
			c.ImportedAt = minuteAt(imported)
		}
		return c
	}
	say := func(th review.ThreadID, min int) review.Message {
		return review.Message{ThreadID: th, Kind: review.MessageSay, CreatedAt: minuteAt(min)}
	}
	in := roundsIn{viewer: "Me", threads: []review.Thread{gh, local},
		comments: map[review.ThreadID][]review.Comment{
			"g": {
				cm("rev", "一つ目", 5, 99), // GitHub's clock is an hour and more ahead
				cm("rev", "二つ目", 10, 0), // at the sending itself: before it
				cm("rev", "三つ目", 11, 0), // after it
				cm("me", "自分", 6, 6), cm("rev", " \n", 6, 6),
				cm("rev", "古い行", -1, 7), // copied before the time was kept
			},
			"l": {{Author: "user:tui", Body: "手元", CreatedAt: minuteAt(6)}},
		},
		messages: []review.Message{say("g", 6), say("g", 7), say("g", 12), say("l", 6), say("", 6),
			{ThreadID: "g", Kind: review.MessageRequest, CreatedAt: minuteAt(6)}},
	}
	pub := sending{publish: true, at: minuteAt(1), ops: []outbox.Op{{Kind: outbox.KindPush, Push: &outbox.PushPayload{OID: strings.Repeat("a", 40)}}}}
	one := sending{at: minuteAt(10), ops: []outbox.Op{
		{Kind: outbox.KindPush, Respond: &outbox.RespondPayload{GitHubOID: strings.Repeat("a", 40), HeadOID: strings.Repeat("b", 40)}},
		{Kind: outbox.KindReply}, {Kind: outbox.KindComment}, {Kind: outbox.KindResolve}, {Kind: outbox.KindRequest}}}
	two := sending{at: minuteAt(20), ops: []outbox.Op{{Kind: outbox.KindReply}}}

	line := func(rs []round) string {
		var out []string
		for _, r := range rs {
			out = append(out, fmt.Sprintf("%d: c%d t%d r%d", r.N, r.Comments, r.Talk, r.Replies))
		}
		return strings.Join(out, ", ")
	}
	for _, tc := range []struct {
		name  string
		sends []sending
		want  string
	}{
		{"none", nil, ""},
		{"published only", []sending{pub}, ""},
		{"once", []sending{pub, one}, "1: c3 t2 r2"},
		{"twice", []sending{pub, one, two}, "1: c3 t2 r2, 2: c1 t1 r1"},
		{"no row of the publish", []sending{one}, "1: c3 t2 r2"},
	} {
		in.sends = tc.sends
		if got := line(planRounds(in)); got != tc.want {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
		}
	}
	if got := sentHead([]sending{pub, one, two}); got != strings.Repeat("b", 40) {
		t.Errorf("the head sent = %q", got) // two pushed nothing: one's
	}
	if got := sentHead([]sending{pub}); got != strings.Repeat("a", 40) {
		t.Errorf("published only: %q", got)
	}
	if got := sentHead([]sending{two}); got != "" {
		t.Errorf("nothing pushed: %q", got)
	}
}

// From the pull request to its second answer: nothing before the first, then a line each,
// the same over the overview and get_review, without a word of anyone's.
func TestRoundsOfAPullRequest(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f, line, fix := fixed(t)
	if rs := f.rounds(t); len(rs) != 0 {
		t.Fatalf("rounds before the first answer = %+v", rs)
	}
	if ov := f.overview(t); ov.LastSent == nil || len(ov.LastSent.Ops) != 2 || ov.SentOID == fix || ov.SentOID == "" {
		t.Fatalf("after the publish: %+v, sent %q", ov.LastSent, ov.SentOID)
	}
	f.clock.add(time.Minute)
	if _, err := f.review.Say(ctx, pubUser, SayInput{Thread: line.ID, Body: "これでよい?"}); err != nil {
		t.Fatal(err)
	}
	f.approveRespond(t, false)
	f.send(t)
	rs := f.rounds(t)
	if len(rs) != 1 || rs[0].N != 1 || rs[0].Comments != 3 || rs[0].Talk != 1 || rs[0].Replies != 1 || rs[0].Pending ||
		!slices.Equal(rs[0].Fixes, []string{fix[:7]}) {
		t.Fatalf("after the first answer: %+v", rs)
	}
	ov := f.overview(t)
	if ov.SentOID != fix || len(ov.Rounds) != 1 || ov.LastSent == nil || len(ov.LastSent.Ops) != 4 || !ov.LastSent.At.Equal(rs[0].SentAt) {
		t.Errorf("overview: sent %q, %+v, %+v", ov.SentOID, ov.Rounds, ov.LastSent)
	}

	// The second: a comment more, no fix.
	f.clock.add(time.Minute)
	f.comment("rev", "ここも見て")
	f.syncPR(t)
	conv := f.convThread(t)
	if _, err := f.review.DraftReply(ctx, pubUser, conv.ID, "見ました"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.review.PickReply(ctx, pubUser, conv.ID, true); err != nil {
		t.Fatal(err)
	}
	f.approveRespond(t, false)
	f.send(t)
	rs = f.rounds(t)
	if len(rs) != 2 || rs[1].N != 2 || rs[1].Comments != 1 || rs[1].Talk != 0 || rs[1].Replies != 1 || len(rs[1].Fixes) != 0 {
		t.Fatalf("after the second answer: %+v (%s)", rs, f.states(t))
	}
	if ov := f.overview(t); ov.SentOID != fix {
		t.Errorf("the second pushed nothing: the head sent = %q, want %s", ov.SentOID, fix)
	}
	d, err := f.query.Detail(ctx, pubMCP, f.change)
	if err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(d.Rounds)
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Rounds) != 2 || !strings.Contains(string(b), `"fixes":[]`) || strings.Contains(string(b), "見") || strings.Contains(string(b), "rev") {
		t.Errorf("get_review's rounds = %s", b)
	}
}

// An answer added to the pending review says so.
func TestRoundOnAPendingReview(t *testing.T) {
	t.Parallel()
	f, _, _ := fixed(t)
	f.approvePending(t, false)
	f.send(t)
	if rs := f.rounds(t); len(rs) != 1 || !rs[0].Pending || rs[0].Replies != 1 {
		t.Errorf("rounds = %+v (%s)", rs, f.states(t))
	}
}

// Since the last sending: refused before it, from the head sent after it, and the whole
// change with a note once that head is gone from the history.
func TestDiffRangeSent(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newSendFix(t)
	read := func() (readmodel.Diff, error) {
		return f.query.DiffRange(ctx, pubUser, DiffInput{Change: f.change, Range: RangeSent})
	}
	if _, err := read(); err == nil || !strings.Contains(err.Error(), "GitHub に送ったことのある自分の PR だけ") {
		t.Fatalf("not sent: %v", err)
	}
	sent := f.git.oid("feat/x")
	f.published(t)
	f.clock.add(time.Minute)
	next := f.commitOnHead("next")
	if _, err := f.review.Refresh(ctx, pubUser, f.change); err != nil {
		t.Fatal(err)
	}
	f.hgit.setDiff(next, changedLine("b.go"))
	d, err := read()
	if err != nil || d.BaseOID != sent || d.HeadOID != next || d.Note != "" || d.Range != RangeSent || len(d.Files) != 1 || d.Files[0].Path != "b.go" {
		t.Fatalf("sent: %+v, %v", d, err)
	}
	// The branch is rewritten: the head sent is not under the new one.
	f.git.setBranch("feat/x", f.git.oid("main"))
	rewritten := f.git.commit("feat/x", "rewritten")
	if _, err := f.review.Refresh(ctx, pubUser, f.change); err != nil {
		t.Fatal(err)
	}
	d, err = read()
	if err != nil || d.HeadOID != rewritten || d.BaseOID == sent || !strings.Contains(d.Note.String(), sent[:7]) {
		t.Errorf("rewritten: %+v, %v", d, err)
	}
	if _, err := f.query.DiffRange(ctx, pubUser, DiffInput{Change: f.change, Range: "sending"}); err == nil {
		t.Error("an unknown range is read")
	}
}

// Who resolved a thread is kept from the reading; a partial one keeps what it did not reach.
func TestPlanSyncKeepsWhoResolved(t *testing.T) {
	t.Parallel()
	own := review.Change{ID: "CH", State: review.StatePublished, PRNumber: 7}
	thread := func(id string, resolved bool, by string) review.GHThreadRead {
		return review.GHThreadRead{NodeID: id, Resolved: resolved, ResolvedBy: by, Subject: review.SubjectFile, Path: "a.go",
			Comments: []review.GHCommentRead{{NodeID: id + "c", Author: "rev", Body: "x", CreatedAt: planReadAt}}}
	}
	old := review.PRSnapshot{ResolvedBy: map[string]string{"A": "old", "B": "old", "C": "old"}}
	snap := func(complete bool) review.PRSnapshot {
		read := review.PRRead{Complete: complete, ReadAt: planReadAt,
			Threads: []review.GHThreadRead{thread("A", true, "octocat"), thread("B", false, "")}}
		p, err := planSync(syncState{change: own, old: old}, read, nil, planNow, planIDs())
		if err != nil {
			t.Fatal(err)
		}
		return p.snap
	}
	if got := fmt.Sprint(snap(true).ResolvedBy); got != "map[A:octocat]" {
		t.Errorf("complete: %s", got)
	}
	if got := fmt.Sprint(snap(false).ResolvedBy); got != "map[A:octocat C:old]" {
		t.Errorf("partial: %s", got)
	}
}

// DISMISSED tells only that a review was withdrawn: of a request for changes when the
// reading before had one, until the reviewer reviews again.
func TestPlanSyncMarksAWithdrawnRequest(t *testing.T) {
	t.Parallel()
	own := review.Change{ID: "CH", State: review.StatePublished, PRNumber: 7}
	var snap review.PRSnapshot
	step := func(state string) bool {
		p, err := planSync(syncState{change: own, old: snap}, review.PRRead{Complete: true, ReadAt: planReadAt,
			Snapshot: review.PRSnapshot{Reviewers: []review.Reviewer{{ID: "U1", Login: "rev", State: state}}}}, nil, planNow, planIDs())
		if err != nil {
			t.Fatal(err)
		}
		snap = p.snap
		return snap.Reviewers[0].Withdrawn
	}
	for i, s := range []struct {
		state string
		want  bool
	}{{"DISMISSED", false}, {"APPROVED", false}, {"DISMISSED", false}, {"CHANGES_REQUESTED", false}, {"DISMISSED", true},
		{"COMMENTED", true}, {"APPROVED", false}} {
		if got := step(s.state); got != s.want {
			t.Errorf("step %d, %s: withdrawn = %v", i, s.state, got)
		}
	}
}
