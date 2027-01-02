package approvalkey

import (
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/amasok/yugao/internal/filelock"
)

// The items of the layout's file, each on its own (openspec/changes/archive/2027-01-02-side-diff design.md 7 章).

func setSide(t *testing.T, l *TUILayout, on bool) {
	t.Helper()
	l.SetDiffSide(on)
	if err := l.Save(); err != nil {
		t.Fatal(err)
	}
}

func wantLayout(t *testing.T, what, path string, left int, side bool) {
	t.Helper()
	l := NewTUILayout(path, nil)
	if l.OverviewLeft() != left || l.DiffSide() != side {
		t.Errorf("%s: %d%%, side by side %v; want %d%%, %v", what, l.OverviewLeft(), l.DiffSide(), left, side)
	}
}

// The file of before has no word of the diff: it is read as it is, and its width stays when
// side by side is chosen. One never set has no width to write.
func TestTUILayoutOldForm(t *testing.T) {
	t.Parallel()
	p := layoutFile(t, `{"version":1,"overview_left":55}`, 0o600)
	wantLayout(t, "the old form", p, 55, false)
	l := NewTUILayout(p, nil)
	for _, tc := range []struct {
		on   bool
		want string
	}{{true, `{"version":1,"overview_left":55,"diff_side":true}`}, {false, `{"version":1,"overview_left":55}`}} {
		setSide(t, l, tc.on)
		if b, err := os.ReadFile(p); err != nil || string(b) != tc.want {
			t.Errorf("%v: %s %v", tc.on, b, err)
		}
	}

	p = layoutPath(t)
	setSide(t, NewTUILayout(p, nil), true)
	if b, err := os.ReadFile(p); err != nil || string(b) != `{"version":1,"diff_side":true}` {
		t.Errorf("no width set: %s %v", b, err)
	}
	wantLayout(t, "no width set", p, 40, true)
}

// An item that cannot be used does not lose the other one, neither read nor written.
func TestTUILayoutItemsAlone(t *testing.T) {
	t.Parallel()
	for body, want := range map[string]tuiLayout{
		`{"version":1,"overview_left":500,"diff_side":true}`:                   {40, true},
		`{"version":1,"overview_left":"55","diff_side":true}`:                  {40, true},
		`{"version":1,"overview_left":99999999999999999999,"diff_side":true}`:  {40, true},
		`{"version":1,"overview_left":null,"diff_side":true}`:                  {40, true},
		`{"version":1,"overview_left":55,"diff_side":"yes"}`:                   {55, false},
		`{"version":1,"overview_left":55,"diff_side":1}`:                       {55, false},
		`{"version":1,"overview_left":55,"diff_side":null}`:                    {55, false},
		`{"version":1,"overview_left":55,"diff_side":true,"another":{"a":[]}}`: {55, true},
		`{"version":2,"overview_left":55,"diff_side":true}`:                    {40, false},
		`{"version":1,"overview_left":55,"diff_side":true`:                     {40, false},
	} {
		p := layoutFile(t, body, 0o600)
		wantLayout(t, body, p, want.left, want.side)
		setLeft(t, NewTUILayout(p, nil), 60)
		wantLayout(t, body+" then 60", p, 60, want.side)
		p = layoutFile(t, body, 0o600)
		setSide(t, NewTUILayout(p, nil), !want.side)
		wantLayout(t, body+" then the other side", p, want.left, !want.side)
	}
}

// Two TUIs open at once: each writes what was set in it, and leaves what the other one set.
func TestTUILayoutTwoTUIsTwoItems(t *testing.T) {
	t.Parallel()
	p := layoutPath(t)
	a, b := NewTUILayout(p, nil), NewTUILayout(p, nil)
	setSide(t, a, true)
	setLeft(t, b, 55)
	wantLayout(t, "one each", p, 55, true)
	setSide(t, a, false)
	wantLayout(t, "back to one column", p, 55, false)
	setSide(t, a, true)
	setLeft(t, b, 60)
	wantLayout(t, "the width again", p, 60, true)
	if a.OverviewLeft() != 40 || b.DiffSide() {
		t.Error("a TUI took what the other one set")
	}
}

// Writing at the very same time loses neither.
func TestTUILayoutWritesTogether(t *testing.T) {
	t.Parallel()
	for range 50 {
		p := layoutFile(t, `{"version":1}`, 0o600)
		a, b := NewTUILayout(p, nil), NewTUILayout(p, nil)
		a.SetDiffSide(true)
		b.SetOverviewLeft(55)
		var wg sync.WaitGroup
		for _, l := range []*TUILayout{a, b} {
			wg.Add(1)
			go func() {
				defer wg.Done()
				if err := l.Save(); err != nil {
					t.Error(err)
				}
			}()
		}
		wg.Wait()
		wantLayout(t, "together", p, 55, true)
		if es, _ := filepath.Glob(filepath.Join(filepath.Dir(p), ".tui-layout-*")); len(es) != 0 {
			t.Fatalf("left in the folder: %v", es)
		}
		if t.Failed() {
			return
		}
	}
}

// A file broken while the TUI runs takes from it what the TUI had; one removed is as it was
// at first, but for what is set.
func TestTUILayoutBrokenMeanwhile(t *testing.T) {
	t.Parallel()
	p := layoutFile(t, `{"version":1,"overview_left":55}`, 0o600)
	l := NewTUILayout(p, nil)
	if err := os.WriteFile(p, []byte(`{"vers`), 0o600); err != nil {
		t.Fatal(err)
	}
	setSide(t, l, true)
	wantLayout(t, "broken", p, 55, true)
	if err := os.Remove(p); err != nil {
		t.Fatal(err)
	}
	setLeft(t, l, 60)
	wantLayout(t, "removed", p, 60, false)
}

// Each item that cannot be kept is told once, whichever was first.
func TestTUILayoutToldOfEach(t *testing.T) {
	t.Parallel()
	l := NewTUILayout("", errors.New("no place"))
	for i, step := range []struct {
		set  func()
		told bool
	}{
		{func() { l.SetOverviewLeft(45) }, true},
		{func() { l.SetOverviewLeft(50) }, false},
		{func() { l.SetDiffSide(true) }, true},
		{func() { l.SetDiffSide(false) }, false},
		{func() { l.SetOverviewLeft(55) }, false},
	} {
		step.set()
		if err := l.Save(); (err != nil) != step.told {
			t.Errorf("step %d: %v", i, err)
		}
	}
}

// An item moved and moved back while the other one is being written is still to be written:
// the file may have another TUI's.
func TestTUILayoutSetWhileWritten(t *testing.T) {
	t.Parallel()
	p := layoutFile(t, `{"version":1,"overview_left":45}`, 0o600)
	l := NewTUILayout(p, nil)
	setLeft(t, NewTUILayout(p, nil), 60)
	l.SetDiffSide(true)
	now, set := l.now, l.set // as Save takes them
	if err := l.write(now, set); err != nil {
		t.Fatal(err)
	}
	l.SetOverviewLeft(50)
	l.SetOverviewLeft(45)
	l.written(now, set)
	if err := l.Save(); err != nil {
		t.Fatal(err)
	}
	wantLayout(t, "moved back", p, 45, true)
}

// A lock that is not let go does not keep the choice from being written.
func TestTUILayoutLockHeld(t *testing.T) {
	t.Parallel()
	p := layoutFile(t, `{"version":1,"overview_left":55}`, 0o600)
	unlock, err := filelock.Lock(p+".lock", 0, "busy")
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	setSide(t, NewTUILayout(p, nil), true)
	wantLayout(t, "the lock held", p, 55, true)
}
