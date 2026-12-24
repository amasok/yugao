package app

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// The cross-repo view's use case (openspec/changes/archive/2026-12-05-cross-repo-view design.md 5.4, 6.3, 7
// 章) on fake ports: when GitHub is asked, and in what order the changes are synced.

type fakeFolders struct{ reg Registration }

func (f *fakeFolders) Load(context.Context) (Registration, error)  { return f.reg, nil }
func (f *fakeFolders) Scan(context.Context) (Candidates, error)    { return Candidates{}, nil }
func (f *fakeFolders) Add(context.Context, []RegisteredRepo) error { return nil }
func (f *fakeFolders) Remove(context.Context, string) error        { return nil }
func (f *fakeFolders) SetWorktrees(context.Context, string) error  { return nil }
func (f *fakeFolders) Worktrees(context.Context, string, []string) (Worktrees, error) {
	return Worktrees{}, nil
}

type fakePeeker struct {
	mu    sync.Mutex
	repos map[string]readmodel.CrossRepo
	fail  map[string]error
	block map[string]chan struct{} // the reading waits until it is closed (a FIFO's store)
	calls map[string]int
}

func (p *fakePeeker) Peek(_ context.Context, name string) (readmodel.CrossRepo, error) {
	p.mu.Lock()
	p.calls[name]++
	wait := p.block[name]
	p.mu.Unlock()
	if wait != nil {
		<-wait
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.fail[name]; err != nil {
		return readmodel.CrossRepo{Name: name, Status: readmodel.CrossUnreadable}, err
	}
	return p.repos[name], nil
}

type fakeOthers struct {
	calls      int
	withOrg    []bool
	orgRefused bool
	teamsKnown bool
	err        error
	rate       review.GitHubRate
}

func (o *fakeOthers) Read(_ context.Context, _ []string, withOrg bool) (review.OthersRead, review.GitHubRate, error) {
	o.calls++
	o.withOrg = append(o.withOrg, withOrg)
	return review.OthersRead{OrgRefused: withOrg && o.orgRefused, TeamsKnown: o.teamsKnown}, o.rate, o.err
}

// fakeSyncers record the order the changes' repositories are opened in, and refuse them.
type fakeSyncers struct {
	mu     sync.Mutex
	opened []string
	block  map[string]chan struct{}
}

func (s *fakeSyncers) Open(_ context.Context, name, _ string) (*Sync, func(), error) {
	s.mu.Lock()
	s.opened = append(s.opened, name)
	wait := s.block[name]
	s.mu.Unlock()
	if wait != nil {
		<-wait
	}
	return nil, nil, errors.New("データなし")
}

func (s *fakeSyncers) took() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.opened...)
}

func crossFixture(n int) (*Cross, *fakeClock, *fakePeeker, *fakeOthers, *fakeSyncers) {
	clock := &fakeClock{now: time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)}
	folders := &fakeFolders{}
	peek := &fakePeeker{repos: map[string]readmodel.CrossRepo{}, fail: map[string]error{}, block: map[string]chan struct{}{},
		calls: map[string]int{}}
	for i := range n {
		name := fmt.Sprintf("r%02d", i)
		folders.reg.Repos = append(folders.reg.Repos, RegisteredRepo{Name: name, GitHub: "acme/" + name})
		peek.repos[name] = readmodel.CrossRepo{Name: name, Status: readmodel.CrossOK, Rows: []readmodel.CrossRow{
			{Repo: name, ChangeID: "c1", State: "published", PRState: review.PROpen},
			{Repo: name, ChangeID: "c2", State: "published"},                    // not read yet
			{Repo: name, ChangeID: "c3", State: "published", PRState: "MERGED"}, // not synced
			{Repo: name, ChangeID: "c4", State: "open"},                         // not published
		}}
	}
	others, syncers := &fakeOthers{}, &fakeSyncers{block: map[string]chan struct{}{}}
	return NewCross(folders, peek, others, syncers, clock), clock, peek, others, syncers
}

func TestCrossOthersAtMostOnceAMinute(t *testing.T) {
	t.Parallel()
	c, clock, _, others, _ := crossFixture(1)
	if _, err := c.Others(context.Background()); err != nil || others.calls != 1 {
		t.Fatalf("first = %v, %d calls", err, others.calls)
	}
	clock.add(59 * time.Second)
	var w *WaitError
	if _, err := c.Others(context.Background()); !errors.As(err, &w) || others.calls != 1 {
		t.Fatalf("within a minute = %v, %d calls", err, others.calls)
	}
	clock.add(2 * time.Second)
	if _, err := c.Others(context.Background()); err != nil || others.calls != 2 {
		t.Fatalf("after a minute = %v, %d calls", err, others.calls)
	}
}

