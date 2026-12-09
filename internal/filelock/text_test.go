package filelock

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/i18n"
)

// What is not a regular file is refused with a pair (Issue #46), and LockOr returns the
// caller's busy error itself.
func TestErrorsInEnglish(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "d")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	_, err := Lock(dir, 0, "busy")
	if err == nil {
		t.Fatal("a folder was locked")
	}
	en, ja := i18n.Message(i18n.En, err), i18n.Message(i18n.Ja, err)
	if en != "d is not a regular file" || !i18n.HasJapanese(ja) {
		t.Errorf("English %q, Japanese %q", en, ja)
	}

	p := filepath.Join(t.TempDir(), "x.lock")
	unlock, err := Lock(p, time.Second, "busy")
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	busy := errors.New("held")
	if u, err := LockOr(p, 0, busy); err != busy {
		if u != nil {
			u()
		}
		t.Errorf("LockOr = %v", err)
	}
}
