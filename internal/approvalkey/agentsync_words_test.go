package approvalkey

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/i18n"
)

// A file of the counts, or of the agents' waits, that is refused is called what it is, not
// the approval key (#128), and the folder to move is the state's.
func TestRefusedCountIsNotCalledTheApprovalKey(t *testing.T) {
	count := func(path string, in []Inside) error { return NewAgentSyncs(path, in).Check() }
	check := func(t *testing.T, err error, what string) {
		t.Helper()
		if err == nil {
			t.Fatal("not refused")
		}
		ja, en := i18n.Message(i18n.Ja, err), i18n.Message(i18n.En, err)
		if strings.Contains(ja, "承認の鍵") || strings.Contains(en, "approval key") {
			t.Errorf("called the approval key: %q, %q", ja, en)
		}
		if !strings.Contains(ja, what) {
			t.Errorf("%q does not say %q", ja, what)
		}
	}
	t.Run("a link", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "state", AgentSyncFile)
		if err := os.Mkdir(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(filepath.Join(t.TempDir(), "elsewhere"), path); err != nil {
			t.Skip(err)
		}
		check(t, count(path, NoRepo()), "回数のファイル")
	})
	t.Run("a folder in its place", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "state", AgentSyncFile)
		if err := os.MkdirAll(path, 0o700); err != nil {
			t.Fatal(err)
		}
		check(t, count(path, NoRepo()), "回数のファイル")
	})
	t.Run("a folder others may write", func(t *testing.T) {
		if !checkPerms {
			t.Skip("no permission bits here")
		}
		dir := filepath.Join(t.TempDir(), "state")
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(dir, 0o777); err != nil {
			t.Fatal(err)
		}
		check(t, count(filepath.Join(dir, AgentSyncFile), NoRepo()), "回数のファイル")
	})
	t.Run("inside the repository", func(t *testing.T) {
		repo := t.TempDir()
		check(t, count(filepath.Join(repo, "state", AgentSyncFile), []Inside{{Common: repo}}), "XDG_STATE_HOME")
	})
	t.Run("the waits inside the repository", func(t *testing.T) {
		repo := t.TempDir()
		_, err := NewAgentWatches(filepath.Join(repo, "state", AgentWatchFile), []Inside{{Common: repo}}).
			Mark(aWatch("agent:mcp:claude-code", "", watchT0), watchT0)
		check(t, err, "XDG_STATE_HOME")
	})
}
