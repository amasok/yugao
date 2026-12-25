package main

import (
	"context"
	"errors"
	"os"
	"slices"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/cli"
	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/localsock"
	"github.com/amasok/yugao/internal/tui"
	"github.com/amasok/yugao/internal/tuiopen"
	"github.com/amasok/yugao/internal/wire"
	"github.com/amasok/yugao/internal/xdg"
)

// The TUI leaves a work tree that a merge's cleanup removes (#258, openspec/changes/
// archive/2026-12-23-pr-followup design-merge.md 3.8): the view ends (tui.ErrMove), the repository is opened
// again in its main work tree (a bare one's dashboard), the process works there from then
// on, and the view opens again and goes on with the cleanup.

// treeDesk knows which work trees are open in a yugao TUI: this one's (trees), and the
// others' by their sockets.
type treeDesk struct {
	dir, home string // the folder of the sockets, and the mark of this environment
	trees     *tui.Remote
}

// newTreeDesk is made before the process may leave its folder (localsock.HomeMark).
func newTreeDesk(e env.Env) *treeDesk {
	return &treeDesk{dir: tuiopen.Dir(xdg.StateDir(e)), home: localsock.HomeMark(e), trees: tui.NewRemote()}
}

// openAt reports whether a TUI may have the work tree of the real path open.
func (d *treeDesk) openAt(ctx context.Context, path string) bool {
	return slices.Contains(d.trees.Where(), path) || tuiopen.OpenAt(ctx, d.dir, d.home, tuiopen.WorktreeMark(d.home, path))
}

// treeCleanup is a screen's cleanup: leaving its work tree takes the mark off it too.
type treeCleanup struct {
	*app.Cleanup
	closed func()
}

func (c treeCleanup) Left() {
	c.closed()
	c.Cleanup.Left()
}

// treeOptions are repoOptions of a screen that has s's work tree open, till close closes s.
func treeOptions(s *wire.Services, theme screenOptions) (o tui.Options, close func() error) {
	o = repoOptions(s, theme)
	closed := func() {}
	if theme.desk != nil {
		closed = theme.desk.trees.OpenTree(s.Top())
	}
	if s.Cleanup != nil {
		o.Cleanup = treeCleanup{Cleanup: s.Cleanup, closed: closed}
	}
	return o, func() error {
		closed()
		return s.Close()
	}
}

// tuiRun is one run of `yugao tui`, over the places it moves to.
type tuiRun struct {
	theme    screenOptions
	settings []wire.Option
	// noArtifacts: [github] artifacts = false. The dashboard has none waiting then (#387).
	noArtifacts bool
	// serve makes the TUI's socket, once, right before its first view.
	serve  func() error
	srv    *tuiopen.Server // (nil: none)
	served bool
	closes []func() error
}

// tuiPlace is where the TUI is: the view of place, with the repository it is in (s nil:
// none).
type tuiPlace struct {
	place wire.Place
	cs    *wire.CrossServices // nil: the repository's screen alone
	s     *wire.Services
	here  *tui.HereRepo
}

func (r *tuiRun) close() {
	for _, f := range slices.Backward(r.closes) {
		f()
	}
	if r.srv != nil {
		r.srv.Close()
	}
}

// open opens the TUI's place in dir.
func (r *tuiRun) open(ctx context.Context, dir string, place wire.Place) (tuiPlace, error) {
	at := tuiPlace{place: place}
	var err error
	if place.Cross {
		at.cs, err = wire.OpenCross(ctx, place.Folder, wire.WithEnv(r.theme.env), wire.WithArtifacts(!r.noArtifacts))
		return at, err
	}
	// Inside a repository: its screen made in dir as before, run behind its screen 2
	// (openspec/changes/archive/2026-12-15-cross-repo-first design-inrepo.md 1 章).
	if at.s, err = wire.Open(ctx, dir, r.settings...); err != nil {
		return at, err
	}
	r.closes = append(r.closes, at.s.Close)
	if at.cs, err = wire.OpenCrossHere(ctx, place.Folder, at.s, wire.WithEnv(r.theme.env), wire.WithArtifacts(!r.noArtifacts)); err != nil {
		// Its folder may not be read as an entry (a link, another user's, a form not
		// known): its screen as before, with no socket (--lane cannot be kept).
		at.cs = nil
	}
	return at, nil
}

// show runs the view at the place at till the user quits, or it is to leave (tui.ErrMove).
func (r *tuiRun) show(ctx context.Context, at *tuiPlace, notes []string, moved *tui.Moved) error {
	if at.cs == nil {
		if r.theme.lane != "" {
			return &cli.ExitError{Code: 1, Err: i18n.Errorf(tTUILaneOneRepo)}
		}
		if at.s.Cleanup != nil {
			at.s.Cleanup.Stay() // (one screen, which cannot go elsewhere)
		}
		o, _ := treeOptions(at.s, r.theme)
		o.StartNotes = notes
		return tui.Run(ctx, o)
	}
	if !r.served {
		if err := r.serve(); err != nil {
			return err
		}
		r.served = true
	}
	if at.s != nil && at.here == nil {
		o, _ := treeOptions(at.s, r.theme)
		at.here = &tui.HereRepo{Key: at.cs.HereKey(), Options: o, Registered: at.cs.HereRegistered}
	}
	// The stores are migrated on opening by the first view only (store-auto-migrate
	// design.md 3 章): not again by the one opened after leaving a work tree.
	theme := r.theme
	r.theme.autoMigrate = false
	return runCross(ctx, at.cs, at.place, theme, at.here, notes, moved, r.settings...)
}

// move opens the TUI elsewhere than in from's work tree, and leaves that. When it cannot,
// the TUI stays, and so does the work tree.
func (r *tuiRun) move(ctx context.Context, from tuiPlace) (tuiPlace, *tui.Moved) {
	mv := from.here.Leaving()
	next, err := r.elsewhere(ctx, from.s.Elsewhere())
	if err != nil {
		from.s.Cleanup.Stay()
		mv.Failed = err
		return from, mv
	}
	if r.srv != nil {
		r.srv.SetFolder(next.place.Folder)
	}
	mv.Cleanup.Left()
	return next, mv
}

var errNoMainTree = errors.New("no main work tree")

// elsewhere opens the TUI at dir and makes it the process's working directory.
func (r *tuiRun) elsewhere(ctx context.Context, dir string) (tuiPlace, error) {
	if dir == "" {
		return tuiPlace{}, errNoMainTree
	}
	place, err := wire.LocateTUI(ctx, dir, wire.WithEnv(r.theme.env))
	if err != nil {
		return tuiPlace{}, err
	}
	next, err := r.open(ctx, dir, place)
	if err != nil {
		return tuiPlace{}, err
	}
	if next.cs == nil {
		return tuiPlace{}, errNoMainTree
	}
	return next, os.Chdir(dir)
}

// run shows the view at the place at, and again wherever it moves to.
func (r *tuiRun) run(ctx context.Context, at tuiPlace, notes []string) error {
	var moved *tui.Moved
	for {
		err := r.show(ctx, &at, notes, moved)
		if !errors.Is(err, tui.ErrMove) {
			return err
		}
		at, moved = r.move(ctx, at)
		// What it was started with is done.
		r.theme.start, r.theme.remoteNotice, notes = tui.StartAt{}, "", nil
	}
}
