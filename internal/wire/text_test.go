package wire

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/approvalkey"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/store"
	"github.com/amasok/yugao/internal/workspace"
)

// The errors of wiring are pairs, and the store's errors are written through
// i18n.Message (Issue #46): in English, no Japanese.
func TestErrorsInEnglish(t *testing.T) {
	t.Parallel()
	errs := []error{ErrNoAgent, ErrOtherCommonDir, ErrForeignGitDir, ErrWebCross, ErrWebRunning, ErrCrossWebRunning,
		ErrNoRunDir, ErrKeyInRegistered, ErrApprovalOutside,
		errMissing, reasonError{store.ErrBusy},
		i18n.Errorf(tNoKeyYet, approvalkey.ErrNoKey), i18n.Errorf(tKeyUnusable, errors.New("x"))}
	for _, err := range errs {
		en, ja := i18n.Message(i18n.En, err), i18n.Message(i18n.Ja, err)
		if en == "" || i18n.HasJapanese(en) || !i18n.HasJapanese(ja) {
			t.Errorf("English %q, Japanese %q", en, ja)
		}
	}
	if !errors.Is(i18n.Errorf(tNoKeyYet, approvalkey.ErrNoKey), approvalkey.ErrNoKey) {
		t.Error("the missing key is not wrapped")
	}
	if errors.Is(reasonError{store.ErrBusy}, store.ErrBusy) {
		t.Error("reasonError wraps what it shows")
	}
}

// What is written into a read model's field and the words of EnterError and PlannedError
// are in the language of now, with the store's error in that language too.
func TestReasonsInEnglish(t *testing.T) {
	if !inOwnProcess(t) {
		return
	}
	org := t.TempDir()
	f, err := workspace.New(filepath.Join(t.TempDir(), "yugao"), org)
	if err != nil {
		t.Fatal(err)
	}
	cs := &CrossServices{folder: f}
	errs := []error{
		store.ErrBusy, store.ErrNoData, store.ErrTimeout, store.ErrVersionChanged,
		&store.VersionError{Have: 1, Want: 2}, &store.VersionError{Have: 3, Want: 2},
		&store.MigrateError{Reached: 1, Step: 2, Backup: "x.db", Err: store.ErrTimeout},
		&store.MigrateError{Reached: 1, Step: 2, Err: errors.New("disk full")},
		fmt.Errorf("%w: %w", store.ErrBackup, errors.New("disk full")),
		store.ErrNotNew,
	}
	i18n.SetDefaultForTests(t, i18n.En)
	// app's own errors move in stage 6: only the words PlannedError puts around it here.
	if got := cs.PlannedError("api", app.ErrBranchChanged); got != "api: the branch changed; reading again" {
		t.Errorf("PlannedError(branch changed) = %q", got)
	}
	for _, e := range errs {
		for _, mig := range []bool{false, true} {
			if got := cs.EnterError("api", mig, e); got == "" || i18n.HasJapanese(got) {
				t.Errorf("EnterError(%v, %v) = %q", e, mig, got)
			}
		}
		if got := cs.PlannedError("api", e); got == "" || i18n.HasJapanese(got) {
			t.Errorf("PlannedError(%v) = %q", e, got)
		}
		if se := storeState(e); se != nil && i18n.HasJapanese(se.Reason.String()) {
			t.Errorf("storeState(%v) = %q", e, se.Reason)
		}
		out, _ := storeFailed(readmodel.CrossRepo{}, e)
		if i18n.HasJapanese(out.Reason.String()) {
			t.Errorf("failed(%v) = %q", e, out.Reason)
		}
	}
	got := cs.EnterError("api", true, fmt.Errorf("%w: %w", store.ErrBackup, errors.New("disk full")))
	if got != "could not migrate api: cannot make the copy (disk full); nothing was changed" {
		t.Errorf("backup = %q", got)
	}
	if got := cs.EnterError("api", false, store.ErrBusy); !strings.Contains(got, "another yugao is using api") {
		t.Errorf("busy = %q", got)
	}
}
