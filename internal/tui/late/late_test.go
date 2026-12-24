package late

import (
	"testing"

	"github.com/amasok/yugao/internal/testguard"
)

// TestMain keeps the tests away from the user's own folders.
func TestMain(m *testing.M) { testguard.Main(m) }

func TestTake(t *testing.T) {
	t.Parallel()
	type place struct {
		gen  int
		path string
	}
	at := place{2, "a.md"}
	for _, tc := range []struct {
		name string
		slot Slot[place]
		want bool
	}{
		{"the same place", At(at), true},
		{"what else holds", At(at).If(true), true},
		{"what else does not hold", At(at).If(false), false},
		{"shut stays shut", At(at).If(false).If(true), false},
		{"another number", At(place{3, "a.md"}), false},
		{"another file", At(place{2, "b.md"}), false},
		{"the zero slot", Slot[place]{}, false},
	} {
		dropped := ""
		got, ok := Of(at, "read").TakeOr(tc.slot, func(v string) { dropped = v })
		wantGot, wantDropped := "", "read"
		if tc.want {
			wantGot, wantDropped = "read", ""
		}
		if ok != tc.want || got != wantGot || dropped != wantDropped {
			t.Errorf("%s: %q, %v, dropped %q", tc.name, got, ok, dropped)
		}
		if got, ok := Of(at, "read").Take(tc.slot); ok != tc.want || got != wantGot {
			t.Errorf("%s: Take %q, %v", tc.name, got, ok)
		}
	}
	// A place that is the zero P takes a reply only when its slot is open.
	if _, ok := Of(0, "read").Take(Slot[int]{}); ok {
		t.Error("the zero slot took a reply asked for at the zero place")
	}
}
