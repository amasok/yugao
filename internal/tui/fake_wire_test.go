package tui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/anchor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// The fakes the drawing tests run on read like wire (#147 段 6b): the board, the overview
// (with a thread of the agent's, whatever its body), the commits, the diff and the file
// of newFixture's and mdFixture's changes are the same, but for the ids, the oids and the
// times. A fake that drifted from the real reads would let a drawing test pass on what
// the TUI never gets.
func TestFakeMatchesWire(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	bodies := append([]string{"\xe2\x80\xae● あなた\U000E0041", "a\x1b]52;c;ZXZpbA==\x07b", evil, mdBody}, markBodies...)

	t.Run("newFixture", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		q, c := fakeFixture()
		for i, body := range bodies {
			if _, err := f.other.Review.AddComment(ctx, agent, app.CommentInput{Change: f.change, Body: body}); err != nil {
				t.Fatal(err)
			}
			c.ov.Threads = append(c.ov.Threads, fakeWholeThread(fmt.Sprint("th_", i), fakeComment(fmt.Sprint("cm_", i), agent, body)))
		}
		// A thread on lines, and the user's draft on one.
		if _, err := f.other.Review.AddComment(ctx, agent, app.CommentInput{Change: f.change, Path: "a.go", Side: "RIGHT", StartLine: 1, Line: 3, Body: "上に\nできる"}); err != nil {
			t.Fatal(err)
		}
		c.ov.Threads = append(c.ov.Threads, fakeLineThread("th_l", "a.go", "RIGHT", 1, 3, fakeComment("cm_l", agent, "上に\nできる")))
		if _, err := f.tui.Review.AddComment(ctx, me, app.CommentInput{Change: f.change, Path: "a.go", Side: "LEFT", StartLine: 4, Line: 4, Body: "消すの?"}); err != nil {
			t.Fatal(err)
		}
		c.ov.Threads = append(c.ov.Threads, fakeLineThread("th_d", "a.go", "LEFT", 4, 4, fakeComment("cm_d", me, "消すの?")))
		sameReads(t, f, q, c, "a.go")
	})
	for name, head := range previewFiles {
		t.Run("mdFixture/"+name, func(t *testing.T) {
			t.Parallel()
			f := mdFixture(t, "base\n", head)
			q, c := fakeMD("base\n", head)
			sameReads(t, f, q, c, "docs/d.md")
		})
	}
}

// writeSide is one side of TestFakeWritesMatchWire: the user's writes, the agent's (as
// another process), the agent's request of a review, and what the user reads.
type writeSide struct {
	user, agent Threads
	request     func(message string) error
	addressed   func(thread, body string) error
	reads       Reads
	change      string
	ids         map[string]string // the step's name for a thread or a comment → its id
}

// writeStep is a write on a side: it names the threads and comments it makes in s.ids.
type writeStep struct {
	name string
	do   func(ctx context.Context, s *writeSide) error
}

