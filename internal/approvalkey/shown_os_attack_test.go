package approvalkey

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/webauthn"
)

// The errors that come from the operating system (a folder that cannot be made, a file
// that cannot be created) carry the whole path in their own text. They reach an agent too,
// so they must not hold the home folder's name either.
func TestAttackOSErrorsHoldNoWholePath(t *testing.T) {
	t.Parallel()
	const secret = "someone-private"
	root := filepath.Join(t.TempDir(), secret)
	if err := os.MkdirAll(root, 0o700); err != nil {
		t.Fatal(err)
	}
	// blocker is a regular file where a folder is needed: MkdirAll fails with its path.
	blocker := filepath.Join(root, "blocker")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	inside := Inside{Common: filepath.Join(t.TempDir(), ".git")}
	deep := filepath.Join(blocker, "yugao")

	check := func(t *testing.T, err error) {
		t.Helper()
		if err == nil {
			t.Fatal("no error")
		}
		msgs := []string{err.Error()}
		for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
			msgs = append(msgs, i18n.Message(l, err))
		}
		for _, m := range msgs {
			if strings.Contains(m, secret) {
				t.Errorf("the whole path is in %q", m)
			}
		}
	}

	t.Run("key folder cannot be made", func(t *testing.T) {
		_, err := New(filepath.Join(deep, FileName), inside).Sign([]byte("m"))
		check(t, err)
	})
	t.Run("others gate folder cannot be made", func(t *testing.T) {
		check(t, NewOthersGate(filepath.Join(deep, OthersReadFile), []Inside{inside}).Update(func(*OthersRecord) bool { return true }))
	})
	t.Run("agent syncs folder cannot be made", func(t *testing.T) {
		check(t, NewAgentSyncs(filepath.Join(deep, "agent-sync.json"), []Inside{inside}).Take())
	})
	t.Run("web credentials folder cannot be made", func(t *testing.T) {
		k := New(filepath.Join(deep, FileName), inside)
		check(t, NewWebCredentials(k).Add(webauthn.Credential{ID: []byte("id"), PublicKey: []byte("pk")}))
	})
}
