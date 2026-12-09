package app

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// The planned branches (openspec/changes/cross-planned design.md 2・3・5 章): the
// worktrees under the place the user set for a folder (folders.toml's worktrees) of each
// registered repository, whose branch has no change of one's own in the repository's
// store. The store is opened only from the registered repository's .git, only to read; no
// git runs and GitHub is not asked. The TUI, `status --planned` and get_status {planned}
// read them the same way.

// Worktree is a worktree of a registered repository: its folder relative to the
// repository and the branch its HEAD names.
type Worktree struct {
	Dir    string
	Branch string
}

// Worktrees are what was found under a repository's worktrees' place: those that checked
// out, and how many did not (Excluded), named no branch (NoBranch) or were beyond the
// bounds (More).
type Worktrees struct {
	List                     []Worktree
	Excluded, NoBranch, More int
}

// PlannedFolders are the registration (with its worktrees' place) and the worktrees of a
// registered repository (workspace).
type PlannedFolders interface {
	Load(ctx context.Context) (Registration, error)
	Worktrees(ctx context.Context, name, dir string) (Worktrees, error)
}

// HeadsPeeker reads a registered repository's store only to read, as Peeker does, and in
// the same transaction which of heads one's own changes have as their head.
type HeadsPeeker interface {
	PeekHeads(ctx context.Context, name string, heads []string) (readmodel.CrossRepo, map[string]bool, error)
}

// ErrNoPlannedPlace is planned branches with nowhere to look: no registration, or no
// worktrees' place set for it.
var ErrNoPlannedPlace = i18n.Errorf(tNoPlannedPlace)

// ErrPlannedRunning is a reading of the planned branches asked for while one runs.
var ErrPlannedRunning = i18n.Errorf(tPlannedRunning)

// plannedRepoWait bounds the wait for one repository: its worktrees (a second) and its
// store (a FIFO put in place of it never comes back). A variable for the tests.
var plannedRepoWait = crossPeekWait + time.Second

// plannedRepoRunning is the note of a repository whose reading, given up on (out of
// time), still runs: another is not begun beside it.
func plannedRepoRunning() string { return tReading.In(i18n.Default()) }

// PlannedReads marks the repositories whose planned branches are being read, so that a
// reading given up on (out of time, its worktrees or store never coming back) is not
// joined by another of the same repository at every reading. The zero value is ready.
type PlannedReads struct {
	mu      sync.Mutex
	reading map[string]bool
}

// begin marks name as being read; false when it already is. A nil r marks nothing.
func (r *PlannedReads) begin(name string) bool {
	if r == nil {
		return true
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.reading[name] {
		return false
	}
	if r.reading == nil {
		r.reading = map[string]bool{}
	}
	r.reading[name] = true
	return true
}

func (r *PlannedReads) end(name string) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.reading, name)
}

// Read is ReadPlanned with r's marks.
func (r *PlannedReads) Read(ctx context.Context, folders PlannedFolders, peeker HeadsPeeker) readmodel.StatusPlanned {
	return readPlanned(ctx, r, folders, peeker)
}

// Of is PlannedOf with r's marks.
func (r *PlannedReads) Of(ctx context.Context, folders PlannedFolders, peeker HeadsPeeker, name string) readmodel.StatusPlanned {
	return plannedOf(ctx, r, folders, peeker, name)
}

// ReadPlanned reads the planned branches of every registered repository of the folder
// (CrossPeekers at once), in the registration's order.
func ReadPlanned(ctx context.Context, folders PlannedFolders, peeker HeadsPeeker) readmodel.StatusPlanned {
	return readPlanned(ctx, nil, folders, peeker)
}

