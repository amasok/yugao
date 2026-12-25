package app

import (
	"fmt"
	"slices"
	"testing"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// What is under a layer is followed to the trunk, past the layer it branches off and past
// where a long stack is cut for the screen (M2); a ring ends.
func TestDownFrom(t *testing.T) {
	t.Parallel()
	id := func(n int) string { return fmt.Sprintf("chg_%026d", n) }
	entry := func(n int, head, base string) readmodel.StackEntry {
		return readmodel.StackEntry{Mine: true, Node: review.StackNode{ChangeID: id(n), Head: head, Base: base}}
	}
	line := func(n int) []readmodel.StackEntry { // 1 is into main
		out := []readmodel.StackEntry{entry(1, "b1", "main")}
		for i := 2; i <= n; i++ {
			out = append(out, entry(i, fmt.Sprint("b", i), fmt.Sprint("b", i-1)))
		}
		return out
	}
	down := func(from int) (ids []string) {
		for i := from; i > 0; i-- {
			ids = append(ids, id(i))
		}
		return ids
	}
	for name, tc := range map[string]struct {
		entries []readmodel.StackEntry
		from    string
		want    []string
		trunk   string
	}{
		"a line":                {line(3), id(3), down(3), "main"},
		"from the middle":       {line(3), id(2), down(2), "main"},
		"in none":               {line(1), id(1), nil, ""},
		"a branch off":          {append(line(3), entry(4, "z2", "b2")), id(4), append([]string{id(4)}, down(2)...), "main"},
		"a branch off a branch": {append(line(3), entry(4, "z2", "b2"), entry(5, "z3", "z2"), entry(6, "z4", "z2")), id(6), append([]string{id(6), id(4)}, down(2)...), "main"},
		"one over the cut":      {line(review.MaxStackLayers + 1), id(review.MaxStackLayers + 1), down(review.MaxStackLayers + 1), "main"},
		"some over the cut":     {line(review.MaxStackLayers + 3), id(review.MaxStackLayers + 3), down(review.MaxStackLayers + 3), "main"},
		"cut twice":             {line(2*review.MaxStackLayers + 2), id(2*review.MaxStackLayers + 2), down(2*review.MaxStackLayers + 2), "main"},
	} {
		layers, trunk := downFrom(tc.entries, tc.from)
		var got []string
		for _, l := range layers {
			got = append(got, l.ChangeID)
		}
		if !slices.Equal(got, tc.want) || trunk.String() != tc.trunk {
			t.Errorf("%s: %q on %q\nwant %q", name, got, trunk, tc.want)
		}
	}
	ring := []readmodel.StackEntry{entry(1, "a", "c"), entry(2, "b", "a"), entry(3, "c", "b")}
	for n := 1; n <= 3; n++ {
		if layers, _ := downFrom(ring, id(n)); len(layers) > 4 {
			t.Errorf("a ring from %d: %d layers", n, len(layers))
		}
	}
}

// Only what stopped with a stack of GitHub's keeps the choice.
func TestKeepsStack(t *testing.T) {
	t.Parallel()
	op := func(stack bool) outbox.Op {
		return outbox.Op{PublishStack: &outbox.PublishStackPayload{Stack: stack, Layers: []outbox.PublishLayer{{ChangeID: "chg_a"}, {ChangeID: "chg_b"}}}}
	}
	for name, tc := range map[string]struct {
		stuck []outbox.Op
		id    review.ChangeID
		want  bool
	}{
		"stacked":         {[]outbox.Op{op(true)}, "chg_b", true},
		"not stacked":     {[]outbox.Op{op(false)}, "chg_b", false},
		"another change":  {[]outbox.Op{op(true)}, "chg_c", false},
		"a publish_pr":    {[]outbox.Op{{Kind: outbox.KindPush}}, "chg_b", false},
		"nothing stopped": {nil, "chg_b", false},
	} {
		if got := keepsStack(opsState{stuck: tc.stuck}, tc.id); got != tc.want {
			t.Errorf("%s: %v", name, got)
		}
	}
}