// The writes the keys make leave on the fakes what they leave on wire (#147 段 6c): the
// same writes, in the same order, on newFixture's change and on fakeFixture's leave the
// same overview after each (the threads, their comments, drafts, rounds, states, whether
// they need the agent; the turn, the round, the agent's last summary), and fail with the
// same kind of error (the sentinel and the field). A fake that drifted would let a test
// of keys pass on writes wire refuses, or show what wire never shows.
func TestFakeWritesMatchWire(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newFixture(t)
	q, c := fakeFixture()
	real := &writeSide{user: f.tui.Review, agent: f.other.Review, reads: f.tui.Query, change: f.change, ids: map[string]string{},
		request: func(m string) error {
			_, _, err := f.other.Review.RequestReview(ctx, agent, "", f.change, m)
			return err
		},
		addressed: func(th, body string) error {
			_, err := f.other.Review.MarkAddressed(ctx, agent, th, nil, body)
			return err
		}}
	fake := &writeSide{user: q.writes(), agent: q.writes(), reads: q, change: c.ov.ID, ids: map[string]string{},
		request:   func(m string) error { return q.tryRequest(c.ov.ID, m) },
		addressed: q.markAddressed}
	add := func(name string, by actor.Actor, in app.CommentInput) writeStep {
		return writeStep{"add " + name, func(ctx context.Context, s *writeSide) error {
			in.Change = s.change
			w := s.user
			if by != me {
				w = s.agent
			}
			th, err := w.AddComment(ctx, by, in)
			if err == nil {
				s.ids[name] = string(th.ID)
			}
			return err
		}}
	}
	user, agentW := me, agent
	firstComment := func(ctx context.Context, s *writeSide, th string) string {
		ov, err := s.reads.Overview(ctx, me, s.change)
		if err != nil {
			t.Fatal(err)
		}
		for _, x := range ov.Threads {
			if x.ID == s.ids[th] {
				return x.Comments[len(x.Comments)-1].ID
			}
		}
		return "cm_none"
	}
	steps := []writeStep{
		add("whole", user, app.CommentInput{Body: "全体に"}),
		add("lines", user, app.CommentInput{Path: "a.go", Side: "RIGHT", StartLine: 3, Line: 4, Body: "三と四"}),
		add("left", user, app.CommentInput{Path: "a.go", Side: "LEFT", StartLine: 4, Line: 4, Body: "消す"}),
		add("outside", user, app.CommentInput{Path: "a.go", Side: "RIGHT", StartLine: 9, Line: 9, Body: "外"}),
		add("nofile", user, app.CommentInput{Path: "b.go", Line: 1, Body: "ない"}),
		add("badrange", user, app.CommentInput{Path: "a.go", StartLine: 4, Line: 3, Body: "逆"}),
		add("empty", user, app.CommentInput{Body: ""}),
		add("moved", user, app.CommentInput{Path: "a.go", Line: 3, Body: "古い", HeadOID: "3333333333333333333333333333333333333333"}),
		add("agent", agentW, app.CommentInput{Body: "エージェントから\x1b[2J"}),
		{"edit draft", func(ctx context.Context, s *writeSide) error {
			_, err := s.user.EditDraft(ctx, me, firstComment(ctx, s, "whole"), "全体に (直した)")
			return err
		}},
		{"edit agent's", func(ctx context.Context, s *writeSide) error {
			_, err := s.user.EditDraft(ctx, me, firstComment(ctx, s, "agent"), "書き換え")
			return err
		}},
		{"agent replies to a draft", func(ctx context.Context, s *writeSide) error {
			_, err := s.agent.Reply(ctx, agent, s.ids["whole"], "見えない")
			return err
		}},
		{"reply to agent", func(ctx context.Context, s *writeSide) error {
			cm, err := s.user.Reply(ctx, me, s.ids["agent"], "返事")
			s.ids["reply"] = string(cm.ID)
			return err
		}},
		{"delete left", func(ctx context.Context, s *writeSide) error {
			gone, err := s.user.DeleteDraft(ctx, me, firstComment(ctx, s, "left"))
			if !gone {
				return errors.New("the thread stayed")
			}
			return err
		}},
		{"delete again", func(ctx context.Context, s *writeSide) error {
			_, err := s.user.DeleteDraft(ctx, me, "cm_none")
			return err
		}},
		{"resolve", func(ctx context.Context, s *writeSide) error {
			_, err := s.user.Resolve(ctx, me, s.ids["agent"])
			return err
		}},
		{"resolve again", func(ctx context.Context, s *writeSide) error {
			_, err := s.user.Resolve(ctx, me, s.ids["agent"])
			return err
		}},
		{"reopen", func(ctx context.Context, s *writeSide) error {
			_, err := s.user.Reopen(ctx, me, s.ids["lines"])
			return err
		}},
		{"resolve lines", func(ctx context.Context, s *writeSide) error {
			_, err := s.user.Resolve(ctx, me, s.ids["lines"])
			return err
		}},
		{"take back on the user's turn", func(ctx context.Context, s *writeSide) error { return s.user.TakeBack(ctx, me, s.change) }},
		{"request on the user's turn", func(ctx context.Context, s *writeSide) error { return s.request("早い") }},
		{"hand off", func(ctx context.Context, s *writeSide) error { _, err := s.user.HandOff(ctx, me, s.change); return err }},
		{"hand off again", func(ctx context.Context, s *writeSide) error { _, err := s.user.HandOff(ctx, me, s.change); return err }},
		{"edit a sent one", func(ctx context.Context, s *writeSide) error {
			_, err := s.user.EditDraft(ctx, me, firstComment(ctx, s, "whole"), "遅い")
			return err
		}},
		add("on the agent's turn", user, app.CommentInput{Body: "番の間に"}),
		{"agent replies", func(ctx context.Context, s *writeSide) error {
			_, err := s.agent.Reply(ctx, agent, s.ids["whole"], "直しました")
			return err
		}},
		{"addressed", func(ctx context.Context, s *writeSide) error { return s.addressed(s.ids["lines"], "直した") }},
		{"addressed again", func(ctx context.Context, s *writeSide) error { return s.addressed(s.ids["lines"], "また") }},
		{"addressed a draft", func(ctx context.Context, s *writeSide) error {
			return s.addressed(s.ids["on the agent's turn"], "見えない")
		}},
		{"request", func(ctx context.Context, s *writeSide) error {
			return s.request("終わりました\x1b]52;c;eA==\x07")
		}},
		{"reopen resolved", func(ctx context.Context, s *writeSide) error {
			_, err := s.user.Reopen(ctx, me, s.ids["lines"]) // (resolved at "resolve lines")
			return err
		}},
		{"hand off 2", func(ctx context.Context, s *writeSide) error { _, err := s.user.HandOff(ctx, me, s.change); return err }},
		{"take back", func(ctx context.Context, s *writeSide) error { return s.user.TakeBack(ctx, me, s.change) }},
		{"hand off what needs the agent", func(ctx context.Context, s *writeSide) error {
			_, err := s.user.HandOff(ctx, me, s.change)
			return err
		}},
		{"take back 2", func(ctx context.Context, s *writeSide) error { return s.user.TakeBack(ctx, me, s.change) }},
		{"resolve all", func(ctx context.Context, s *writeSide) error {
			var errs []error
			for _, n := range []string{"whole", "lines", "agent", "on the agent's turn"} {
				_, err := s.user.Resolve(ctx, me, s.ids[n])
				errs = append(errs, err)
			}
			return errors.Join(errs...)
		}},
		{"hand off nothing", func(ctx context.Context, s *writeSide) error { _, err := s.user.HandOff(ctx, me, s.change); return err }},
		{"unknown thread", func(ctx context.Context, s *writeSide) error {
			_, err := s.user.Reply(ctx, me, "th_none", "x")
			return err
		}},
		{"close", func(ctx context.Context, s *writeSide) error { return s.user.Close(ctx, me, s.change) }},
		{"close again", func(ctx context.Context, s *writeSide) error { return s.user.Close(ctx, me, s.change) }},
		add("on a closed change", user, app.CommentInput{Body: "遅い"}),
		{"reopen on a closed change", func(ctx context.Context, s *writeSide) error {
			_, err := s.user.Reopen(ctx, me, s.ids["whole"])
			return err
		}},
	}
	kinds := map[string]string{}
	for _, st := range steps {
		rerr, kerr := st.do(ctx, real), st.do(ctx, fake)
		kinds[st.name] = errKind(rerr)
		if errKind(rerr) != errKind(kerr) {
			t.Errorf("%s: wire %v (%s), fake %v (%s)", st.name, rerr, errKind(rerr), kerr, errKind(kerr))
		}
		ro, err := real.reads.Overview(ctx, me, real.change)
		if err != nil {
			t.Fatal(err)
		}
		ko, _ := fake.reads.Overview(ctx, me, fake.change)
		if ro.HandedOffAt.IsZero() != ko.HandedOffAt.IsZero() {
			t.Errorf("%s: handed off at: wire %v, fake %v", st.name, ro.HandedOffAt, ko.HandedOffAt)
		}
		rj, _ := json.MarshalIndent(normOverview(ro), "", " ")
		kj, _ := json.MarshalIndent(normOverview(ko), "", " ")
		if string(rj) != string(kj) {
			t.Fatalf("%s: wire\n%s\nfake\n%s", st.name, rj, kj)
		}
	}
	// The steps went through the refusals they are for, and the writes went.
	for name, want := range map[string]error{"add outside": anchor.ErrOutsideHunk, "add nofile": anchor.ErrNotInDiff,
		"add badrange": anchor.ErrBadRange, "add empty": review.ErrBodyEmpty, "add moved": app.ErrDiffMoved,
		"edit agent's": review.ErrNotDraft, "agent replies to a draft": app.ErrThreadNotFound,
		"delete again": app.ErrCommentNotFound, "resolve again": review.ErrAlreadyResolved, "reopen": review.ErrAlreadyOpen,
		"take back on the user's turn": review.ErrUserTurn, "request on the user's turn": review.ErrUserTurn,
		"hand off again": review.ErrAgentTurn, "edit a sent one": review.ErrNotDraft,
		"hand off nothing": review.ErrNothingToHandOff, "unknown thread": app.ErrThreadNotFound,
		"addressed again": review.ErrAlreadyAddressed, "addressed a draft": app.ErrThreadNotFound,
		"close again": review.ErrChangeClosed, "add on a closed change": review.ErrChangeClosed,
		"reopen on a closed change": review.ErrChangeClosed} {
		if !strings.HasSuffix(kinds[name], want.Error()) {
			t.Errorf("%s: %s, not %v", name, kinds[name], want)
		}
	}
	for _, name := range []string{"add whole", "add lines", "add left", "add agent", "edit draft", "reply to agent",
		"delete left", "resolve", "resolve lines", "hand off", "agent replies", "addressed", "request", "add on the agent's turn",
		"reopen resolved", "hand off 2", "take back", "hand off what needs the agent", "take back 2", "resolve all", "close"} {
		if kinds[name] != "nil" {
			t.Errorf("%s: %q, want nil", name, kinds[name])
		}
	}
}

