package wire

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/workspace"
	"github.com/amasok/yugao/internal/xdg"
)

// The MCP server starts another person's pull request only of the repository the user
// registered in folders.toml (#50): the store's repo_meta and .git/config, which a sandbox
// can write, name no other repository to read with the user's token.

// register registers the fixture's repository in the cross-repo view's folders.toml with
// owner/name gh.
func (f *pubFixture) register(t *testing.T, gh string) {
	t.Helper()
	fo := registration(t, filepath.Dir(f.repo.Dir))
	if err := fo.Add([]workspace.Repo{{Name: filepath.Base(f.repo.Dir), GitHub: gh}}); err != nil {
		t.Fatal(err)
	}
}

// registration is folder's registration in the folders.toml all the tests share, which
// keeps 100 folders at most: the folder's entry is taken out when t ends.
func registration(t *testing.T, folder string) *workspace.Folder {
	t.Helper()
	fo, err := workspace.New(xdg.ConfigDir(tenv(t)), folder)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := fo.Forget(); err != nil {
			t.Errorf("taking %s out of folders.toml: %v", folder, err)
		}
	})
	return fo
}

// readyForMCP is a theirs fixture whose key the TUI made (its start, then closed).
func readyForMCP(t *testing.T) *theirsFixture {
	t.Helper()
	w := newTheirs(t)
	w.start(t)
	if err := w.s.Review.Close(ctx, user, "pr:2"); err != nil {
		t.Fatal(err)
	}
	return w
}

// refused checks the MCP server's start of #2 is refused with want, before GitHub is
// read and with nothing fetched.
func (w *theirsFixture) refused(t *testing.T, m *Services, want error) {
	t.Helper()
	n := len(w.fake.Queries())
	before := w.ref(t, "refs/yugao/pr/2/head")
	_, _, err := m.Sync.StartTheirs(ctx, actor.AgentMCP("claude"), 2, nil)
	if !errors.Is(err, want) {
		t.Fatalf("err = %v, want %v", err, want)
	}
	if got := len(w.fake.Queries()); got != n {
		t.Errorf("GitHub was asked %d more times", got-n)
	}
	if got := w.ref(t, "refs/yugao/pr/2/head"); got != before {
		t.Errorf("refs/yugao/pr/2/head moved to %s", got)
	}
}

func TestMCPTheirsNeedsTheRegistration(t *testing.T) {
	t.Parallel()
	w := readyForMCP(t)
	m := w.openMCP(t)
	w.refused(t, m, app.ErrTheirsUnregistered)
	// Registered without an owner/name: still not known.
	w.register(t, "")
	w.refused(t, m, app.ErrTheirsUnregistered)
}

func TestMCPTheirsRegisteredStarts(t *testing.T) {
	t.Parallel()
	w := readyForMCP(t)
	w.register(t, "OCTO/hello")
	m := w.openMCP(t)
	c, _, err := m.Sync.StartTheirs(ctx, actor.AgentMCP("claude"), 2, nil)
	if err != nil {
		t.Fatal(err)
	}
	if c.HeadOID != w.head {
		t.Errorf("head = %s, want %s", c.HeadOID, w.head)
	}
}

func TestAttackMCPTheirsRepoMetaRewritten(t *testing.T) {
	t.Parallel()
	w := readyForMCP(t)
	w.register(t, "octo/hello")
	if _, err := w.rawDB(t).Exec(`UPDATE repo_meta SET owner = 'attacker', name = 'evil'`); err != nil {
		t.Fatal(err)
	}
	m := w.openMCP(t)
	w.refused(t, m, app.ErrTheirsRepoMismatch)
}

func TestAttackMCPTheirsRemoteRewritten(t *testing.T) {
	t.Parallel()
	w := readyForMCP(t)
	w.register(t, "octo/hello")
	// No repo_meta: the owner/name comes from .git/config.
	if _, err := w.rawDB(t).Exec(`DELETE FROM repo_meta`); err != nil {
		t.Fatal(err)
	}
	w.repo.Git("remote", "set-url", "origin", "https://github.com/attacker/evil.git")
	m := w.openMCP(t)
	w.refused(t, m, app.ErrTheirsRepoMismatch)
}

// The registration of another folder's repository of the same name does not count.
func TestAttackMCPTheirsOtherFolderRegistered(t *testing.T) {
	t.Parallel()
	w := readyForMCP(t)
	other := t.TempDir()
	fo := registration(t, other)
	if err := fo.Add([]workspace.Repo{{Name: filepath.Base(w.repo.Dir), GitHub: "octo/hello"}}); err != nil {
		t.Fatal(err)
	}
	m := w.openMCP(t)
	w.refused(t, m, app.ErrTheirsUnregistered)
}

// A work tree whose .git a sandbox made a link, or a gitfile, to a registered
// repository's .git does not borrow that repository's registration: the server running
// there reads no other person's pull request of it.
func TestAttackMCPTheirsBorrowedGitDir(t *testing.T) {
	t.Parallel()
	for _, how := range []string{"link", "gitfile"} {
		t.Run(how, func(t *testing.T) {
			w := readyForMCP(t)
			w.register(t, "octo/hello")
			other := filepath.Join(t.TempDir(), "sandboxed")
			if err := os.Mkdir(other, 0o755); err != nil {
				t.Fatal(err)
			}
			git := filepath.Join(w.repo.Dir, ".git")
			dotgit := filepath.Join(other, ".git")
			var err error
			if how == "link" {
				err = os.Symlink(git, dotgit)
			} else {
				err = os.WriteFile(dotgit, []byte("gitdir: "+git+"\n"), 0o644)
			}
			if err != nil {
				t.Fatal(err)
			}
			// #54: the server does not start there at all.
			n := len(w.fake.Queries())
			m, err := OpenMCP(ctx, other, WithEnv(tenv(t)), func(o *options) { o.stateDir = w.stateDir })
			if !errors.Is(err, ErrForeignGitDir) {
				if m != nil {
					m.Close()
				}
				t.Fatalf("OpenMCP = %v, want ErrForeignGitDir", err)
			}
			if got := len(w.fake.Queries()); got != n {
				t.Errorf("GitHub was asked %d more times", got-n)
			}
		})
	}
}
