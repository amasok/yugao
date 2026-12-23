package app

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// The question only threads (openspec/changes/chrome-ask design.md 3.2): a question on a line
// of another person's pull request reaches the agent and is never a draft nor sent.

// asked is another person's change (b.go's line 2 rewritten) with a question on b.go:2.
func asked(t *testing.T, by actor.Actor) (w *theirsFix, id, thread string) {
	t.Helper()
	w = newTheirsFix(t, changedLine("b.go"))
	id = w.start(t)
	th, m, err := w.review.StartThread(context.Background(), by, CommentInput{Change: id, Path: "b.go", Line: 2, Body: "ここは何のため?"})
	if err != nil {
		t.Fatal(err)
	}
	if !th.Question || m.ThreadID != th.ID || m.Author != by || m.Path != "b.go" || m.Line != 2 || m.Left {
		t.Fatalf("thread %+v, message %+v", th, m)
	}
	return w, id, string(th.ID)
}

func shownThread(t *testing.T, w *theirsFix, viewer actor.Actor, id, thread string) readmodel.Thread {
	t.Helper()
	ths, err := w.query.Threads(context.Background(), viewer, id, ThreadFilter{State: "all"})
	if err != nil {
		t.Fatal(err)
	}
	for _, th := range ths {
		if th.ID == thread {
			return th
		}
	}
	t.Fatalf("%s is not shown %s of %+v", viewer, thread, ths)
	return readmodel.Thread{}
}

func TestQuestionReachesTheAgent(t *testing.T) {
	t.Parallel()
	for _, by := range []actor.Actor{actor.UserChrome, pubUser} {
		t.Run(string(by), func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			w, id, thread := asked(t, by)
			th := shownThread(t, w, pubMCP, id, thread)
			if !th.Question || th.Messages != 1 || th.ReplyDraft != nil || th.Origin != "local" {
				t.Errorf("the agent reads %+v", th)
			}
			ms, err := w.query.Messages(ctx, pubMCP, id, "")
			if err != nil || len(ms.Messages) != 1 {
				t.Fatalf("messages = %+v, %v", ms, err)
			}
			if m := ms.Messages[0]; m.Thread != thread || m.Path.String() != "b.go" || m.Line != 2 || m.Side != "" ||
				m.AuthorKind != "user" || m.FromChrome() != (by == actor.UserChrome) {
				t.Errorf("message = %+v", m)
			}
			// A wait is ended by it.
			got, err := w.query.WaitMessages(ctx, pubMCP, id, readmodel.MessagesFromStart, time.Second)
			if err != nil || got.Status != readmodel.MessagesSaid {
				t.Errorf("wait = %+v, %v", got, err)
			}
			if st := shownThread(t, w, pubUser, id, thread).Talk; st == nil || st.State != string(review.TalkAwaitingAgent) {
				t.Errorf("talk = %+v", st)
			}
			if _, err := w.review.Say(ctx, pubMCP, SayInput{Thread: thread, Body: "互換のためです"}); err != nil {
				t.Fatal(err)
			}
			if st := shownThread(t, w, pubUser, id, thread).Talk; st == nil || st.State != string(review.TalkOpen) || st.Says != 2 {
				t.Errorf("talk after the answer = %+v", st)
			}
			if _, err := w.review.Resolve(ctx, pubUser, thread); err != nil {
				t.Fatal(err)
			}
			if st := shownThread(t, w, pubUser, id, thread).Talk; st.State != string(review.TalkResolved) {
				t.Errorf("talk resolved = %+v", st)
			}
			// The user's next word opens it again.
			if _, err := w.review.Say(ctx, by, SayInput{Thread: thread, Body: "もう 1 つ"}); err != nil {
				t.Fatal(err)
			}
			if st := shownThread(t, w, pubUser, id, thread).Talk; st.State != string(review.TalkAwaitingAgent) {
				t.Errorf("talk asked again = %+v", st)
			}
		})
	}
}

