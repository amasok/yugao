package store

import (
	"errors"
	"testing"

	"github.com/amasok/yugao/internal/i18n"
)

// withLang sets the language of Error() for one test, and puts Japanese back after it (the
// tests that change it are not parallel).
func withLang(t *testing.T, l i18n.Lang) {
	t.Helper()
	i18n.SetDefault(l)
	t.Cleanup(func() { i18n.SetDefault(i18n.Ja) })
}

func noJapanese(t *testing.T, what string, ss ...string) {
	t.Helper()
	for _, s := range ss {
		if s == "" || i18n.HasJapanese(s) {
			t.Errorf("%s: %q", what, s)
		}
	}
}

// In English the store's errors have no Japanese, and errors.Is and errors.As find them
// as before (Issue #46, tasks.md 4.4).
func TestErrorsInEnglish(t *testing.T) {
	withLang(t, i18n.En)
	errs := []error{
		ErrNotNew, ErrSendLocked, ErrWebLocked, ErrNewerSchema, ErrNoData, ErrTooLarge, ErrTooBigValue,
		ErrShape, ErrSwapped, ErrTimeout, ErrBusy, ErrBackup, ErrVersionChanged, ErrVersion,
		&VersionError{Have: 1, Want: 2}, &VersionError{Have: 3, Want: 2},
		&MigrateError{Step: 2, Err: ErrShape},
		placeError(".git", tWhyMissing), placeError(".git/commondir", tWhyCommondir),
		&fileError{"/x/yugao", badTooOpen}, &fileError{"/x/yugao.db", badHardLink}, &fileError{"/x", 99},
	}
	for _, err := range errs {
		noJapanese(t, "Error", err.Error())
		noJapanese(t, "Message", i18n.Message(i18n.En, err))
		if !i18n.HasJapanese(i18n.Message(i18n.Ja, err)) && err != ErrBackup {
			t.Errorf("Message(Ja) = %q, want Japanese", i18n.Message(i18n.Ja, err))
		}
	}
	if !errors.Is(&VersionError{Have: 1, Want: 2}, ErrVersion) {
		t.Error("VersionError is not ErrVersion")
	}
	if !errors.Is(&MigrateError{Step: 2, Err: ErrShape}, ErrShape) {
		t.Error("MigrateError does not wrap its error")
	}
}

// placeErr tells the reason of checkDir and checkFile by its value, not by the text: in
// English (where the text has none of the Japanese words it once looked for) every reason
// is still told, and the PlaceError is written in the language asked for.
func TestPlaceErrByValue(t *testing.T) {
	for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
		withLang(t, l)
		for r, why := range placeWhys {
			var pe *PlaceError
			if !errors.As(placeErr(".git/yugao", &fileError{"/abs/yugao", r}), &pe) {
				t.Fatalf("%v: not a PlaceError", r)
			}
			if pe.why != why || pe.Why != why.In(l) || pe.Path != ".git/yugao" {
				t.Errorf("%v %v: PlaceError = %+v, want why %q", l, r, pe, why.In(l))
			}
			if got, want := pe.Localize(i18n.Ja), tPlace.F(i18n.Ja, ".git/yugao", why.In(i18n.Ja)); got != want {
				t.Errorf("Localize(Ja) = %q, want %q", got, want)
			}
			noJapanese(t, "Localize(En)", pe.Localize(i18n.En))
		}
	}
	var pe *PlaceError
	if !errors.As(placeErr("x", errors.New("other")), &pe) || pe.why != tWhyUnusable {
		t.Errorf("another error: %+v", pe)
	}
}
