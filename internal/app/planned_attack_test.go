package app

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/testsupport/await"
)

// The planned branches beyond planned_test.go (openspec/changes/cross-planned design.md
// 3・5 章).

// slowFolders holds the reading of a repository until hold returns, and counts the readings.
type slowFolders struct {
	reg   Registration
	hold  func(name string)
	calls atomic.Int32
	wts   func(name string) (Worktrees, error)
}

func (s *slowFolders) Load(context.Context) (Registration, error) { return s.reg, nil }
func (s *slowFolders) Worktrees(_ context.Context, name string, _ []string) (Worktrees, error) {
	s.calls.Add(1)
	if s.hold != nil {
		s.hold(name)
	}
	return s.wts(name)
}

func (*slowFolders) Scan(context.Context) (Candidates, error)    { return Candidates{}, nil }
func (*slowFolders) Add(context.Context, []RegisteredRepo) error { return nil }
func (*slowFolders) Remove(context.Context, string) error        { return nil }
func (*slowFolders) SetWorktrees(context.Context, string) error  { return nil }

// PlannedReads.Read reads many repositories at once but gives them in the registration's order,
// whichever comes back first.
func TestReadPlannedAttackOrderWhateverComesFirst(t *testing.T) {
	t.Parallel()
	const n = 30
	var repos []RegisteredRepo
	for i := range n {
		repos = append(repos, RegisteredRepo{Name: fmt.Sprintf("r%02d", i)})
	}
	f := &slowFolders{
		reg: Registration{Worktrees: ".w", Repos: repos},
		wts: func(name string) (Worktrees, error) {
			return Worktrees{List: []Worktree{{".w/" + name, "b-" + name}}}, nil
		},
	}
	// Of the readings held at once, the last in the registration comes back first; the
	// next one goes only once another reading came in its place.
	type held struct {
		name string
		free chan struct{}
	}
	in := make(chan held)
	f.hold = func(name string) {
		h := held{name, make(chan struct{})}
		in <- h
		<-h.free
	}
	h := &headsPeeker{status: map[string]string{}}
	for _, r := range repos {
		h.status[r.Name] = readmodel.CrossNoData
	}
	read := make(chan readmodel.StatusPlanned, 1)
	go func() { read <- new(PlannedReads).Read(context.Background(), f, h) }()
	var now []held
	for came, went := 0, 0; went < n; went++ {
		for came < n && len(now) < CrossPeekers {
			now = append(now, await.Recv(t, "a reading beside the ones held", in))
			came++
		}
		slices.SortFunc(now, func(a, b held) int { return strings.Compare(a.name, b.name) })
		close(now[len(now)-1].free)
		now = now[:len(now)-1]
	}
	p := await.Recv(t, "the planned branches", read)
	if len(p.Rows) != n {
		t.Fatalf("rows = %d", len(p.Rows))
	}
	for i, r := range p.Rows {
		if r.Repo != fmt.Sprintf("r%02d", i) {
			t.Fatalf("row %d is %s", i, r.Repo)
		}
	}
}

// Each of the several states of a store: nothing is decided, a note is given, no row.
func TestReadPlannedAttackStoreStates(t *testing.T) {
	t.Parallel()
	for status, wantText := range map[string]string{
		readmodel.CrossNewer:      statusNewer(),
		readmodel.CrossOlder:      statusOlder(),
		readmodel.CrossMissing:    "読めません: x",
		readmodel.CrossUnreadable: "読めません: x",
		"":                        "読めません: x",
		"surprise":                "読めません: x",
	} {
		f := &plannedFolders{reg: Registration{Worktrees: ".w", Repos: []RegisteredRepo{{Name: "api"}}},
			wts: map[string]Worktrees{"api": {List: []Worktree{{".w/a", "a"}}}}}
		h := &headsPeeker{status: map[string]string{"api": status}}
		p := new(PlannedReads).Read(context.Background(), f, h)
		if len(p.Rows) != 0 || len(p.Notes) != 1 || p.Notes[0].Text.String() != wantText {
			t.Errorf("status %q: rows %d notes %+v", status, len(p.Rows), p.Notes)
		}
	}
}

