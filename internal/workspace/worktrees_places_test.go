//go:build !windows

package workspace

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
	"github.com/amasok/yugao/internal/xdg"
)

// Looking for worktrees in several places (openspec/changes/archive/2026-12-15-mcp-repos-bare design.md
// 3 章): a bare repository of form 1 at P, its worktrees main and feat right under P, and
// infra-wt-side in P's parent beside other repositories.

type placesFixture struct {
	b      *gitfixture.Bare
	parent string // P's parent
}

func newPlaces(t *testing.T) *placesFixture {
	t.Helper()
	b := gitfixture.NewBare(t, gitfixture.FormDotGit)
	parent := filepath.Dir(b.Dir)
	b.WorktreeDir = parent
	b.AddWorktree("proj-wt-side", "side", true)
	b.WorktreeDir = b.Dir
	// Another normal repository, a plain folder and another bare repository's worktree in
	// the parent: none is a candidate, none is counted.
	if err := os.MkdirAll(filepath.Join(parent, "other", ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(parent, "plain"), 0o755); err != nil {
		t.Fatal(err)
	}
	o := gitfixture.NewBare(t, gitfixture.FormDotGit)
	o.WorktreeDir = parent
	o.AddWorktree("aaa-other-wt", "other-x", true)
	return &placesFixture{b: b, parent: parent}
}

func (x *placesFixture) find(t *testing.T, places Places) Worktrees {
	t.Helper()
	w, err := repoWorktrees(x.b.Dir, places, os.Getenv("HOME"), xdg.ConfigDir(env.OS()))
	if err != nil {
		t.Fatal(err)
	}
	return w
}

func TestWorktreesPlacesParent(t *testing.T) {
	t.Parallel()
	x := newPlaces(t)
	if got := branches(x.find(t, nil)); got != "feat=feat/x,main=main" {
		t.Errorf("no place: %q", got)
	}
	w := x.find(t, Places{x.parent})
	side := filepath.Join(x.parent, "proj-wt-side")
	if got := branches(w); got != "feat=feat/x,main=main,"+side+"=side" {
		t.Errorf("with the parent: %q", got)
	}
	if w.Excluded != 0 || w.NoBranch != 0 || w.More != 0 || w.Unusable != 0 {
		t.Errorf("counted: %+v", w)
	}
}

// The same folder written as "." and as P's path is looked in once.
func TestWorktreesPlacesSameFolderOnce(t *testing.T) {
	t.Parallel()
	x := newPlaces(t)
	if got := branches(x.find(t, Places{".", x.b.Dir})); got != "feat=feat/x,main=main" {
		t.Errorf("got %q", got)
	}
}

// A place that is a link is left out alone and counted; the others are looked in.
func TestWorktreesPlacesLinkLeftOut(t *testing.T) {
	t.Parallel()
	x := newPlaces(t)
	link := filepath.Join(t.TempDir(), "link")
	if real, err := filepath.EvalSymlinks(filepath.Dir(link)); err == nil {
		link = filepath.Join(real, "link")
	}
	if err := os.Symlink(x.parent, link); err != nil {
		t.Fatal(err)
	}
	w := x.find(t, Places{link, x.parent})
	if w.Unusable != 1 || !strings.Contains(branches(w), "=side") {
		t.Errorf("w = %+v", w)
	}
}

// The forms the places do not fit: the normal form with two or an absolute one, form 3
// with a relative one.
func TestWorktreesPlacesWrongForm(t *testing.T) {
	t.Parallel()
	n := gitfixture.NewBare(t, gitfixture.FormNameGit)
	if _, err := repoWorktrees(n.Dir, Places{"rel"}, os.Getenv("HOME"), ""); err == nil {
		t.Error("form 3 took a relative place")
	}
	r := gitfixture.New(t)
	for _, ps := range []Places{{".a", ".b"}, {filepath.Dir(r.Dir)}} {
		if _, err := repoWorktrees(r.Dir, ps, os.Getenv("HOME"), ""); err == nil {
			t.Errorf("the normal form took %q", ps)
		}
	}
}

func TestCheckPlaces(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	cfg := filepath.Join(base, "config", "yugao")
	state := filepath.Join(base, "state", "yugao")
	home := filepath.Join(base, "home")
	abs := filepath.Join(base, "work")
	nine := Places{"a", "b", "c", "d", "e", "f", "g", "h", "i"}
	for _, c := range []struct {
		form   Form
		places Places
		want   error // nil, ErrPlaceMany, ErrPlaceForm, or errAny
	}{
		{FormNormal, nil, nil},
		{FormNormal, Places{".worktrees"}, nil},
		{FormNormal, Places{".a", ".b"}, ErrPlaceForm},
		{FormNormal, Places{abs}, ErrPlaceForm},
		{FormNormal, Places{"."}, ErrPlaceForm},
		{FormDotGit, Places{".", ".wt", abs}, nil},
		{FormDotGit, nine, ErrPlaceMany},
		{FormDotGit, Places{".wt", ""}, errAny},
		{FormDotGit, Places{"../x"}, errAny},
		{FormNameGit, Places{abs}, nil},
		{FormNameGit, Places{".wt"}, ErrPlaceForm},
		{FormNameGit, Places{home}, errAny},
		{FormNameGit, Places{cfg}, errAny},
		{FormNameGit, Places{filepath.Join(cfg, "x")}, errAny},
		{FormNameGit, Places{base}, errAny},                        // holds the settings' folder
		{FormDotBare, Places{filepath.Dir(state)}, errAny},         // holds the state folder
		{FormDotBare, Places{filepath.Join(state, "wts")}, errAny}, // inside the state folder
	} {
		err := CheckPlaces(c.form, c.places, home, cfg, state)
		switch {
		case c.want == nil && err != nil:
			t.Errorf("%v %q: %v", c.form, c.places, err)
		case c.want == errAny && err == nil:
			t.Errorf("%v %q: accepted", c.form, c.places)
		case c.want != nil && c.want != errAny && !errors.Is(err, c.want):
			t.Errorf("%v %q: %v, want %v", c.form, c.places, err, c.want)
		}
	}
}

var errAny = errors.New("any error")
