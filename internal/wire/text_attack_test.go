package wire

import (
	"errors"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/store"
)

// A reason kept in a read model's field is written when it is made: switching the
// language afterwards does not change it (Issue #46).
func TestAttackReasonFixedAtCreation(t *testing.T) {
	if !inOwnProcess(t) {
		return
	}
	i18n.SetDefaultForTests(t, i18n.En)
	out, _ := storeFailed(readmodel.CrossRepo{}, store.ErrNoData)
	missing := say(tMissing)
	unread := unreadable(store.ErrBusy).String()
	i18n.SetDefaultForTests(t, i18n.Ja)
	if out.Reason != "no data" || missing != "not found" {
		t.Errorf("reasons changed with the language: %q %q", out.Reason, missing)
	}
	if i18n.HasJapanese(unread) || !strings.HasPrefix(unread, "cannot read: ") {
		t.Errorf("unreadable = %q", unread)
	}
	if got := say(tMissing); got != "見つかりません" {
		t.Errorf("Japanese reason = %q", got)
	}
	ja, _ := storeFailed(readmodel.CrossRepo{}, store.ErrNoData)
	if ja.Reason != "データなし" {
		t.Errorf("Japanese no data = %q", ja.Reason)
	}
	if got := unreadable(store.ErrBusy).String(); !strings.HasPrefix(got, "読めません: ") {
		t.Errorf("Japanese unreadable = %q", got)
	}
}

// reasonError shows one safe line of at most 200 characters in either language, and does
// not wrap what it shows.
func TestAttackReasonErrorShape(t *testing.T) {
	t.Parallel()
	long := errors.New("a\x1b[31m\n\tb " + strings.Repeat("あ", 500))
	re := reasonError{long}
	for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
		s := i18n.Message(l, re)
		if strings.ContainsAny(s, "\x1b\n\t") {
			t.Errorf("%v: control characters in %q", l, s)
		}
		if n := len([]rune(s)); n > 200 {
			t.Errorf("%v: %d characters", l, n)
		}
		if !strings.HasSuffix(s, "…") {
			t.Errorf("%v: not cut with …: %q", l, s)
		}
	}
	if errors.Unwrap(re) != nil || errors.Is(re, long) {
		t.Error("reasonError wraps its error")
	}
	if en := i18n.Message(i18n.En, i18n.Errorf(tKeyUnusable, reasonError{store.ErrBusy})); en == "" || i18n.HasJapanese(en) {
		t.Errorf("wrapped reasonError in English: %q", en)
	}
	if !errors.Is(errMissing, errMissing) || errors.Is(errMissing, ErrOtherCommonDir) {
		t.Error("errors.Is on the sentinels")
	}
	if got := i18n.Message(i18n.Ja, errMissing); got != "見つかりません" {
		t.Errorf("errMissing = %q", got)
	}
}

// The verbs of each pair agree between the languages (a mismatch would print
// %!s(MISSING)).
func TestAttackSameVerbs(t *testing.T) {
	t.Parallel()
	for _, tx := range []i18n.Text{tMigrateFailed, tMigrateFailedBackup, tEnterBusy, tEnterVersionChanged, tEnterNoBackup,
		tEnterMigrateFailed, tEnterNoData, tEnterOlder, tEnterNewer, tEnterFailed, tPlannedBranchChanged, tPlannedDataMade,
		tPlannedNoData, tPlannedOlder, tPlannedCannot, tUnreadable} {
		ja, en := tx.In(i18n.Ja), tx.In(i18n.En)
		if strings.Count(ja, "%") != strings.Count(en, "%") {
			t.Errorf("%q vs %q", ja, en)
		}
	}
}