// A store that answers OK with no heads of one's own: every worktree is planned; and one
// that answers with all of them: none is.
func TestReadPlannedAttackMineHeads(t *testing.T) {
	t.Parallel()
	f := &plannedFolders{reg: Registration{Worktrees: ".w", Repos: []RegisteredRepo{{Name: "api"}}},
		wts: map[string]Worktrees{"api": {List: []Worktree{{".w/a", "a"}, {".w/b", "b"}}}}}
	h := &headsPeeker{status: map[string]string{"api": readmodel.CrossOK}}
	if p := new(PlannedReads).Read(context.Background(), f, h); len(p.Rows) != 2 {
		t.Errorf("rows = %v", rowsJSON(p))
	}
	h.mine = map[string]map[string]bool{"api": {"a": true, "b": true, "zzz": true}}
	if p := new(PlannedReads).Read(context.Background(), f, h); len(p.Rows) != 0 || len(p.Notes) != 0 {
		t.Errorf("planned = %+v", p)
	}
	// Only the worktrees' own branches are asked, in order.
	if got := strings.Join(h.asked["api"], ","); got != "a,b" {
		t.Errorf("asked = %s", got)
	}
}

// No worktree: the store is not even opened.
func TestReadPlannedAttackNoWorktreesNoStore(t *testing.T) {
	t.Parallel()
	f := &plannedFolders{reg: Registration{Worktrees: ".w", Repos: []RegisteredRepo{{Name: "api"}}},
		wts: map[string]Worktrees{"api": {Excluded: 3}}}
	h := &headsPeeker{status: map[string]string{"api": readmodel.CrossOK}}
	p := new(PlannedReads).Read(context.Background(), f, h)
	if len(h.asked) != 0 || len(p.Rows) != 0 || len(p.Notes) != 1 || p.Notes[0].Excluded != 3 {
		t.Errorf("asked %v planned %+v", h.asked, p)
	}
}

// An error of the worktrees' reading is shown made safe, on one line.
func TestReadPlannedAttackErrorText(t *testing.T) {
	t.Parallel()
	f := &plannedFolders{reg: Registration{Worktrees: ".w", Repos: []RegisteredRepo{{Name: "api"}}},
		err: map[string]error{"api": errors.New("bad\x1b[2J\n" + strings.Repeat("x", 1000))}}
	p := new(PlannedReads).Read(context.Background(), f, &headsPeeker{})
	if len(p.Notes) != 1 || strings.ContainsAny(p.Notes[0].Text.String(), "\x1b\n") || len(p.Notes[0].Text.String()) > 1000 {
		t.Errorf("notes = %+v", p.Notes)
	}
}

// A registration of no repositories, an empty place: ok with nothing.
func TestReadPlannedAttackEmpty(t *testing.T) {
	t.Parallel()
	f := &plannedFolders{reg: Registration{Worktrees: ".w"}}
	p := new(PlannedReads).Read(context.Background(), f, &headsPeeker{})
	if p.State != readmodel.PlannedOK || p.Rows == nil || p.Notes == nil || len(p.Rows) != 0 {
		t.Errorf("planned = %+v", p)
	}
}

// A repository whose worktrees' reading never comes back (a FIFO) does not hold the
// others beyond the per-repository wait; the context's end ends it at once.
func TestReadPlannedAttackHungWorktrees(t *testing.T) {
	block := make(chan struct{})
	defer close(block)
	f := &blockingNamed{plannedFolders: &plannedFolders{
		reg: Registration{Worktrees: ".w", Repos: []RegisteredRepo{{Name: "hung"}, {Name: "ok"}}},
		wts: map[string]Worktrees{"ok": {List: []Worktree{{".w/a", "a"}}}}}, hang: "hung", block: block}
	h := &headsPeeker{status: map[string]string{"ok": readmodel.CrossNoData}}
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	start := time.Now()
	p := new(PlannedReads).Read(ctx, f, h)
	if time.Since(start) > 2*time.Second {
		t.Errorf("took %v", time.Since(start))
	}
	if len(p.Notes) == 0 || p.Notes[0].Repo != "hung" || p.Notes[0].Text.String() != statusTimeout() {
		t.Errorf("notes = %+v", p.Notes)
	}
}

type blockingNamed struct {
	*plannedFolders
	hang  string
	block chan struct{}
}

func (b *blockingNamed) Worktrees(ctx context.Context, name string, dir []string) (Worktrees, error) {
	if name == b.hang {
		<-b.block
	}
	return b.plannedFolders.Worktrees(ctx, name, dir)
}

