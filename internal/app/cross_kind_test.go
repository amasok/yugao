package app

import (
	"context"
	"testing"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// #103: the notes of the others' reading carry their kinds, so that an agent can tell
// them apart without reading the texts (which follow the display's language).
func TestCrossOthersNoteKinds(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name                 string
		read                 review.OthersRead
		notes                map[string]string // repo → kind
		directKind, teamKind string
	}{
		{
			name: "unreadable and more",
			read: review.OthersRead{
				RepoErrs: map[string]string{"acme/r01": "forbidden"},
				RepoMore: map[string]int{"acme/r00": 7},
			},
			notes: map[string]string{"r01": readmodel.NoteUnreadable, "r00": readmodel.NoteMore},
		},
		{
			name:       "scopes",
			read:       review.OthersRead{DirectErr: "d", DirectScopes: true, TeamErr: "t", TeamScopes: true},
			directKind: readmodel.NoteScopes, teamKind: readmodel.NoteScopes,
		},
		{
			name:       "failed",
			read:       review.OthersRead{DirectErr: "d", TeamErr: "t"},
			directKind: readmodel.NoteFailed, teamKind: readmodel.NoteFailed,
		},
		{
			name:     "team only",
			read:     review.OthersRead{TeamErr: "t", TeamScopes: true},
			teamKind: readmodel.NoteScopes,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c, _, _, _, _ := crossFixture(2)
			c.others = funcOthers(func() (review.OthersRead, review.GitHubRate, error) {
				return tc.read, review.GitHubRate{}, nil
			})
			got, err := c.Others(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			kinds := map[string]string{}
			for _, n := range got.Notes {
				kinds[n.Repo] = n.Kind
			}
			if len(kinds) != len(tc.notes) {
				t.Errorf("notes = %+v", got.Notes)
			}
			for repo, k := range tc.notes {
				if kinds[repo] != k {
					t.Errorf("kind of %s = %q, want %q", repo, kinds[repo], k)
				}
			}
			if got.DirectNoteKind != tc.directKind || got.TeamNoteKind != tc.teamKind {
				t.Errorf("direct kind = %q, team kind = %q, want %q, %q", got.DirectNoteKind, got.TeamNoteKind, tc.directKind, tc.teamKind)
			}
		})
	}
}

// #103: the owner cut by the reading's query budget is said with the kind owner_cut.
func TestGatedOthersOwnerCutKind(t *testing.T) {
	t.Parallel()
	folders, others, gate, clock := reviewsFixture(
		RegisteredRepo{Name: "a", GitHub: "acme/a"}, RegisteredRepo{Name: "b", GitHub: "beta/b"})
	// Both owners take 1 + 1 + 2 queries (and one kept); acme alone fits in 4.
	g := NewGatedOthers(folders, others, gate, clock).WithQueryBudget(QueryBudget{Max: 4,
		Check: func(int) error { return nil }, Take: func(int) error { return nil }})
	got, err := g.Read(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Notes) != 1 || got.Notes[0].Repo != "beta" || got.Notes[0].Kind != readmodel.NoteOwnerCut {
		t.Errorf("notes = %+v", got.Notes)
	}
}
