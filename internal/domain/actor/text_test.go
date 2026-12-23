package actor

import (
	"errors"
	"testing"

	"github.com/amasok/yugao/internal/i18n"
)

// In English the errors of who may do what have no Japanese, and errors.Is finds them
// through what Check returns (Issue #46, tasks.md 3.3). In Japanese they are as before.
func TestErrorsInEnglish(t *testing.T) {
	for _, err := range []error{ErrNoSyncFromCLI, ErrUserOnly, ErrAgentOnly, ErrTUIOnly, ErrNotFromChrome, ErrUnknownActor} {
		en := i18n.Message(i18n.En, err)
		if en == "" || i18n.HasJapanese(en) || en == err.Error() {
			t.Errorf("en = %q, ja = %q", en, err.Error())
		}
	}
	if got := ErrUserOnly.Error(); got != "この操作はユーザーだけができます" {
		t.Errorf("ja = %q", got)
	}
	err := Check(AgentCLI, OpSync)
	if !errors.Is(err, ErrNoSyncFromCLI) {
		t.Fatalf("Check = %v", err)
	}
	if en := i18n.Message(i18n.En, err); i18n.HasJapanese(en) {
		t.Errorf("Check in English = %q", en)
	}
}
