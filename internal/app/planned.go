package app

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// The planned branches (openspec/changes/cross-planned design.md 2・3・5 章): the
// worktrees under the place the user set for a folder (folders.toml's worktrees) of each
// registered repository, whose branch has no change of one's own in the repository's
// store. The store is opened only from the registered repository's .git, only to read; no
// git runs and GitHub is not asked. The TUI, `status --planned` and get_status {planned}
// read them the same way.

// shownWorktree is how a worktree's folder dir is shown and printed: as it is when
// relative to the repository, its name alone when absolute (form 3's place). An absolute
// path is never shown (it may hold the home folder's path); the TUI opens dir itself
// (readmodel.PlannedRow.Open).
func shownWorktree(dir string) string {
	if filepath.IsAbs(dir) || strings.HasPrefix(dir, "/") || strings.HasPrefix(dir, `\`) {
		return filepath.Base(dir)
	}
	return dir
}

// Worktree is a worktree of a registered repository: its folder relative to the
// repository (absolute for form 3, name.git, whose place is an absolute path) and the
// branch its HEAD names.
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
	// Unusable is how many places written were left out (a link, another's, unreadable;
	// openspec/changes/archive/2026-12-15-mcp-repos-bare design.md 3 章 の 2).
	Unusable int
	// Head is the branch a bare repository's G/HEAD names ("" for the normal form, or
	// when it could not be read): its worktree stands for the main work tree and is not a
	// planned PR (openspec/changes/archive/2026-12-14-ghq-anywhere design-bare.md 3 章).
	Head string
}

// PlannedRegistry is the registration (with its worktrees' place) and the worktrees of a
// registered repository (workspace).
type PlannedRegistry interface {
	Load(ctx context.Context) (Registration, error)
	Worktrees(ctx context.Context, key string, places []string) (Worktrees, error)
}

// HeadsPeeker reads a registered repository's store only to read, as Peeker does, and in
// the same transaction which of heads one's own changes have as their head.
type HeadsPeeker interface {
	PeekHeads(ctx context.Context, key string, heads []string) (readmodel.CrossRepo, map[string]bool, error)
}

// ErrNoPlannedPlace is planned branches with nowhere to look: no registration, or no
// worktrees' place set for it.
var ErrNoPlannedPlace = i18n.Errorf(tNoPlannedPlace)

// ErrPlannedRunning is a reading of the planned branches asked for while one runs.
var ErrPlannedRunning = i18n.Errorf(tPlannedRunning)

// plannedRepoWait bounds the wait for one repository: its worktrees (a second) and its
// store (a FIFO put in place of it never comes back). PlannedReads.wait changes it.
const plannedRepoWait = crossPeekWait + time.Second

// plannedRepoRunning is the note of a repository whose reading, given up on (out of
// time), still runs: another is not begun beside it.
func plannedRepoRunning() string { return tReading.In(i18n.Default()) }

// PlannedReads marks the repositories whose planned branches are being read, so that a
// reading given up on (out of time, its worktrees or store never coming back) is not
// joined by another of the same repository at every reading. The zero value is ready.
type PlannedReads struct {
	mu      sync.Mutex
	reading map[string]bool
	// wait bounds the wait for one repository (0: plannedRepoWait). The tests shorten it.
	wait time.Duration
}

// repoWait is how long one repository is waited for. A nil r waits plannedRepoWait.
func (r *PlannedReads) repoWait() time.Duration {
	if r == nil || r.wait <= 0 {
		return plannedRepoWait
	}
	return r.wait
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
func (r *PlannedReads) Read(ctx context.Context, reg PlannedRegistry, peeker HeadsPeeker) readmodel.StatusPlanned {
	return readPlanned(ctx, r, reg, peeker)
}

// Of is PlannedOf with r's marks.
func (r *PlannedReads) Of(ctx context.Context, reg PlannedRegistry, peeker HeadsPeeker, name string) readmodel.StatusPlanned {
	return plannedOf(ctx, r, reg, peeker, name)
}

// ReadPlanned reads the planned branches of every registered repository (CrossPeekers at
// once), in the registration's order.
func ReadPlanned(ctx context.Context, reg PlannedRegistry, peeker HeadsPeeker) readmodel.StatusPlanned {
	return readPlanned(ctx, nil, reg, peeker)
}

func readPlanned(ctx context.Context, reads *PlannedReads, regPort PlannedRegistry, peeker HeadsPeeker) readmodel.StatusPlanned {
	reg, err := regPort.Load(ctx)
	if err != nil {
		return readmodel.PlannedNotRead(err.Error())
	}
	if why := plannedRefused(reg); why != "" {
		return readmodel.PlannedNotRead(why)
	}
	type todo struct {
		idx  int
		repo RegisteredRepo
		dir  []string
	}
	var todos []todo
	out := make([]readmodel.PlannedRepo, len(reg.Repos))
	for i, r := range reg.Repos {
		out[i] = readmodel.PlannedRepo{Key: r.RepoKey(), Name: r.Name}
		if r.Duplicate || r.Form == FormMissing {
			continue
		}
		dir := plannedPlaces(reg, r)
		if len(dir) == 0 {
			continue
		}
		todos = append(todos, todo{idx: i, repo: r, dir: dir})
	}
	sem := make(chan struct{}, CrossPeekers)
	var wg sync.WaitGroup
	for _, td := range todos {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			out[td.idx] = plannedRepo(ctx, reads, regPort, peeker, td.repo, td.dir)
		}()
	}
	wg.Wait()
	return readmodel.StatusPlannedOf(out)
}

// PlannedOf reads the planned branches of the one registered repository key/name (a status
// run in the repository or one of its worktrees, the MCP server's).
func PlannedOf(ctx context.Context, reg PlannedRegistry, peeker HeadsPeeker, name string) readmodel.StatusPlanned {
	return plannedOf(ctx, nil, reg, peeker, name)
}

func plannedOf(ctx context.Context, reads *PlannedReads, regPort PlannedRegistry, peeker HeadsPeeker, name string) readmodel.StatusPlanned {
	reg, err := regPort.Load(ctx)
	if err != nil {
		return readmodel.PlannedNotRead(err.Error())
	}
	if why := plannedRefused(reg); why != "" {
		return readmodel.PlannedNotRead(why)
	}
	for _, r := range reg.Repos {
		if r.RepoKey() == name || r.Name == name {
			if r.Duplicate || r.Form == FormMissing {
				return readmodel.PlannedNotRead(ErrNoPlannedPlace.Error())
			}
			dir := plannedPlaces(reg, r)
			if len(dir) == 0 {
				return readmodel.PlannedNotRead(ErrNoPlannedPlace.Error())
			}
			return readmodel.StatusPlannedOf([]readmodel.PlannedRepo{plannedRepo(ctx, reads, regPort, peeker, r, dir)})
		}
	}
	return readmodel.PlannedNotRead(ErrNoPlannedPlace.Error())
}

// plannedRefused is why reg's planned branches are not read ("" when they are).
func plannedRefused(reg Registration) string {
	switch {
	case reg.Refused != "":
		return reg.Refused
	case !reg.HasPlanned():
		return ErrNoPlannedPlace.Error()
	}
	return ""
}

// plannedPlaces are where r's worktrees are looked for (openspec/changes/archive/2026-12-15-mcp-repos-bare
// design.md 3.1): its entry's places; else, for the bare forms 1 and 2, right under its
// folder ("."; [planned] is not theirs; they look there with places set too), none for
// form 3; else the registration's [planned] (none when it is not set).
func plannedPlaces(reg Registration, r RegisteredRepo) []string {
	switch {
	case len(r.Worktrees) > 0:
		return r.Worktrees
	case r.Form == FormBare && r.NeedsPlace:
		return nil
	case r.Form == FormBare:
		return []string{"."}
	case reg.Worktrees == "":
		return nil
	}
	return []string{reg.Worktrees}
}

// plannedRepo reads the planned branches of r in places dir, at most reads.repoWait(), not
// beside a reading of r (reads) given up on that still runs.
func plannedRepo(ctx context.Context, reads *PlannedReads, regPort PlannedRegistry, peeker HeadsPeeker, r RegisteredRepo, dir []string) readmodel.PlannedRepo {
	rk := r.RepoKey()
	if !reads.begin(rk) {
		return readmodel.PlannedRepo{Key: rk, Name: r.Name, Text: plannedRepoRunning()}
	}
	ctx, cancel := context.WithTimeout(ctx, reads.repoWait())
	defer cancel()
	ch := make(chan readmodel.PlannedRepo, 1)
	go func() {
		got := readPlannedRepo(ctx, regPort, peeker, r, dir)
		reads.end(rk) // before the answer: who has it may read again at once
		ch <- got
	}()
	select {
	case got := <-ch:
		return got
	case <-ctx.Done():
		return readmodel.PlannedRepo{Key: rk, Name: r.Name, Text: statusTimeout()}
	}
}

func readPlannedRepo(ctx context.Context, regPort PlannedRegistry, peeker HeadsPeeker, r RegisteredRepo, dir []string) readmodel.PlannedRepo {
	rk := r.RepoKey()
	out := readmodel.PlannedRepo{Key: rk, Name: r.Name}
	w, err := regPort.Worktrees(ctx, rk, dir)
	if err != nil {
		out.Text = tCannotReadOf.F(i18n.Default(), i18n.Message(i18n.Default(), err))
		return out
	}
	out.Excluded, out.NoBranch, out.More, out.Unusable = w.Excluded, w.NoBranch, w.More, w.Unusable
	if len(w.List) == 0 {
		return out
	}
	heads := make([]string, len(w.List))
	for i, t := range w.List {
		heads[i] = t.Branch
	}
	cr, mine, _ := peeker.PeekHeads(ctx, rk, heads)
	switch cr.Status {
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
		out.Text = cr.Reason.String()
		if out.Text == "" {
			out.Text = statusTimeout()
		}
		return out
	}
	for _, t := range w.List {
		if w.Head != "" && t.Branch == w.Head {
			continue // the bare repository's own branch (design-bare.md 3 章)
		}
		if !mine[t.Branch] {
			out.Rows = append(out.Rows, readmodel.PlannedRow{Key: rk, Repo: r.Name, Branch: termsafe.VisibleText(t.Branch),
				Worktree: termsafe.VisibleText(shownWorktree(t.Dir)), Open: termsafe.VisibleText(t.Dir)})
		}
	}
	return out
}

// Planned reads the planned branches of the registered repositories (the TUI's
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
	return c.plannedReads.Read(ctx, c.reg, hp), nil
}

// ErrBranchChanged is a planned branch to start whose worktree, looked at again, is no
// longer there or names another branch than the one shown.
var ErrBranchChanged = i18n.Errorf(tBranchChanged)

// CheckPlanned looks again (design.md 4.2 の 1) at the worktree dir (relative to the
// registered repository key) under the worktrees' place, as the planned branches are
// read: nil only when it still checks out and names branch, whole.
func (c *Cross) CheckPlanned(ctx context.Context, key, dir, branch string) error {
	reg, err := c.reg.Load(ctx)
	if err != nil {
		return err
	}
	if why := plannedRefused(reg); why != "" {
		return errors.New(why)
	}
	var target *RegisteredRepo
	for i := range reg.Repos {
		if reg.Repos[i].RepoKey() == key {
			target = &reg.Repos[i]
			break
		}
	}
	if target == nil || target.Duplicate || target.Form == FormMissing {
		return ErrNoPlannedPlace
	}
	wtDir := plannedPlaces(reg, *target)
	if len(wtDir) == 0 {
		return ErrNoPlannedPlace
	}
	w, err := c.reg.Worktrees(ctx, target.RepoKey(), wtDir)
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

// SetWorktrees sets where the registered repositories keep their worktrees (the user only,
// the TUI's p): "" sets none.
func (c *Cross) SetWorktrees(ctx context.Context, by actor.Actor, dir string) error {
	if err := actor.Check(by, actor.OpRegisterRepo); err != nil {
		return err
	}
	return c.reg.SetWorktrees(ctx, dir)
}

// RepoWorktreesSetter sets one registered repository's worktrees' place (the entry's
// worktrees). A Registry that has it lets the TUI's p set it.
type RepoWorktreesSetter interface {
	// CheckRepoWorktrees checks places for the repository key as it is found now
	// (workspace.CheckPlaces, openspec/changes/archive/2026-12-15-mcp-repos-bare design.md 2 章), and says
	// what saving them would change besides.
	CheckRepoWorktrees(ctx context.Context, key string, places []string) (PlaceCheck, error)
	SetRepoWorktrees(ctx context.Context, key string, places []string) error
}

// PlaceCheck is what saving places of worktrees would change besides them (design.md 2 章).
type PlaceCheck struct {
	// MCPOff: a place holds the way to config.toml, so the MCP server's [mcp] repos would no
	// longer be used.
	MCPOff bool
}

// MaxRepoPlaces is how many places of worktrees a repository may have
// (workspace.MaxPlaces).
const MaxRepoPlaces = 8

// ErrRepoPlaceForm is a place of the wrong kind for the repository: an absolute path is
// form 3's (name.git) only, and form 3 takes nothing else (design-bare.md 2.1,
// design-tui.md 4 章).
var ErrRepoPlaceForm = i18n.Errorf(tRepoPlaceForm)

// ErrRepoPlaceMany is more places than MaxRepoPlaces, or an empty one among them
// (openspec/changes/archive/2026-12-15-mcp-repos-bare design.md 2 章).
var ErrRepoPlaceMany = i18n.Errorf(tRepoPlaceMany, MaxRepoPlaces)

// ErrRepoPlaceGone is a place set for a repository no longer registered.
var ErrRepoPlaceGone = i18n.Errorf(tRepoPlaceGone)

// CheckRepoWorktrees checks places for the registered repository key before they are
// saved (the user only, the TUI's p): the same refusals as SetRepoWorktrees, and what
// saving them would change besides.
func (c *Cross) CheckRepoWorktrees(ctx context.Context, by actor.Actor, key string, places []string) (PlaceCheck, error) {
	if err := actor.Check(by, actor.OpRegisterRepo); err != nil {
		return PlaceCheck{}, err
	}
	s, ok := c.reg.(RepoWorktreesSetter)
	if !ok {
		return PlaceCheck{}, errOneRepo
	}
	if err := c.checkRepoPlaces(ctx, key, places); err != nil {
		return PlaceCheck{}, err
	}
	return s.CheckRepoWorktrees(ctx, key, places)
}

// checkRepoPlaces refuses places that do not fit the registered repository key as the
// registration says it is (design.md 1 章 の表): the repository's own place is checked
// again where it is written (RepoWorktreesSetter).
func (c *Cross) checkRepoPlaces(ctx context.Context, key string, places []string) error {
	if len(places) > MaxRepoPlaces || (len(places) > 1 && slices.Contains(places, "")) {
		return ErrRepoPlaceMany
	}
	reg, err := c.reg.Load(ctx)
	if err != nil {
		return err
	}
	found := false
	for _, r := range reg.Repos {
		if r.RepoKey() != key {
			continue
		}
		found = true
		for _, p := range places {
			switch {
			case p == "":
			case r.Form == FormBare && r.NeedsPlace && !filepath.IsAbs(p):
				return ErrRepoPlaceForm
			case r.Form != FormBare && (len(places) > 1 || filepath.IsAbs(p)):
				return ErrRepoPlaceForm
			}
		}
	}
	if !found {
		return ErrRepoPlaceGone // (taken out meanwhile: nothing would be written)
	}
	return nil
}

// SetRepoWorktrees sets where the worktrees of the registered repository key are (the user
// only, the TUI's p): places in order, none (or one "") taking the entry's value away (the
// default again). They are checked (CheckRepoWorktrees) before they are written.
func (c *Cross) SetRepoWorktrees(ctx context.Context, by actor.Actor, key string, places []string) error {
	if err := actor.Check(by, actor.OpRegisterRepo); err != nil {
		return err
	}
	s, ok := c.reg.(RepoWorktreesSetter)
	if !ok {
		return errOneRepo
	}
	if len(places) == 1 && places[0] == "" {
		places = nil
	}
	if err := c.checkRepoPlaces(ctx, key, places); err != nil {
		return err
	}
	if _, err := s.CheckRepoWorktrees(ctx, key, places); err != nil {
		return err
	}
	return s.SetRepoWorktrees(ctx, key, places)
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
