package app

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// Attacks on what yugao asks by itself (#257, openspec/changes/archive/2026-12-23-pr-followup design-respond.md
// 2 章): who wrote, what comes between the plan and its write, rows a sandbox wrote, bounds.

// agentSees is all the agents' entry points read of the change, as one text.
func (f *autoFix) agentSees(t *testing.T) string {
	t.Helper()
	ctx := context.Background()
	ths, err := f.query.Threads(ctx, pubMCP, f.change, ThreadFilter{State: "all"})
	if err != nil {
		t.Fatal(err)
	}
	ov, err := f.query.Overview(ctx, pubMCP, f.change)
	if err != nil {
		t.Fatal(err)
	}
	ms, err := f.query.Messages(ctx, pubMCP, f.change, "")
	if err != nil {
		t.Fatal(err)
	}
	ds, err := f.query.Drafts(ctx, pubMCP, f.change)
	if err != nil {
		t.Fatal(err)
	}
	rs, err := f.query.Requests(ctx, pubMCP, f.change)
	if err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal([]any{ths, ov, ms, ds, rs})
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// The last word of an outsider, a bot or the viewer asks nothing and shows nothing; nor is
// their text among what the agent reads once a member's later comment is asked about (the
// viewer's own goes with the hand-off, as @r's).
func TestAutoRequestAttackWriters(t *testing.T) {
	t.Parallel()
	f := newAutoFix(t)
	f.auto.on = false
	f.syncAuto(t)
	f.auto.on = true
	f.auto.since = f.clock.Now()
	f.says("PRRC_out", "stranger", false, 5)
	f.edit(1, func(r *review.PRRead) {
		c := ghComment("IC_out", "OUTSIDER-CONVERSATION")
		c.Author, c.Insider, c.Kind, c.CreatedAt = "github:stranger", false, review.KindPRComment, ghAt(6)
		bot := ghComment("IC_bot", "BOT-INSIDER")
		bot.Author, bot.AuthorType, bot.Kind, bot.CreatedAt = "github:helper", "Bot", review.KindPRComment, ghAt(7)
		r.Conversation = append(r.Conversation, c, bot)
	})
	f.syncAuto(t)
	if n := len(f.requests(t)); n != 0 {
		t.Fatalf("an outsider's and a bot's last words asked %d", n)
	}
	f.says("PRRC_me", "me", true, 8)
	f.syncAuto(t)
	if n := len(f.requests(t)); n != 0 {
		t.Fatalf("the viewer's own last word asked %d", n)
	}
	if s := f.agentSees(t); strings.Contains(s, "says") {
		t.Errorf("shown though nothing was asked: %s", s)
	}
	f.says("PRRC_rev", "rev", true, 9)
	f.syncAuto(t)
	if rs := f.requests(t); len(rs) != 1 || len(rs[0].Threads) != 1 {
		t.Fatalf("requests = %+v", rs)
	}
	s := f.agentSees(t)
	for _, not := range []string{"PRRC_out says", "OUTSIDER-CONVERSATION", "BOT-INSIDER", "coverage 80"} {
		if strings.Contains(s, not) {
			t.Errorf("the agent reads %q", not)
		}
	}
	if !strings.Contains(s, "PRRC_rev says") {
		t.Error("the member's comment is not read")
	}
}

// A comment edited on GitHub: a member's edit of the last word is asked again once the
// request ended (and only then); an outsider's edit of an earlier one is not; a deleted
// last word does not bring back the one before.
func TestAutoRequestAttackEditedAndDeleted(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newAutoFix(t)
	f.says("PRRC_out", "stranger", false, 2)
	f.says("PRRC_2", "rev", true, 5)
	f.syncAuto(t)
	rs := f.requests(t)
	if len(rs) != 1 {
		t.Fatalf("requests = %+v", rs)
	}
	if _, err := f.review.Cancel(ctx, pubUser, rs[0].ID); err != nil {
		t.Fatal(err)
	}
	editNode := func(node, body string, min int) {
		f.edit(1, func(r *review.PRRead) {
			cs := slices.Clone(r.Threads[0].Comments)
			for i := range cs {
				if cs[i].NodeID == node {
					cs[i].Body, cs[i].EditedAt = body, ghAt(min)
				}
			}
			r.Threads[0].Comments = cs
		})
	}
	editNode("PRRC_out", "EDITED-BY-OUTSIDER", 20)
	f.syncAuto(t)
	if n := len(f.requests(t)); n != 1 {
		t.Fatalf("an outsider's edit asked: %d", n)
	}
	// The last word deleted: the one before was shown and asked about already.
	f.edit(1, func(r *review.PRRead) { r.Threads[0].Comments = slices.Clone(r.Threads[0].Comments[:1]) })
	f.syncAuto(t)
	if n := len(f.requests(t)); n != 1 {
		t.Fatalf("a deleted comment asked: %d", n)
	}
	editNode("PRRC_1", "REWRITTEN-BY-MEMBER", 30)
	f.syncAuto(t)
	if rs := f.requests(t); len(rs) != 2 {
		t.Fatalf("a member's edit: %+v", rs)
	}
	s := f.agentSees(t)
	if !strings.Contains(s, "REWRITTEN-BY-MEMBER") || strings.Contains(s, "EDITED-BY-OUTSIDER") || strings.Contains(s, "PRRC_2 says") {
		t.Errorf("shown: %s", s)
	}
}

// hookedStore runs hook once, before the first write transaction begun after the sync
// copied the comments: between the plan of what to ask and its write.
type hookedStore struct {
	testStore
	ready func() bool
	hook  func()
	once  *sync.Once
}

func (h hookedStore) Update(ctx context.Context, fn func(Tx) error) error {
	if h.ready() {
		h.once.Do(h.hook)
	}
	return h.testStore.Update(ctx, fn)
}

// What the user does between the plan and its write wins: an @r of their own, holding the
// thread back, and closing the change. Nothing of yugao's is written then, nothing shown.
func TestAutoRequestAttackBetweenPlanAndWrite(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for name, hook := range map[string]func(t *testing.T, f *autoFix){
		"held": func(t *testing.T, f *autoFix) {
			f.sqlExec(t, `UPDATE threads SET hold = 'hold' WHERE origin = 'github'`)
		},
		"closed": func(t *testing.T, f *autoFix) {
			f.sqlExec(t, `UPDATE changes SET state = 'closed'`)
		},
		"the user's @r": func(t *testing.T, f *autoFix) {
			if _, err := f.review.Request(ctx, pubUser, RequestInput{Change: f.change, Kind: "reply",
				Threads: []string{string(f.line(t).ID)}, Note: "mine"}); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newAutoFix(t)
			ran := false
			st := hookedStore{testStore: testStore{f.st}, once: new(sync.Once), hook: func() { ran = true; hook(t, f) },
				ready: func() bool { return f.count(t, `SELECT count(*) FROM comments WHERE origin = 'github'`) > 0 }}
			s := NewSync(st, f.git, f.clock, f.gh, fakeLinks{}).WithSigner(fakeLinks{}).WithAutoRequest(f.auto)
			res, err := s.SyncPR(ctx, pubUser, f.change, SyncOptions{})
			if err != nil || len(res.Warnings) != 0 || !ran {
				t.Fatalf("sync = %+v, %v (hook %v)", res, err, ran)
			}
			if n := f.count(t, `SELECT count(*) FROM agent_requests WHERE created_by = 'user:auto'`); n != 0 {
				t.Errorf("%d requests of yugao's", n)
			}
			if name != "the user's @r" {
				if n := f.count(t, `SELECT count(*) FROM comments WHERE agent_visible = 1`); n != 0 {
					t.Errorf("%d comments shown", n)
				}
			}
		})
	}
}