// PlannedReads.Of: a name that is not in the registration, one that looks like a path, and one
// that differs by case: unavailable, and nothing is looked at.
func TestPlannedOfAttackNames(t *testing.T) {
	t.Parallel()
	f := &slowFolders{reg: Registration{Worktrees: ".w", Repos: []RegisteredRepo{{Name: "api"}}},
		wts: func(string) (Worktrees, error) { return Worktrees{List: []Worktree{{".w/a", "a"}}}, nil }}
	h := &headsPeeker{status: map[string]string{"api": readmodel.CrossNoData}}
	for _, name := range []string{"API", "../api", "api/", "", "api\x00", "api ", "./api"} {
		if p := new(PlannedReads).Of(context.Background(), f, h, name); p.State != readmodel.PlannedUnavailable {
			t.Errorf("%q: %+v", name, p)
		}
	}
	if f.calls.Load() != 0 || len(h.asked) != 0 {
		t.Errorf("something was read: %d, %v", f.calls.Load(), h.asked)
	}
}

// A refused registration or a missing place for PlannedReads.Of: no reading.
func TestPlannedOfAttackNoPlace(t *testing.T) {
	t.Parallel()
	f := &slowFolders{reg: Registration{Repos: []RegisteredRepo{{Name: "api"}}, Skipped: 2},
		wts: func(string) (Worktrees, error) { return Worktrees{}, nil }}
	p := new(PlannedReads).Of(context.Background(), f, &headsPeeker{}, "api")
	if p.State != readmodel.PlannedUnavailable || p.Reason.String() != ErrNoPlannedPlace.Error() || f.calls.Load() != 0 {
		t.Errorf("planned = %+v", p)
	}
	f.reg = Registration{Worktrees: ".w", Refused: "だめ", Repos: f.reg.Repos}
	if p := new(PlannedReads).Of(context.Background(), f, &headsPeeker{}, "api"); p.State != readmodel.PlannedUnavailable || p.Reason != "だめ" {
		t.Errorf("planned = %+v", p)
	}
}

// Cross.Planned with a peeker that cannot read heads: unavailable, not a panic; the
// reading flag is not left set.
func TestCrossPlannedAttackNoHeadsPeeker(t *testing.T) {
	t.Parallel()
	c := NewCross(&fakeFolders{reg: Registration{Worktrees: ".w", Repos: []RegisteredRepo{{Name: "api"}}}},
		&fakePeeker{}, nil, nil, SystemClock{})
	for range 2 {
		p, err := c.Planned(context.Background())
		if err != nil || p.State != readmodel.PlannedUnavailable {
			t.Errorf("planned = %+v, %v", p, err)
		}
	}
}

// Many at once: only one reading runs, the others are told so; afterwards another runs.
func TestCrossPlannedAttackConcurrent(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		release := make(chan struct{})
		f := &slowFolders{reg: Registration{Worktrees: ".w", Repos: []RegisteredRepo{{Name: "api"}}},
			hold: func(string) { <-release },
			wts:  func(string) (Worktrees, error) { return Worktrees{List: []Worktree{{".w/a", "a"}}}, nil }}
		c := NewCross(f, &headsOnly{}, nil, nil, SystemClock{})
		var wg sync.WaitGroup
		var ok, busy atomic.Int32
		for range 20 {
			wg.Go(func() {
				_, err := c.Planned(context.Background())
				switch {
				case err == nil:
					ok.Add(1)
				case errors.Is(err, ErrPlannedRunning):
					busy.Add(1)
				default:
					t.Error(err)
				}
			})
		}
		synctest.Wait() // one reads, and the others were told so
		if ok.Load() != 0 || busy.Load() != 19 || f.calls.Load() != 1 {
			t.Errorf("while one reads: ok %d busy %d readings %d", ok.Load(), busy.Load(), f.calls.Load())
		}
		close(release)
		wg.Wait()
		if ok.Load() != 1 || busy.Load() != 19 || f.calls.Load() != 1 {
			t.Errorf("ok %d busy %d readings %d", ok.Load(), busy.Load(), f.calls.Load())
		}
		if _, err := c.Planned(context.Background()); err != nil {
			t.Errorf("after: %v", err)
		}
	})
}

