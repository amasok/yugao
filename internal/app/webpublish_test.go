package app

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/readmodel"
)

// The picks of the browser's screen to publish several layers (openspec/changes/archive/2026-12-25-stacked-prs
// design-tui.md 6 章): each is of one layer, or of the stack.

// pickLayers is two layers, ch_0 under ch_1, both of pickPublish's values.
func pickLayers() readmodel.PublishPreview {
	low, top := pickPublish(), pickPublish()
	low.ChangeID = "ch_0"
	pv := top
	pv.Stack = &readmodel.PublishStack{Layers: []readmodel.PublishPreview{low, top}, Trunk: "main", Stack: true, CanStack: true, Size: 2}
	return pv
}

func publishChoices(pv readmodel.PublishPreview) *readmodel.WebChoices {
	return readmodel.WebScreenOf(readmodel.ApprovalScreenIn{Kind: readmodel.ScreenPublish, Publish: &pv}, nil).Choices
}

func TestPublishLayersPicked(t *testing.T) {
	t.Parallel()
	c := publishChoices(pickLayers())
	if c.Publish == nil || len(c.Publish.Layers) != 2 || c.Draft != nil || c.Task != nil || len(c.Reviewers) != 0 {
		t.Fatalf("choices = %+v", c)
	}
	ps := []WebPick{{What: PickDraft, On: true, Layer: "ch_0"}, {What: PickTask, Layer: "ch_1"}, {What: PickReviewer, Key: "rv:U_b", On: true, Layer: "ch_0"},
		{What: PickStack}}
	for _, p := range ps {
		if err := CheckWebPick(c, p); err != nil {
			t.Errorf("%+v: %v", p, err)
		}
	}
	w := picks(t, ps...)
	if err := shownPicks(c, w); err != nil {
		t.Error(err)
	}
	pv := pickLayers()
	got, err := ApplyWebPicks(pv, w)
	if err != nil {
		t.Fatal(err)
	}
	want := pickLayers()
	want.Stack.Stack = false
	want.Stack.Layers[0].Draft, want.Stack.Layers[0].Reviewers[1].Selected, want.Stack.Layers[1].TaskOff = true, true, true
	if !reflect.DeepEqual(got, readmodel.Screen(want)) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
	if !reflect.DeepEqual(pv, pickLayers()) {
		t.Error("the screen given changed")
	}
	// Picked again, the layer's other picks stay, and the ones made before are not changed.
	again, err := w.With(WebPick{What: PickDraft, Layer: "ch_0"})
	if err != nil || *again.Publish["ch_0"].Draft || !again.Publish["ch_0"].Reviewers["rv:U_b"] || !*w.Publish["ch_0"].Draft {
		t.Errorf("again: %+v, %v; before %+v", again, err, w)
	}
}

func TestPublishLayersPicksRefused(t *testing.T) {
	t.Parallel()
	c, alone := publishChoices(pickLayers()), publishChoices(pickPublish())
	for _, p := range []WebPick{
		{What: PickDraft, On: true}, {What: PickTask, On: true}, {What: PickReviewer, Key: "rv:U_b", On: true}, // of no layer
		{What: PickDraft, On: true, Layer: "ch_other"},
		{What: PickReviewer, Key: "rv:U_c", On: true, Layer: "ch_0"}, // may not be asked
		{What: PickStack, On: true, Layer: "ch_0"},
		{What: PickMethod, Value: "SQUASH", Layer: "ch_0"},
		{What: PickEvent, Value: "APPROVE", Layer: "ch_0"},
		{What: PickCleanup, Key: "worktree", On: true, Layer: "ch_0"},
	} {
		if err := CheckWebPick(c, p); !errors.Is(err, ErrBadPick) {
			t.Errorf("%+v on the screen: %v", p, err)
		}
		w, err := (WebPicks{}).With(p)
		if err != nil {
			continue
		}
		if got, err := ApplyWebPicks(pickLayers(), w); !errors.Is(err, ErrBadPick) || got != nil {
			t.Errorf("%+v put on: %+v, %v", p, got, err)
		}
	}
	for _, p := range []WebPick{{What: PickStack, On: true}, {What: PickDraft, On: true, Layer: "ch_1"}} {
		if err := CheckWebPick(alone, p); !errors.Is(err, ErrBadPick) {
			t.Errorf("%+v on the screen of one: %v", p, err)
		}
		for name, pv := range map[string]readmodel.Screen{"publish": pickPublish(), "merge": pickMerge(), "review": pickReview(), "respond": pickRespond()} {
			if got, err := ApplyWebPicks(pv, picks(t, p)); !errors.Is(err, ErrBadPick) || got != nil {
				t.Errorf("%s: %+v put on: %+v, %v", name, p, got, err)
			}
		}
	}
	// Where GitHub's stack cannot be made it is not picked in.
	no := pickLayers()
	no.Stack.Stack, no.Stack.CanStack = false, false
	if err := CheckWebPick(publishChoices(no), WebPick{What: PickStack, On: true}); !errors.Is(err, ErrBadPick) {
		t.Errorf("a stack that cannot be: %v", err)
	}
	if got, err := ApplyWebPicks(no, picks(t, WebPick{What: PickStack, On: true})); !errors.Is(err, ErrBadPick) || got != nil {
		t.Errorf("a stack that cannot be, put on: %+v, %v", got, err)
	}
	// The picks hold no more layers than one approval has, whatever the page asks.
	var w WebPicks
	var err error
	for i := range outbox.MaxPublishLayers {
		if w, err = w.With(WebPick{What: PickDraft, Layer: fmt.Sprint("ch_", i)}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := w.With(WebPick{What: PickDraft, Layer: "ch_more"}); !errors.Is(err, ErrBadPick) {
		t.Errorf("one layer more: %v", err)
	}
	if _, err := (WebPicks{}).With(WebPick{What: PickDraft, Layer: strings.Repeat("x", 300)}); !errors.Is(err, ErrBadPick) {
		t.Errorf("a long name: %v", err)
	}
}

// It is approved by its own screen, in the TUI and in the browser, and by no group.
func TestPublishLayersInNoGroup(t *testing.T) {
	t.Parallel()
	for in, want := range map[approvedIn]error{{web: true}: nil, {}: nil, {group: true}: ErrLayersAlone, {group: true, web: true}: ErrLayersAlone} {
		if _, err := opOf(pickLayers(), in); !errors.Is(err, want) {
			t.Errorf("%+v: %v", in, err)
		}
	}
}