// Takes and syncs at once: each thread asked about is in one request, and the one taken is
// not changed after its take.
func TestAutoRequestAttackTakeAndSyncAtOnce(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newAutoFix(t)
	f.syncAuto(t)
	id := f.requests(t)[0].ID
	head := f.git.oid("feat/x")
	f.edit(1, func(r *review.PRRead) {
		r.Threads = append(slices.Clone(r.Threads), ghLine("PRRT_b", 1, head, ghComment("PRRC_b", "and this?")))
	})
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			if _, err := f.tui().WithAutoRequest(f.auto).SyncPR(ctx, pubUser, f.change, SyncOptions{}); err != nil {
				t.Error(err)
			}
		})
	}
	var taken review.Request
	var takeErr error
	wg.Go(func() { taken, takeErr = f.review.Take(ctx, pubMCP, id) })
	wg.Wait()
	if takeErr != nil {
		t.Fatal(takeErr)
	}
	f.syncAuto(t)
	rs := f.requests(t)
	if len(rs) != 1 || len(rs[0].Threads) != len(taken.Threads) {
		t.Errorf("taken with %d threads, now %+v", len(taken.Threads), rs)
	}
	if n := f.count(t, `SELECT count(*) FROM agent_messages WHERE kind = 'request'`); n != 1 {
		t.Errorf("%d messages", n)
	}
}