func readPlanned(ctx context.Context, reads *PlannedReads, folders PlannedFolders, peeker HeadsPeeker) readmodel.StatusPlanned {
	reg, err := folders.Load(ctx)
	if err != nil {
		return readmodel.PlannedNotRead(err.Error())
	}
	if why := plannedRefused(reg); why != "" {
		return readmodel.PlannedNotRead(why)
	}
	out := make([]readmodel.PlannedRepo, len(reg.Repos))
	sem := make(chan struct{}, CrossPeekers)
	var wg sync.WaitGroup
	for i, r := range reg.Repos {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			out[i] = plannedRepo(ctx, reads, folders, peeker, r.Name, reg.Worktrees)
		}()
	}
	wg.Wait()
	return readmodel.StatusPlannedOf(out)
}

// PlannedOf reads the planned branches of the one registered repository name of the
// folder (a status run in the repository or one of its worktrees, the MCP server's).
func PlannedOf(ctx context.Context, folders PlannedFolders, peeker HeadsPeeker, name string) readmodel.StatusPlanned {
	return plannedOf(ctx, nil, folders, peeker, name)
}

func plannedOf(ctx context.Context, reads *PlannedReads, folders PlannedFolders, peeker HeadsPeeker, name string) readmodel.StatusPlanned {
	reg, err := folders.Load(ctx)
	if err != nil {
		return readmodel.PlannedNotRead(err.Error())
	}
	if why := plannedRefused(reg); why != "" {
		return readmodel.PlannedNotRead(why)
	}
	for _, r := range reg.Repos {
		if r.Name == name {
			return readmodel.StatusPlannedOf([]readmodel.PlannedRepo{plannedRepo(ctx, reads, folders, peeker, name, reg.Worktrees)})
		}
	}
	return readmodel.PlannedNotRead(ErrNoPlannedPlace.Error())
}

// plannedRefused is why reg's planned branches are not read ("" when they are).
func plannedRefused(reg Registration) string {
	switch {
	case reg.Refused != "":
		return reg.Refused
	case reg.Worktrees == "":
		return ErrNoPlannedPlace.Error()
	}
	return ""
}

// plannedRepo reads the planned branches of name under dir, at most plannedRepoWait, not
// beside a reading of name (reads) given up on that still runs.
func plannedRepo(ctx context.Context, reads *PlannedReads, folders PlannedFolders, peeker HeadsPeeker, name, dir string) readmodel.PlannedRepo {
	if !reads.begin(name) {
		return readmodel.PlannedRepo{Name: name, Text: plannedRepoRunning()}
	}
	ctx, cancel := context.WithTimeout(ctx, plannedRepoWait)
	defer cancel()
	ch := make(chan readmodel.PlannedRepo, 1)
	go func() {
		defer reads.end(name)
		ch <- readPlannedRepo(ctx, folders, peeker, name, dir)
	}()
	select {
	case r := <-ch:
		return r
	case <-ctx.Done():
		return readmodel.PlannedRepo{Name: name, Text: statusTimeout()}
	}
}

func readPlannedRepo(ctx context.Context, folders PlannedFolders, peeker HeadsPeeker, name, dir string) readmodel.PlannedRepo {
	out := readmodel.PlannedRepo{Name: name}
	w, err := folders.Worktrees(ctx, name, dir)
	if err != nil {
		out.Text = tCannotReadOf.F(i18n.Default(), i18n.Message(i18n.Default(), err))
		return out
	}
	out.Excluded, out.NoBranch, out.More = w.Excluded, w.NoBranch, w.More
	if len(w.List) == 0 {
		return out
	}
	heads := make([]string, len(w.List))
	for i, t := range w.List {
		heads[i] = t.Branch
	}
	r, mine, _ := peeker.PeekHeads(ctx, name, heads)
	switch r.Status {
	case readmodel.CrossOK:
	case readmodel.CrossNoData:
		mine = nil // no store: every worktree is planned
	case readmodel.CrossOlder:
		out.Text = statusOlder()
		return out
	case readmodel.CrossNewer:
		out.Text = statusNewer()
		return out
	default:
		// Not read (busy, out of time, missing): nothing is decided.
		out.Text = r.Reason
		if out.Text == "" {
			out.Text = statusTimeout()
		}
		return out
	}
	for _, t := range w.List {
		if !mine[t.Branch] {
			out.Rows = append(out.Rows, readmodel.PlannedRow{Repo: name, Branch: t.Branch, Worktree: t.Dir})
		}
	}
	return out
}

