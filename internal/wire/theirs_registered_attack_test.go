package wire

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/github"
	"github.com/amasok/yugao/internal/gitrepo"
	"github.com/amasok/yugao/internal/workspace"
	"github.com/amasok/yugao/internal/xdg"
)

// Attacks on the MCP server's check of the registration (#50).

// openMCPAt is openMCP for a directory other than the fixture's repository.
func (f *pubFixture) openMCPAt(t *testing.T, dir string) *Services {
	t.Helper()
	s, err := OpenMCP(ctx, dir, WithGitHubClient(func(context.Context) (*github.Client, error) {
		return github.New("gho_test", github.WithEndpoint(f.fake.URL+"/graphql"), github.WithHTTPClient(f.fake.Client()))
	}), func(o *options) { o.stateDir = f.stateDir })
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

// The registration names another repository than the store's: refused before GitHub.
func TestAttackMCPTheirsRegistrationDiffersFromStore(t *testing.T) {
	w := readyForMCP(t)
	w.register(t, "other/hello")
	m := w.openMCP(t)
	w.refused(t, m, app.ErrTheirsRepoMismatch)
}

// A registered name with a longer/shorter owner, or a prefix of the right one, is not it.
func TestAttackMCPTheirsRegistrationNotAPrefixMatch(t *testing.T) {
	for _, gh := range []string{"octo/hell", "oct/hello", "octo/hello2", "xocto/hello"} {
		t.Run(gh, func(t *testing.T) {
			w := readyForMCP(t)
			w.register(t, gh)
			w.refused(t, w.openMCP(t), app.ErrTheirsRepoMismatch)
		})
	}
}

// The registration is read at every start: one taken away while the server runs stops it,
// one changed to another repository stops it.
func TestAttackMCPTheirsRegistrationChangesWhileRunning(t *testing.T) {
	w := readyForMCP(t)
	w.register(t, "octo/hello")
	m := w.openMCP(t)
	fo, err := workspace.New(xdg.ConfigDir(), filepath.Dir(w.repo.Dir))
	if err != nil {
		t.Fatal(err)
	}
	if err := fo.Remove(filepath.Base(w.repo.Dir)); err != nil {
		t.Fatal(err)
	}
	w.refused(t, m, app.ErrTheirsUnregistered)
	w.register(t, "attacker/evil")
	w.refused(t, m, app.ErrTheirsRepoMismatch)
}

// A repository registered under another case of its name is not the registered one.
func TestAttackMCPTheirsNameCase(t *testing.T) {
	w := readyForMCP(t)
	name := filepath.Base(w.repo.Dir)
	up := strings.ToUpper(name)
	if up == name {
		up = strings.ToLower(name)
	}
	fo, err := workspace.New(xdg.ConfigDir(), filepath.Dir(w.repo.Dir))
	if err != nil {
		t.Fatal(err)
	}
	if err := fo.Add([]workspace.Repo{{Name: up, GitHub: "octo/hello"}}); err != nil {
		t.Skipf("not registrable: %v", err)
	}
	w.refused(t, w.openMCP(t), app.ErrTheirsUnregistered)
}

// The server opened through a symbolic link to the folder is the same repository.
func TestAttackMCPTheirsOpenedThroughFolderLink(t *testing.T) {
	w := readyForMCP(t)
	w.register(t, "octo/hello")
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(filepath.Dir(w.repo.Dir), link); err != nil {
		t.Fatal(err)
	}
	m := w.openMCPAt(t, filepath.Join(link, filepath.Base(w.repo.Dir)))
	if _, _, err := m.Sync.StartTheirs(ctx, actor.AgentMCP("claude"), 2, nil); err != nil {
		t.Fatalf("err = %v", err)
	}
}

// A symbolic link to the repository, in a folder that registers the link's name, is not
// a registered repository of that name: the registration is of the real one.
func TestAttackMCPTheirsRepoLinkedFromRegisteredFolder(t *testing.T) {
	w := readyForMCP(t)
	folder := t.TempDir()
	if err := os.Symlink(w.repo.Dir, filepath.Join(folder, "alias")); err != nil {
		t.Fatal(err)
	}
	fo, err := workspace.New(xdg.ConfigDir(), folder)
	if err != nil {
		t.Fatal(err)
	}
	if err := fo.Add([]workspace.Repo{{Name: "alias", GitHub: "octo/hello"}}); err != nil {
		t.Skipf("not registrable: %v", err)
	}
	m := w.openMCPAt(t, filepath.Join(folder, "alias"))
	_, _, err = m.Sync.StartTheirs(ctx, actor.AgentMCP("claude"), 2, nil)
	if !errors.Is(err, app.ErrTheirsUnregistered) {
		t.Fatalf("err = %v", err)
	}
}

// A linked worktree of the registered repository shares its common directory: it starts.
func TestAttackMCPTheirsFromLinkedWorktree(t *testing.T) {
	w := readyForMCP(t)
	w.register(t, "octo/hello")
	wt := filepath.Join(t.TempDir(), "wt")
	gitRun(t, w.repo.Dir, "worktree", "add", "-q", "-b", "wt-branch", wt)
	gitrepo.RedirectRepoForTests(t, wt, originURL, w.bare)
	m := w.openMCPAt(t, wt)
	if _, _, err := m.Sync.StartTheirs(ctx, actor.AgentMCP("claude"), 2, nil); err != nil {
		t.Fatalf("err = %v", err)
	}
}

// A linked worktree inside another registered folder does not borrow that folder's
// registration of its own name: the common directory decides.
func TestAttackMCPTheirsWorktreeNamedLikeRegistered(t *testing.T) {
	w := readyForMCP(t)
	folder := t.TempDir()
	wt := filepath.Join(folder, "reg")
	gitRun(t, w.repo.Dir, "worktree", "add", "-q", "-b", "wt-reg", wt)
	fo, err := workspace.New(xdg.ConfigDir(), folder)
	if err != nil {
		t.Fatal(err)
	}
	if err := fo.Add([]workspace.Repo{{Name: "reg", GitHub: "octo/hello"}}); err != nil {
		t.Skipf("not registrable: %v", err)
	}
	m := w.openMCPAt(t, wt)
	_, _, err = m.Sync.StartTheirs(ctx, actor.AgentMCP("claude"), 2, nil)
	if !errors.Is(err, app.ErrTheirsUnregistered) {
		t.Fatalf("err = %v", err)
	}
}

// The .git moved elsewhere and linked back: the common directory is the real one, in a
// folder that is not registered.
func TestAttackMCPTheirsGitDirIsALink(t *testing.T) {
	w := readyForMCP(t)
	w.register(t, "octo/hello")
	m0 := w.openMCP(t)
	m0.Close()
	elsewhere := filepath.Join(t.TempDir(), "real")
	if err := os.MkdirAll(elsewhere, 0o755); err != nil {
		t.Fatal(err)
	}
	git := filepath.Join(w.repo.Dir, ".git")
	if err := os.Rename(git, filepath.Join(elsewhere, ".git")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(elsewhere, ".git"), git); err != nil {
		t.Fatal(err)
	}
	m, err := OpenMCP(ctx, w.repo.Dir, WithGitHubClient(func(context.Context) (*github.Client, error) {
		return github.New("gho_test", github.WithEndpoint(w.fake.URL+"/graphql"), github.WithHTTPClient(w.fake.Client()))
	}), func(o *options) { o.stateDir = w.stateDir })
	if err != nil {
		t.Skipf("the store is not opened through a linked .git: %v", err)
	}
	defer m.Close()
	n := len(w.fake.Queries())
	_, _, err = m.Sync.StartTheirs(ctx, actor.AgentMCP("claude"), 2, nil)
	if !errors.Is(err, app.ErrTheirsUnregistered) {
		t.Fatalf("err = %v", err)
	}
	if got := len(w.fake.Queries()); got != n {
		t.Errorf("GitHub was asked %d more times", got-n)
	}
}

// The user's TUI start is unchanged: no registration needed.
func TestAttackUserStartNeedsNoRegistration(t *testing.T) {
	w := newTheirs(t)
	if _, _, err := w.s.Sync.StartTheirs(ctx, user, 2, nil); err != nil {
		t.Fatal(err)
	}
}

// The other paths that choose the owner/name are guarded by the link's signature, which
// holds owner/name: with repo_meta rewritten (or removed and .git/config rewritten) after
// a theirs change exists, the MCP server's sync, the TUI's fetch and the fast-forward's
// LinkedPR all refuse, and GitHub is not asked.
func TestAttackRewrittenRepoMetaStopsEveryOtherPath(t *testing.T) {
	for name, rewrite := range map[string]func(t *testing.T, w *theirsFixture){
		"repo_meta": func(t *testing.T, w *theirsFixture) {
			if _, err := w.rawDB(t).Exec(`UPDATE repo_meta SET owner = 'attacker', name = 'evil'`); err != nil {
				t.Fatal(err)
			}
		},
		"repo_meta owner only": func(t *testing.T, w *theirsFixture) {
			if _, err := w.rawDB(t).Exec(`UPDATE repo_meta SET owner = 'attacker'`); err != nil {
				t.Fatal(err)
			}
		},
		"repo_meta removed, remote rewritten": func(t *testing.T, w *theirsFixture) {
			if _, err := w.rawDB(t).Exec(`DELETE FROM repo_meta`); err != nil {
				t.Skipf("the store refused: %v", err)
			}
			w.repo.Git("remote", "set-url", "origin", "https://github.com/attacker/evil.git")
		},
	} {
		t.Run(name, func(t *testing.T) {
			w := newTheirs(t)
			w.register(t, "octo/hello")
			c := w.start(t)
			rewrite(t, w)
			m := w.openMCP(t)
			n := len(w.fake.Queries())
			if _, err := m.Sync.SyncPR(ctx, actor.AgentMCP("claude"), c.ID, app.SyncOptions{Force: true}); err == nil {
				t.Error("SyncPR worked after repo_meta was rewritten")
			}
			if _, err := w.s.Sync.FetchTheirs(ctx, user, c.ID, nil); err == nil {
				t.Error("FetchTheirs worked after repo_meta was rewritten")
			}
			if _, err := w.s.Sync.LinkedPR(ctx, c.ID); err == nil {
				t.Error("LinkedPR gave a pull request after repo_meta was rewritten")
			}
			if got := len(w.fake.Queries()); got != n {
				t.Errorf("GitHub was asked %d more times", got-n)
			}
		})
	}
}
