package app

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// The status's reviews (openspec/changes/archive/2026-12-08-status-reviews design.md 2・3・4 章) on fake
// ports: when GitHub is asked, what the gap's file keeps, and the states.

// memGate is the gap's file in memory, shared by "processes" (GatedOthers made anew).
type memGate struct {
	mu     sync.Mutex
	rec    OthersRecord
	err    error
	writes int
}

func (g *memGate) Update(_ context.Context, fn func(r *OthersRecord) bool) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.err != nil {
		return g.err
	}
	rec := g.rec
	rec.Reads = map[string]time.Time{}
	for k, v := range g.rec.Reads {
		rec.Reads[k] = v
	}
	rec.OrgRefused = map[string]time.Time{}
	for k, v := range g.rec.OrgRefused {
		rec.OrgRefused[k] = v
	}
	if fn(&rec) {
		g.rec = rec
		g.writes++
	}
	return nil
}

// prOthers gives prs, counting the readings and the repositories asked.
type prOthers struct {
	mu         sync.Mutex
	calls      int
	repos      [][]string
	withOrg    []bool
	prs        []review.OtherPR
	teamsKnown bool
	orgRefused bool
	rate       review.GitHubRate
	err        error
	after      func() // run after the reading (another process meanwhile)
}

func (o *prOthers) Read(_ context.Context, repos []string, withOrg bool) (review.OthersRead, review.GitHubRate, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.calls++
	if o.after != nil {
		o.after()
	}
	o.repos = append(o.repos, repos)
	o.withOrg = append(o.withOrg, withOrg)
	return review.OthersRead{PRs: o.prs, TeamsKnown: o.teamsKnown, OrgRefused: o.orgRefused}, o.rate, o.err
}

func reviewsFixture(repos ...RegisteredRepo) (*fakeFolders, *prOthers, *memGate, *fakeClock) {
	return &fakeFolders{reg: Registration{Repos: repos}}, &prOthers{}, &memGate{},
		&fakeClock{now: time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)}
}

func TestGatedOthersGapAcrossProcesses(t *testing.T) {
	t.Parallel()
	folders, others, gate, clock := reviewsFixture(RegisteredRepo{Name: "api", GitHub: "acme/api"})
	others.prs = []review.OtherPR{{Repo: "acme/api", Number: 52, Title: "Add", Author: "alice", Ask: review.AskDirect}}
	read := func() (readmodel.Others, error) {
		return NewGatedOthers(folders, others, gate, clock).Read(context.Background())
	}
	o, err := read()
	if err != nil || len(o.PRs) != 1 || o.PRs[0].Repo != "api" {
		t.Fatalf("first: %+v %v", o, err)
	}
	clock.add(30 * time.Second)
	_, err = read()
	var w *WaitError
	if !errors.As(err, &w) || w.RetryAfter != 30*time.Second {
		t.Fatalf("second within the minute: %v", err)
	}
	if others.calls != 1 {
		t.Fatalf("GitHub asked %d times, want 1", others.calls)
	}
	// Another scope (another registration) is read at once.
	folders.reg.Repos = append(folders.reg.Repos, RegisteredRepo{Name: "web", GitHub: "acme/web"})
	if _, err := read(); err != nil || others.calls != 2 {
		t.Fatalf("another scope: %v, calls %d", err, others.calls)
	}
	folders.reg.Repos = folders.reg.Repos[:1]
	clock.add(31 * time.Second)
	if _, err := read(); err != nil || others.calls != 3 {
		t.Fatalf("after 61 s: %v, calls %d", err, others.calls)
	}
	// The file keeps hashes, not names.
	for k := range gate.rec.Reads {
		if strings.Contains(k, "acme") || len(k) != 64 {
			t.Errorf("a scope's key %q", k)
		}
	}
}

