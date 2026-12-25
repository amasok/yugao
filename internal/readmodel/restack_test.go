package readmodel

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/review"
)

// What is to be stacked again, from the store's values only (openspec/changes/archive/2026-12-25-stacked-prs
// design-tui.md 7 章, tasks 6.1・6.6): the five reasons, the lower head that was never
// recorded, and whose layers are in it.

// restackEntries are one's own a on main, b on a, c on b, each on the layer under it.
func restackEntries() []StackEntry {
	e := []StackEntry{mineLayer(1, "a", "main", oidA, ""), mineLayer(2, "b", "a", oidB, oidA), mineLayer(3, "c", "b", oidC, oidB)}
	e[0].BaseOID = oidD
	return e
}

func positions(r *StackRestack) []int {
	var out []int
	for _, l := range r.Layers {
		out = append(out, l.Position)
	}
	return out
}

func TestRestackReasons(t *testing.T) {
	t.Parallel()
	oidE, oidF := strings.Repeat("e", 40), strings.Repeat("f", 40)
	for _, tc := range []struct {
		name   string
		set    func(e []StackEntry) []StackEntry
		from   int // the change seen from
		reason string
		layers []RestackLayer
	}{
		{"lower added", func(e []StackEntry) []StackEntry { e[0].HeadOID = oidE; return e }, 2, review.StaleLowerAdded,
			[]RestackLayer{{Position: 2, Number: 2, Head: "b", Onto: "a", UnderOID: oidA}, {Position: 3, Number: 3, Head: "c", Onto: "b", UnderOID: oidB}}},
		{"lower rewritten", func(e []StackEntry) []StackEntry { e[0].HeadOID = oidE; e[1].UnderRewritten = true; return e }, 2, review.StaleLowerRewritten,
			[]RestackLayer{{Position: 2, Number: 2, Head: "b", Onto: "a", UnderOID: oidA}, {Position: 3, Number: 3, Head: "c", Onto: "b", UnderOID: oidB}}},
		{"lower landed", func(e []StackEntry) []StackEntry {
			// a went into the trunk squashed: b is on main now, and still carries a's commits.
			e[1].Node.Base, e[1].BaseOID = "main", oidF
			return e[1:]
		}, 2, review.StaleLowerLanded,
			[]RestackLayer{{Position: 1, Number: 2, Head: "b", Onto: "main", UnderOID: oidA}, {Position: 2, Number: 3, Head: "c", Onto: "b", UnderOID: oidB}}},
		{"unknown lower", func(e []StackEntry) []StackEntry { e[1].UnderOID, e[0].HeadOID = "", oidE; return e }, 2, review.StaleUnknownLower,
			[]RestackLayer{{Position: 2, Number: 2, Head: "b", Onto: "a"}, {Position: 3, Number: 3, Head: "c", Onto: "b", UnderOID: oidB}}},
		{"trunk moved", func(e []StackEntry) []StackEntry {
			for i := range e {
				e[i].Node.Stack = review.StackRef{Number: 9, Position: i + 1, Size: 3}
			}
			e[0].MergeState = review.MergeStateBehind
			return e
		}, 1, review.StaleTrunkMoved,
			[]RestackLayer{{Position: 1, Number: 1, Head: "a", Onto: "main", UnderOID: oidD}, {Position: 2, Number: 2, Head: "b", Onto: "a", UnderOID: oidA},
				{Position: 3, Number: 3, Head: "c", Onto: "b", UnderOID: oidB}}},
	} {
		s := StacksOf(tc.set(restackEntries()))[chgID(tc.from)]
		if s == nil || s.Restack == nil {
			t.Errorf("%s: nothing to stack again: %+v", tc.name, s)
			continue
		}
		if s.Restack.Reason != tc.reason || !reflect.DeepEqual(s.Restack.Layers, tc.layers) {
			t.Errorf("%s:\n got %q %+v\nwant %q %+v", tc.name, s.Restack.Reason, s.Restack.Layers, tc.reason, tc.layers)
		}
	}
}

