package app

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// Attacks on the question only threads and the marks of a sending (openspec/changes/chrome-ask
// design.md 2.5・3 章).

const strayAt = "2026-12-01T00:00:00.000000000Z"

// Approved first, asked afterwards (with a head already read), and what an older yugao wrote
// on the question meanwhile: the send carries the approved draft alone.
func TestAttackQuestionAddedAfterApproval(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w, id, _ := drafted(t)
	w.approveLine(t, id, "")
	th, _, err := w.review.StartThread(ctx, actor.UserChrome, CommentInput{Change: id, Path: "b.go", Line: 1, Body: "承認後の質問"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.review.Say(ctx, pubMCP, SayInput{Thread: string(th.ID), Body: "承認後の答え"}); err != nil {
		t.Fatal(err)
	}
	w.strayDraft(t, id, string(th.ID))
	w.send(t)
	ws := w.hub.reviewWrites()
	if len(ws) != 1 || len(ws[0].lines) != 1 {
		t.Fatalf("sent %+v", ws)
	}
	all := ws[0].body + ws[0].lines[0].body
	for _, s := range []string{"承認後の質問", "承認後の答え", "古い版"} {
		if strings.Contains(all, s) {
			t.Errorf("sent %q in %q", s, all)
		}
	}
	if got := w.query1(t, `SELECT state FROM gh_replies WHERE body = '古い版の下書き'`); got != "draft" {
		t.Errorf("the stray draft is %s", got)
	}
}

// Rows an older yugao wrote on a question (comments too, an agent's proposal too) move neither
// the screen to approve, its digest, the group's digest, nor the counts, and no decision of
// the user's on a proposal takes them.
func TestAttackStrayRowsChangeNothing(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w, id, _ := drafted(t)
	th, _, err := w.review.StartThread(ctx, actor.UserChrome, CommentInput{Change: id, Path: "b.go", Line: 1, Body: "なぜ?"})
	if err != nil {
		t.Fatal(err)
	}
	thread := string(th.ID)
	type seen struct{ lines, digest, group, drafts, overview, threadDrafts string }
	read := func() (s seen) {
		t.Helper()
		pv := w.prepareReview(t, id)
		for i := range pv.Lines {
			pv.Lines[i].Selected = true
		}
		d, err := w.publish.ApprovalDigests(ctx, pubUser, pv)
		if err != nil {
			t.Fatal(err)
		}
		s.lines, s.digest = fmt.Sprintf("%d/%d/%d/%v", len(pv.Lines), len(pv.Replies), len(pv.Resolves), pv.Body != nil), d.Fingerprint
		if err := w.review.store.View(ctx, func(tx ReadTx) error {
			c, err := tx.Change(review.ChangeID(id))
			if err != nil {
				return err
			}
			g, err := groupDrafts(tx, c)
			s.group = fmt.Sprintf("%+v", g)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		ds, err := w.query.Drafts(ctx, pubUser, id)
		if err != nil {
			t.Fatal(err)
		}
		s.drafts = fmt.Sprintf("%d/%d", len(ds.Drafts), ds.Hidden)
		ov, err := w.query.Overview(ctx, pubUser, id)
		if err != nil {
			t.Fatal(err)
		}
		s.overview = fmt.Sprintf("%d %+v", ov.Drafts, ov.Outbox)
		return s
	}
	before := read()
	w.strayDraft(t, id, thread)
	if err := w.exec(t, `UPDATE gh_replies SET written_by = 'agent:cli' WHERE body = '古い版の下書き'`); err != nil {
		t.Fatal(err)
	}
	if after := read(); after != before {
		t.Errorf("a stray draft and plan moved:\n %+v\n %+v", before, after)
	}
	tries := map[string]func() error{
		"accept": func() error {
			_, err := w.review.AcceptSeen(ctx, pubUser, thread, "古い版の下書き", 1)
			return err
		},
		"edit": func() error { _, err := w.review.EditAccept(ctx, pubUser, thread, "直した", 1); return err },
		"discard": func() error {
			return w.review.Discard(ctx, pubUser, thread, 1)
		},
		"delete": func() error { return w.review.DeleteReply(ctx, pubUser, thread, "古い版の下書き", 1) },
		"pick": func() error {
			_, err := w.review.PickSeen(ctx, pubUser, thread, "古い版の下書き", 1, true)
			return err
		},
		"edit plan": func() error { _, err := w.review.EditPlan(ctx, pubUser, "", thread, 1, "直した"); return err },
		"discard plan": func() error {
			return w.review.DiscardPlan(ctx, pubUser, thread, 1)
		},
	}
	for name, do := range tries {
		if err := do(); !errors.Is(err, review.ErrQuestionThread) {
			t.Errorf("%s: %v", name, err)
		}
	}
	for i, state := range []string{"draft", "sent_local"} {
		if err := w.exec(t, `INSERT INTO comments (id, thread_id, author, body, state, origin, round, created_at, updated_at)
  VALUES (?, ?, 'user:tui', '古い版のコメント', ?, 'local', 1, ?, ?)`, fmt.Sprintf("cm_01J0000000000000000000999%d", i), thread, state, strayAt, strayAt); err != nil {
			t.Fatal(err)
		}
	}
	after := read()
	if after.lines != before.lines || after.digest != before.digest || after.group != before.group {
		t.Errorf("stray comments moved what is sent:\n %+v\n %+v", before, after)
	}
}

// What is left on questions does not use up the line drafts of the review, and a line draft
// written where a question is makes a thread of its own.
func TestAttackQuestionsAndTheLineDraftLimit(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w := newTheirsFix(t, addedFile("b.go", 2))
	id := w.start(t)
	w.give(t, id)
	for i := range review.MaxLineDrafts {
		th, _, err := w.review.StartThread(ctx, actor.UserChrome, CommentInput{Change: id, Path: "b.go", Line: 1, Body: "q"})
		if err != nil {
			t.Fatal(err)
		}
		if err := w.exec(t, `INSERT INTO gh_replies (id, change_id, thread_id, body, written_by, picked, state, created_at, updated_at)
  VALUES (?, ?, ?, 'x', 'user:tui', 1, 'draft', ?, ?)`, fmt.Sprintf("rp_01J000000000000000000%05d", i), id, string(th.ID), strayAt, strayAt); err != nil {
			t.Fatal(err)
		}
	}
	th, _, err := w.review.DraftReplyAt(ctx, pubAgent, DraftAtInput{Change: id, Path: "b.go", Line: 1, Body: "指摘"})
	if err != nil {
		t.Fatalf("a line draft past the questions: %v", err)
	}
	if th.Question || w.query1(t, `SELECT count(*) FROM threads WHERE id = ? AND question = 0`, string(th.ID)) != "1" {
		t.Errorf("the draft went on a question: %+v", th)
	}
	if _, _, err := w.review.RequestReview(ctx, pubAgent, "", id, "読みました"); err != nil {
		t.Fatal(err)
	}
	if pv := w.prepareReview(t, id); len(pv.Lines) != 1 {
		t.Errorf("lines = %d", len(pv.Lines))
	}
}

// The mark compares what was sent with what is read back: a text the store gives back changed
// (line ends, controls, invisible characters) is still the same text sent again.
func TestAttackSendMarkOddTexts(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newSendFix(t)
	bodies := []string{
		"a\r\nb\r\n", "  前後の空白  \n\n", "\ttab", "a\x00b", "a\x1b]52;c;QQ==\x07b", "a\u2028b\u2029c",
		"\ufeffbom", "zw\u200b\ufe0fx", "❤\ufe0f\ufe0f 👨‍👩‍👧", "\u202eabc", strings.Repeat("長", 21000),
	}
	for i, body := range bodies {
		mark := fmt.Sprintf("%032x", i+1)
		for _, path := range []string{"", "a.go"} {
			in := CommentInput{Change: f.change, Body: body, Mark: mark, Path: path}
			if path != "" {
				in.Line, in.Mark = 2, fmt.Sprintf("%032x", i+1000)
			}
			th, m, err := f.review.StartThread(ctx, actor.UserChrome, in)
			if err != nil {
				t.Fatalf("%d %q: %v", i, path, err)
			}
			th2, m2, err := f.review.StartThread(ctx, actor.UserChrome, in)
			if err != nil || th2.ID != th.ID || m2.ID != m.ID {
				t.Errorf("start %d %q again: %v", i, path, err)
			}
			say := SayInput{Thread: string(th.ID), Body: body, Mark: fmt.Sprintf("%032x", i+2000+1000*len(path))}
			a, err := f.review.Say(ctx, actor.UserChrome, say)
			if err != nil {
				t.Fatalf("say %d: %v", i, err)
			}
			if b, err := f.review.Say(ctx, actor.UserChrome, say); err != nil || b.ID != a.ID {
				t.Errorf("say %d again: %v", i, err)
			}
		}
	}
	if n, want := f.query1(t, `SELECT count(*) FROM agent_messages`), fmt.Sprint(4*len(bodies)); n != want {
		t.Errorf("%s messages, want %s", n, want)
	}
}

// Sent again when nothing new could be written any more (the change closed, the conversation
// full and the agent's messages gone for newer ones): the first answer, and nothing new.
func TestAttackSendMarkAfterEverythingMoved(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w := newTheirsFix(t, changedLine("b.go"))
	id := w.start(t)
	in := CommentInput{Change: id, Path: "b.go", Line: 2, Side: "LEFT", Body: "なぜ消した?", Mark: markA}
	th, m, err := w.review.StartThread(ctx, actor.UserChrome, in)
	if err != nil {
		t.Fatal(err)
	}
	say := SayInput{Thread: string(th.ID), Body: "続き", Mark: markB}
	said, err := w.review.Say(ctx, actor.UserChrome, say)
	if err != nil {
		t.Fatal(err)
	}
	if err := w.exec(t, `WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM n WHERE i < ?)
INSERT INTO agent_messages (id, change_id, author, kind, body, thread_id, created_at)
SELECT printf('msg_01J000000000000000000%05d', i), ?, 'agent:cli', 'say', 'a', ?, ? FROM n`,
		review.MaxMessagesPerChange, id, string(th.ID), strayAt); err != nil {
		t.Fatal(err)
	}
	if _, err := w.review.Say(ctx, pubMCP, SayInput{Thread: string(th.ID), Body: "上限で古いものが消える"}); err != nil {
		t.Fatal(err)
	}
	if err := w.review.Close(ctx, pubUser, id); err != nil {
		t.Fatal(err)
	}
	total := w.query1(t, `SELECT count(*) FROM agent_messages`)
	th2, m2, err := w.review.StartThread(ctx, actor.UserChrome, in)
	if err != nil || th2.ID != th.ID || m2.ID != m.ID || !m2.Left {
		t.Errorf("start again: %v %+v", err, m2)
	}
	again, err := w.review.Say(ctx, actor.UserChrome, say)
	if err != nil || again.ID != said.ID || !again.Left {
		t.Errorf("say again: %v %+v", err, again)
	}
	say.Mark = strings.Repeat("d", 32)
	if _, err := w.review.Say(ctx, actor.UserChrome, say); err == nil {
		t.Error("a new mark on a closed change was taken")
	}
	if n := w.query1(t, `SELECT count(*) FROM agent_messages`); n != total {
		t.Errorf("messages %s -> %s", total, n)
	}
}

// One mark raced with different texts, and by the two ways of sending: one is written, the
// others are refused as the mark used.
func TestAttackSendMarkRacedWithOtherInputs(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w := newTheirsFix(t, changedLine("b.go"))
	id := w.start(t)
	const n = 9
	errs := make([]error, n)
	var wg sync.WaitGroup
	for i := range n {
		wg.Go(func() {
			body := fmt.Sprintf("文 %d", i)
			switch i % 3 {
			case 0:
				_, _, errs[i] = w.review.StartThread(ctx, actor.UserChrome, CommentInput{Change: id, Path: "b.go", Line: 2, Body: body, Mark: markA})
			case 1:
				_, errs[i] = w.review.Say(ctx, actor.UserChrome, SayInput{Change: id, Body: body, Mark: markA})
			default:
				_, errs[i] = w.review.Say(ctx, pubUser, SayInput{Change: id, Path: "b.go", Line: 2, Body: body, Mark: markA})
			}
		})
	}
	wg.Wait()
	won := 0
	for _, err := range errs {
		if err == nil {
			won++
		} else if !errors.Is(err, ErrSendMarkUsed) {
			t.Errorf("err = %v", err)
		}
	}
	if got := w.query1(t, `SELECT count(*) FROM agent_messages`); won != 1 || got != "1" {
		t.Errorf("%d won, %s messages", won, got)
	}
	if got := w.query1(t, `SELECT count(*) FROM threads t WHERE NOT EXISTS (SELECT 1 FROM agent_messages m WHERE m.thread_id = t.id) AND question = 1`); got != "0" {
		t.Errorf("%s threads with no word", got)
	}
}

// onceClock runs then, once, at the first reading of the time: between a sending's first look
// for its mark and its write.
type onceClock struct {
	Clock
	once sync.Once
	then func()
}

func (c *onceClock) Now() time.Time {
	c.once.Do(c.then)
	return c.Clock.Now()
}

// The same sending written whole between another's look and its write: the late one finds it
// and answers the same, or is refused as the mark used when it says something else.
func TestAttackSendMarkWrittenInBetween(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for _, say := range []bool{false, true} {
		for _, body := range []string{"同じ文", "違う文"} {
			w := newTheirsFix(t, changedLine("b.go"))
			id := w.start(t)
			send := func(r *Review, body string) (string, error) {
				if say {
					m, err := r.Say(ctx, actor.UserChrome, SayInput{Change: id, Path: "b.go", Line: 2, Body: body, Mark: markA})
					return m.ID, err
				}
				_, m, err := r.StartThread(ctx, actor.UserChrome, CommentInput{Change: id, Path: "b.go", Line: 2, Body: body, Mark: markA})
				return m.ID, err
			}
			late := *w.review
			var first string
			late.clock = &onceClock{Clock: w.review.clock, then: func() {
				var err error
				if first, err = send(w.review, "同じ文"); err != nil {
					t.Error(err)
				}
			}}
			got, err := send(&late, body)
			if body == "同じ文" && (err != nil || got != first) {
				t.Errorf("say %v: %q, %v; want %q", say, got, err, first)
			}
			if body != "同じ文" && !errors.Is(err, ErrSendMarkUsed) {
				t.Errorf("say %v, another text: %v", say, err)
			}
			if n := w.query1(t, `SELECT (SELECT count(*) FROM agent_messages) || '/' || (SELECT count(*) FROM threads WHERE question = 1)`); n != map[bool]string{false: "1/1", true: "1/0"}[say] {
				t.Errorf("say %v: messages/threads = %s", say, n)
			}
		}
	}
}

// Nothing of the user's but asking and talking is user:chrome's, however the use case is
// reached.
func TestAttackChromeDoesNothingElse(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w, id, thread := drafted(t)
	before := w.query1(t, `SELECT (SELECT count(*) FROM events) || '/' || (SELECT count(*) FROM outbox) || '/' ||
  (SELECT group_concat(state || picked || body) FROM gh_replies) || '/' || (SELECT group_concat(state) FROM threads) || '/' ||
  (SELECT group_concat(state) FROM changes)`)
	chrome := actor.UserChrome
	pv := w.prepareReview(t, id)
	tries := map[string]func() error{
		"approve review": func() error { _, err := w.publish.ApproveReview(ctx, chrome, pv); return err },
		"prepare review": func() error { _, err := w.publish.PrepareReview(ctx, chrome, id, false); return err },
		"approve group": func() error {
			_, err := w.publish.ApproveAll(ctx, chrome, SendSelection{Screens: []readmodel.Screen{pv}, GroupID: "grp_x", GroupRev: 1})
			return err
		},
		"close":   func() error { return w.review.Close(ctx, chrome, id) },
		"resolve": func() error { _, err := w.review.Resolve(ctx, chrome, thread); return err },
		"comment": func() error {
			_, err := w.review.AddComment(ctx, chrome, CommentInput{Change: id, Body: "x"})
			return err
		},
		"reply": func() error { _, err := w.review.Reply(ctx, chrome, thread, "x"); return err },
		"draft": func() error { _, err := w.review.DraftReply(ctx, chrome, thread, "x"); return err },
		"pick": func() error {
			_, err := w.review.PickSeen(ctx, chrome, thread, "名前が分かりにくい", 1, false)
			return err
		},
		"delete": func() error { return w.review.DeleteReply(ctx, chrome, thread, "名前が分かりにくい", 1) },
		"accept": func() error {
			_, err := w.review.AcceptSeen(ctx, chrome, thread, "名前が分かりにくい", 1)
			return err
		},
		"discard": func() error { return w.review.Discard(ctx, chrome, thread, 1) },
		"hand off": func() error {
			_, err := w.review.HandOff(ctx, chrome, id)
			return err
		},
		"sync": func() error { _, err := w.sync.SyncPR(ctx, chrome, id, SyncOptions{}); return err },
		"take in": func() error {
			_, _, err := w.sync.StartTheirs(ctx, chrome, "", 2, nil)
			return err
		},
		"show": func() error {
			_, err := w.review.Say(ctx, chrome, SayInput{Change: id, Body: "x", Show: true})
			return err
		},
	}
	for name, do := range tries {
		if err := do(); err == nil {
			t.Errorf("%s: done", name)
		}
	}
	if after := w.query1(t, `SELECT (SELECT count(*) FROM events) || '/' || (SELECT count(*) FROM outbox) || '/' ||
  (SELECT group_concat(state || picked || body) FROM gh_replies) || '/' || (SELECT group_concat(state) FROM threads) || '/' ||
  (SELECT group_concat(state) FROM changes)`); after != before {
		t.Errorf("changed:\n %s\n %s", before, after)
	}
	if w.opIn(t, id, string(outbox.KindSubmitReview), "pending") {
		t.Error("an operation waits")
	}
}

// A question on a deleted line asked while the agent waits is told as LEFT, on the wait of the
// whole change and of the thread alone.
func TestAttackLeftAskedDuringAWait(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w := newTheirsFix(t, changedLine("b.go"))
	id := w.start(t)
	wait := startWait(t, w.query, w.st, func(q *Query) (readmodel.Messages, error) {
		return q.WaitMessages(ctx, pubMCP, id, "", 10*time.Second)
	})
	th, _, err := w.review.StartThread(ctx, actor.UserChrome, CommentInput{Change: id, Path: "b.go", Line: 2, Side: "LEFT", Body: "なぜ消した?"})
	if err != nil {
		t.Fatal(err)
	}
	got := wait.end(t).res
	if wait.err != nil || len(got.Messages) != 1 || got.Messages[0].Side != "LEFT" {
		t.Fatalf("wait = %+v, %v", got, wait.err)
	}
	one, err := w.query.ThreadMessages(ctx, pubMCP, id, string(th.ID), "")
	if err != nil || len(one.Messages) != 1 || one.Messages[0].Side != "LEFT" {
		t.Errorf("thread = %+v, %v", one, err)
	}
}

func TestAttackChangeOfPR(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w := newTheirsFix(t)
	repo := w.query1(t, `SELECT owner || '/' || name FROM repo_meta`)
	exec := func(q string, args ...any) {
		t.Helper()
		if err := w.exec(t, q, args...); err != nil {
			t.Fatal(err)
		}
	}
	ask := func(number int) (PRChange, error) { return w.query.ChangeOfPR(ctx, repo, number) }
	for _, bad := range []string{"", repo + "/", " " + repo, repo + "x", strings.Split(repo, "/")[1]} {
		if _, err := w.query.ChangeOfPR(ctx, bad, 2); !errors.Is(err, ErrChangeNotFound) {
			t.Errorf("repo %q: %v", bad, err)
		}
	}
	for _, bad := range []int{-1, 0} {
		if _, err := ask(bad); !errors.Is(err, review.ErrBadPRNumber) {
			t.Errorf("number %d: %v", bad, err)
		}
	}
	theirs := w.start(t)
	// Two closed: the newer one.
	if err := w.review.Close(ctx, pubUser, theirs); err != nil {
		t.Fatal(err)
	}
	newer := w.start(t)
	if err := w.review.Close(ctx, pubUser, newer); err != nil {
		t.Fatal(err)
	}
	if got, err := ask(2); err != nil || got.ID != review.ChangeID(newer) || !got.ReadOnly {
		t.Errorf("two closed = %+v, %v; want %s", got, err, newer)
	}
	// One's own published goes before them, read and written; its pull request merged, only
	// read.
	exec(`UPDATE changes SET pr_number = 2, state = 'published' WHERE id = ?`, w.change)
	if got, err := ask(2); err != nil || got.ID != review.ChangeID(w.change) || got.Theirs || got.ReadOnly {
		t.Errorf("published = %+v, %v", got, err)
	}
	exec(`INSERT INTO pr_snapshots (change_id, number, node_id, state, is_draft, head_oid, base_branch, review_decision, mergeable, merge_state,
  merge_methods, checks, reviewers, viewer_id, viewer_login, complete, read_at, synced_at, author, title, body, body_cut, text_read)
SELECT ?, number, node_id, 'MERGED', is_draft, head_oid, base_branch, review_decision, mergeable, merge_state,
  merge_methods, checks, reviewers, viewer_id, viewer_login, complete, read_at, synced_at, author, title, body, body_cut, text_read
FROM pr_snapshots WHERE change_id = ?`, w.change, newer)
	if got, err := ask(2); err != nil || got.ID != review.ChangeID(w.change) || !got.ReadOnly {
		t.Errorf("published, merged = %+v, %v", got, err)
	}
	// Two of one's own: none is chosen, even with another person's there.
	exec(`INSERT INTO changes (id, role, base_branch, head_branch, start_oid, base_oid, head_oid, turn, state, title, created_by, created_at, updated_at, pr_number)
SELECT 'chg_01J00000000000000000000777', role, base_branch, 'feat/other', start_oid, base_oid, head_oid, turn, 'open', title, created_by, created_at, updated_at, 2
FROM changes WHERE id = ?`, w.change)
	if _, err := ask(2); !errors.Is(err, ErrManyChangesOfPR) {
		t.Errorf("two of one's own: %v", err)
	}
}