func TestGatedOthersNoRepoAsksNothing(t *testing.T) {
	t.Parallel()
	folders, others, gate, clock := reviewsFixture(RegisteredRepo{Name: "api"})
	_, err := NewGatedOthers(folders, others, gate, clock).Read(context.Background())
	if !errors.Is(err, ErrNoReviewRepo) || others.calls != 0 || gate.writes != 0 {
		t.Fatalf("err %v, calls %d, writes %d", err, others.calls, gate.writes)
	}
	folders.reg = Registration{Refused: "使えません"}
	_, err = NewGatedOthers(folders, others, gate, clock).Read(context.Background())
	if r := reviewsNotRead(err); r.State != readmodel.ReviewsUnavailable || others.calls != 0 {
		t.Fatalf("refused: %+v", r)
	}
}

func TestGatedOthersGateErrorIsUnavailable(t *testing.T) {
	t.Parallel()
	folders, others, gate, clock := reviewsFixture(RegisteredRepo{Name: "api", GitHub: "acme/api"})
	gate.err = errors.New("ほかのプロセスが使っています")
	_, err := NewGatedOthers(folders, others, gate, clock).Read(context.Background())
	r := reviewsNotRead(err)
	if r.State != readmodel.ReviewsUnavailable || !strings.Contains(r.Reason, "ほかのプロセス") || others.calls != 0 {
		t.Fatalf("%+v, calls %d", r, others.calls)
	}
}

func TestGatedOthersRateLimit(t *testing.T) {
	t.Parallel()
	folders, others, gate, clock := reviewsFixture(RegisteredRepo{Name: "api", GitHub: "acme/api"})
	read := func() error {
		_, err := NewGatedOthers(folders, others, gate, clock).Read(context.Background())
		return err
	}
	others.err = &review.RateLimitedError{}
	var w *WaitError
	if err := read(); !errors.As(err, &w) {
		t.Fatalf("limited: %v", err)
	}
	if !gate.rec.Until.Equal(clock.Now().Add(minBackoff)) || gate.rec.Backoff != minBackoff {
		t.Fatalf("pause %v %v", gate.rec.Until, gate.rec.Backoff)
	}
	// Another process waits it out without asking.
	clock.add(30 * time.Second)
	if err := read(); !errors.As(err, &w) || others.calls != 1 {
		t.Fatalf("during the pause: %v, calls %d", err, others.calls)
	}
	// A limit again soon after doubles the pause (another scope: the gap does not hold).
	clock.add(40 * time.Second)
	folders.reg.Repos = append(folders.reg.Repos, RegisteredRepo{Name: "web", GitHub: "acme/web"})
	if err := read(); !errors.As(err, &w) || others.calls != 2 {
		t.Fatalf("again: %v, calls %d", err, others.calls)
	}
	if gate.rec.Backoff != 2*minBackoff {
		t.Fatalf("backoff %v, want 2m", gate.rec.Backoff)
	}
}

func TestGatedOthersBoundsAPauseAhead(t *testing.T) {
	t.Parallel()
	folders, others, gate, clock := reviewsFixture(RegisteredRepo{Name: "api", GitHub: "acme/api"})
	gate.rec.Until = clock.Now().Add(10 * time.Hour)
	gate.rec.Rate = review.GitHubRate{Limit: 5000, Remaining: 10, ResetAt: clock.Now().Add(10 * time.Hour), Known: true}
	_, err := NewGatedOthers(folders, others, gate, clock).Read(context.Background())
	var w *WaitError
	if !errors.As(err, &w) || w.RetryAfter != maxBackoff {
		t.Fatalf("until ahead: %v", err)
	}
	clock.add(maxBackoff)
	_, err = NewGatedOthers(folders, others, gate, clock).Read(context.Background())
	// The reset was cut to an hour after it was first seen.
	if !errors.As(err, &w) || w.RetryAfter != 45*time.Minute || !strings.Contains(w.Why.In(i18n.Ja), "残り") {
		t.Fatalf("low points: %v", err)
	}
	clock.add(45 * time.Minute)
	if _, err := NewGatedOthers(folders, others, gate, clock).Read(context.Background()); err != nil || others.calls != 1 {
		t.Fatalf("after the bounds: %v, calls %d", err, others.calls)
	}
}