// A repository registered since the last reading is read at once (#42): the minute's gap
// holds only for the same repositories.
func TestCrossOthersReadAgainAfterRegistering(t *testing.T) {
	t.Parallel()
	c, clock, _, others, _ := crossFixture(0)
	if _, err := c.Others(context.Background()); err != nil {
		t.Fatal(err)
	}
	folders := c.reg.(*fakeFolders)
	folders.reg.Repos = append(folders.reg.Repos, RegisteredRepo{Name: "api", GitHub: "acme/api"})
	clock.add(5 * time.Second)
	if _, err := c.Others(context.Background()); err != nil || others.calls != 1 {
		t.Fatalf("after registering = %v, %d calls", err, others.calls)
	}
	clock.add(5 * time.Second)
	var w *WaitError
	if _, err := c.Others(context.Background()); !errors.As(err, &w) || others.calls != 1 {
		t.Fatalf("same repositories again = %v, %d calls", err, others.calls)
	}
	// The same repository written in another case is the same.
	folders.reg.Repos[0].GitHub = "ACME/api"
	if _, err := c.Others(context.Background()); !errors.As(err, &w) || others.calls != 1 {
		t.Fatalf("other case = %v, %d calls", err, others.calls)
	}
}

// A 429 of the others' reading pauses the sync too, and the pause doubles.
func TestCrossRateLimitIsShared(t *testing.T) {
	t.Parallel()
	c, clock, _, others, syncers := crossFixture(2)
	others.err = &review.RateLimitedError{}
	var w *WaitError
	if _, err := c.Others(context.Background()); !errors.As(err, &w) || w.RetryAfter != time.Minute {
		t.Fatalf("others = %v", err)
	}
	if _, err := c.SyncOwn(context.Background(), actor.UserTUI, true); !errors.As(err, &w) || len(syncers.opened) != 0 {
		t.Fatalf("sync = %v, opened %v", err, syncers.opened)
	}
	clock.add(61 * time.Second)
	if _, err := c.Others(context.Background()); !errors.As(err, &w) || w.RetryAfter != 2*time.Minute {
		t.Fatalf("again = %v", err)
	}
}

// Less than a fifth of GitHub's points left: nothing is asked until they are reset (at
// most an hour).
func TestCrossLowRateWaits(t *testing.T) {
	t.Parallel()
	c, clock, _, others, syncers := crossFixture(1)
	others.rate = review.GitHubRate{Known: true, Limit: 5000, Remaining: 999, ResetAt: clock.Now().Add(3 * time.Hour)}
	if _, err := c.Others(context.Background()); err != nil {
		t.Fatal(err)
	}
	clock.add(2 * time.Minute)
	var w *WaitError
	if _, err := c.Others(context.Background()); !errors.As(err, &w) || w.RetryAfter > time.Hour {
		t.Fatalf("others = %v", err)
	}
	if _, err := c.SyncOwn(context.Background(), actor.UserTUI, true); !errors.As(err, &w) || len(syncers.opened) != 0 {
		t.Fatalf("sync = %v", err)
	}
	clock.add(time.Hour)
	if _, err := c.SyncOwn(context.Background(), actor.UserTUI, true); err != nil {
		t.Fatalf("after an hour = %v", err)
	}
}

