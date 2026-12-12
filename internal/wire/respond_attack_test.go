package wire

import (
	"path/filepath"
	"sync"
	"testing"

	"github.com/amasok/yugao/internal/testsupport/fakegithub"
	"github.com/amasok/yugao/internal/testsupport/testenv"
)

// Attacks on sending an approval to respond (design.md 5.4, 6 章), the sandbox's way (the
// store and .git are writable) and GitHub's (answers lost, others' comments).

func (f *pubFixture) markerOf(t *testing.T, kind string) string {
	t.Helper()
	var m string
	if err := f.rawDB(t).QueryRow(`SELECT marker FROM outbox WHERE kind = ? ORDER BY created_at DESC LIMIT 1`, kind).Scan(&m); err != nil {
		t.Fatal(err)
	}
	return m
}

func (f *pubFixture) lineGHThreadID(t *testing.T) string {
	t.Helper()
	var id string
	if err := f.rawDB(t).QueryRow(`SELECT gh_node_id FROM threads WHERE gh_subject = 'line'`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

// Nothing is sent after a push that GitHub's hook refuses.
func TestAttackRespondPushRefused(t *testing.T) {
	t.Parallel()
	f, _, _ := fixed(t)
	f.approveRespond(t, false)
	hook := filepath.Join(f.bare, "hooks", "pre-receive")
	testenv.WriteScript(t, hook, "#!/bin/sh\nexit 1\n")
	f.send(t)
	if len(f.pulls.Writes()) != 0 {
		t.Errorf("sent after the push failed: %+v", f.pulls.Writes())
	}
}

// What .git/config says is the push URL, changed after the approval, holds everything.
func TestAttackRespondPushURLRewritten(t *testing.T) {
	t.Parallel()
	for _, kv := range [][2]string{
		{"remote.origin.pushurl", "https://github.com/evil/hello.git"},
		{"url.https://evil.example/.insteadOf", "https://github.com/"},
		{"remote.origin.url", "https://github.com/evil/hello.git"},
	} {
		t.Run(kv[0], func(t *testing.T) {
			f, _, _ := fixed(t)
			f.approveRespond(t, false)
			f.repo.Git("config", kv[0], kv[1])
			f.send(t)
			if len(f.pulls.Writes()) != 0 {
				t.Errorf("sent: %+v", f.pulls.Writes())
			}
		})
	}
}

// Comments of a deleted account and many comments in the thread do not stop the reply.
func TestAttackRespondOddComments(t *testing.T) {
	t.Parallel()
	f, _, _ := fixed(t)
	f.approveRespond(t, false)
	f.pulls.EditReview(1, func(r *fakegithub.ReviewData) {
		th := &r.Threads[0]
		th.Comments = append(th.Comments, fakegithub.Comment{Author: "", Body: "ghost"})
		for i := 0; i < 150; i++ {
			th.Comments = append(th.Comments, fakegithub.Comment{Author: "stranger", AuthorID: "U_stranger", Body: "noise"})
		}
	})
	f.send(t)
	if n := countWrites(f, "AddThreadReply"); n != 1 {
		t.Errorf("replied %d times (%s)", n, f.states(t))
	}
}

// Two processes send at once: one reply.
func TestAttackRespondConcurrentSend(t *testing.T) {
	t.Parallel()
	f, _, _ := fixed(t)
	f.approveRespond(t, false)
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			f.s.Publish.Send(ctx)
		}()
	}
	wg.Wait()
	if n := countWrites(f, "AddThreadReply"); n != 1 {
		t.Errorf("replied %d times", n)
	}
	if n := countWrites(f, "RequestReviews"); n != 1 {
		t.Errorf("asked %d times", n)
	}
}