func TestGatedOthersNoTokenUsesNoGap(t *testing.T) {
	t.Parallel()
	folders, others, gate, clock := reviewsFixture(RegisteredRepo{Name: "api", GitHub: "acme/api"})
	others.err = outbox.ErrNotLoggedIn
	for range 2 {
		_, err := NewGatedOthers(folders, others, gate, clock).Read(context.Background())
		if r := reviewsNotRead(err); r.State != readmodel.ReviewsUnavailable || !strings.Contains(r.Reason, "gh auth login") {
			t.Fatalf("%+v", r)
		}
		clock.add(5 * time.Second)
	}
	if len(gate.rec.Reads) != 0 {
		t.Fatalf("the gap was used: %v", gate.rec.Reads)
	}
	others.err = nil
	if _, err := NewGatedOthers(folders, others, gate, clock).Read(context.Background()); err != nil {
		t.Fatalf("after logging in: %v", err)
	}
}

func TestGatedOthersKeepsALongerPause(t *testing.T) {
	t.Parallel()
	folders, others, gate, clock := reviewsFixture(RegisteredRepo{Name: "api", GitHub: "acme/api"})
	others.err = &review.RateLimitedError{}
	longer := clock.Now().Add(10 * time.Minute)
	// Another process wrote a longer pause while this one read.
	others.after = func() { gate.rec.Until = longer }
	_, _ = NewGatedOthers(folders, others, gate, clock).Read(context.Background())
	if !gate.rec.Until.Equal(longer) {
		t.Fatalf("until %v, want the longer %v", gate.rec.Until, longer)
	}
}

func TestAgentOthersCountFileIsUnavailable(t *testing.T) {
	t.Parallel()
	s, others, _, _, _ := agentFixture("acme/api", 30)
	s.agents = brokenAgents{}
	_, err := s.AgentOthers(context.Background(), "api")
	if r := reviewsNotRead(err); r.State != readmodel.ReviewsUnavailable || others.calls != 0 {
		t.Fatalf("%+v", r)
	}
}

type brokenAgents struct{}

func (brokenAgents) Take() error { return errors.New("agent-sync.json を読めません") }

func TestGatedOthersClockBackDoesNotWait(t *testing.T) {
	t.Parallel()
	folders, others, gate, clock := reviewsFixture(RegisteredRepo{Name: "api", GitHub: "acme/api"})
	if _, err := NewGatedOthers(folders, others, gate, clock).Read(context.Background()); err != nil {
		t.Fatal(err)
	}
	clock.add(-time.Hour)
	if _, err := NewGatedOthers(folders, others, gate, clock).Read(context.Background()); err != nil || others.calls != 2 {
		t.Fatalf("a clock set back: %v, calls %d", err, others.calls)
	}
}

// fakeRegistry is the owner/name the user registered.
type fakeRegistry string

func (f fakeRegistry) RegisteredRepo(context.Context) (string, error) { return string(f), nil }

// countAgents counts the agents' readings, refusing past n.
type countAgents struct{ n, taken int }

func (c *countAgents) Take() error {
	if c.taken >= c.n {
		return &AgentLimitError{Message: "取り込みの上限です。60 分後に", RetryAfter: time.Hour}
	}
	c.taken++
	return nil
}

func agentFixture(reg string, limit int) (*Sync, *prOthers, *memGate, *fakeClock, *countAgents) {
	_, others, gate, clock := reviewsFixture()
	agents := &countAgents{n: limit}
	s := &Sync{deps: deps{clock: clock}, last: map[review.ChangeID]time.Time{}, agents: agents}
	if reg != "" {
		s.WithRegisteredRepo(fakeRegistry(reg))
	}
	s.WithAgentOthers(others, gate)
	return s, others, gate, clock, agents
}

func TestAgentOthersCountsOnlyReadings(t *testing.T) {
	t.Parallel()
	s, others, gate, clock, agents := agentFixture("acme/api", 1)
	if _, err := s.AgentOthers(context.Background(), "api"); err != nil || agents.taken != 1 || others.calls != 1 {
		t.Fatalf("first: %v, taken %d, calls %d", err, agents.taken, others.calls)
	}
	// Within the gap: a wait, not counted.
	clock.add(10 * time.Second)
	_, err := s.AgentOthers(context.Background(), "api")
	var w *WaitError
	if !errors.As(err, &w) || agents.taken != 1 {
		t.Fatalf("within the gap: %v, taken %d", err, agents.taken)
	}
	// Past the agents' limit: a wait, and the gap's time is not written.
	clock.add(time.Minute)
	before := gate.rec
	_, err = s.AgentOthers(context.Background(), "api")
	var lim *AgentLimitError
	if !errors.As(err, &lim) || others.calls != 1 {
		t.Fatalf("over the limit: %v, calls %d", err, others.calls)
	}
	for k, v := range before.Reads {
		if !gate.rec.Reads[k].Equal(v) {
			t.Fatalf("the gap's time changed on a refusal")
		}
	}
	if r := reviewsNotRead(err); r.State != readmodel.ReviewsWait || r.RetryAfterSec != 3600 {
		t.Fatalf("%+v", r)
	}
}