// sameReads fails when what q answers for c is not what f's Query answers for its change.
func sameReads(t *testing.T, f *fixture, q *fakeQuery, c *fakeChange, path string) {
	t.Helper()
	ctx := context.Background()
	real, fake := f.tui.Query, Reads(q)
	same := func(what string, r, k any) {
		t.Helper()
		rj, _ := json.MarshalIndent(r, "", " ")
		kj, _ := json.MarshalIndent(k, "", " ")
		if string(rj) != string(kj) {
			t.Errorf("%s: wire\n%s\nfake\n%s", what, rj, kj)
		}
	}
	rb, err := real.Board(ctx, me)
	if err != nil {
		t.Fatal(err)
	}
	kb, _ := fake.Board(ctx, me)
	for i := range rb {
		rb[i] = normItem(rb[i])
	}
	for i := range kb {
		kb[i] = normItem(kb[i])
	}
	same("board", rb, kb)
	ro, err := real.Overview(ctx, me, f.change)
	if err != nil {
		t.Fatal(err)
	}
	ko, _ := fake.Overview(ctx, me, c.ov.ID)
	for _, ov := range []readmodel.Overview{ro, ko} {
		for _, th := range ov.Threads {
			if th.Anchor != nil && th.Anchor.CommitOID != ov.HeadOID {
				t.Errorf("a thread made on %s, the head is %s", th.Anchor.CommitOID, ov.HeadOID)
			}
		}
	}
	same("overview", normOverview(ro), normOverview(ko))
	rc, err := real.Commits(ctx, f.change)
	if err != nil {
		t.Fatal(err)
	}
	kc, _ := fake.Commits(ctx, c.ov.ID)
	for i := range rc {
		rc[i].OID = ""
	}
	for i := range kc {
		kc[i].OID = ""
	}
	same("commits", rc, kc)
	for _, p := range []string{"", path} {
		rd, err := real.Diff(ctx, f.change, p)
		if err != nil {
			t.Fatal(err)
		}
		kd, _ := fake.Diff(ctx, c.ov.ID, p)
		rd.BaseOID, rd.HeadOID, kd.BaseOID, kd.HeadOID = "", "", "", ""
		same("diff of "+p, rd, kd)
	}
	rf, rerr := real.File(ctx, f.change, path, 1<<20)
	kf, kerr := fake.File(ctx, c.ov.ID, path, 1<<20)
	if rerr != nil || kerr != nil || string(rf.Data) != string(kf.Data) || rf.HeadOID != ro.HeadOID || kf.HeadOID != ko.HeadOID {
		t.Errorf("file %s: wire %q %v, fake %q %v", path, rf.Data, rerr, kf.Data, kerr)
	}
	if _, err := fake.File(ctx, c.ov.ID, path, len(kf.Data)-1); len(kf.Data) > 0 && err == nil {
		t.Errorf("the fake read %s over its limit", path)
	}
}