// 31 repositories: 30 are taken this round, in turn; the one left is taken in the next
// round, before those just tried.
func TestCrossSyncTakesThirtyInTurn(t *testing.T) {
	t.Parallel()
	c, clock, _, _, syncers := crossFixture(31)
	res, err := c.SyncOwn(context.Background(), actor.UserTUI, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(syncers.opened) != 30 || syncers.opened[0] != "r00" || syncers.opened[29] != "r29" || res.Tried != 0 {
		t.Fatalf("opened %d: %v (tried %d)", len(syncers.opened), syncers.opened, res.Tried)
	}
	if notes := c.SyncNotes(); len(notes) != 30 {
		t.Errorf("notes = %+v", notes)
	}
	clock.add(5 * time.Minute)
	syncers.opened = nil
	if _, err := c.SyncOwn(context.Background(), actor.UserTUI, false); err != nil {
		t.Fatal(err)
	}
	if len(syncers.opened) == 0 || syncers.opened[0] != "r00" {
		t.Errorf("second round = %v", syncers.opened)
	}
}

// Only the user syncs, and two syncs do not run at once.
func TestCrossSyncIsTheUsers(t *testing.T) {
	t.Parallel()
	c, _, _, _, _ := crossFixture(1)
	if _, err := c.SyncOwn(context.Background(), actor.AgentCLI, true); err == nil {
		t.Error("an agent synced")
	}
	c.mu.Lock()
	c.syncing = true
	c.mu.Unlock()
	if _, err := c.SyncOwn(context.Background(), actor.UserTUI, true); !errors.Is(err, ErrCrossSyncRunning) {
		t.Errorf("err = %v", err)
	}
}

// A repository that is busy is shown as last read, marked stale.
func TestCrossPeekKeepsTheLastReading(t *testing.T) {
	t.Parallel()
	c, _, peek, _, _ := crossFixture(1)
	first := c.Peek(context.Background(), "r00")
	if first.Status != readmodel.CrossOK || first.Stale {
		t.Fatalf("first = %+v", first)
	}
	peek.fail["r00"] = errors.New("busy")
	again := c.Peek(context.Background(), "r00")
	if again.Status != readmodel.CrossOK || !again.Stale || len(again.Rows) != 4 {
		t.Errorf("again = %+v", again)
	}
}

// A reading asked for while another of the repository runs (the view's own and the sync's,
// both begun when the view opens or on g) waits for it and reads: it does not come back as
// "reading", which the view would show until the store changed (#127).
func TestCrossPeekWaitsForTheRunningReading(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		c, _, peek, _, _ := crossFixture(1)
		release := make(chan struct{})
		peek.block["r00"] = release
		got := make(chan readmodel.CrossRepo, 3)
		for range 3 {
			go func() { got <- c.Peek(context.Background(), "r00") }()
		}
		synctest.Wait()
		select {
		case r := <-got:
			t.Errorf("came back while the reading ran: %+v", r)
			got <- r
		default:
		}
		if n := peek.calls["r00"]; n != 1 {
			t.Errorf("%d readings at once", n)
		}
		close(release)
		for range 3 {
			if r := <-got; r.Status != readmodel.CrossOK || r.Stale {
				t.Errorf("r = %+v", r)
			}
		}
	})
}

// The wait for a running reading is bounded as a reading is, and one that ran out of it is
// not waited for again.
func TestCrossPeekWaitIsBounded(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		c, _, peek, _, _ := crossFixture(1)
		release := make(chan struct{})
		defer close(release)
		peek.block["r00"] = release
		go c.Peek(context.Background(), "r00")
		synctest.Wait()
		// Canceled while it waits: back at once.
		ctx, cancel := context.WithCancel(context.Background())
		canceled := make(chan readmodel.CrossRepo, 1)
		begun := time.Now()
		go func() { canceled <- c.Peek(ctx, "r00") }()
		synctest.Wait()
		cancel()
		if r := <-canceled; time.Since(begun) != 0 || r.Status != readmodel.CrossUnreadable {
			t.Errorf("canceled: %v, %+v", time.Since(begun), r)
		}
		for i, want := range []time.Duration{crossPeekWait, 0} {
			start := time.Now()
			r := c.Peek(context.Background(), "r00")
			if d := time.Since(start); d != want || r.Status != readmodel.CrossUnreadable {
				t.Errorf("%d: %v, %+v", i, d, r)
			}
		}
	})
}

// The registration's own writes are the user's.
func TestCrossRegisterIsTheUsers(t *testing.T) {
	t.Parallel()
	c, _, _, _, _ := crossFixture(0)
	if err := c.Register(context.Background(), actor.AgentMCP("x"), []RegisteredRepo{{Name: "api"}}); err == nil {
		t.Error("an agent registered")
	}
	if err := c.Unregister(context.Background(), actor.AgentCLI, "api"); err == nil {
		t.Error("an agent unregistered")
	}
	if err := c.Register(context.Background(), actor.UserTUI, []RegisteredRepo{{Name: "api"}}); err != nil {
		t.Error(err)
	}
}