// racingGate is memGate where another process reads every scope already read, just
// before the update numbered at (1 is the first).
type racingGate struct {
	*memGate
	clock *fakeClock
	at, n int
}

func (g *racingGate) Update(ctx context.Context, fn func(r *OthersRecord) bool) error {
	g.n++
	if g.n == g.at {
		g.mu.Lock()
		for k := range g.rec.Reads {
			g.rec.Reads[k] = g.clock.Now()
		}
		g.mu.Unlock()
	}
	return g.memGate.Update(ctx, fn)
}

// Two agents at once, of which the gap lets one through: the one turned away is not
// counted (issue #83).
func TestAgentOthersRaceLostIsNotCounted(t *testing.T) {
	t.Parallel()
	s, others, gate, clock, agents := agentFixture("acme/api", 30)
	if _, err := s.AgentOthers(context.Background(), "api"); err != nil || agents.taken != 1 {
		t.Fatalf("first: %v, taken %d", err, agents.taken)
	}
	clock.add(2 * time.Minute)
	// Another process reads between this one's first look at the gap and its reading.
	s.agentGate = &racingGate{memGate: gate, clock: clock, at: 2}
	_, err := s.AgentOthers(context.Background(), "api")
	var w *WaitError
	if !errors.As(err, &w) {
		t.Fatalf("want a wait: %v", err)
	}
	if agents.taken != 1 || others.calls != 1 {
		t.Fatalf("taken %d, calls %d: a reading turned away was counted", agents.taken, others.calls)
	}
}

// readyOthers is prOthers that says whether there is a token without reading.
type readyOthers struct {
	*prOthers
	ready error
}

func (o readyOthers) Ready(context.Context) error { return o.ready }

// No token: GitHub is not asked, and the agents' readings are not counted (issue #83).
func TestAgentOthersNoTokenIsNotCounted(t *testing.T) {
	t.Parallel()
	s, others, gate, _, agents := agentFixture("acme/api", 30)
	others.err = outbox.ErrNotLoggedIn
	s.WithAgentOthers(readyOthers{prOthers: others, ready: outbox.ErrNotLoggedIn}, gate)
	_, err := s.AgentOthers(context.Background(), "api")
	if r := reviewsNotRead(err); r.State != readmodel.ReviewsUnavailable || !strings.Contains(r.Reason, "gh auth login") {
		t.Fatalf("%+v", r)
	}
	if agents.taken != 0 || others.calls != 0 || len(gate.rec.Reads) != 0 {
		t.Fatalf("taken %d, calls %d, reads %v", agents.taken, others.calls, gate.rec.Reads)
	}
}

func TestAgentOthersUnregisteredAsksNothing(t *testing.T) {
	t.Parallel()
	s, others, gate, _, agents := agentFixture("", 30)
	_, err := s.AgentOthers(context.Background(), "api")
	if !errors.Is(err, ErrNoReviewRepo) || others.calls != 0 || agents.taken != 0 || gate.writes != 0 {
		t.Fatalf("err %v", err)
	}
}

func TestAgentOthersReadsTheRegisteredOnly(t *testing.T) {
	t.Parallel()
	s, others, _, _, _ := agentFixture("acme/api", 30)
	if _, err := s.AgentOthers(context.Background(), "api"); err != nil {
		t.Fatal(err)
	}
	if len(others.repos) != 1 || len(others.repos[0]) != 1 || others.repos[0][0] != "acme/api" {
		t.Fatalf("asked %v", others.repos)
	}
}