func normItem(it readmodel.BoardItem) readmodel.BoardItem {
	it.ID, it.Repo, it.BaseOID, it.HeadOID, it.ReviewedOID = "", "", "", "", ""
	it.UpdatedAt, it.HandedOffAt = time.Time{}, time.Time{}
	return it
}

func normOverview(ov readmodel.Overview) readmodel.Overview {
	ov.BoardItem = normItem(ov.BoardItem)
	ths := make([]readmodel.Thread, len(ov.Threads))
	for i, th := range ov.Threads {
		th.ID = ""
		if a := th.Anchor; a != nil {
			cp := *a
			cp.CommitOID = ""
			th.Anchor = &cp
		}
		cs := make([]readmodel.Comment, len(th.Comments))
		for j, c := range th.Comments {
			c.ID, c.CreatedAt = "", ""
			cs[j] = c
		}
		th.Comments = cs
		ths[i] = th
	}
	ov.Threads = ths
	return ov
}

// The fakes of what an agent asked for together (fakeSend.SendTogether, fakeGroups) answer
// like wire's: the group with the change's list, a Discard at another rev refused with
// ErrGroupChanged and one of no group with ErrGroupNotFound, and once discarded the change
// alone.
func TestFakeGroupsMatchWire(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newFixture(t)
	out, err := f.other.Review.GroupApprovals(ctx, agent, app.GroupInput{Items: []review.GroupItemIn{
		{Change: f.change, Kind: readmodel.ScreenPublish, Label: "req-7"}}, Reason: "まとめて"})
	if err != nil {
		t.Fatal(err)
	}
	real, err := f.tui.Publish.SendTogether(ctx, me, f.change, "")
	if err != nil || real.Group == nil {
		t.Fatalf("together %+v, %v", real, err)
	}
	g := *real.Group
	send := &fakeSend{group: &g, list: real.Lists[0]}
	for _, side := range []struct {
		name string
		g    Groups
		p    SendLister
	}{{"wire", f.tui.Groups, f.tui.Publish}, {"fake", &fakeGroups{f: send}, send}} {
		s, err := side.p.SendTogether(ctx, me, f.change, "")
		if err != nil || s.Group == nil || s.Group.ID != out.GroupID || len(s.Group.Items) != 1 || s.Group.Items[0].N != 1 || len(s.Lists) != 1 ||
			s.Lists[0].ChangeID != f.change || s.Group.Rationale != "まとめて" {
			t.Fatalf("%s: together %+v, %v", side.name, s, err)
		}
		if err := side.g.Discard(ctx, me, "grp_zzzzzzzzzzzzzzzzzzzz", 0); !errors.Is(err, app.ErrGroupNotFound) {
			t.Errorf("%s: of no group: %v", side.name, err)
		}
		if err := side.g.Discard(ctx, me, out.GroupID, 5); !errors.Is(err, review.ErrGroupChanged) {
			t.Errorf("%s: at another rev: %v", side.name, err)
		}
		if err := side.g.Discard(ctx, me, out.GroupID, s.Group.Rev); err != nil {
			t.Errorf("%s: %v", side.name, err)
		}
		if s, err := side.p.SendTogether(ctx, me, f.change, ""); err != nil || s.Group != nil || len(s.Lists) != 1 {
			t.Errorf("%s: discarded, together %+v, %v", side.name, s.Group, err)
		}
	}
}
