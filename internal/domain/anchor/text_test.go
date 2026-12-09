package anchor

import (
	"testing"

	"github.com/amasok/yugao/internal/i18n"
)

// In English the errors of a position in the diff have no Japanese (Issue #46, tasks.md
// 3.3). In Japanese they are as before.
func TestErrorsInEnglish(t *testing.T) {
	for _, err := range []error{ErrNotInDiff, ErrOutsideHunk, ErrBadRange, ErrBadSide, ErrDiffTooLarge} {
		en := i18n.Message(i18n.En, err)
		if en == "" || i18n.HasJapanese(en) || en == err.Error() {
			t.Errorf("en = %q, ja = %q", en, err.Error())
		}
	}
	if got := ErrBadSide.Error(); got != "side は LEFT か RIGHT です" {
		t.Errorf("ja = %q", got)
	}
}