// A cancelled context ends the reading and frees the flag.
func TestCrossPlannedAttackCancelled(t *testing.T) {
	t.Parallel()
	block := make(chan struct{})
	defer close(block)
	f := &blockingNamed{plannedFolders: &plannedFolders{reg: Registration{Worktrees: ".w", Repos: []RegisteredRepo{{Name: "api"}}}}, hang: "api", block: block}
	c := NewCross(&crossOnly{f}, &headsOnly{}, nil, nil, SystemClock{})
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	if _, err := c.Planned(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Planned(ctx); errors.Is(err, ErrPlannedRunning) {
		t.Error("the flag was left set")
	}
}

// crossOnly makes the planned folders a Folders.
type crossOnly struct{ *blockingNamed }

func (crossOnly) Scan(context.Context) (Candidates, error)    { return Candidates{}, nil }
func (crossOnly) Add(context.Context, []RegisteredRepo) error { return nil }
func (crossOnly) Remove(context.Context, string) error        { return nil }
func (crossOnly) SetWorktrees(context.Context, string) error  { return nil }

// setting the place is the user's: an agent is refused and nothing is written.
type setFolders struct {
	*fakeFolders
	set []string
}

func (s *setFolders) SetWorktrees(_ context.Context, dir string) error {
	s.set = append(s.set, dir)
	return nil
}

func TestCrossSetWorktreesAttackWho(t *testing.T) {
	t.Parallel()
	f := &setFolders{fakeFolders: &fakeFolders{}}
	c := NewCross(f, &headsOnly{}, nil, nil, SystemClock{})
	for _, by := range []actor.Actor{actor.AgentCLI, actor.AgentMCP("x"), actor.AgentMCP(""), actor.Actor(""), actor.Actor("user:evil"), actor.Actor("github:x")} {
		if err := c.SetWorktrees(context.Background(), by, "../../etc"); err == nil {
			t.Errorf("%q was allowed", by)
		}
	}
	if len(f.set) != 0 {
		t.Errorf("written: %v", f.set)
	}
	if err := c.SetWorktrees(context.Background(), actor.UserTUI, ".w"); err != nil || len(f.set) != 1 {
		t.Errorf("user: %v, %v", err, f.set)
	}
}

// A planned reader that never comes back does not hold the status: the rest is read, and
// the planned branches say time ran out. Asked together with the reviews they are read
// alongside.
func TestStatusAttackHungPlannedReader(t *testing.T) {
	s := NewStatus(readmodel.StatusRepo, &fakeFolders{}, &fakePeeker{}, SystemClock{})
	s.allMax = 100 * time.Millisecond
	block := make(chan struct{})
	defer close(block)
	s.WithPlanned(PlannedReaderFunc(func(context.Context) readmodel.StatusPlanned {
		<-block
		return readmodel.StatusPlanned{}
	}))
	start := time.Now()
	st, err := s.ReadWith(context.Background(), StatusAsk{Planned: true})
	if err != nil || time.Since(start) > 3*time.Second {
		t.Fatalf("%v after %v", err, time.Since(start))
	}
	if st.Planned == nil || st.Planned.State != readmodel.PlannedUnavailable || st.Planned.Reason.String() != statusTimeout() {
		t.Errorf("planned = %+v", st.Planned)
	}
}

// A status not asked for the planned branches (nothing, or the reviews) never reads them,
// even with a reader.
func TestStatusAttackPlannedOnlyWhenAsked(t *testing.T) {
	t.Parallel()
	s := NewStatus(readmodel.StatusRepo, &fakeFolders{}, &fakePeeker{}, SystemClock{})
	var called atomic.Int32
	s.WithPlanned(PlannedReaderFunc(func(context.Context) readmodel.StatusPlanned {
		called.Add(1)
		return readmodel.StatusPlannedOf(nil)
	}))
	for _, ask := range []StatusAsk{{}, {Reviews: true}} {
		st, err := s.ReadWith(context.Background(), ask)
		if err != nil || st.Planned != nil {
			t.Errorf("%+v: planned %+v, %v", ask, st.Planned, err)
		}
	}
	if called.Load() != 0 {
		t.Errorf("the reader was called %d times", called.Load())
	}
	// Many readings at once of one status.
	var wg sync.WaitGroup
	for range 10 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if st, err := s.ReadWith(context.Background(), StatusAsk{Planned: true}); err != nil || st.Planned == nil {
				t.Errorf("planned = %+v, %v", st.Planned, err)
			}
		}()
	}
	wg.Wait()
	if called.Load() != 10 {
		t.Errorf("called %d", called.Load())
	}
}
