package agentask

import (
	"testing"
	"time"

	"github.com/amasok/yugao/internal/i18n"
)

// Durations in the errors: the unit changes at whole minutes, and the Japanese text is the
// one from before (Issue #46).
func TestAttackDurationText(t *testing.T) {
	cases := []struct {
		d      time.Duration
		ja, en string
	}{
		{time.Minute, "1 分", "1 minute"},
		{5 * time.Minute, "5 分", "5 minutes"},
		{90 * time.Second, "90 秒", "90 seconds"},
		{time.Second, "1 秒", "1 second"},
		{59 * time.Second, "59 秒", "59 seconds"},
		{0, "0 秒", "0 seconds"},
		{1500 * time.Millisecond, "1.5s", "1.5s"},
		{-time.Second, "-1 秒", "-1 seconds"},
	}
	for _, c := range cases {
		d := minutes(c.d)
		if got := i18n.Message(i18n.Ja, d); got != c.ja {
			t.Errorf("%v ja = %q, want %q", c.d, got, c.ja)
		}
		if got := i18n.Message(i18n.En, d); got != c.en {
			t.Errorf("%v en = %q, want %q", c.d, got, c.en)
		}
		if i18n.Message(i18n.Ja, i18n.Errorf(tNoAnswerIn, d)) != c.ja+" で答えが返りませんでした" {
			t.Errorf("%v: nested in the error", c.d)
		}
	}
}
