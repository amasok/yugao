package ghsync

import (
	"context"
	"errors"
	"runtime"
	"sync"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/github"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// queriesOn counts what the account n's GitHub was asked besides the viewer.
func (g *ghAccounts) queriesOn(n int) int {
	k := 0
	for _, q := range g.servers[n].Queries() {
		if q.Operation != "Viewer" {
			k++
		}
	}
	return k
}

// Every read that matches an operation is refused, and reads nothing, as another account
// than the approval's (gh switched after the kept client was read): #237 の 4.
func TestAttackLooksNeverReadAsAnotherAccount(t *testing.T) {
	respond := &outbox.RespondPayload{Owner: "octo", Name: "hello", Number: 1, PRNodeID: "PR_1", ThreadNodeID: "T_1"}
	cases := map[string]func(s *Sender, vf func(outbox.Op) outbox.Verified) bool{
		"Look": func(s *Sender, v func(outbox.Op) outbox.Verified) bool {
			r := s.Look(ctx, v(outbox.Op{Kind: outbox.KindReply, ApprovalKind: outbox.ApprovalRespond, Viewer: me, Respond: respond}))
			return r.Failed != nil && r.Failed.Outcome == outbox.Moved
		},
		"LookReview": func(s *Sender, v func(outbox.Op) outbox.Verified) bool {
			r := s.LookReview(ctx, v(outbox.Op{Kind: outbox.KindReviewThread, ApprovalKind: outbox.ApprovalReview, Viewer: me,
				Review: &outbox.ReviewPayload{Owner: "octo", Name: "hello", Number: 1, PRNodeID: "PR_1"}}))
			return r.Failed != nil && r.Failed.Outcome == outbox.Moved
		},
		"ReviewBody": func(s *Sender, v func(outbox.Op) outbox.Verified) bool {
			r := s.ReviewBody(ctx, v(outbox.Op{Kind: outbox.KindReviewBody, ApprovalKind: outbox.ApprovalReview, Viewer: me,
				Review: &outbox.ReviewPayload{Owner: "octo", Name: "hello", Number: 1, PRNodeID: "PR_1", Mode: outbox.ModePending}}))
			return r.Outcome == outbox.Moved
		},
		"PullRequestText": func(s *Sender, v func(outbox.Op) outbox.Verified) bool {
			r := s.PullRequestText(ctx, v(outbox.Op{Kind: outbox.KindUpdatePR, ApprovalKind: outbox.ApprovalEdit, Viewer: me,
				Edit: &outbox.EditPayload{Owner: "octo", Name: "hello", Number: 1, PRNodeID: "PR_1", SetTitle: true}}))
			return r.Failed != nil && r.Failed.Outcome == outbox.Moved
		},
		"LookArtifact": func(s *Sender, v func(outbox.Op) outbox.Verified) bool {
			r := s.LookArtifact(ctx, v(outbox.Op{Kind: outbox.KindPutArtifact, ApprovalKind: outbox.ApprovalArtifact, Viewer: me,
				Artifact: &outbox.ArtifactPayload{Owner: "octo", Name: "hello", Number: 1, PRNodeID: "PR_1", ArtifactName: "report"}}))
			return r.Failed != nil && r.Failed.Outcome == outbox.Moved
		},
		"Find": func(s *Sender, v func(outbox.Op) outbox.Verified) bool {
			r := s.Find(ctx, v(outbox.Op{Kind: outbox.KindCreatePR, ApprovalKind: outbox.ApprovalPublish, Viewer: me,
				Create: &outbox.CreatePayload{Owner: "octo", Name: "hello", Head: "feat/x", Base: "main"}}), nil, time.Time{})
			return r.Failed != nil && r.Failed.Outcome == outbox.Moved
		},
	}
	for name, run := range cases {
		t.Run(name, func(t *testing.T) {
			g := newGHAccounts(t)
			s := New(nil, WithClient(g.source))
			s.acct.recheck = 0
			if _, err := s.Viewer(ctx); err != nil {
				t.Fatal(err)
			}
			g.switchTo(1)
			if !run(s, func(o outbox.Op) outbox.Verified { return vf(t, o) }) {
				t.Errorf("%s was not refused as Moved", name)
			}
			if n := g.queriesOn(1); n != 0 {
				t.Errorf("%s read %d times as the other account", name, n)
			}
			if n := g.queriesOn(0); n != 0 {
				t.Errorf("%s read %d times after the switch from the old client", name, n)
			}
		})
	}
}

// Failures to read gh's token (an error, no client) right before a write stop the write,
// even within recheckAfter of a good read; and the write goes again when gh is back.
func TestAttackWriteStopsWhenTheTokenCannotBeRead(t *testing.T) {
	for name, fail := range map[string]func(*ghAccounts) (*github.Client, error){
		"error":     func(*ghAccounts) (*github.Client, error) { return nil, errors.New("gh broke") },
		"no client": func(*ghAccounts) (*github.Client, error) { return nil, nil },
	} {
		t.Run(name, func(t *testing.T) {
			g := newGHAccounts(t)
			broken := false
			var mu sync.Mutex
			src := func(c context.Context) (*github.Client, error) {
				mu.Lock()
				b := broken
				mu.Unlock()
				if b {
					return fail(g)
				}
				return g.source(c)
			}
			s := New(nil, WithClient(src))
			if _, err := s.Viewer(ctx); err != nil {
				t.Fatal(err)
			}
			pr := g.pulls[0].Add(fakegithub.PR{Head: "feat/x", Base: "main"})
			mu.Lock()
			broken = true
			mu.Unlock()
			if r := s.RequestReviews(ctx, vf(t, requestOp(me, pr.ID))); r.Outcome == outbox.Sent {
				t.Fatalf("sent with the token unreadable: %+v", r)
			}
			if n := g.count(0, "RequestReviews"); n != 0 {
				t.Fatalf("written %d times", n)
			}
			mu.Lock()
			broken = false
			mu.Unlock()
			if r := s.RequestReviews(ctx, vf(t, requestOp(me, pr.ID))); r.Outcome != outbox.Sent {
				t.Errorf("after gh is back: %+v", r)
			}
		})
	}
}

// Switching away and back within the window: the write goes as the approval's account,
// to its GitHub, and asks no viewer again.
func TestAttackWriteAfterSwitchAndBack(t *testing.T) {
	g := newGHAccounts(t)
	s := New(nil, WithClient(g.source))
	if _, err := s.Viewer(ctx); err != nil {
		t.Fatal(err)
	}
	pr := g.pulls[0].Add(fakegithub.PR{Head: "feat/x", Base: "main"})
	g.switchTo(1)
	g.switchTo(0)
	if r := s.RequestReviews(ctx, vf(t, requestOp(me, pr.ID))); r.Outcome != outbox.Sent {
		t.Fatalf("report = %+v", r)
	}
	if g.count(0, "Viewer") != 1 {
		t.Errorf("viewer asked %d times", g.count(0, "Viewer"))
	}
	if g.queriesOn(1) != 0 {
		t.Errorf("the other account's GitHub was queried")
	}
}

// Many writes at once while gh flips between the accounts, and logs out: none is ever sent
// to the other account's GitHub, and the run is race-free.
func TestAttackConcurrentWritesWhileSwitching(t *testing.T) {
	g := newGHAccounts(t)
	s := New(nil, WithClient(g.source))
	if _, err := s.Viewer(ctx); err != nil {
		t.Fatal(err)
	}
	pr := g.pulls[0].Add(fakegithub.PR{Head: "feat/x", Base: "main"})
	g.pulls[1].Add(fakegithub.PR{Head: "feat/x", Base: "main"})
	stop := make(chan struct{})
	var flip sync.WaitGroup
	flip.Add(1)
	go func() {
		defer flip.Done()
		for i := 0; ; i++ {
			select {
			case <-stop:
				return
			default:
			}
			g.switchTo(i % 2)
			if i%7 == 0 {
				g.mu.Lock()
				g.loggedIn = !g.loggedIn
				g.mu.Unlock()
			}
			runtime.Gosched()
		}
	}()
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 10; j++ {
				s.RequestReviews(ctx, vf(t, requestOp(me, pr.ID)))
				s.PullRequestState(ctx, vf(t, outbox.Op{Kind: outbox.KindMerge, ApprovalKind: outbox.ApprovalMerge, Viewer: me,
					Merge: &outbox.MergePayload{PRNodeID: pr.ID}}))
			}
		}()
	}
	wg.Wait()
	close(stop)
	flip.Wait()
	if n := g.count(1, "RequestReviews") + g.count(1, "PullRequestState"); n != 0 {
		t.Errorf("%d requests reached the other account's GitHub", n)
	}
}
