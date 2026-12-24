package app

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/readmodel"
)

// Boundaries of With and ApplyWebPicks (#168 c).

func TestWebPicksWithKeyBound(t *testing.T) {
	t.Parallel()
	ok := "reply:" + strings.Repeat("a", maxPickKey-len("reply:"))
	if len(ok) != maxPickKey {
		t.Fatal("setup")
	}
	if w, err := (WebPicks{}).With(WebPick{What: PickItem, Key: ok, On: true}); err != nil || !w.Items[ok] {
		t.Errorf("a key of exactly %d bytes: %v", maxPickKey, err)
	}
	if _, err := (WebPicks{}).With(WebPick{What: PickItem, Key: ok + "a"}); !errors.Is(err, ErrBadPick) {
		t.Errorf("a key one byte over: %v", err)
	}
	// An invalid UTF-8 key is refused or kept, never crashes; the error stays short.
	_, err := (WebPicks{}).With(WebPick{What: PickItem, Key: "reply:\xff" + strings.Repeat("b", 1000)})
	if !errors.Is(err, ErrBadPick) {
		t.Errorf("invalid key: %v", err)
	}
}

func TestWebPicksWithCountBound(t *testing.T) {
	t.Parallel()
	var w WebPicks
	var err error
	for i := 0; i < maxPicks; i++ {
		kind, key := PickItem, fmt.Sprintf("reply:t%d", i)
		if i%3 == 1 {
			kind, key = PickReviewer, fmt.Sprintf("rv:u%d", i)
		}
		if w, err = w.With(WebPick{What: kind, Key: key, On: true}); err != nil {
			t.Fatalf("key %d of %d refused: %v", i, maxPicks, err)
		}
	}
	// The (maxPicks+1)th new key is refused, in any of the three maps.
	for _, p := range []WebPick{
		{What: PickItem, Key: "line:new"},
		{What: PickResolve, Key: "reply:new"},
		{What: PickReviewer, Key: "rv:new"},
	} {
		if got, err := w.With(p); !errors.Is(err, ErrBadPick) || !reflect.DeepEqual(got, w) {
			t.Errorf("%+v over the bound: %v", p, err)
		}
	}
	// A key already held may still be changed at the bound.
	w2, err := w.With(WebPick{What: PickItem, Key: "reply:t0", On: false})
	if err != nil || w2.Items["reply:t0"] {
		t.Errorf("an existing key at the bound: %v", err)
	}
	// The same key in Items and Resolve counts twice.
	var v WebPicks
	for i := 0; i < maxPicks/2; i++ {
		k := fmt.Sprintf("reply:t%d", i)
		if v, err = v.With(WebPick{What: PickItem, Key: k, On: true}); err != nil {
			t.Fatal(err)
		}
		if v, err = v.With(WebPick{What: PickResolve, Key: k, On: true}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := v.With(WebPick{What: PickItem, Key: "reply:x"}); !errors.Is(err, ErrBadPick) {
		t.Errorf("Items+Resolve not counted: %v", err)
	}
}

// Empty picks are the screen itself, for every kind; a pick that names nothing on the
// screen is refused even when it is "off".
func TestApplyWebPicksEmptyAndUnknown(t *testing.T) {
	t.Parallel()
	for _, pv := range []readmodel.Screen{pickPublish(), pickRespond(), pickMerge(), pickReview()} {
		got, err := ApplyWebPicks(pv, WebPicks{})
		if err != nil || !reflect.DeepEqual(got, pv) {
			t.Errorf("%T: empty picks: %v", pv, err)
		}
		// Maps that are non-nil but empty are empty too.
		got, err = ApplyWebPicks(pv, WebPicks{Items: map[string]bool{}, Resolve: map[string]bool{}, Reviewers: map[string]bool{}})
		if err != nil || !reflect.DeepEqual(got, pv) {
			t.Errorf("%T: empty maps: %v", pv, err)
		}
	}
	for _, pv := range []readmodel.Screen{nil, readmodel.EditPreview{}, readmodel.LinkPreview{}, &readmodel.MergePreview{},
		(*readmodel.MergePreview)(nil)} {
		if _, err := ApplyWebPicks(pv, picks(t, WebPick{What: PickMethod, Value: "MERGE"})); !errors.Is(err, ErrBadPick) {
			t.Errorf("%T: %v", pv, err)
		}
	}
	for _, p := range []WebPick{
		{What: PickItem, Key: "reply:nope"},
		{What: PickItem, Key: "line:th_l1"}, // a respond screen has no lines
		{What: PickItem, Key: "body:th_b"},
		{What: PickReviewer, Key: "rv:nope"},
	} {
		if _, err := ApplyWebPicks(pickRespond(), picks(t, p)); !errors.Is(err, ErrBadPick) {
			t.Errorf("respond %+v: %v", p, err)
		}
	}
	// Kinds of a screen that does not have them.
	for _, tc := range []struct {
		pv readmodel.Screen
		p  WebPick
	}{
		{pickMerge(), WebPick{What: PickDraft, On: true}},
		{pickMerge(), WebPick{What: PickEvent, Value: "COMMENT"}},
		{pickPublish(), WebPick{What: PickMethod, Value: "MERGE"}},
		{pickPublish(), WebPick{What: PickSendMode, Value: "submit"}},
		{pickRespond(), WebPick{What: PickEvent, Value: "COMMENT"}},
		{pickReview(), WebPick{What: PickReviewer, Key: "rv:U_a", On: true}},
		{pickReview(), WebPick{What: PickMethod, Value: "SQUASH"}},
	} {
		if _, err := ApplyWebPicks(tc.pv, picks(t, tc.p)); !errors.Is(err, ErrBadPick) {
			t.Errorf("%T %+v: %v", tc.pv, tc.p, err)
		}
	}
}

// A reviewer already picked may be picked off when it cannot be picked on; one that cannot
// be picked on is refused, and an unsendable row may be turned off.
func TestApplyWebPicksOffIsAlwaysAllowed(t *testing.T) {
	t.Parallel()
	got, err := ApplyWebPicks(pickPublish(), picks(t, WebPick{What: PickReviewer, Key: "rv:U_a"}))
	if err != nil || got.(readmodel.PublishPreview).Reviewers[0].Selected {
		t.Errorf("off: %v", err)
	}
	if _, err := ApplyWebPicks(pickPublish(), picks(t, WebPick{What: PickReviewer, Key: "rv:U_c", On: true})); !errors.Is(err, ErrBadPick) {
		t.Errorf("a reviewer who cannot be asked: %v", err)
	}
	if _, err := ApplyWebPicks(pickRespond(), picks(t, WebPick{What: PickItem, Key: "reply:th_3", On: true})); !errors.Is(err, ErrBadPick) {
		t.Errorf("an unsendable reply on: %v", err)
	}
	if _, err := ApplyWebPicks(pickRespond(), picks(t, WebPick{What: PickItem, Key: "reply:th_3"})); err != nil {
		t.Errorf("an unsendable reply off: %v", err)
	}
	// Resolve on a reply of another's thread is refused.
	if _, err := ApplyWebPicks(pickRespond(), picks(t, WebPick{What: PickResolve, Key: "reply:th_2", On: true})); !errors.Is(err, ErrBadPick) {
		t.Errorf("resolve of a thread that cannot be resolved: %v", err)
	}
	// One bad pick among good ones refuses all, and the input is intact.
	base := pickRespond()
	w := picks(t, WebPick{What: PickItem, Key: "reply:th_1"}, WebPick{What: PickItem, Key: "reply:ghost"})
	if got, err := ApplyWebPicks(base, w); !errors.Is(err, ErrBadPick) || got != nil {
		t.Errorf("partial: %v %v", got, err)
	}
	if !reflect.DeepEqual(base, pickRespond()) {
		t.Error("the screen given changed")
	}
}
