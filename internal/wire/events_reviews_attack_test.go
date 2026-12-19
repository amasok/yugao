package wire

import (
	"context"
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/amasok/yugao/internal/approvalkey"
	"github.com/amasok/yugao/internal/github"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// Attacks on `events --follow --reviews` through wire (#197 stage 3, tasks.md 3.6): the
// real GatedOthers (gap's file, query budget, agent-sync.json) against the fake GitHub,
// its lines through app.ReviewsWatch. The watch sleeps with the time package, so each test
// runs it in a synctest bubble (the clock jumps while it sleeps). The tests' names have
// "Status" so that the one folders.toml is not shared by two of them at once.

type watchFx struct {
	x      *reviewsFx
	mu     sync.Mutex
	lines  []readmodel.EventLine
	warned []termsafe.Text
	done   chan struct{}
	cancel context.CancelFunc
}

// noKeepAlive is the fake GitHub's client that keeps no idle connection: a goroutine of
// the bubble blocked on one would hold the bubble's clock.
func (x *reviewsFx) noKeepAlive() Option {
	hc := &http.Client{Transport: &http.Transport{DisableKeepAlives: true}}
	return WithGitHubClient(func(context.Context) (*github.Client, error) {
		return github.New("gho_test", github.WithEndpoint(x.f.fake.URL+"/graphql"), github.WithHTTPClient(hc))
	})
}

func (w *watchFx) take() []readmodel.EventLine {
	w.mu.Lock()
	defer w.mu.Unlock()
	out := w.lines
	w.lines = nil
	return out
}

func kindsOf(ls []readmodel.EventLine) string {
	var ks []string
	for _, l := range ls {
		ks = append(ks, l.Kind)
	}
	return strings.Join(ks, ",")
}

// startWatch opens the watch (requested 5 minutes) of x's folder and runs it.
func (x *reviewsFx) startWatch(t *testing.T, state string) *watchFx {
	t.Helper()
	watch, err := OpenEventsReviews(ctx, x.folder, 5*time.Minute, append([]Option{WithEnv(tenv(t))}, x.opts(state, x.noKeepAlive())...)...)
	if err != nil {
		t.Fatal(err)
	}
	w := &watchFx{x: x, done: make(chan struct{})}
	cctx, cancel := context.WithCancel(context.Background())
	w.cancel = cancel
	go func() {
		defer close(w.done)
		_ = watch.Run(cctx, func(l readmodel.EventLine) error {
			w.mu.Lock()
			w.lines = append(w.lines, l)
			w.mu.Unlock()
			return nil
		}, func(s termsafe.Text) {
			w.mu.Lock()
			w.warned = append(w.warned, s)
			w.mu.Unlock()
		})
	}()
	return w
}

func (w *watchFx) stop() {
	w.cancel()
	synctest.Wait()
	<-w.done
}

// settle lets time pass and waits for the watch to sleep again.
func settle(d time.Duration) {
	time.Sleep(d)
	synctest.Wait()
}

// bodyAsked is whether a query after the first n asked for a body (of a pull request or a
// comment).
func bodyAsked(x *reviewsFx, n int) bool {
	for _, q := range x.f.fake.Queries()[n:] {
		if strings.Contains(q.Query, "body") {
			return true
		}
	}
	return false
}

// One repository and one owner: one interval line (720 and 300 seconds), nothing on the
// first reading; then the requests, the opened and the own PR's activity, and the same
// reading again prints nothing. The queries of a reading are those of status --reviews,
// and no body is asked.
func TestAttackStatusEventsReviewsThroughWire(t *testing.T) {
	t.Parallel()
	x := newReviewsFx(t)
	x.others.InTeams("octo/frontend")
	x.others.Edit("octo", "hello", func(r *fakegithub.OtherRepo) {
		r.PRs = append(r.PRs, fakegithub.OtherPR{Number: 9, Title: "mine", Author: "me", Head: "feat/x", Base: "main", Reviews: 1, Comments: 1, UpdatedAt: time.Now()})
	})
	// What status --reviews asks, in a state of its own.
	n0 := x.asked()
	x.read(t, x.folder, x.state(t))
	perReading := x.asked() - n0
	if perReading < 3 {
		t.Fatalf("a reading asked %d queries", perReading)
	}

	synctest.Test(t, func(t *testing.T) {
		w := x.startWatch(t, x.state(t))
		defer w.stop()
		n1 := x.asked()
		synctest.Wait()
		first := w.take()
		if got := kindsOf(first); got != "interval" || first[0].IntervalSec != 720 || first[0].RequestedSec != 300 {
			t.Fatalf("first reading's lines = %+v", first)
		}
		if got := x.asked() - n1; got != perReading {
			t.Errorf("first reading asked %d queries, status --reviews %d", got, perReading)
		}

		x.others.Edit("octo", "hello", func(r *fakegithub.OtherRepo) {
			now := time.Now()
			r.PRs = append(r.PRs,
				fakegithub.OtherPR{Number: 10, Title: "asked me", Author: "carol", Users: []string{"me"}, UpdatedAt: now},
				fakegithub.OtherPR{Number: 11, Title: "asked team", Author: "dave", Teams: []string{"octo/frontend"}, UpdatedAt: now},
				fakegithub.OtherPR{Number: 12, Title: "just opened", Author: "erin", UpdatedAt: now})
			for i := range r.PRs {
				if r.PRs[i].Number == 9 {
					r.PRs[i].Reviews, r.PRs[i].Comments = 3, 4
				}
			}
		})
		n2 := x.asked()
		settle(13 * time.Minute)
		// (The viewer is known from the first reading, so it is not asked again.)
		if got := x.asked() - n2; got > perReading || got < perReading-1 {
			t.Errorf("second reading asked %d queries, status --reviews %d", got, perReading)
		}
		lines := w.take()
		by := map[string]readmodel.EventLine{}
		for _, l := range lines {
			by[l.Kind+":"+string(rune('0'+l.Number%10))] = l
		}
		// (my_pr_activity of the own PR #9 is TestAttackStatusEventsReviewsMyPRCountsThroughWire.)
		var others []readmodel.EventLine
		for _, l := range lines {
			if l.Kind != "my_pr_activity" {
				others = append(others, l)
			}
		}
		if len(others) != 3 {
			t.Fatalf("lines = %+v", lines)
		}
		if l := by["review_requested:0"]; l.To != "me" || l.Repo != "octo/hello" || l.Number != 10 || l.Author != "carol" {
			t.Errorf("to me = %+v", l)
		}
		if l := by["review_requested:1"]; l.To != "team" || l.Team != "octo/frontend" || l.Number != 11 {
			t.Errorf("to team = %+v", l)
		}
		if l := by["pr_opened:2"]; l.Number != 12 || l.Title != "just opened" {
			t.Errorf("opened = %+v", l)
		}

		// The same again, then fewer reviews: nothing.
		settle(13 * time.Minute)
		x.others.Edit("octo", "hello", func(r *fakegithub.OtherRepo) {
			for i := range r.PRs {
				if r.PRs[i].Number == 9 {
					r.PRs[i].Reviews, r.PRs[i].Comments = 0, 0
				}
			}
		})
		settle(13 * time.Minute)
		if got := w.take(); len(got) != 0 {
			t.Fatalf("again = %+v", got)
		}
		if bodyAsked(x, n0) {
			t.Error("a body was asked of GitHub")
		}
		w.mu.Lock()
		warned := w.warned
		w.mu.Unlock()
		if len(warned) != 0 {
			t.Errorf("warned %v", warned)
		}
	})
}

// A pull request with a hostile title and names reaches the line bounded and safe.
func TestAttackStatusEventsReviewsHostileTextsThroughWire(t *testing.T) {
	t.Parallel()
	x := newReviewsFx(t)
	synctest.Test(t, func(t *testing.T) {
		w := x.startWatch(t, x.state(t))
		defer w.stop()
		synctest.Wait()
		w.take()
		evil := "a\r\nb\x1b[31m\x1b]0;x\x07‮\U000E0041" + strings.Repeat("あ", 300)
		x.others.Edit("octo", "hello", func(r *fakegithub.OtherRepo) {
			r.PRs = append(r.PRs, fakegithub.OtherPR{Number: 20, Title: evil, Author: strings.Repeat("n", 150), UpdatedAt: time.Now()},
				fakegithub.OtherPR{Number: 21, Title: evil, Author: evil, Users: []string{"me"}, UpdatedAt: time.Now()})
		})
		settle(13 * time.Minute)
		lines := w.take()
		if len(lines) != 2 {
			t.Fatalf("lines = %+v", lines)
		}
		for _, l := range lines {
			b, err := json.Marshal(l)
			if err != nil {
				t.Fatal(err)
			}
			if len(l.Title) > 200 || len(l.Author) > 100 || hostile(string(b[:0])+string(l.Title)+string(l.Author)) {
				t.Errorf("line = %q (%d, %d bytes)", b, len(l.Title), len(l.Author))
			}
		}
	})
}

// GitHub's reading limit (the agents' 30 an hour already taken): one wait line however
// long it lasts, GitHub is not asked meanwhile, and after it the watch goes on.
func TestAttackStatusEventsReviewsWaitThroughWire(t *testing.T) {
	t.Parallel()
	x := newReviewsFx(t)
	state := x.state(t)
	synctest.Test(t, func(t *testing.T) {
		syncs := approvalkey.NewAgentSyncs(filepath.Join(state, approvalkey.AgentSyncFile), approvalkey.NoRepo())
		if err := syncs.TakeN(approvalkey.AgentSyncsPerHour); err != nil {
			t.Fatal(err)
		}
		n0 := x.asked()
		w := x.startWatch(t, state)
		defer w.stop()
		synctest.Wait()
		lines := w.take()
		if got := kindsOf(lines); got != "interval,wait" || lines[1].RetryAfterSec < 1 || lines[1].RetryAfterSec > 3600 {
			t.Fatalf("lines = %+v", lines)
		}
		for i := 0; i < 3; i++ {
			settle(10 * time.Minute)
			if got := w.take(); len(got) != 0 && kindsOf(got) != "" {
				for _, l := range got {
					if l.Kind == "wait" {
						t.Fatalf("a wait again: %+v", got)
					}
				}
			}
		}
		if x.asked() != n0 {
			t.Errorf("GitHub was asked %d times while waiting", x.asked()-n0)
		}
		// After the hour the reading is the base: no lines, and GitHub is asked.
		settle(2 * time.Hour)
		for _, l := range w.take() {
			if l.Kind != "interval" && l.Kind != "wait" {
				t.Errorf("line after the wait: %+v", l)
			}
		}
		if x.asked() == n0 {
			t.Error("GitHub was never asked after the wait")
		}
	})
}
