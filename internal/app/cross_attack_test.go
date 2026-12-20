package app

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// Attacks on the cross-repo view's use case (cross-repo-view design.md 5.4, 6.3, 7 章).

// An asking of GitHub's others at once many times reads once.
func TestAttackCrossOthersConcurrentReadsOnce(t *testing.T) {
	t.Parallel()
	c, _, _, _, _ := crossFixture(1)
	var calls atomic.Int32
	c.others = funcOthers(func() (review.OthersRead, review.GitHubRate, error) {
		calls.Add(1)
		time.Sleep(50 * time.Millisecond)
		return review.OthersRead{}, review.GitHubRate{}, nil
	})
	var wg sync.WaitGroup
	for range 12 {
		wg.Add(1)
		go func() { defer wg.Done(); c.Others(context.Background()) }()
	}
	wg.Wait()
	if n := calls.Load(); n != 1 {
		t.Errorf("GitHub was read %d times", n)
	}
}

type funcOthers func() (review.OthersRead, review.GitHubRate, error)

func (f funcOthers) Read(context.Context, []string, bool) (review.OthersRead, review.GitHubRate, error) {
	return f()
}

// GitHub's rate said in hostile numbers does not make the view wait for long.
func TestAttackCrossHostileRate(t *testing.T) {
	t.Parallel()
	for name, rate := range map[string]review.GitHubRate{
		"reset in year 3000": {Known: true, Limit: 5000, Remaining: 0, ResetAt: time.Date(3000, 1, 1, 0, 0, 0, 0, time.UTC)},
		"reset max time":     {Known: true, Limit: 5000, Remaining: 0, ResetAt: time.Unix(1<<62, 0)},
		"reset in the past":  {Known: true, Limit: 5000, Remaining: 0, ResetAt: time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)},
		"zero limit":         {Known: true, Limit: 0, Remaining: 0},
		"negative":           {Known: true, Limit: 5000, Remaining: -5, ResetAt: time.Date(3000, 1, 1, 0, 0, 0, 0, time.UTC)},
		"huge remaining":     {Known: true, Limit: 5000, Remaining: 1 << 62},
		"unknown":            {Known: false, Limit: 5000, Remaining: 0, ResetAt: time.Date(3000, 1, 1, 0, 0, 0, 0, time.UTC)},
	} {
		t.Run(name, func(t *testing.T) {
			c, clock, _, others, _ := crossFixture(1)
			others.rate = rate
			if _, err := c.Others(context.Background()); err != nil {
				t.Fatal(err)
			}
			clock.add(2 * time.Minute)
			_, err := c.Others(context.Background())
			var w *WaitError
			if errors.As(err, &w) && w.RetryAfter > time.Hour {
				t.Errorf("waits %v", w.RetryAfter)
			}
			// Always free again within an hour.
			clock.add(time.Hour + time.Minute)
			if _, err := c.Others(context.Background()); err != nil {
				t.Errorf("an hour later: %v", err)
			}
		})
	}
}

// The pause after a 429 is a minute at least, 15 minutes at most, whatever GitHub's own
// time says, and doubles only while the limits come one on another.
func TestAttackCrossPauseBounds(t *testing.T) {
	t.Parallel()
	c, clock, _, others, _ := crossFixture(1)
	var want = []time.Duration{time.Minute, 2 * time.Minute, 4 * time.Minute, 8 * time.Minute, 15 * time.Minute, 15 * time.Minute}
	for i, d := range want {
		others.err = &review.RateLimitedError{Until: clock.Now().Add(-time.Hour)} // a time in the past
		_, err := c.Others(context.Background())
		var w *WaitError
		if !errors.As(err, &w) || w.RetryAfter != d {
			t.Fatalf("limit %d: %v, want %v", i, err, d)
		}
		clock.add(d + time.Second)
	}
	// GitHub's own time far ahead is cut to 15 minutes.
	others.err = &review.RateLimitedError{Until: clock.Now().Add(100 * time.Hour)}
	_, err := c.Others(context.Background())
	var w *WaitError
	if !errors.As(err, &w) || w.RetryAfter > 15*time.Minute {
		t.Errorf("far ahead: %v", err)
	}
	// A quiet hour: it starts at a minute again.
	clock.add(3 * time.Hour)
	others.err = &review.RateLimitedError{}
	_, err = c.Others(context.Background())
	if !errors.As(err, &w) || w.RetryAfter != time.Minute {
		t.Errorf("after a quiet time: %v", err)
	}
}