// Planned reads the planned branches of the folder's registered repositories (the TUI's
// 「PR 予定」). Another reading is not begun while one runs (ErrPlannedRunning).
func (c *Cross) Planned(ctx context.Context) (readmodel.StatusPlanned, error) {
	hp, ok := c.peeker.(HeadsPeeker)
	if !ok {
		return readmodel.PlannedNotRead(ErrNoPlannedPlace.Error()), nil
	}
	c.mu.Lock()
	if c.planning {
		c.mu.Unlock()
		return readmodel.StatusPlanned{}, ErrPlannedRunning
	}
	c.planning = true
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		c.planning = false
		c.mu.Unlock()
	}()
	return c.plannedReads.Read(ctx, c.folders, hp), nil
}

// ErrBranchChanged is a planned branch to start whose worktree, looked at again, is no
// longer there or names another branch than the one shown.
var ErrBranchChanged = i18n.Errorf(tBranchChanged)

// CheckPlanned looks again (design.md 4.2 の 1) at the worktree dir (relative to the
// registered repository name) under the folder's worktrees' place, as the planned
// branches are read: nil only when it still checks out and names branch, whole.
func (c *Cross) CheckPlanned(ctx context.Context, name, dir, branch string) error {
	reg, err := c.folders.Load(ctx)
	if err != nil {
		return err
	}
	if why := plannedRefused(reg); why != "" {
		return errors.New(why)
	}
	found := false
	for _, r := range reg.Repos {
		found = found || r.Name == name
	}
	if !found {
		return ErrNoPlannedPlace
	}
	w, err := c.folders.Worktrees(ctx, name, reg.Worktrees)
	if err != nil {
		return err
	}
	for _, t := range w.List {
		if t.Dir == dir {
			if t.Branch == branch {
				return nil
			}
			break
		}
	}
	return ErrBranchChanged
}

// SetWorktrees sets where the folder's registered repositories keep their worktrees
// (the user only, the TUI's p): "" sets none.
func (c *Cross) SetWorktrees(ctx context.Context, by actor.Actor, dir string) error {
	if err := actor.Check(by, actor.OpRegisterRepo); err != nil {
		return err
	}
	return c.folders.SetWorktrees(ctx, dir)
}

// StatusPlannedReader reads the planned branches of a status.
type StatusPlannedReader interface {
	Planned(ctx context.Context) readmodel.StatusPlanned
}

// PlannedReaderFunc makes a function a StatusPlannedReader.
type PlannedReaderFunc func(ctx context.Context) readmodel.StatusPlanned

func (f PlannedReaderFunc) Planned(ctx context.Context) readmodel.StatusPlanned { return f(ctx) }

// WithPlanned gives the status the reader of its planned branches (ReadWith with
// Planned).
func (s *Status) WithPlanned(r StatusPlannedReader) *Status {
	s.planned = r
	return s
}

// readPlanned reads the planned branches alongside the stores, at most allMax.
func (s *Status) readPlanned(ctx context.Context) <-chan readmodel.StatusPlanned {
	ch := make(chan readmodel.StatusPlanned, 1)
	if s.planned == nil {
		ch <- readmodel.PlannedNotRead(ErrNoPlannedPlace.Error())
		return ch
	}
	go func() {
		ctx, cancel := context.WithTimeout(ctx, s.allMax)
		defer cancel()
		res := make(chan readmodel.StatusPlanned, 1)
		go func() { res <- s.planned.Planned(ctx) }()
		select {
		case p := <-res:
			ch <- p
		case <-ctx.Done():
			ch <- readmodel.PlannedNotRead(statusTimeout())
		}
	}()
	return ch
}