func TestReviewsNotReadStates(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		err   error
		state string
		has   string
	}{
		{&WaitError{RetryAfter: 1500 * time.Millisecond, Why: tJustRead}, readmodel.ReviewsWait, "読んだばかり"},
		{ErrNoReviewRepo, readmodel.ReviewsUnavailable, "owner/name"},
		{outbox.ErrNotLoggedIn, readmodel.ReviewsUnavailable, "gh auth login"},
		{outbox.ErrNoGH, readmodel.ReviewsUnavailable, "gh auth login"},
		{&unavailableError{why: "x"}, readmodel.ReviewsUnavailable, "x"},
		{context.DeadlineExceeded, readmodel.ReviewsFailed, "時間切れ"},
		{errors.New("GitHub につながりません\x1b[31m"), readmodel.ReviewsFailed, "つながりません"},
	} {
		r := reviewsNotRead(c.err)
		if r.State != c.state || !strings.Contains(r.Reason, c.has) || strings.ContainsRune(r.Reason, 0x1b) {
			t.Errorf("%v: %+v", c.err, r)
		}
		if (r.State == readmodel.ReviewsWait) != (r.RetryAfterSec > 0) || len(r.PRs) != 0 || !r.External {
			t.Errorf("%v: %+v", c.err, r)
		}
	}
	if r := reviewsNotRead(&WaitError{RetryAfter: 1500 * time.Millisecond}); r.RetryAfterSec != 2 {
		t.Errorf("retry_after_sec %d", r.RetryAfterSec)
	}
}

// stubReviews gives o or err, after wait.
type stubReviews struct {
	o     readmodel.Others
	err   error
	calls int
	wait  chan struct{}
}

func (s *stubReviews) Read(ctx context.Context) (readmodel.Others, error) {
	s.calls++
	if s.wait != nil {
		select {
		case <-s.wait:
		case <-ctx.Done():
			return readmodel.Others{}, ctx.Err()
		}
	}
	return s.o, s.err
}

func TestStatusReadWithReviews(t *testing.T) {
	t.Parallel()
	clock := &fakeClock{now: time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)}
	folders := &fakeFolders{reg: Registration{Repos: []RegisteredRepo{{Name: "api"}}}}
	peeker := &fakePeeker{repos: map[string]readmodel.CrossRepo{"api": {Name: "api", Status: readmodel.CrossOK,
		Theirs: map[int]string{52: "c-8f2a"}, TheirsAwaiting: map[int]int{52: 2}}}, calls: map[string]int{}}
	r := &stubReviews{o: readmodel.Others{ReadAt: clock.Now(), PRs: []readmodel.OtherPR{{Repo: "api", Number: 52, Ask: "direct"}}}}
	st := NewStatus(readmodel.StatusFolder, folders, peeker, clock).WithReviews(r)

	plain, err := st.Read(context.Background())
	if err != nil || plain.Reviews != nil || r.calls != 0 {
		t.Fatalf("Read asked for the reviews: %+v %v", plain.Reviews, err)
	}
	got, err := st.ReadWith(context.Background(), StatusAsk{Reviews: true})
	if err != nil || got.Reviews == nil || got.Reviews.State != readmodel.ReviewsOK {
		t.Fatalf("%+v %v", got.Reviews, err)
	}
	if p := got.Reviews.PRs[0]; p.ReviewingChange != "c-8f2a" || p.Answered != 2 {
		t.Fatalf("row %+v", p)
	}

	none, err := NewStatus(readmodel.StatusFolder, folders, peeker, clock).ReadWith(context.Background(), StatusAsk{Reviews: true})
	if err != nil || none.Reviews.State != readmodel.ReviewsUnavailable {
		t.Fatalf("no reader: %+v", none.Reviews)
	}
}