// A store that does not come back (a FIFO put in its place) is not waited for: the other
// repositories are shown, and it is not read again until its reading comes back.
func TestCrossRowsDoNotWaitForAHungStore(t *testing.T) {
	c, _, peek, _, _ := crossFixture(2)
	c.peekMax = 50 * time.Millisecond
	release := make(chan struct{})
	peek.block["r00"] = release
	for range 3 {
		done := make(chan []readmodel.CrossRepo, 1)
		go func() { rows, _, _ := c.Rows(context.Background()); done <- rows }()
		select {
		case rows := <-done:
			if rows[0].Status != readmodel.CrossUnreadable || rows[1].Status != readmodel.CrossOK {
				t.Fatalf("rows = %+v", rows)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("Rows waited for the hung store")
		}
	}
	peek.mu.Lock()
	calls := peek.calls["r00"]
	peek.mu.Unlock()
	if calls != 1 {
		t.Errorf("the hung store was read %d times", calls)
	}
	close(release)
	deadline := time.Now().Add(5 * time.Second)
	for {
		if r := c.Peek(context.Background(), "r00"); r.Status == readmodel.CrossOK && !r.Stale {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("not read again after it came back")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// A sync whose store does not come back is left: the round goes on to the other
// repositories, and the next rounds leave that repository until it comes back.
func TestCrossSyncDoesNotWaitForAHungStore(t *testing.T) {
	c, clock, _, _, syncers := crossFixture(2)
	c.syncMax = 50 * time.Millisecond
	release := make(chan struct{})
	syncers.block["r00"] = release
	done := make(chan error, 1)
	go func() { _, err := c.SyncOwn(context.Background(), actor.UserTUI, true); done <- err }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("SyncOwn waited for the hung store")
	}
	if got := syncers.took(); len(got) != 2 || got[1] != "r01" {
		t.Errorf("opened = %v", got)
	}
	// r01's sync, which does not hang, can still outlast the 50 ms on a loaded machine and
	// be left as hung until it comes back (#127): the next round begins after it has.
	waitNotHung(t, c, "r01")
	clock.add(5 * time.Minute)
	if _, err := c.SyncOwn(context.Background(), actor.UserTUI, true); err != nil {
		t.Fatal(err)
	}
	if got := syncers.took(); len(got) != 3 || got[2] != "r01" {
		t.Errorf("the hung repository was opened again: %v", got)
	}
	close(release)
	waitNotHung(t, c, "r00", "r01")
	clock.add(5 * time.Minute)
	if _, err := c.SyncOwn(context.Background(), actor.UserTUI, true); err != nil {
		t.Fatal(err)
	}
	if got := syncers.took(); len(got) != 5 || got[3] != "r00" {
		t.Errorf("after it came back = %v", got)
	}
}

// waitNotHung waits until no sync of names is left running (Cross.hung).
func waitNotHung(t *testing.T, c *Cross, names ...string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		c.mu.Lock()
		hung := slices.ContainsFunc(names, func(n string) bool { return c.hung[n] })
		c.mu.Unlock()
		if !hung {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("still hung after it came back: %v", names)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestCrossOrgRefusedMemoryAndManualRetry(t *testing.T) {
	t.Parallel()
	c, clock, _, others, _ := crossFixture(1)
	others.orgRefused = true

	// 1st auto read asks withOrg=true, records refusal in memory.
	got, err := c.Others(context.Background())
	if err != nil || got.TeamsKnown {
		t.Fatalf("first: %+v, %v", got, err)
	}
	// 2nd auto read (after gap) skips org.
	clock.add(61 * time.Second)
	if _, err := c.Others(context.Background()); err != nil {
		t.Fatal(err)
	}
	// Manual read (g) tries org again.
	clock.add(61 * time.Second)
	if _, err := c.OthersTryOrg(context.Background()); err != nil {
		t.Fatal(err)
	}
	// Once granted and read succeeds, next auto read uses org again.
	others.orgRefused = false
	others.teamsKnown = true
	clock.add(61 * time.Second)
	got, err = c.OthersTryOrg(context.Background())
	if err != nil || !got.TeamsKnown {
		t.Fatalf("manual granted: %+v, %v", got, err)
	}
	clock.add(61 * time.Second)
	got, err = c.Others(context.Background())
	if err != nil || !got.TeamsKnown {
		t.Fatalf("auto after grant: %+v, %v", got, err)
	}
	want := []bool{true, false, true, true, true}
	if len(others.withOrg) != len(want) {
		t.Fatalf("withOrg = %v, want %v", others.withOrg, want)
	}
	for i := range want {
		if others.withOrg[i] != want[i] {
			t.Errorf("withOrg[%d] = %v, want %v (all: %v)", i, others.withOrg[i], want[i], others.withOrg)
		}
	}
}
