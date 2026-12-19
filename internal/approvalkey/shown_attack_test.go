package approvalkey

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/i18n"
)

// The errors of the key and of the state folder's files reach an agent (MCP's errors,
// get_status's reasons): they name a file by its last two names, never by its whole path
// (which holds the home folder's, the user's name).
func TestAttackErrorsHoldNoWholePath(t *testing.T) {
	t.Parallel()
	repo := filepath.Join(t.TempDir(), "someone-private")
	common := filepath.Join(repo, ".git")
	check := func(t *testing.T, err error, want string) {
		t.Helper()
		if err == nil {
			t.Fatal("no error")
		}
		for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
			msg := i18n.Message(l, err)
			if strings.Contains(msg, "someone-private") || strings.Contains(msg, repo) {
				t.Errorf("%s: the whole path is in %q", l, msg)
			}
			if !strings.Contains(msg, want) {
				t.Errorf("%s: %q does not name %s", l, msg, want)
			}
		}
	}

	t.Run("key inside the repository", func(t *testing.T) {
		k := New(filepath.Join(repo, ".config", "yugao", FileName), Inside{Top: repo, Common: common})
		_, err := k.Sign([]byte("m"))
		check(t, err, filepath.Join("yugao", FileName))
	})
	t.Run("key of another owner", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "someone-private", "config", "yugao")
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		k := New(filepath.Join(dir, FileName), Inside{Common: filepath.Join(t.TempDir(), ".git")})
		if _, err := k.Sign([]byte("m")); err != nil {
			t.Fatal(err)
		}
		k.uid++
		_, err := k.Sign([]byte("m"))
		if err == nil {
			t.Fatal("no error")
		}
		for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
			if msg := i18n.Message(l, err); strings.Contains(msg, "someone-private") {
				t.Errorf("%s: the whole path is in %q", l, msg)
			}
		}
	})
	t.Run("reading times inside the repository", func(t *testing.T) {
		g := NewOthersGate(filepath.Join(repo, ".state", "yugao", OthersReadFile), []Inside{{Top: repo, Common: common}})
		err := g.Update(func(*OthersRecord) bool { return true })
		check(t, err, filepath.Join("yugao", OthersReadFile))
	})
}

func TestShown(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		filepath.Join(string(filepath.Separator), "home", "u", ".config", "yugao", "approval.key"): filepath.Join("yugao", "approval.key"),
		filepath.Join(string(filepath.Separator), "home", "u", ".config", "yugao"):                 filepath.Join(".config", "yugao"),
		filepath.Join(string(filepath.Separator), "x"):                                             "x",
		"approval.key": "approval.key",
	} {
		if got := shown(in); got != want {
			t.Errorf("shown(%q) = %q, want %q", in, got, want)
		}
	}
}