// A question on a line deleted is on the left side, told in the messages of every reader and
// in what the writer gets back; on one's own change too.
func TestQuestionOnADeletedLine(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w := newTheirsFix(t, changedLine("b.go"))
	theirs := w.start(t)
	for _, tc := range []struct{ change, path string }{{theirs, "b.go"}, {w.change, "a.go"}} {
		th, m, err := w.review.StartThread(ctx, actor.UserChrome, CommentInput{Change: tc.change, Path: tc.path, Line: 2, Side: "LEFT", Body: "なぜ消した?"})
		if err != nil {
			t.Fatal(err)
		}
		if !m.Left || th.Question != (tc.change == theirs) {
			t.Errorf("%s: thread %+v, message %+v", tc.path, th, m)
		}
		if a, err := w.review.Say(ctx, pubMCP, SayInput{Thread: string(th.ID), Body: "不要になったため"}); err != nil || !a.Left {
			t.Errorf("%s: answer %+v, %v", tc.path, a, err)
		}
		// On the change, not on a thread: no side.
		if _, err := w.review.Say(ctx, pubUser, SayInput{Change: tc.change, Path: tc.path, Line: 2, Body: "新しい行"}); err != nil {
			t.Fatal(err)
		}
		for _, v := range []actor.Actor{pubMCP, pubUser} {
			ms, err := w.query.Messages(ctx, v, tc.change, "")
			if err != nil || len(ms.Messages) != 3 {
				t.Fatalf("messages = %+v, %v", ms, err)
			}
			for i, want := range []string{"LEFT", "LEFT", ""} {
				if got := ms.Messages[i].Side; got != want {
					t.Errorf("%s %s: message %d side %q, want %q", tc.path, v, i, got, want)
				}
			}
		}
		got, err := w.query.WaitMessages(ctx, pubMCP, tc.change, readmodel.MessagesFromStart, time.Second)
		if err != nil || got.Messages[0].Side != "LEFT" {
			t.Errorf("wait = %+v, %v", got, err)
		}
		if f := shownThread(t, w, pubUser, tc.change, string(th.ID)).Talk.First; f == nil || f.Side != "LEFT" {
			t.Errorf("first = %+v", f)
		}
	}
}