// What the others' reading gives is shown under the registered names, and what it says
// of repositories that are not registered is left out; the texts are safe and short.
func TestAttackCrossOthersResult(t *testing.T) {
	t.Parallel()
	c, _, _, _, _ := crossFixture(2)
	long := strings.Repeat("x", 5000)
	c.others = funcOthers(func() (review.OthersRead, review.GitHubRate, error) {
		return review.OthersRead{
			PRs: []review.OtherPR{
				{Repo: "ACME/R00", Number: 1, Title: "a", Author: "bob", Ask: review.AskDirect},
				{Repo: "acme/secret", Number: 2, Title: "b", Author: "bob"},
			},
			RepoErrs:  map[string]string{"acme/r01": "\x1b[2J" + long, "acme/secret": "leak"},
			RepoMore:  map[string]int{"acme/r00": 7, "acme/other": 3},
			DirectErr: "\x1b]52;c;x\x07" + long,
			TeamErr:   long,
		}, review.GitHubRate{}, nil
	})
	got, err := c.Others(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(got.PRs) != 1 || got.PRs[0].Repo != "r00" {
		t.Errorf("prs = %+v", got.PRs)
	}
	for _, n := range got.Notes {
		if n.Repo != "r00" && n.Repo != "r01" {
			t.Errorf("note of %q", n.Repo)
		}
		if strings.ContainsAny(n.Text.String(), "\x1b\x07\n") || len([]rune(n.Text)) > 300 {
			t.Errorf("note = %q", n.Text)
		}
	}
	for _, s := range []string{got.DirectNote, got.TeamNote} {
		if strings.ContainsAny(s, "\x1b\x07\n") || len([]rune(s)) > 400 {
			t.Errorf("note = %q", s)
		}
	}
}

// No more than CrossPeekers stores are read at once, and a repository being read is not
// read twice at once.
func TestAttackCrossPeekConcurrency(t *testing.T) {
	t.Parallel()
	c, _, _, _, _ := crossFixture(40)
	var now, peak atomic.Int32
	per := map[string]*atomic.Int32{}
	var mu sync.Mutex
	c.peeker = funcPeeker(func(name string) (readmodel.CrossRepo, error) {
		n := now.Add(1)
		for {
			p := peak.Load()
			if n <= p || peak.CompareAndSwap(p, n) {
				break
			}
		}
		mu.Lock()
		if per[name] == nil {
			per[name] = &atomic.Int32{}
		}
		p := per[name]
		mu.Unlock()
		if p.Add(1) > 1 {
			t.Errorf("%s read twice at once", name)
		}
		time.Sleep(5 * time.Millisecond)
		p.Add(-1)
		now.Add(-1)
		return readmodel.CrossRepo{Name: name, Status: readmodel.CrossOK}, nil
	})
	var wg sync.WaitGroup
	for range 3 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			rows, _, err := c.Rows(context.Background())
			if err != nil || len(rows) != 40 {
				t.Errorf("rows = %d, %v", len(rows), err)
			}
		}()
	}
	wg.Wait()
	// Three Rows at once may each have 4 in flight; one alone never more than 4.
	if peak.Load() > 3*CrossPeekers {
		t.Errorf("peak = %d", peak.Load())
	}
	peak.Store(0)
	if _, _, err := c.Rows(context.Background()); err != nil {
		t.Fatal(err)
	}
	if peak.Load() > CrossPeekers {
		t.Errorf("one Rows peaked at %d", peak.Load())
	}
}

type funcPeeker func(name string) (readmodel.CrossRepo, error)

func (f funcPeeker) Peek(_ context.Context, name string) (readmodel.CrossRepo, error) { return f(name) }

// A repository whose reading fails the first time (no earlier reading) shows what the
// reading said, not an empty row; one that fails after working shows the last, stale.
func TestAttackCrossPeekFailures(t *testing.T) {
	t.Parallel()
	c, _, peek, _, _ := crossFixture(1)
	peek.fail["r00"] = errors.New("busy")
	r := c.Peek(context.Background(), "r00")
	if r.Status != readmodel.CrossUnreadable || r.Stale {
		t.Errorf("r = %+v", r)
	}
	delete(peek.fail, "r00")
	if r := c.Peek(context.Background(), "r00"); r.Status != readmodel.CrossOK || r.Stale {
		t.Errorf("r = %+v", r)
	}
	// Taken out of the registration: its last reading is forgotten.
	if err := c.Unregister(context.Background(), actor.UserTUI, "r00"); err != nil {
		t.Fatal(err)
	}
	peek.fail["r00"] = errors.New("busy")
	if r := c.Peek(context.Background(), "r00"); r.Stale {
		t.Errorf("a forgotten reading came back: %+v", r)
	}
}