// Seen from a layer over the one to stack again, the same layers are told (the lowest
// first); from a layer under it, nothing is: that one stays as it is.
func TestRestackSeenFrom(t *testing.T) {
	t.Parallel()
	e := restackEntries()
	e[0].HeadOID = strings.Repeat("e", 40)
	stacks := StacksOf(e)
	if r := stacks[chgID(3)].Restack; r == nil || !reflect.DeepEqual(positions(r), []int{2, 3}) || r.Reason != review.StaleLowerAdded {
		t.Errorf("from the top: %+v", r)
	}
	if r := stacks[chgID(1)].Restack; r != nil {
		t.Errorf("from the layer that changed: %+v", r)
	}
	// Nothing changed: nothing is told, and the JSON has no key of it.
	s := StacksOf(restackEntries())[chgID(2)]
	if s.Restack != nil {
		t.Fatalf("nothing changed: %+v", s.Restack)
	}
	if b, err := json.Marshal(s); err != nil || strings.Contains(string(b), "restack") {
		t.Errorf("JSON of a stack with nothing to stack again: %s (%v)", b, err)
	}
	b, err := json.Marshal(stacks[chgID(2)].Restack)
	if want := `{"reason":"lower_added","layers":[{"position":2,"number":2,"head":"b","onto":"a","under_oid":"` + oidA +
		`"},{"position":3,"number":3,"head":"c","onto":"b","under_oid":"` + oidB + `"}]}`; err != nil || string(b) != want {
		t.Errorf("JSON:\n got %s\nwant %s (%v)", b, want, err)
	}
}

// Another person's layer is never in it: not the one seen from, not one that is to be
// stacked again under one's own, and not one over one's own (nor one's own over that).
func TestRestackLeavesOthersLayers(t *testing.T) {
	t.Parallel()
	oidE := strings.Repeat("e", 40)
	// Theirs in the middle, stale; one's own on top of it is not stale itself.
	e := restackEntries()
	e[0].HeadOID, e[1].Mine = oidE, false
	stacks := StacksOf(e)
	for _, n := range []int{1, 2, 3} {
		if r := stacks[chgID(n)].Restack; r != nil {
			t.Errorf("their stale layer, seen from %d: %+v", n, r)
		}
	}
	// One's own stale layer with theirs over it, and one's own over that: only the first.
	e = append(restackEntries(), mineLayer(4, "d", "c", strings.Repeat("9", 40), oidC))
	e[0].HeadOID, e[2].Mine = oidE, false
	stacks = StacksOf(e)
	if r := stacks[chgID(2)].Restack; r == nil || !reflect.DeepEqual(positions(r), []int{2}) {
		t.Errorf("theirs over one's own: %+v", r)
	}
	if r := stacks[chgID(3)].Restack; r != nil {
		t.Errorf("seen from their layer: %+v", r)
	}
	if r := stacks[chgID(4)].Restack; r == nil || !reflect.DeepEqual(positions(r), []int{2}) {
		t.Errorf("seen from one's own over theirs: %+v", r)
	}
	// A pull request not taken in (no change here) is nobody's to rebase here.
	e = restackEntries()
	e[0].HeadOID = oidE
	e[1].Mine, e[1].Unread, e[1].Node.ChangeID = false, true, ""
	if r := StacksOf(e)[chgID(3)].Restack; r != nil {
		t.Errorf("over a pull request not taken in: %+v", r)
	}
}

// An object id that is not one is told as none (the command then puts every commit again).
func TestRestackUnderNotAnOID(t *testing.T) {
	t.Parallel()
	e := restackEntries()
	e[0].HeadOID, e[1].UnderOID = strings.Repeat("e", 40), "$(reboot)"
	r := StacksOf(e)[chgID(2)].Restack
	if r == nil || r.Layers[0].UnderOID != "" {
		t.Errorf("%+v", r)
	}
}
