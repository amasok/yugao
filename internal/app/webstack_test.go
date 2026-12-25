package app

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// The layers of a GitHub stack picked in the browser (openspec/changes/archive/2026-12-25-stacked-prs design.md
// 12 章の C).

// pickStack is a stack of four, the lowest three of which may go in and two do, each with a
// worktree; the third's is not chosen at first.
func pickStack() readmodel.MergePreview {
	pv := pickMerge()
	pv.Stack = &readmodel.MergeStack{Number: 900, Merging: 2, Max: 3}
	plan := &readmodel.CleanupPlan{In: 2}
	for n := 1; n <= 4; n++ {
		pv.Stack.Layers = append(pv.Stack.Layers, readmodel.MergeStackLayer{Number: n, HeadOID: strings.Repeat("a", 40)})
		plan.Items = append(plan.Items, readmodel.CleanupItem{Step: review.CleanupWorktree, Layer: n, Number: n, Can: n < 4, On: n < 3})
	}
	plan.Items = append(plan.Items, readmodel.CleanupItem{Step: review.CleanupBase, Can: true, On: true})
	pv.Cleanup = plan
	return pv
}

func choicesOf(pv readmodel.MergePreview) *readmodel.WebChoices {
	return readmodel.WebScreenOf(readmodel.ApprovalScreenIn{Kind: readmodel.ScreenMerge, Merge: &pv}, nil).Choices
}

// cleaned are the layers whose worktree goes.
func cleaned(pv readmodel.MergePreview) (out []int) {
	for i, it := range pv.Cleanup.Items {
		if it.Layer > 0 && pv.Cleanup.Chosen(i) {
			out = append(out, it.Layer)
		}
	}
	return out
}

func layersPick(v string) WebPick { return WebPick{What: PickLayers, Value: v} }

func TestLayersPicked(t *testing.T) {
	t.Parallel()
	off, on := WebPick{What: PickCleanup, Key: "worktree"}, WebPick{What: PickCleanup, Key: "worktree", On: true}
	for name, c := range map[string]struct {
		picks []WebPick
		in    int
		goes  []int
	}{
		"one fewer":                 {[]WebPick{layersPick("1")}, 1, []int{1}},
		"one more, its own not in":  {[]WebPick{layersPick("3")}, 3, []int{1, 2}},
		"chosen of all three":       {[]WebPick{layersPick("3"), on}, 3, []int{1, 2, 3}},
		"chosen of the two then":    {[]WebPick{on, layersPick("3")}, 3, []int{1, 2}},
		"put out, and one more":     {[]WebPick{off, layersPick("3")}, 3, nil},
		"put out, fewer, more":      {[]WebPick{off, layersPick("1"), layersPick("2")}, 2, nil},
		"fewer, and as it was then": {[]WebPick{layersPick("1"), layersPick("2")}, 2, []int{1, 2}},
	} {
		pv := pickStack()
		got, err := ApplyWebPicks(pv, picks(t, c.picks...))
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		m := got.(readmodel.MergePreview)
		if m.Stack.Merging != c.in || m.Cleanup.In != c.in || !reflect.DeepEqual(cleaned(m), c.goes) {
			t.Errorf("%s: %d in, %v go", name, m.Stack.Merging, cleaned(m))
		}
		if !reflect.DeepEqual(pv, pickStack()) {
			t.Errorf("%s: the screen given changed", name)
		}
		// The page is told the layers that go in, and the rows of theirs only.
		ch := choicesOf(m)
		in, rows := 0, 0
		for _, l := range ch.Stack.Layers {
			if l.In {
				in++
			}
		}
		for _, r := range ch.Cleanup {
			if r.Number > c.in {
				t.Errorf("%s: a row of #%d, which stays", name, r.Number)
			}
			if r.Key == "worktree" {
				rows++
			}
		}
		if in != c.in || rows != c.in || len(ch.Stack.Layers) != 4 || ch.Stack.Merging != c.in || ch.Stack.Max != 3 {
			t.Errorf("%s: the page has %+v, %d rows", name, ch.Stack, rows)
		}
	}
}

func TestLayersRefused(t *testing.T) {
	t.Parallel()
	c := choicesOf(pickStack())
	for v, form := range map[string]bool{"1": true, "3": true, "4": true, "10": true, "11": false, "0": false, "-1": false, "+2": false, "02": false,
		"": false, "x": false, "99999999999999999999": false} {
		if err := CheckWebPick(c, layersPick(v)); (err == nil) != (v == "1" || v == "3") {
			t.Errorf("%q on the screen: %v", v, err)
		}
		w, err := (WebPicks{}).With(layersPick(v))
		if (err == nil) != form {
			t.Errorf("%q: %v", v, err)
		}
		if v == "4" || v == "10" { // (more than may go in, though the page asked)
			if got, err := ApplyWebPicks(pickStack(), w); !errors.Is(err, ErrBadPick) || got != nil {
				t.Errorf("%q put on: %+v, %v", v, got, err)
			}
		}
	}
	for _, p := range []WebPick{{What: PickLayers, Value: "1", Key: "x"}, {What: PickLayers, Value: "1", On: true}} {
		if _, err := (WebPicks{}).With(p); !errors.Is(err, ErrBadPick) {
			t.Errorf("With(%+v) = %v", p, err)
		}
	}
	if err := CheckWebPick(choicesOf(pickClean()), layersPick("1")); !errors.Is(err, ErrBadPick) {
		t.Errorf("a merge of one: %v", err)
	}
	for name, pv := range map[string]readmodel.Screen{"a merge of one": pickMerge(), "publish": pickPublish(), "review": pickReview(), "respond": pickRespond(),
		"edit": readmodel.EditPreview{}} {
		if got, err := ApplyWebPicks(pv, WebPicks{Layers: 1}); !errors.Is(err, ErrBadPick) || got != nil {
			t.Errorf("%s: %+v, %v", name, got, err)
		}
	}
	if (WebPicks{Layers: 1}).Empty() {
		t.Error("a pick of the layers is none")
	}
}

// The merge of a stack is approved in the browser by its own screen, and by no group.
func TestStackInNoGroup(t *testing.T) {
	t.Parallel()
	for in, want := range map[approvedIn]error{{web: true}: nil, {}: nil, {group: true}: ErrStackAlone, {group: true, web: true}: ErrStackAlone} {
		if _, err := opOf(pickStack(), in); !errors.Is(err, want) {
			t.Errorf("%+v: %v", in, err)
		}
	}
	if outbox.MaxMergeLayers != 10 {
		t.Error("TestLayersRefused is of 10 layers at most")
	}
}