func TestStatusReviewsTimeOut(t *testing.T) {
	t.Parallel()
	clock := &fakeClock{now: time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)}
	folders := &fakeFolders{reg: Registration{Repos: []RegisteredRepo{{Name: "api"}}}}
	peeker := &fakePeeker{repos: map[string]readmodel.CrossRepo{"api": {Name: "api", Status: readmodel.CrossOK}}, calls: map[string]int{}}
	r := &stubReviews{wait: make(chan struct{})}
	defer close(r.wait)
	st := NewStatus(readmodel.StatusFolder, folders, peeker, clock).WithReviews(r)
	st.reviewsMax = 50 * time.Millisecond
	got, err := st.ReadWith(context.Background(), StatusAsk{Reviews: true})
	if err != nil || got.Reviews.State != readmodel.ReviewsFailed || len(got.Repos) != 1 {
		t.Fatalf("%+v %v", got.Reviews, err)
	}
}

func TestGatedOthersOrgRefusedHold24h(t *testing.T) {
	t.Parallel()
	folders, others, gate, clock := reviewsFixture(RegisteredRepo{Name: "api", GitHub: "acme/api"})
	others.orgRefused = true

	// 1st CLI call: asks withOrg=true, gets refused, records cli timestamp.
	if _, err := NewGatedOthers(folders, others, gate, clock).Read(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, ok := gate.rec.OrgRefused[reviewsCLI]; !ok {
		t.Fatalf("org_refused not recorded: %+v", gate.rec)
	}

	// 61s later: within 24h, so withOrg=false.
	clock.add(61 * time.Second)
	if _, err := NewGatedOthers(folders, others, gate, clock).Read(context.Background()); err != nil {
		t.Fatal(err)
	}

	// 23h59m later: still within 24h, withOrg=false.
	clock.add(24*time.Hour - 2*time.Minute)
	if _, err := NewGatedOthers(folders, others, gate, clock).Read(context.Background()); err != nil {
		t.Fatal(err)
	}

	// Past 24h, and permission fixed: withOrg=true and clears cli org_refused.
	others.orgRefused = false
	others.teamsKnown = true
	clock.add(2 * time.Minute)
	got, err := NewGatedOthers(folders, others, gate, clock).Read(context.Background())
	if err != nil || !got.TeamsKnown {
		t.Fatalf("after 24h: %+v, %v", got, err)
	}
	if _, ok := gate.rec.OrgRefused[reviewsCLI]; ok {
		t.Errorf("cli org_refused was not cleared: %+v", gate.rec.OrgRefused)
	}

	want := []bool{true, false, false, true}
	if len(others.withOrg) != len(want) {
		t.Fatalf("withOrg = %v, want %v", others.withOrg, want)
	}
	for i := range want {
		if others.withOrg[i] != want[i] {
			t.Errorf("withOrg[%d] = %v, want %v", i, others.withOrg[i], want[i])
		}
	}
}

func TestGatedOthersOrgRefusedIsPerEntryAndClockBackSafe(t *testing.T) {
	t.Parallel()
	s, others, gate, clock, agents := agentFixture("acme/api", 30)
	// CLI already refused at now; MCP must still ask withOrg=true.
	gate.rec.OrgRefused = map[string]time.Time{reviewsCLI: clock.Now()}
	others.orgRefused = true

	if _, err := s.AgentOthers(context.Background(), "api"); err != nil {
		t.Fatal(err)
	}
	if len(others.withOrg) != 1 || !others.withOrg[0] {
		t.Fatalf("mcp withOrg = %v, want [true]", others.withOrg)
	}
	if agents.taken != 1 {
		t.Fatalf("agent read count = %d, want 1", agents.taken)
	}
	if _, ok := gate.rec.OrgRefused[reviewsMCP]; !ok {
		t.Fatalf("mcp org_refused not recorded: %+v", gate.rec.OrgRefused)
	}
	// Subsequent MCP call within 24h skips org.
	clock.add(61 * time.Second)
	if _, err := s.AgentOthers(context.Background(), "api"); err != nil {
		t.Fatal(err)
	}
	if others.withOrg[1] {
		t.Errorf("second mcp call asked org")
	}

	// Clock set before recorded time does not block org forever.
	gate.rec.OrgRefused[reviewsMCP] = clock.Now().Add(time.Hour)
	clock.add(61 * time.Second)
	if _, err := s.AgentOthers(context.Background(), "api"); err != nil {
		t.Fatal(err)
	}
	if !others.withOrg[2] {
		t.Errorf("clock before recorded org_refused skipped org")
	}
}
