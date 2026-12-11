//go:build unix

package wire

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/amasok/yugao/internal/app"
)

// #43 の 5: what runs on push could not be read again at the approval (here a pre-push
// hook made a FIFO after the screen): the approval is refused as changed, saying why (the
// TUI opens the screen again with it), not with git's error alone; nothing is sent.
func TestApproveAfterPushRunsChanged(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	p := f.prepare(t)
	hook := filepath.Join(f.repo.Dir, ".git", "hooks", "pre-push")
	if err := os.MkdirAll(filepath.Dir(hook), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(hook, 0o755); err != nil {
		t.Fatal(err)
	}
	_, err := f.s.Publish.Approve(ctx, user, approveInput(p))
	if !errors.Is(err, app.ErrChanged) || !strings.Contains(err.Error(), "フック") {
		t.Errorf("Approve = %v, want ErrChanged with the hook", err)
	}
	f.send(t)
	f.noSend(t)
}

// What is not git's reading (the same branch for head and base, a store not of GitHub)
// keeps its own error: only the reading of what runs on push is taken as a change.
func TestApproveKeepsOtherErrors(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	p := f.prepare(t)
	cfg, err := os.OpenFile(filepath.Join(f.repo.Dir, ".git", "config"), os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := cfg.WriteString("[broken\n"); err != nil {
		t.Fatal(err)
	}
	cfg.Close()
	if _, err := f.s.Publish.Approve(ctx, user, approveInput(p)); err == nil || errors.Is(err, app.ErrChanged) {
		t.Errorf("Approve = %v, want git's own error", err)
	}
}
