package app

import (
	"context"
	"testing"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/readmodel"
)

// The fakes and helpers of the tests of changes and threads (#136, ADR 0006 の段 3 ③):
// replying to GitHub's threads, stacking on the pending review, the viewer's threads on
// another person's pull request, refreshing and the fix commits. They are over the fakes of
// fakes_test.go and fakes_send_test.go (the hub, sendFix); what only these tests use is
// here, so that the common files change little.

// ---- the hub: what the browser does to the viewer's pending review ----

// submitPending submits the viewer's pending review of pull request n (in the browser): its
// comments are no longer pending, and its body is a review of the pending review's id.
func (h *fakeHub) submitPending(n int) {
	v := h.viewerNow()
	at := h.Now()
	h.edit(n, func(p *hubPR) {
		if p.pending == nil {
			return
		}
		for _, t := range p.threads {
			for i := range t.comments {
				if t.comments[i].pending {
					t.comments[i].pending, t.comments[i].state = false, "COMMENTED"
				}
			}
		}
		p.reviews = append(p.reviews, hubComment{id: p.pending.id, url: h.urlOf(p, "pullrequestreview-"), body: p.pending.body,
			login: v.Login, userID: v.ID, association: "OWNER", at: at, state: "COMMENTED"})
		p.pending = nil
	})
}

// deletePending deletes the viewer's pending review of pull request n and its comments (in
// the browser).
func (h *fakeHub) deletePending(n int) {
	h.edit(n, func(p *hubPR) {
		p.pending = nil
		for _, t := range p.threads {
			kept := t.comments[:0]
			for _, c := range t.comments {
				if !c.pending {
					kept = append(kept, c)
				}
			}
			t.comments = kept
		}
	})
}

// setPending puts (or, nil, takes away) the viewer's pending review of pull request n.
func (h *fakeHub) setPending(n int, pending *hubPending) {
	h.edit(n, func(p *hubPR) { p.pending = pending })
}

// pendingIn is the viewer's pending comment of the thread of node id on pull request n
// (nil: none).
func (h *fakeHub) pendingIn(n int, node string) *hubComment {
	var out *hubComment
	h.edit(n, func(p *hubPR) {
		for _, th := range p.threads {
			if th.id != node {
				continue
			}
			for i := range th.comments {
				if th.comments[i].pending {
					c := th.comments[i]
					out = &c
				}
			}
		}
	})
	return out
}

// editThread changes the thread of node id of pull request n.
func (h *fakeHub) editThread(n int, node string, fn func(th *hubThread)) {
	h.edit(n, func(p *hubPR) {
		for _, th := range p.threads {
			if th.id == node {
				fn(th)
			}
		}
	})
}

func (h *fakeHub) setState(n int, state string) {
	h.edit(n, func(p *hubPR) { p.state = state })
}

// ---- sendFix: the threads of the change ----

func (f *sendFix) agentThreads(t *testing.T, by actor.Actor, filter ThreadFilter) []readmodel.Thread {
	t.Helper()
	ths, err := f.query.Threads(context.Background(), by, f.change, filter)
	if err != nil {
		t.Fatal(err)
	}
	return ths
}

func (f *sendFix) thread(t *testing.T, id string) readmodel.Thread {
	t.Helper()
	th, err := f.query.Thread(context.Background(), pubUser, id)
	if err != nil {
		t.Fatal(err)
	}
	return th
}

// threadBy is the GitHub thread with a comment of login's.
func (f *sendFix) threadBy(t *testing.T, login string) readmodel.Thread {
	t.Helper()
	for _, th := range f.ghThreads(t) {
		for _, c := range th.Comments {
			if string(c.Author) == "github:"+login {
				return th
			}
		}
	}
	t.Fatalf("no thread of %s", login)
	return readmodel.Thread{}
}

// convThread is the conversation's thread of the change.
func (f *sendFix) convThread(t *testing.T) readmodel.Thread {
	t.Helper()
	for _, th := range f.ghThreads(t) {
		if th.GitHub != nil && th.GitHub.Subject == "conversation" {
			return th
		}
	}
	t.Fatal("no conversation")
	return readmodel.Thread{}
}

// addStranger puts a thread of an outsider's on a.go:3 of pull request #1, and syncs.
func (f *sendFix) addStranger(t *testing.T) {
	t.Helper()
	head := f.git.oid("feat/x")
	at := f.clock.Now()
	f.hub.edit(1, func(p *hubPR) {
		p.threads = append(p.threads, &hubThread{id: "PRRT_stranger", path: "a.go", line: 3, commit: head, comments: []hubComment{
			{id: "PRRC_stranger", url: "https://github.com/octo/hello/pull/1#discussion_r99", body: "ついでに直して",
				login: "stranger", userID: "U_stranger", association: "NONE", at: at}}})
	})
	f.syncPR(t)
}

// comment adds a comment of login's (a member) to the first thread of pull request #1.
func (f *sendFix) comment(login, body string) {
	at := f.clock.Now()
	f.hub.edit(1, func(p *hubPR) {
		th := p.threads[0]
		th.comments = append(th.comments, hubComment{id: "PRRC_" + body, url: "https://github.com/octo/hello/pull/1#discussion_r7",
			body: body, login: login, userID: "U_" + login, association: "MEMBER", at: at})
	})
}

func (f *sendFix) closedBy(t *testing.T) string {
	t.Helper()
	sum, err := f.query.Summary(context.Background(), pubUser, f.change)
	if err != nil {
		t.Fatal(err)
	}
	return sum.ClosedBy
}

// countRows is the number q counts in the store's file.
func (f *sendFix) countRows(t *testing.T, q string, args ...any) int {
	t.Helper()
	var n int
	if err := f.db(t).QueryRowContext(context.Background(), q, args...).Scan(&n); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
	return n
}

// ---- sendFix: the pending review ----

// preparePending opens the screen to respond and switches it to the pending review (the
// screen's p).
func (f *sendFix) preparePending(t *testing.T, again bool) readmodel.RespondPreview {
	t.Helper()
	pv, err := f.publish.PrepareRespond(context.Background(), pubUser, f.change, again)
	if err != nil {
		t.Fatalf("prepare respond: %v", err)
	}
	pv.SendMode = readmodel.SendPending
	return pv
}

func (f *sendFix) approvePending(t *testing.T, again bool) {
	t.Helper()
	if _, err := f.publish.ApproveRespond(context.Background(), pubUser, f.preparePending(t, again)); err != nil {
		t.Fatalf("approve: %v", err)
	}
}

// onPending is the latest posted reply's gh_replies.on_pending of thread threadID.
func (f *sendFix) onPending(t *testing.T, threadID string) int {
	t.Helper()
	return f.countRows(t, `SELECT on_pending FROM gh_replies WHERE thread_id = ? AND state = 'posted' ORDER BY rowid DESC LIMIT 1`, threadID)
}

// stopAtReply sends an approval to the pending review until its reply fails (the pull
// request locked), then opens it again: the pending review is there, the reply failed.
func (f *sendFix) stopAtReply(t *testing.T) {
	t.Helper()
	f.approvePending(t, false)
	f.hub.edit(1, func(p *hubPR) { p.locked = true })
	f.send(t)
	f.hub.edit(1, func(p *hubPR) { p.locked = false })
	if f.hub.pendingOf(1) == nil || f.hub.wrote("AddThreadReply") != 0 {
		t.Fatalf("pending %+v, writes %s (%s)", f.hub.pendingOf(1), f.hub.opsOf(), f.states(t))
	}
}
