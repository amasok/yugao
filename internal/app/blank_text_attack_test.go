package app

import (
	"errors"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/termsafe"
)

// Whatever the screens show nothing of is refused as a reply and as a plan: every code point
// alone, as termsafe (the screens' text) has it (#260).
func TestAttackNothingShownIsRefused(t *testing.T) {
	t.Parallel()
	bad := 0
	for r := rune(1); r <= 0x10ffff && bad < 10; r++ {
		if r >= 0xd800 && r <= 0xdfff {
			continue
		}
		s := strings.Repeat(string(r), 3)
		if strings.TrimSpace(termsafe.String(s)) != "" {
			continue
		}
		if err := review.ValidateReplyBody(s); !errors.Is(err, review.ErrBodyEmpty) {
			bad++
			t.Errorf("reply of U+%04X: %v", r, err)
		}
		if err := review.ValidatePlanBody(s); !errors.Is(err, review.ErrBodyEmpty) {
			bad++
			t.Errorf("plan of U+%04X: %v", r, err)
		}
	}
}
