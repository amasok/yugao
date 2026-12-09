package approvalkey

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/i18n"
)

// ErrAgentSyncLimit rounds the wait up to whole minutes (at least 1), says it the same as
// before in Japanese, and is still found by errors.As through wrapping (Issue #46).
func TestAttackSyncLimitBoundaries(t *testing.T) {
	one := "the limit of syncs; try in 1 minute"
	cases := []struct {
		d      time.Duration
		ja, en string
	}{
		{-time.Hour, "取り込みの上限です。1 分後に", one},
		{0, "取り込みの上限です。1 分後に", one},
		{time.Nanosecond, "取り込みの上限です。1 分後に", one},
		{time.Minute, "取り込みの上限です。1 分後に", one},
		{time.Minute + time.Nanosecond, "取り込みの上限です。2 分後に", "the limit of syncs; try in 2 minutes"},
		{time.Hour, "取り込みの上限です。60 分後に", "the limit of syncs; try in 60 minutes"},
	}
	for _, c := range cases {
		e := &ErrAgentSyncLimit{RetryAfter: c.d}
		if got := i18n.Message(i18n.Ja, e); got != c.ja {
			t.Errorf("%v ja = %q", c.d, got)
		}
		if got := i18n.Message(i18n.En, e); got != c.en {
			t.Errorf("%v en = %q", c.d, got)
		}
		if e.Error() != c.ja {
			t.Errorf("%v Error() = %q", c.d, e.Error())
		}
	}
	wrapped := fmt.Errorf("sync: %w", &ErrAgentSyncLimit{RetryAfter: time.Minute})
	wrapped2 := i18n.Errorf(tFileUnread, "p", error(&ErrAgentSyncLimit{RetryAfter: time.Minute}))
	for _, err := range []error{wrapped, wrapped2} {
		var le *ErrAgentSyncLimit
		if !errors.As(err, &le) || le.RetryAfter != time.Minute {
			t.Errorf("errors.As failed on %v", err)
		}
	}
	if en := i18n.Message(i18n.En, wrapped2); i18n.HasJapanese(en) {
		t.Errorf("wrapped in English: %q", en)
	}
}
