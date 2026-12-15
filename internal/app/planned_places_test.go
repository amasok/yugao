package app

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/amasok/yugao/internal/domain/actor"
)

// The places of a registered repository's worktrees (openspec/changes/archive/2026-12-15-mcp-repos-bare
// design.md 1・2 章・3.1).

func TestPlannedPlaces(t *testing.T) {
	t.Parallel()
	reg := Registration{Worktrees: ".w"}
	for _, c := range []struct {
		r    RegisteredRepo
		want []string
	}{
		{RegisteredRepo{}, []string{".w"}},
		{RegisteredRepo{Worktrees: []string{".a"}}, []string{".a"}},
		{RegisteredRepo{Form: FormBare}, []string{"."}},
		{RegisteredRepo{Form: FormBare, Worktrees: []string{".", "/abs"}}, []string{".", "/abs"}},
		{RegisteredRepo{Form: FormBare, NeedsPlace: true}, nil},
		{RegisteredRepo{Form: FormBare, NeedsPlace: true, Worktrees: []string{"/a", "/b"}}, []string{"/a", "/b"}},
	} {
		if got := plannedPlaces(reg, c.r); !slices.Equal(got, c.want) {
			t.Errorf("%+v: %q, want %q", c.r, got, c.want)
		}
	}
	if got := plannedPlaces(Registration{}, RegisteredRepo{}); got != nil {
		t.Errorf("no default: %q", got)
	}
	if !(Registration{Repos: []RegisteredRepo{{Worktrees: []string{".a"}}}}).HasPlanned() {
		t.Error("HasPlanned with a place of an entry")
	}
}

// placeSetter records the places written and checked.
type placeSetter struct {
	*fakeFolders
	set, checked [][]string
	check        PlaceCheck
	err          error
}

func (s *placeSetter) CheckRepoWorktrees(_ context.Context, _ string, places []string) (PlaceCheck, error) {
	s.checked = append(s.checked, places)
	return s.check, s.err
}

func (s *placeSetter) SetRepoWorktrees(_ context.Context, _ string, places []string) error {
	s.set = append(s.set, places)
	return nil
}

// SetRepoWorktrees refuses what does not fit the form (design.md 1 章 の表) and more than
// 8 places before anything is checked or written; the setter's check runs before the
// write.
func TestSetRepoWorktreesForms(t *testing.T) {
	t.Parallel()
	repos := []RegisteredRepo{
		{Key: "/n", Form: FormNormal},
		{Key: "/b", Form: FormBare},
		{Key: "/g", Form: FormBare, NeedsPlace: true},
	}
	nine := []string{"a", "b", "c", "d", "e", "f", "g", "h", "i"}
	for _, c := range []struct {
		key    string
		places []string
		want   error
	}{
		{"/n", []string{".a", ".b"}, ErrRepoPlaceForm},
		{"/n", []string{"/abs"}, ErrRepoPlaceForm},
		{"/g", []string{"/abs", ".rel"}, ErrRepoPlaceForm},
		{"/b", nine, ErrRepoPlaceMany},
		{"/b", []string{".a", ""}, ErrRepoPlaceMany},
		{"/gone", []string{".a"}, ErrRepoPlaceGone},
	} {
		s := &placeSetter{fakeFolders: &fakeFolders{reg: Registration{Repos: repos}}}
		c2 := NewCross(s, &headsOnly{}, nil, nil, SystemClock{})
		if err := c2.SetRepoWorktrees(context.Background(), actor.UserTUI, c.key, c.places); !errors.Is(err, c.want) {
			t.Errorf("%s %q: %v, want %v", c.key, c.places, err, c.want)
		}
		if len(s.set) != 0 || len(s.checked) != 0 {
			t.Errorf("%s %q: checked %q, written %q", c.key, c.places, s.checked, s.set)
		}
	}
	s := &placeSetter{fakeFolders: &fakeFolders{reg: Registration{Repos: repos}}}
	c := NewCross(s, &headsOnly{}, nil, nil, SystemClock{})
	if err := c.SetRepoWorktrees(context.Background(), actor.UserTUI, "/b", []string{".", ".wt", "/abs"}); err != nil {
		t.Fatal(err)
	}
	if len(s.checked) != 1 || len(s.set) != 1 || !slices.Equal(s.set[0], []string{".", ".wt", "/abs"}) {
		t.Errorf("checked %q, written %q", s.checked, s.set)
	}
	// One "" is none: the default again.
	if err := c.SetRepoWorktrees(context.Background(), actor.UserTUI, "/g", []string{""}); err != nil || s.set[1] != nil {
		t.Errorf("\"\": %v, written %q", err, s.set)
	}
	// The setter's refusal: nothing written.
	s.err = errors.New("refused")
	if err := c.SetRepoWorktrees(context.Background(), actor.UserTUI, "/b", []string{".x"}); err == nil || len(s.set) != 2 {
		t.Errorf("refused: %v, written %q", err, s.set)
	}
	// An agent may neither check nor set.
	if _, err := c.CheckRepoWorktrees(context.Background(), actor.AgentMCP("x"), "/b", []string{".x"}); err == nil {
		t.Error("an agent checked places")
	}
}
