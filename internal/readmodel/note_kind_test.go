package readmodel

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

// #103: the notes of a status's reviews carry kinds of their sets, so that an agent can
// tell them apart without reading the texts (which follow the display's language).
func TestReviewsNoteKinds(t *testing.T) {
	others := Others{
		Notes: []RepoNote{
			{Repo: "a", Kind: NoteUnreadable, Text: "x"},
			{Repo: "b", Kind: NoteMore, Text: "x"},
			{Repo: "acme", Kind: NoteOwnerCut, Text: "x"},
			{Repo: "c", Kind: "boss\x1b", Text: "x"}, // of no known kind
		},
		DirectNote: "d", DirectNoteKind: NoteScopes,
		TeamNote: "t", TeamNoteKind: NoteFailed,
		MineFork: map[string]int{"api": 1}, MinePartial: true, MineNote: "m",
		Mine: []MinePR{{Repo: "web", Number: 1}}, // web's store is not known: unconfirmed
	}
	r := ReviewsOf(others, nil)
	var kinds []string
	for _, n := range r.Notes {
		kinds = append(kinds, n.Kind)
	}
	if got := strings.Join(kinds, ","); got != "unreadable,more,owner_cut,unreadable" {
		t.Errorf("notes' kinds = %s", got)
	}
	kinds = nil
	for _, n := range r.MineNotes {
		kinds = append(kinds, n.Kind)
	}
	if got := strings.Join(kinds, ","); got != "unconfirmed,fork,partial,failed" {
		t.Errorf("mine notes' kinds = %s", got)
	}
	if r.DirectNoteKind != NoteScopes || r.TeamNoteKind != NoteFailed {
		t.Errorf("direct kind = %q, team kind = %q", r.DirectNoteKind, r.TeamNoteKind)
	}

	b, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"direct_note_kind":"scopes"`, `"team_note_kind":"failed"`, `"kind":"owner_cut"`, `"kind":"partial"`} {
		if !strings.Contains(string(b), want) {
			t.Errorf("JSON lacks %s: %s", want, b)
		}
	}
}

// #103: a note's kind of no known value, or a note without a kind, is given its set's
// first; a search's kind is "" when its note is.
func TestReviewsNoteKindFallback(t *testing.T) {
	r := ReviewsOf(Others{DirectNote: "d", DirectNoteKind: "other", TeamNoteKind: NoteScopes}, nil)
	if r.DirectNoteKind != NoteFailed {
		t.Errorf("direct kind = %q, want failed", r.DirectNoteKind)
	}
	if r.TeamNote != "" || r.TeamNoteKind != "" {
		t.Errorf("team note = %q, kind = %q, want both empty", r.TeamNote, r.TeamNoteKind)
	}
	r = ReviewsOf(Others{}, nil)
	b, _ := json.Marshal(r)
	if !strings.Contains(string(b), `"direct_note_kind":""`) || !strings.Contains(string(b), `"team_note_kind":""`) {
		t.Errorf("kinds not there when empty: %s", b)
	}
}

// Every key of a status's reviews is in the table of docs/cli.md and docs/en/cli.md, and
// the kinds' values are named there.
func TestReviewsKeysInDocs(t *testing.T) {
	values := []string{NoteUnreadable, NoteMore, NoteOwnerCut, NoteUnconfirmed, NoteFork, NotePartial, NoteFailed, NoteScopes}
	for _, path := range []string{"../../docs/cli.md", "../../docs/en/cli.md"} {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		doc := string(data)
		for _, k := range reviewsKeys {
			if strings.Count(k, ".") != 1 {
				continue
			}
			if !strings.Contains(doc, "`"+k+"`") && !strings.Contains(doc, "`"+k+"[]`") {
				t.Errorf("%s does not name %s", path, k)
			}
		}
		for _, v := range values {
			if !strings.Contains(doc, "`"+v+"`") {
				t.Errorf("%s does not name the kind %s", path, v)
			}
		}
	}
}
