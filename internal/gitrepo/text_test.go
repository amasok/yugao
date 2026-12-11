package gitrepo

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/i18n"
)

// withLang sets the language of Error() for one test (Issue #46).
func withLang(t *testing.T, l i18n.Lang) {
	t.Helper()
	i18n.SetDefault(l)
	t.Cleanup(func() { i18n.SetDefault(i18n.Ja) })
}

// The errors of running git are written in the language of whoever shows them (Issue
// #46): in English, no Japanese, and errors.Is still sees the sentinels.
func TestErrorsInEnglish(t *testing.T) {
	_, specErr := blobSpec("x", "a")
	_, pathErr := blobSpec(strings.Repeat("a", 40), "../a")
	_, hunkErr := parseHunkHeader("@@ nonsense")
	wrapped := i18n.Errorf(tWithCause, ErrNotRepo, errors.New("exit status 128"))
	errs := []error{ErrTooLarge, ErrNotFetched, ErrFileTooLarge, ErrBare, ErrNotRepo, ErrBadBranch,
		ErrDetached, ErrOldGit, errBadOID, errUnreadableLog, specErr, pathErr, hunkErr, wrapped,
		i18n.Errorf(tHookUnreadable, "/x/pre-push", os.ErrPermission), i18n.Errorf(tLargerThan, maxHookBytes)}
	for _, err := range errs {
		en, ja := i18n.Message(i18n.En, err), i18n.Message(i18n.Ja, err)
		if en == "" || i18n.HasJapanese(en) {
			t.Errorf("English %q (Japanese %q)", en, ja)
		}
		if !i18n.HasJapanese(ja) {
			t.Errorf("Japanese %q", ja)
		}
	}
	if !errors.Is(wrapped, ErrNotRepo) {
		t.Error("errors.Is(wrapped, ErrNotRepo) is false")
	}
	if !errors.Is(i18n.Errorf(tHookUnreadable, "p", os.ErrPermission), os.ErrPermission) {
		t.Error("the hook's error does not wrap its cause")
	}
}

// Why a .asana.json is not read is written when it is read, in the language of now.
func TestTaskFileWhyInEnglish(t *testing.T) {
	withLang(t, i18n.En)
	p := filepath.Join(t.TempDir(), ".asana.json")
	if err := os.Mkdir(p, 0o700); err != nil {
		t.Fatal(err)
	}
	_, err := readTaskFile(p)
	var te *outbox.TaskFileError
	if !errors.As(err, &te) || i18n.HasJapanese(te.Why) || !strings.Contains(te.Why, "not a regular file") {
		t.Errorf("readTaskFile = %v", err)
	}
}

// The value of a hook is part of the approval's fingerprint: the same in every language.
func TestHookValueSameInEnglish(t *testing.T) {
	ctx := context.Background()
	work, _ := repos(t)
	r, err := Open(ctx, osEnv, work)
	if err != nil {
		t.Fatal(err)
	}
	hook := filepath.Join(r.CommonDir(), "hooks", "pre-push")
	os.MkdirAll(filepath.Dir(hook), 0o755)
	if err := os.WriteFile(hook, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	ja, err := r.PushRuns(ctx, "origin")
	if err != nil {
		t.Fatal(err)
	}
	withLang(t, i18n.En)
	en, err := r.PushRuns(ctx, "origin")
	if err != nil {
		t.Fatal(err)
	}
	if outbox.PushRunsDigest(ja) != outbox.PushRunsDigest(en) {
		t.Errorf("the runs differ by language:\n%+v\n%+v", ja, en)
	}
	found := false
	for _, x := range en {
		if x.Kind == outbox.RunHook {
			found = true
			if !strings.HasSuffix(x.Value, " バイト") {
				t.Errorf("hook value %q", x.Value)
			}
		}
	}
	if !found {
		t.Errorf("no hook in %+v", en)
	}
}
