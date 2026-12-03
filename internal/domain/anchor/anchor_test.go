package anchor

import (
	"errors"
	"testing"

	"github.com/amasok/yugao/internal/testguard"
)

func TestMain(m *testing.M) { testguard.Main(m) }

func TestValidate(t *testing.T) {
	files := []File{
		{Path: "a.go", Status: Modified, Hunks: []Hunk{
			{OldStart: 10, OldLines: 4, NewStart: 10, NewLines: 5},  // old 10-13, new 10-14
			{OldStart: 40, OldLines: 3, NewStart: 41, NewLines: 2}}, // old 40-42, new 41-42
		},
		{Path: "new.go", Status: Added, Hunks: []Hunk{{OldStart: 0, OldLines: 0, NewStart: 1, NewLines: 3}}},
		{Path: "gone.go", Status: Deleted, Hunks: []Hunk{{OldStart: 1, OldLines: 2, NewStart: 0, NewLines: 0}}},
		{Path: "img.png", Status: Added, Binary: true},
	}
	for _, tc := range []struct {
		name string
		a    Anchor
		want error
	}{
		{"one line, first of hunk", Anchor{Path: "a.go", Side: Right, StartLine: 10, Line: 10}, nil},
		{"last line of hunk", Anchor{Path: "a.go", Side: Right, StartLine: 14, Line: 14}, nil},
		{"range inside hunk", Anchor{Path: "a.go", Side: Right, StartLine: 11, Line: 14}, nil},
		{"one past the hunk", Anchor{Path: "a.go", Side: Right, StartLine: 15, Line: 15}, ErrOutsideHunk},
		{"one before the hunk", Anchor{Path: "a.go", Side: Right, StartLine: 9, Line: 9}, ErrOutsideHunk},
		{"range across two hunks", Anchor{Path: "a.go", Side: Right, StartLine: 12, Line: 41}, ErrOutsideHunk},
		{"range sticking out", Anchor{Path: "a.go", Side: Right, StartLine: 13, Line: 15}, ErrOutsideHunk},
		{"left side", Anchor{Path: "a.go", Side: Left, StartLine: 40, Line: 42}, nil},
		{"left past", Anchor{Path: "a.go", Side: Left, StartLine: 43, Line: 43}, ErrOutsideHunk},
		{"added file right", Anchor{Path: "new.go", Side: Right, StartLine: 1, Line: 3}, nil},
		{"added file left", Anchor{Path: "new.go", Side: Left, StartLine: 1, Line: 1}, ErrOutsideHunk},
		{"deleted file left", Anchor{Path: "gone.go", Side: Left, StartLine: 2, Line: 2}, nil},
		{"deleted file right", Anchor{Path: "gone.go", Side: Right, StartLine: 1, Line: 1}, ErrOutsideHunk},
		{"binary", Anchor{Path: "img.png", Side: Right, StartLine: 1, Line: 1}, ErrOutsideHunk},
		{"not in diff", Anchor{Path: "other.go", Side: Right, StartLine: 1, Line: 1}, ErrNotInDiff},
		{"start after line", Anchor{Path: "a.go", Side: Right, StartLine: 12, Line: 11}, ErrBadRange},
		{"zero line", Anchor{Path: "a.go", Side: Right, StartLine: 0, Line: 0}, ErrBadRange},
		{"bad side", Anchor{Path: "a.go", Side: "BOTH", StartLine: 10, Line: 10}, ErrBadSide},
	} {
		if err := Validate(tc.a, files); !errors.Is(err, tc.want) {
			t.Errorf("%s: Validate = %v, want %v", tc.name, err, tc.want)
		}
	}
}
