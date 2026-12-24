package approvalkey

import (
	"time"

	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/ratewindow"
)

// ChromeWriteFile is the file that counts the writes of `yugao chrome host`
// (openspec/changes/archive/2026-12-24-chrome-ask design-bridge.md 2 章), in yugao's state folder: Chrome may
// run more than one host, and they count together. Times only.
const ChromeWriteFile = "chrome-writes.json"

// The bounds of those writes.
const (
	ChromeWritesPerMinute = 10
	ChromeWritesPerHour   = 120
)

// ErrChromeWriteLimit is why a write is refused: too many in the last minute or hour.
type ErrChromeWriteLimit struct{ RetryAfter time.Duration }

func (e *ErrChromeWriteLimit) Error() string { return e.Localize(i18n.Default()) }

// Localize writes the error in l (i18n.Localizer).
func (e *ErrChromeWriteLimit) Localize(l i18n.Lang) string { return tChromeWriteLimit.In(l) }

// ChromeWrites counts them in a file, of AgentSyncs's form and with its checks.
type ChromeWrites struct{ times *AgentSyncs }

// NewChromeWrites is the count kept at path, which must not be inside any of the
// repositories in (NoRepo for none; nil and a repository without its git folder panic).
func NewChromeWrites(path string, in []Inside) *ChromeWrites {
	return &ChromeWrites{NewAgentSyncs(path, in)}
}

// Take counts one write now, unless there is no room for it (*ErrChromeWriteLimit, with
// when there is). A file that cannot be read or written refuses too: nothing is written
// without a count.
func (c *ChromeWrites) Take() error {
	return c.times.update(func(now time.Time, kept []time.Time, ahead bool) ([]time.Time, bool, error) {
		if wait, ok := ratewindow.Room(kept, now, 1, ratewindow.Limit{N: ChromeWritesPerMinute, Per: time.Minute},
			ratewindow.Limit{N: ChromeWritesPerHour, Per: time.Hour}); !ok {
			return kept, ahead, &ErrChromeWriteLimit{RetryAfter: wait}
		}
		return append(kept, now), true, nil
	})
}
