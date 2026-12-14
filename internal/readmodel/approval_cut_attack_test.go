package readmodel

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/amasok/yugao/internal/termsafe"
)

// textOf cuts the body on a character's boundary, at most limit bytes, whatever the
// character widths and hostile bytes around the cut are; Bytes is the whole safe body.
func TestAttackTextOfCutsOnBoundary(t *testing.T) {
	t.Parallel()
	for _, unit := range []string{"a", "é", "あ", "😀", "\x1b[31mx", "‮y", "\xff", "á"} {
		for _, limit := range []int{0, 1, 2, 3, 4, 5, 7, 4096} {
			raw := strings.Repeat(unit, 3000)
			x := textOf("T\x1b[0m"+unit, raw, limit)
			b := x.Body.String()
			if len(b) > limit {
				t.Errorf("%q limit %d: body is %d bytes", unit, limit, len(b))
			}
			if !utf8.ValidString(b) || !termsafe.Safe(b) {
				t.Errorf("%q limit %d: body %q", unit, limit, b)
			}
			if !termsafe.Safe(x.Title.String()) {
				t.Errorf("title %q", x.Title)
			}
			if x.Bytes != len(termsafe.TextOf(raw)) {
				t.Errorf("%q: Bytes = %d", unit, x.Bytes)
			}
			if x.Truncated != (x.Bytes > limit) {
				t.Errorf("%q limit %d: Truncated = %v with %d bytes", unit, limit, x.Truncated, x.Bytes)
			}
		}
	}
}

// A long hostile title is cut at MaxApprovalBody (+ the ellipsis), still whole UTF-8.
func TestAttackTextOfTitleCap(t *testing.T) {
	t.Parallel()
	x := textOf(strings.Repeat("あ‮", MaxApprovalBody), "", 10)
	s := x.Title.String()
	if !utf8.ValidString(s) || !termsafe.Safe(s) || len(s) > MaxApprovalBody+len("…") {
		t.Errorf("title is %d bytes, safe=%v", len(s), termsafe.Safe(s))
	}
}

// note is capped at maxApprovalNote bytes plus the ellipsis, and safe.
func TestAttackNoteCap(t *testing.T) {
	t.Parallel()
	s := note(strings.Repeat("😀\x1b[2J", maxApprovalNote)).String()
	if !utf8.ValidString(s) || !termsafe.Safe(s) || len(s) > maxApprovalNote+len("…") {
		t.Errorf("note is %d bytes", len(s))
	}
}
