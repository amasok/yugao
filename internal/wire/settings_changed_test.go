package wire

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/amasok/yugao/internal/app"
)

// #43 の 5: git's settings changed after the screen was confirmed (here, made unreadable):
// the approval is refused as changed (the TUI opens the screen again and says why), not
// with git's error alone, and nothing is sent.
func TestApproveAfterGitSettingsChanged(t *testing.T) {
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
	if _, err := f.s.Publish.Approve(ctx, user, approveInput(p)); !errors.Is(err, app.ErrChanged) {
		t.Errorf("Approve = %v, want ErrChanged", err)
	}
	f.send(t)
	f.noSend(t)
}
