package readmodel

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/review"
)

// A layer says the viewer's own approval (stacked-prs tasks 4b.5) only of another person's
// open pull request taken in: not of one's own, of one not taken in, nor of one merged.
func TestStackLayerYours(t *testing.T) {
	t.Parallel()
	theirs := func(n int, head, base string) StackEntry {
		return StackEntry{Title: "t", PRState: review.PROpen, ViewerApproved: true,
			Node: review.StackNode{ChangeID: chgID(n), Number: n, Head: head, Base: base}}
	}
	yours := func(e []StackEntry, from, n int) string {
		t.Helper()
		s := StacksOf(e)[chgID(from)]
		if s == nil {
			t.Fatalf("no stack of %d", from)
		}
		for _, l := range s.Layers {
			if l.Number == n {
				return l.Yours
			}
		}
		t.Fatalf("no layer %d: %+v", n, s.Layers)
		return ""
	}
	e := []StackEntry{theirs(1, "a", "main"), theirs(2, "b", "a")}
	e[1].ViewerApproved = false
	if got := yours(e, 2, 1); got != StackYoursApproved {
		t.Errorf("the layer approved: %q", got)
	}
	if got := yours(e, 2, 2); got != "" {
		t.Errorf("the layer not approved: %q", got)
	}
	b, err := json.Marshal(StacksOf(e)[chgID(2)])
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(string(b), `"yours":"approved"`) != 1 {
		t.Errorf("the JSON says it not once: %s", b)
	}
	// One's own layer, whatever the entry says.
	mine := []StackEntry{theirs(1, "a", "main"), theirs(2, "b", "a")}
	mine[0].Mine, mine[1].Mine = true, true
	if got := yours(mine, 2, 1); got != "" {
		t.Errorf("one's own layer: %q", got)
	}
	// One merged: its review is over.
	merged := []StackEntry{theirs(1, "a", "main"), theirs(2, "b", "a")}
	merged[0].PRState = review.PRMerged
	if s := StacksOf(merged)[chgID(2)]; s != nil {
		for _, l := range s.Layers {
			if l.Number == 1 && l.Yours != "" {
				t.Errorf("a merged layer: %q", l.Yours)
			}
		}
	}
	// A pull request not taken in: nothing was read of it.
	listed := []StackEntry{theirs(1, "a", "main"), theirs(2, "b", "a")}
	listed[0].Node.ChangeID = ""
	if got := yours(listed, 2, 1); got != "" {
		t.Errorf("a layer not taken in: %q", got)
	}
}