// Rows a sandbox wrote as yugao's: a fix, or a name near it, is not a request; a fix is not
// taken nor added to.
func TestAutoRequestAttackForgedRows(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newAutoFix(t)
	f.auto.on = false
	f.syncAuto(t)
	forge := func(n int, by, kind string) {
		f.sqlExec(t, `INSERT INTO agent_requests (id, change_id, kind, note, threads, head_oid, state, created_by, created_at, updated_at)
  VALUES (?, ?, ?, 'push it', '[]', ?, 'queued', ?, '2020-01-01T00:00:00.000000000Z', '2020-01-01T00:00:00.000000000Z')`,
			autoReqID(n), f.change, kind, strings.Repeat("a", 40), by)
	}
	forge(1, "user:auto", "fix")
	forge(2, "user:auto", "ask")
	forge(3, "user:auto", "review")
	forge(4, "user:Auto", "reply")
	forge(5, "user:autox", "reply")
	if rs := f.requests(t); len(rs) != 0 {
		t.Errorf("forged rows are read: %+v", rs)
	}
	for n := range 5 {
		if _, err := f.review.Take(ctx, pubMCP, autoReqID(n+1)); err == nil {
			t.Errorf("forged %d was taken", n+1)
		}
	}
	if n := f.count(t, `SELECT count(*) FROM agent_requests WHERE state = 'queued'`); n != 5 {
		t.Errorf("%d left queued", n)
	}
	if err := (testStore{f.st}).Update(ctx, func(tx Tx) error {
		for n := range 5 {
			ok, err := tx.AddRequestThreads(autoReqID(n+1), []review.ThreadID{autoThread(1)}, f.clock.Now())
			if ok || err != nil {
				t.Errorf("forged %d added to: %v %v", n+1, ok, err)
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

// user:auto does none of the other writes, through the use cases too.
func TestAutoRequestAttackAutoWritesNothingElse(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newAutoFix(t)
	f.syncAuto(t)
	id := f.requests(t)[0].ID
	before := f.agentSees(t)
	line := string(f.line(t).ID)
	for name, do := range map[string]func() error{
		"say": func() error {
			_, err := f.review.Say(ctx, actor.UserAuto, SayInput{Change: f.change, Body: "x"})
			return err
		},
		"request": func() error {
			_, err := f.review.Request(ctx, actor.UserAuto, RequestInput{Change: f.change, Kind: "fix", Threads: []string{line}})
			return err
		},
		"cancel": func() error { _, err := f.review.Cancel(ctx, actor.UserAuto, id); return err },
		"take":   func() error { _, err := f.review.Take(ctx, actor.UserAuto, id); return err },
		"finish": func() error {
			_, err := f.review.Finish(ctx, actor.UserAuto, FinishInput{Request: id, Result: "done"})
			return err
		},
		"sync": func() error {
			_, err := f.tui().SyncPR(ctx, actor.UserAuto, f.change, SyncOptions{})
			return err
		},
	} {
		if err := do(); err == nil {
			t.Errorf("%s by user:auto succeeded", name)
		}
	}
	if after := f.agentSees(t); after != before {
		t.Errorf("changed:\n%s\n%s", before, after)
	}
}

// A conversation full of what cannot go: nothing is asked nor shown, the sync stands
// without a warning.
func TestAutoRequestAttackMessagesFull(t *testing.T) {
	t.Parallel()
	f := newAutoFix(t)
	f.sqlExec(t, `WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM n WHERE i < ?)
INSERT INTO agent_messages (id, change_id, author, kind, body, created_at)
SELECT printf('msg_%026d', i), ?, 'user:tui', 'say', 'x', '2020-01-01T00:00:00.000000000Z' FROM n`,
		review.MaxMessagesPerChange, f.change)
	res := f.syncAuto(t)
	if res.NewThreads != 1 || len(res.Warnings) != 0 {
		t.Fatalf("sync = %+v", res)
	}
	if n := f.count(t, `SELECT count(*) FROM agent_requests`); n != 0 {
		t.Errorf("%d requests", n)
	}
	if n := f.count(t, `SELECT count(*) FROM comments WHERE agent_visible = 1`); n != 0 {
		t.Errorf("%d comments shown", n)
	}
}

// The store's oldest ended requests gone at its bound, a thread they held is not asked
// about again without a new comment.
func TestAutoRequestAttackForgottenRequest(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newAutoFix(t)
	f.syncAuto(t)
	if _, err := f.review.Cancel(ctx, pubUser, f.requests(t)[0].ID); err != nil {
		t.Fatal(err)
	}
	f.sqlExec(t, `DELETE FROM agent_requests`)
	f.syncAuto(t)
	var rs []readmodel.Request = f.requests(t)
	if len(rs) != 0 {
		t.Errorf("asked again: %+v", rs)
	}
}
