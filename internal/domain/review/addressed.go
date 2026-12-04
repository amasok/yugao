package review

import (
	"errors"
	"time"
)

// ErrAlreadyAddressed is why a thread the agent already said is dealt with is not marked again.
var ErrAlreadyAddressed = errors.New("このスレッドは既に対応済みです")

// MarkAddressed says the thread is dealt with (the agent's): only an open thread may be.
func (t *Thread) MarkAddressed(now time.Time) error {
	switch t.State {
	case ThreadResolved:
		return ErrAlreadyResolved
	case ThreadAddressed:
		return ErrAlreadyAddressed
	}
	t.State = ThreadAddressed
	t.UpdatedAt = now
	return nil
}
