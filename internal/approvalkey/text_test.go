package approvalkey

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/i18n"
)

// The errors of the approval key and the state files are written in the language of
// whoever shows them (Issue #46): in English, no Japanese; errors.Is still sees the
// sentinels.
func TestErrorsInEnglish(t *testing.T) {
	f := filepath.Join(t.TempDir(), "f")
	if err := os.WriteFile(f, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Lstat(f)
	if err != nil {
		t.Fatal(err)
	}
	_, fieldErr := fromJSON(webCredentialJSON{ID: "!"})
	broken := i18n.Errorf(tWebCredsField, webCredentialsWhat, f, fieldErr, ErrWebCredentialsBroken)
	errs := []error{ErrNoKey, ErrWebCredentialsSignature, ErrWebCredentialsBroken, ErrWebCredentialGone,
		ErrWebCredentialExists, ErrTooManyWebCredentials, ErrOthersReadBroken,
		checkDirAs(tKeyWhat, f, fi, os.Getuid()), checkDirAs(othersWhat, f, fi, os.Getuid()), broken,
		&ErrAgentSyncLimit{RetryAfter: 90 * time.Second}, &ErrAgentSyncLimit{RetryAfter: time.Second}}
	for _, err := range errs {
		if err == nil {
			t.Fatal("no error")
		}
		en, ja := i18n.Message(i18n.En, err), i18n.Message(i18n.Ja, err)
		if en == "" || i18n.HasJapanese(en) {
			t.Errorf("English %q (Japanese %q)", en, ja)
		}
		if !i18n.HasJapanese(ja) {
			t.Errorf("Japanese %q", ja)
		}
	}
	if !errors.Is(broken, ErrWebCredentialsBroken) {
		t.Error("errors.Is(broken, ErrWebCredentialsBroken) is false")
	}
	if got := i18n.Message(i18n.En, &ErrAgentSyncLimit{RetryAfter: time.Second}); got != "the limit of syncs; try in 1 minute" {
		t.Errorf("one minute = %q", got)
	}
	if got := (&ErrAgentSyncLimit{RetryAfter: 90 * time.Second}).Error(); got != "取り込みの上限です。2 分後に" {
		t.Errorf("Japanese Error() = %q", got)
	}
}

// The lock's busy error is a pair too.
func TestLockBusyInEnglish(t *testing.T) {
	p := filepath.Join(t.TempDir(), "x.lock")
	unlock, err := lockFileAs(p, tOthersBusy)
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	done := make(chan error, 1)
	go func() {
		u, err := lockFileAs(p, tOthersBusy)
		if u != nil {
			u()
		}
		done <- err
	}()
	err = <-done
	if err == nil {
		t.Fatal("the second lock was had")
	}
	if en := i18n.Message(i18n.En, err); i18n.HasJapanese(en) || en != tOthersBusy.In(i18n.En) {
		t.Errorf("English %q", en)
	}
}
