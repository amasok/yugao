package app

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/readmodel"
)

// The planned branches (openspec/changes/cross-planned design.md 3・5 章) with fake ports.

type plannedFolders struct {
	reg Registration
	wts map[string]Worktrees
	err map[string]error
}

func (p *plannedFolders) Load(context.Context) (Registration, error) { return p.reg, nil }
func (p *plannedFolders) Worktrees(_ context.Context, name string, _ []string) (Worktrees, error) {
	return p.wts[name], p.err[name]
}

type headsPeeker struct {
	status map[string]string
	mine   map[string]map[string]bool
	block  chan struct{}
	mu     sync.Mutex
	asked  map[string][]string
}

func (h *headsPeeker) PeekHeads(_ context.Context, name string, heads []string) (readmodel.CrossRepo, map[string]bool, error) {
	if h.block != nil {
		<-h.block
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.asked == nil {
		h.asked = map[string][]string{}
	}
	h.asked[name] = heads
	return readmodel.CrossRepo{Name: name, Status: h.status[name], Reason: "読めません: x"}, h.mine[name], nil
}

func rowsJSON(p readmodel.StatusPlanned) string {
	b, _ := json.Marshal(p.Rows)
	return string(b)
}

func TestReadPlanned(t *testing.T) {
	t.Parallel()
	f := &plannedFolders{
		reg: Registration{Worktrees: ".w", Repos: []RegisteredRepo{{Name: "api"}, {Name: "web"}, {Name: "old"}, {Name: "gone"}}},
		wts: map[string]Worktrees{
			"api": {List: []Worktree{{".w/a", "a"}, {".w/b", "b"}, {".w/c", "c"}}, Excluded: 1},
			"web": {List: []Worktree{{".w/s", "s"}}, NoBranch: 2},
			"old": {List: []Worktree{{".w/o", "o"}}},
		},
		err: map[string]error{"gone": errors.New("見つかりません")},
	}
	h := &headsPeeker{status: map[string]string{"api": readmodel.CrossOK, "web": readmodel.CrossNoData, "old": readmodel.CrossOlder},
		mine: map[string]map[string]bool{"api": {"b": true}, "web": {"s": true}}}
	p := new(PlannedReads).Read(context.Background(), f, h)
	want := `[{"repo":"api","branch":"a","worktree":".w/a"},{"repo":"api","branch":"c","worktree":".w/c"},{"repo":"web","branch":"s","worktree":".w/s"}]`
	if p.State != readmodel.PlannedOK || rowsJSON(p) != want {
		t.Errorf("planned = %s %s", p.State, rowsJSON(p))
	}
	b, _ := json.Marshal(p.Notes)
	wantNotes := `[{"repo":"api","excluded":1,"no_branch":0,"more":0,"text":""},{"repo":"web","excluded":0,"no_branch":2,"more":0,"text":""},` +
		`{"repo":"old","excluded":0,"no_branch":0,"more":0,"text":"` + statusOlder() + `"},{"repo":"gone","excluded":0,"no_branch":0,"more":0,"text":"読めません: 見つかりません"}]`
	if string(b) != wantNotes {
		t.Errorf("notes = %s", b)
	}
	if len(h.asked["api"]) != 3 || h.asked["gone"] != nil {
		t.Errorf("asked = %v", h.asked)
	}
	// No place, a refused registration: unavailable, no worktree looked for.
	for _, reg := range []Registration{{Repos: f.reg.Repos}, {Worktrees: ".w", Refused: "だめ"}} {
		f.reg = reg
		h.asked = nil
		if p := new(PlannedReads).Read(context.Background(), f, h); p.State != readmodel.PlannedUnavailable || len(h.asked) != 0 {
			t.Errorf("%+v: planned = %+v", reg, p)
		}
	}
}

func TestPlannedOfOneRepository(t *testing.T) {
	t.Parallel()
	f := &plannedFolders{reg: Registration{Worktrees: ".w", Repos: []RegisteredRepo{{Name: "api"}, {Name: "web"}}},
		wts: map[string]Worktrees{"api": {List: []Worktree{{".w/a", "a"}}}, "web": {List: []Worktree{{".w/s", "s"}}}}}
	h := &headsPeeker{status: map[string]string{"api": readmodel.CrossNoData, "web": readmodel.CrossNoData}}
	if p := new(PlannedReads).Of(context.Background(), f, h, "web"); rowsJSON(p) != `[{"repo":"web","branch":"s","worktree":".w/s"}]` {
		t.Errorf("planned = %s", rowsJSON(p))
	}
	if p := new(PlannedReads).Of(context.Background(), f, h, "other"); p.State != readmodel.PlannedUnavailable {
		t.Errorf("planned = %+v", p)
	}
}

// A store that never comes back: the repository's note says so, and the others are read.
func TestReadPlannedHungStore(t *testing.T) {
	t.Parallel()
	f := &plannedFolders{reg: Registration{Worktrees: ".w", Repos: []RegisteredRepo{{Name: "api"}}},
		wts: map[string]Worktrees{"api": {List: []Worktree{{".w/a", "a"}}}}}
	h := &headsPeeker{block: make(chan struct{})}
	defer close(h.block)
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	p := new(PlannedReads).Read(ctx, f, h)
	if len(p.Rows) != 0 || len(p.Notes) != 1 || p.Notes[0].Text.String() != statusTimeout() {
		t.Errorf("planned = %+v", p)
	}
}

// A status asked for its planned branches without a reader: unavailable; not asked: none.
func TestStatusPlannedWithoutReader(t *testing.T) {
	t.Parallel()
	s := NewStatus(readmodel.StatusRepo, &fakeFolders{}, &fakePeeker{}, SystemClock{})
	st, err := s.ReadWith(context.Background(), StatusAsk{Planned: true})
	if err != nil || st.Planned == nil || st.Planned.State != readmodel.PlannedUnavailable {
		t.Errorf("planned = %+v, %v", st.Planned, err)
	}
	st, _ = s.Read(context.Background())
	if st.Planned != nil {
		t.Errorf("planned = %+v", st.Planned)
	}
	called := false
	s.WithPlanned(PlannedReaderFunc(func(context.Context) readmodel.StatusPlanned {
		called = true
		return readmodel.StatusPlannedOf(nil)
	}))
	if st, _ = s.Read(context.Background()); st.Planned != nil || called {
		t.Errorf("read without asking: %+v, called %v", st.Planned, called)
	}
	if st, _ = s.ReadWith(context.Background(), StatusAsk{Planned: true}); st.Planned == nil || st.Planned.State != readmodel.PlannedOK {
		t.Errorf("planned = %+v", st.Planned)
	}
}

// The cross-repo view does not begin a reading while one runs.
func TestCrossPlannedNotDoubled(t *testing.T) {
	t.Parallel()
	f := &blockingFolders{fakeFolders: &fakeFolders{reg: Registration{Worktrees: ".w", Repos: []RegisteredRepo{{Name: "api"}}}},
		block: make(chan struct{}), started: make(chan struct{}, 1)}
	c := NewCross(f, &headsOnly{}, nil, nil, SystemClock{})
	done := make(chan error)
	go func() { _, err := c.Planned(context.Background()); done <- err }()
	<-f.started
	if _, err := c.Planned(context.Background()); !errors.Is(err, ErrPlannedRunning) {
		t.Errorf("second reading: %v", err)
	}
	close(f.block)
	if err := <-done; err != nil {
		t.Errorf("first reading: %v", err)
	}
	if p, err := c.Planned(context.Background()); err != nil || rowsJSON(p) != `[{"repo":"api","branch":"a","worktree":".w/a"}]` {
		t.Errorf("after: %s, %v", rowsJSON(p), err)
	}
}

// blockingFolders are folders whose worktrees' reading waits until block is closed.
type blockingFolders struct {
	*fakeFolders
	block   chan struct{}
	started chan struct{}
}

func (b *blockingFolders) Worktrees(context.Context, string, []string) (Worktrees, error) {
	select {
	case b.started <- struct{}{}:
	default:
	}
	<-b.block
	return Worktrees{List: []Worktree{{".w/a", "a"}}}, nil
}

// headsOnly is a peeker of stores that are not there.
type headsOnly struct{}

func (headsOnly) Peek(context.Context, string) (readmodel.CrossRepo, error) {
	return readmodel.CrossRepo{}, nil
}

func (headsOnly) PeekHeads(context.Context, string, []string) (readmodel.CrossRepo, map[string]bool, error) {
	return readmodel.CrossRepo{Status: readmodel.CrossNoData}, nil, nil
}