func TestQuestionOnlyOnLines(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w := newTheirsFix(t, changedLine("b.go"))
	id := w.start(t)
	for name, in := range map[string]CommentInput{
		"whole": {Change: id, Body: "x"},
		"title": {Change: id, Body: "x", About: review.PartTitle},
		"body":  {Change: id, Body: "x", About: review.PartBody, Line: 1},
	} {
		if _, _, err := w.review.StartThread(ctx, pubUser, in); !errors.Is(err, errStartThreadTheirs) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, _, err := w.review.StartThread(ctx, pubUser, CommentInput{Change: id, Body: "x", Path: "b.go", Line: 99}); err == nil {
		t.Error("off the diff")
	}
	if n := w.query1(t, `SELECT (SELECT count(*) FROM threads WHERE origin = 'local') + (SELECT count(*) FROM agent_messages)`); n != "0" {
		t.Errorf("%s rows left", n)
	}
	// On one's own change nothing is a question only thread.
	th, _, err := w.review.StartThread(ctx, pubUser, CommentInput{Change: w.change, Path: "a.go", Line: 2, Body: "x"})
	if err != nil || th.Question {
		t.Errorf("own = %+v, %v", th, err)
	}
}

// No writer puts a draft, a plan, a comment or a mark on it, and nothing is left of the try.
func TestQuestionTakesNoDraft(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w, id, thread := asked(t, actor.UserChrome)
	rows := func() string {
		return w.query1(t, `SELECT (SELECT count(*) FROM gh_replies) || '/' || (SELECT count(*) FROM thread_plans) || '/' ||
  (SELECT count(*) FROM comments c JOIN threads t ON t.id = c.thread_id WHERE t.id = ?) || '/' || (SELECT state FROM threads WHERE id = ?)`, thread, thread)
	}
	before := rows()
	try := map[string]func(by actor.Actor) error{
		"draft": func(by actor.Actor) error { _, err := w.review.DraftReply(ctx, by, thread, "x"); return err },
		"draft for": func(by actor.Actor) error {
			_, err := w.review.DraftReplyFor(ctx, by, thread, "x", "", "")
			return err
		},
		"plan":  func(by actor.Actor) error { _, err := w.review.DraftReplyFor(ctx, by, thread, "", "x", ""); return err },
		"reply": func(by actor.Actor) error { _, err := w.review.Reply(ctx, by, thread, "x"); return err },
	}
	for name, do := range try {
		for _, by := range []actor.Actor{pubUser, pubAgent, pubMCP} {
			if err := do(by); !errors.Is(err, review.ErrQuestionThread) {
				t.Errorf("%s by %s: %v", name, by, err)
			}
		}
		if err := do(actor.UserChrome); !errors.Is(err, actor.ErrNotFromChrome) {
			t.Errorf("%s by user:chrome: %v", name, err)
		}
	}
	if _, err := w.review.MarkAddressed(ctx, pubMCP, thread, nil, "直しました"); !errors.Is(err, review.ErrQuestionThread) {
		t.Errorf("mark addressed: %v", err)
	}
	if _, err := w.review.AcceptPlan(ctx, pubUser, "", thread, "x", 1); !errors.Is(err, review.ErrQuestionThread) {
		t.Errorf("accept a plan: %v", err)
	}
	if got := rows(); got != before {
		t.Errorf("rows %s -> %s", before, got)
	}
	if ds, err := w.query.Drafts(ctx, pubUser, id); err != nil || len(ds.Drafts) != 0 {
		t.Errorf("drafts = %+v, %v", ds, err)
	}
}

// A question on lines that have a line draft is a thread of its own; the draft is sent, the
// question is not.
func TestQuestionBesideALineDraft(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w, id, draft := drafted(t)
	digest := func() string {
		t.Helper()
		pv := w.prepareReview(t, id)
		if len(pv.Lines) != 1 {
			t.Fatalf("lines = %+v", pv.Lines)
		}
		pv.Lines[0].Selected = true
		d, err := w.publish.ApprovalDigests(ctx, pubUser, pv)
		if err != nil {
			t.Fatal(err)
		}
		return d.Fingerprint
	}
	before := digest()
	th, _, err := w.review.StartThread(ctx, actor.UserChrome, CommentInput{Change: id, Path: "b.go", Line: 1, Body: "秘密の質問"})
	if err != nil {
		t.Fatal(err)
	}
	if string(th.ID) == draft {
		t.Fatal("the question went in the draft's thread")
	}
	if shownThread(t, w, pubMCP, id, draft).Question {
		t.Error("the draft's thread is told as a question")
	}
	if after := digest(); after != before {
		t.Errorf("the approval's digest moved with a question: %s -> %s", before, after)
	}
	w.approveLine(t, id, "")
	w.send(t)
	ws := w.hub.reviewWrites()
	if len(ws) != 1 || len(ws[0].lines) != 1 || strings.Contains(ws[0].body+ws[0].lines[0].body, "秘密の質問") {
		t.Errorf("sent %+v", ws)
	}
}

// strayDraft is a draft an older yugao, which does not know the questions, wrote on thread.
func (w *theirsFix) strayDraft(t *testing.T, id, thread string) {
	t.Helper()
	const at = "2026-12-01T00:00:00.000000000Z"
	if err := w.exec(t, `INSERT INTO gh_replies (id, change_id, thread_id, body, written_by, picked, state, created_at, updated_at)
  VALUES ('rp_01J00000000000000000009999', ?, ?, '古い版の下書き', 'user:tui', 1, 'draft', ?, ?)`, id, thread, at, at); err != nil {
		t.Fatal(err)
	}
	if err := w.exec(t, `INSERT INTO thread_plans (thread_id, change_id, body, written_by, version, state, created_at, updated_at)
  VALUES (?, ?, '古い版の対応案', 'agent:cli', 1, 'waiting', ?, ?)`, thread, id, at, at); err != nil {
		t.Fatal(err)
	}
}

// Nor is it in the digest of a group's review, which the line draft beside it is in.
func TestQuestionStrayDraftNotInGroupDigest(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w, id, draft := drafted(t)
	th, _, err := w.review.StartThread(ctx, actor.UserChrome, CommentInput{Change: id, Path: "b.go", Line: 1, Body: "なぜ?"})
	if err != nil {
		t.Fatal(err)
	}
	digest := func() (d string) {
		t.Helper()
		if err := (testStore{w.st}).View(ctx, func(tx ReadTx) error {
			c, err := tx.Change(review.ChangeID(id))
			if err != nil {
				return err
			}
			d, err = GroupDigest(ctx, tx, w.hgit, c, readmodel.ScreenReview)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return d
	}
	before := digest()
	w.strayDraft(t, id, string(th.ID))
	if after := digest(); after != before {
		t.Error("the question's stray draft moved the digest")
	}
	if err := w.exec(t, `UPDATE gh_replies SET body = 'x' WHERE thread_id = ?`, draft); err != nil {
		t.Fatal(err)
	}
	if after := digest(); after == before {
		t.Error("the line draft is not in the digest")
	}
}

// What an older yugao wrote on a question is on no screen, in no count and never sent, even
// when a screen made by hand names it.
func TestQuestionStrayDraftNotSent(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w, id, thread := asked(t, actor.UserChrome)
	clean := w.prepareReview(t, id)
	w.strayDraft(t, id, thread)
	pv := w.prepareReview(t, id)
	if len(pv.Lines) != len(clean.Lines) || len(pv.Lines) != 0 || len(pv.Replies)+len(pv.Resolves) != 0 {
		t.Fatalf("on the screen: %+v", pv)
	}
	if ds, err := w.query.Drafts(ctx, pubUser, id); err != nil || len(ds.Drafts) != 0 || ds.Hidden != 0 {
		t.Errorf("drafts = %+v, %v", ds, err)
	}
	if ds, err := w.query.Drafts(ctx, pubMCP, id); err != nil || len(ds.Drafts) != 0 || ds.Hidden != 0 {
		t.Errorf("the agent's drafts = %+v, %v", ds, err)
	}
	if th := shownThread(t, w, pubUser, id, thread); th.ReplyDraft != nil || th.Plan != nil || th.Talk.State != string(review.TalkAwaitingAgent) {
		t.Errorf("thread = %+v (talk %+v)", th, th.Talk)
	}
	pv.Lines = []readmodel.ReviewItem{{ThreadID: thread, ReplyID: "rp_01J00000000000000000009999", Body: "古い版の下書き",
		CanSend: true, Selected: true, Path: "b.go", Side: "RIGHT", StartLine: 2, Line: 2}}
	if _, err := w.publish.ApproveReview(ctx, pubUser, pv); err == nil {
		t.Error("approved a screen with the question's draft")
	}
	w.send(t)
	if n := len(w.hub.reviewWrites()); n != 0 || w.opIn(t, id, string(outbox.KindSubmitReview), "pending", "sending", "done") {
		t.Errorf("sent %d", n)
	}
}

// user:chrome shows nothing to the agent: neither a thread not handed nor a draft.
func TestChromeShowsNothing(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newSendFix(t)
	th, err := f.review.AddComment(ctx, pubUser, CommentInput{Change: f.change, Body: "まだ渡していない", Path: "a.go", Line: 2})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.review.Say(ctx, actor.UserChrome, SayInput{Thread: string(th.ID), Body: "x", Show: true}); !errors.Is(err, actor.ErrNotFromChrome) {
		t.Errorf("show: %v", err)
	}
	if _, err := f.review.Say(ctx, actor.UserChrome, SayInput{Thread: string(th.ID), Body: "x"}); !errors.Is(err, ErrThreadHasDrafts) {
		t.Errorf("without show: %v", err)
	}
	if n := f.query1(t, `SELECT (SELECT count(*) FROM agent_messages) || '/' || (SELECT count(*) FROM comments WHERE state = 'sent_local')`); n != "0/0" {
		t.Errorf("written: %s", n)
	}
}

func TestChangeOfPR(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w := newTheirsFix(t)
	repo := w.query1(t, `SELECT owner || '/' || name FROM repo_meta`)
	if _, err := w.query.ChangeOfPR(ctx, repo, 2); !errors.Is(err, ErrChangeNotFound) {
		t.Errorf("not taken in: %v", err)
	}
	theirs := w.start(t)
	got, err := w.query.ChangeOfPR(ctx, strings.ToUpper(repo), 2)
	if err != nil || got != (PRChange{ID: review.ChangeID(theirs), Theirs: true}) {
		t.Errorf("theirs = %+v, %v", got, err)
	}
	if _, err := w.query.ChangeOfPR(ctx, "octocat/other", 2); !errors.Is(err, ErrChangeNotFound) {
		t.Errorf("another repository: %v", err)
	}
	if _, err := w.query.ChangeOfPR(ctx, repo, 0); !errors.Is(err, review.ErrBadPRNumber) {
		t.Errorf("no number: %v", err)
	}
	// One's own goes first.
	if err := w.exec(t, `UPDATE changes SET pr_number = 2 WHERE id = ?`, w.change); err != nil {
		t.Fatal(err)
	}
	if got, err := w.query.ChangeOfPR(ctx, repo, 2); err != nil || got.ID != review.ChangeID(w.change) || got.Theirs || got.ReadOnly {
		t.Errorf("mine = %+v, %v", got, err)
	}
	if err := w.exec(t, `UPDATE changes SET pr_number = NULL WHERE id = ?`, w.change); err != nil {
		t.Fatal(err)
	}
	// Closed: only read.
	if err := w.review.Close(ctx, pubUser, theirs); err != nil {
		t.Fatal(err)
	}
	if got, err := w.query.ChangeOfPR(ctx, repo, 2); err != nil || got.ID != review.ChangeID(theirs) || !got.ReadOnly {
		t.Errorf("closed = %+v, %v", got, err)
	}
	// Taken in again: the open one.
	again := w.start(t)
	if got, err := w.query.ChangeOfPR(ctx, repo, 2); err != nil || got.ID != review.ChangeID(again) || got.ReadOnly {
		t.Errorf("again = %+v, %v", got, err)
	}
}