// Syncs asked at once: one runs, the rest are refused; the opening of the stores is not
// doubled.
func TestAttackCrossSyncConcurrently(t *testing.T) {
	t.Parallel()
	c, _, _, _, _ := crossFixture(3)
	release := make(chan struct{})
	var opens atomic.Int32
	c.syncers = funcSyncers(func(ctx context.Context, name, _ string) (*Sync, func(), error) {
		opens.Add(1)
		<-release
		return nil, nil, errors.New("データなし")
	})
	var wg sync.WaitGroup
	var running, other atomic.Int32
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := c.SyncOwn(context.Background(), actor.UserTUI, true)
			switch {
			case errors.Is(err, ErrCrossSyncRunning):
				running.Add(1)
			default:
				other.Add(1)
			}
		}()
	}
	deadline := time.Now().Add(5 * time.Second)
	// The total is set after the targets are read, and the store is opened after
	// that; wait for the open too, or a loaded machine reads the progress too early.
	for (running.Load() < 7 || opens.Load() == 0) && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if d, total := c.SyncProgress(); total == 0 || d > total {
		t.Errorf("progress = %d/%d", d, total)
	}
	close(release)
	wg.Wait()
	if running.Load() != 7 || other.Load() != 1 {
		t.Errorf("refused %d, ran %d", running.Load(), other.Load())
	}
	if d, total := c.SyncProgress(); d != 0 || total != 0 {
		t.Errorf("progress after = %d/%d", d, total)
	}
}

type funcSyncers func(ctx context.Context, name, github string) (*Sync, func(), error)

func (f funcSyncers) Open(ctx context.Context, name, github string) (*Sync, func(), error) {
	return f(ctx, name, github)
}

