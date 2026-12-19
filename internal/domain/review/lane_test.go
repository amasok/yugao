package review

import (
	"strings"
	"testing"
)

// The form of a lane (#221, openspec/changes/archive/2026-12-19-approval-lane design.md 3.1).
func TestValidLane(t *testing.T) {
	for _, ok := range []string{"a", "0", "prj-a", "web.v2", "A_b-c.d", strings.Repeat("a", 64)} {
		if !ValidLane(ok) || LaneOf(ok) != Lane(ok) {
			t.Errorf("%q refused", ok)
		}
	}
	for _, bad := range []string{"", "a b", strings.Repeat("a", 65), "\x1b[31m", "ｐｒｊ", " prj", ".", "..", "-x", "_x",
		"a/b", "a\n", "é", "a\x00"} {
		if ValidLane(bad) || LaneOf(bad) != "" {
			t.Errorf("%q let in", bad)
		}
	}
}

// An item waiting in a group has the group's lane; any other, its change's (design.md 5.1).
func TestItemLane(t *testing.T) {
	if got := ItemLane("g", true, "c"); got != "g" {
		t.Errorf("in a group: %q", got)
	}
	if got := ItemLane("", true, "c"); got != "" {
		t.Errorf("in a group without a lane: %q", got)
	}
	if got := ItemLane("g", false, "c"); got != "c" {
		t.Errorf("in no group: %q", got)
	}
}
