package app

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// The cross-repo view's use case (openspec/changes/cross-repo-view design.md 5.4, 6.3, 7
// 章) on fake ports: when GitHub is asked, and in what order the changes are synced.

type moveClock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *moveClock) Now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.now }
func (c *moveClock) add(d time.Duration) {
	c.mu.Lock()
	c.now = c.now.Add(d)
	c.mu.Unlock()
}

type fakeFolders struct{ reg Registration }

func (f *fakeFolders) Load(context.Context) (Registration, error)  { return f.reg, nil }
func (f *fakeFolders) Scan(context.Context) (Candidates, error)    { return Candidates{}, nil }
func (f *fakeFolders) Add(context.Context, []RegisteredRepo) error { return nil }
func (f *fakeFolders) Remove(context.Context, string) error        { return nil }

type fakePeeker struct {
	mu    sync.Mutex
	repos map[string]readmodel.CrossRepo
	fail  map[string]error
}

func (p *fakePeeker) Peek(_ context.Context, name string) (readmodel.CrossRepo, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.fail[name]; err != nil {
		return readmodel.CrossRepo{Name: name, Status: readmodel.CrossUnreadable}, err
	}
	return p.repos[name], nil
}

type fakeOthers struct {
	calls int
	err   error
	rate  review.GitHubRate
}

func (o *fakeOthers) Read(context.Context, []string) (review.OthersRead, review.GitHubRate, error) {
	o.calls++
	return review.OthersRead{}, o.rate, o.err
}

// fakeSyncers record the order the changes' repositories are opened in, and refuse them.
type fakeSyncers struct {
	mu     sync.Mutex
	opened []string
}

func (s *fakeSyncers) Open(_ context.Context, name, _ string) (*Sync, func(), error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.opened = append(s.opened, name)
	return nil, nil, errors.New("データなし")
}

func crossFixture(n int) (*Cross, *moveClock, *fakePeeker, *fakeOthers, *fakeSyncers) {
	clock := &moveClock{now: time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)}
	folders := &fakeFolders{}
	peek := &fakePeeker{repos: map[string]readmodel.CrossRepo{}, fail: map[string]error{}}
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
	others, syncers := &fakeOthers{}, &fakeSyncers{}
	return NewCross(folders, peek, others, syncers, clock), clock, peek, others, syncers
}

func TestCrossOthersAtMostOnceAMinute(t *testing.T) {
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

// A 429 of the others' reading pauses the sync too, and the pause doubles.
func TestCrossRateLimitIsShared(t *testing.T) {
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

// The registration's own writes are the user's.
func TestCrossRegisterIsTheUsers(t *testing.T) {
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