// A store that cannot be opened with a hostile message: the note is short and safe, one
// per repository, and the other repositories are still tried.
func TestAttackCrossSyncNotes(t *testing.T) {
	t.Parallel()
	c, _, _, _, _ := crossFixture(3)
	var opened []string
	c.syncers = funcSyncers(func(_ context.Context, name, _ string) (*Sync, func(), error) {
		opened = append(opened, name)
		return nil, nil, errors.New("\x1b[2J\x07" + strings.Repeat("あ", 3000) + "\nsecond line")
	})
	res, err := c.SyncOwn(context.Background(), actor.UserTUI, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(opened) != 3 {
		t.Errorf("opened %v", opened)
	}
	if len(res.Notes) != 3 {
		t.Fatalf("notes = %+v", res.Notes)
	}
	for _, n := range res.Notes {
		if strings.ContainsAny(n.Text.String(), "\x1b\x07\n") || len([]rune(n.Text)) > 260 {
			t.Errorf("note = %q", n.Text)
		}
	}
}

// A registered repository without a GitHub name is not synced and not opened.
func TestAttackCrossSyncNoGitHubName(t *testing.T) {
	t.Parallel()
	c, _, _, _, _ := crossFixture(1)
	c.reg.(*fakeFolders).reg.Repos[0].GitHub = ""
	var opens atomic.Int32
	c.syncers = funcSyncers(func(context.Context, string, string) (*Sync, func(), error) {
		opens.Add(1)
		return nil, nil, errors.New("x")
	})
	if _, err := c.SyncOwn(context.Background(), actor.UserTUI, true); err != nil {
		t.Fatal(err)
	}
	if opens.Load() != 0 {
		t.Errorf("opened %d stores of a repository without a GitHub name", opens.Load())
	}
}

// Sync targets: what a sandbox wrote in rows decides nothing it should not.
func TestAttackCrossTargets(t *testing.T) {
	t.Parallel()
	c, clock, peek, _, _ := crossFixture(1)
	now := clock.Now()
	peek.repos["r00"] = readmodel.CrossRepo{Name: "r00", Status: readmodel.CrossOK, Rows: []readmodel.CrossRow{
		{ChangeID: "future", State: "published", SyncedAt: now.Add(100 * time.Hour)},
		{ChangeID: "fresh", State: "published", SyncedAt: now.Add(-30 * time.Second)},
		{ChangeID: "old", State: "published", SyncedAt: now.Add(-time.Hour)},
		{ChangeID: "never", State: "published"},
		{ChangeID: "merged", State: "published", PRState: review.PRMerged},
		{ChangeID: "closed", State: "closed"},
		{ChangeID: "weird", State: "\x1b[2Jpublished"},
	}}
	ts, err := c.targets(context.Background(), false)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, x := range ts {
		got = append(got, x.change)
	}
	// Never synced and a time ahead come first (no earlier sync), then the oldest.
	want := map[string]bool{"future": true, "never": true, "old": true}
	if len(got) != 3 {
		t.Fatalf("targets = %v", got)
	}
	for _, g := range got {
		if !want[g] {
			t.Errorf("target %s", g)
		}
	}
	if got[2] != "old" {
		t.Errorf("order = %v", got)
	}
	// Forced: fresh (a minute ago) is still within 60 seconds? no, 1 minute is the bound.
	ts, _ = c.targets(context.Background(), true)
	for _, x := range ts {
		if x.change == "fresh" {
			t.Error("fresh synced within the forced gap")
		}
	}
}

// A repository that cannot be read is not a target and does not stop the others'.
func TestAttackCrossTargetsSkipUnreadable(t *testing.T) {
	t.Parallel()
	c, _, peek, _, _ := crossFixture(3)
	peek.fail["r01"] = errors.New("busy")
	ts, err := c.targets(context.Background(), true)
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range ts {
		if x.repo.Name == "r01" {
			t.Errorf("target of an unreadable repository: %+v", x)
		}
	}
	if len(ts) != 4 { // c1 and c2 of two repositories
		t.Errorf("targets = %d", len(ts))
	}
	peek.fail["r01"] = nil
	delete(peek.fail, "r01")
	peek.repos["r02"] = readmodel.CrossRepo{Name: "r02", Status: readmodel.CrossNoData}
	ts, _ = c.targets(context.Background(), true)
	for _, x := range ts {
		if x.repo.Name == "r02" {
			t.Error("a repository without data is a target")
		}
	}
}

// Rows of a registration that cannot be loaded is the error, not an empty list that
// looks like no repositories.
func TestAttackCrossRowsLoadError(t *testing.T) {
	t.Parallel()
	c, _, _, _, _ := crossFixture(1)
	c.reg = errFolders{}
	if _, _, err := c.Rows(context.Background()); err == nil {
		t.Error("no error")
	}
	if _, err := c.Others(context.Background()); err == nil {
		t.Error("others: no error")
	}
	if _, err := c.SyncOwn(context.Background(), actor.UserTUI, true); err == nil {
		t.Error("sync: no error")
	}
	if _, err := c.Candidates(context.Background()); err == nil {
		t.Error("candidates: no error")
	}
}

type errFolders struct{}

func (errFolders) Load(context.Context) (Registration, error) {
	return Registration{}, fmt.Errorf("boom")
}
func (errFolders) Scan(context.Context) (Candidates, error) { return Candidates{}, nil }
func (errFolders) Add(context.Context, []RegisteredRepo) error {
	return fmt.Errorf("boom")
}
func (errFolders) Remove(context.Context, string) error { return fmt.Errorf("boom") }
func (errFolders) SetWorktrees(context.Context, string) error {
	return fmt.Errorf("boom")
}
func (errFolders) Worktrees(context.Context, string, []string) (Worktrees, error) {
	return Worktrees{}, fmt.Errorf("boom")
}

// Candidates: those registered are marked whatever their case, and a registration that
// is refused does not mark any.
func TestAttackCrossCandidatesMarks(t *testing.T) {
	t.Parallel()
	c, _, _, _, _ := crossFixture(0)
	f := c.reg.(*fakeFolders)
	f.reg.Repos = []RegisteredRepo{{Name: "API"}}
	c.reg = scanFolders{f, Candidates{List: []Candidate{{Name: "api"}, {Name: "web"}}}}
	got, err := c.Candidates(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !got.List[0].Registered || got.List[1].Registered {
		t.Errorf("list = %+v", got.List)
	}
}

type scanFolders struct {
	*fakeFolders
	cs Candidates
}

func (s scanFolders) Scan(context.Context) (Candidates, error) { return s.cs, nil }
