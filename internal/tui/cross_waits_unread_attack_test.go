package tui

import "testing"

// The keys were on the file tree: ! again before the diff that was gone back to is read
// keeps them there.
func TestWaitsAgainBeforeReadKeepsTheTree(t *testing.T) {
	t.Parallel()
	v := waitsCross(t, waitsQuery(), false, false)
	v.into(t)
	waitsKeys(v.c, "d", "h", "j")
	before := crossScreen(v.c)
	waitsKeys(v.c, "!")
	f := &waitsFuzz{v: v}
	f.press("esc")
	for v.c.inner == nil && len(f.queue) > 0 {
		f.deliver(0)
	}
	if v.c.inner == nil {
		t.Fatalf("not back: %q", v.c.status)
	}
	f.queue = nil // (nothing of it is read)
	waitsKeys(v.c, "!", "esc")
	if after := crossScreen(v.c); after != before {
		t.Errorf("before\n%s\nafter\n%s", before, after)
	}
}
