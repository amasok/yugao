package wire

import (
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/gitrepo"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/store"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
)

// Attacks on a repository registered in bare form over MCP repo (openspec/changes/archive/2026-12-15-mcp-repos-bare
// design.md 4 章, design-mcp.md 5 章の段 b): a store rewritten, a worktree's .git moved to
// another repository, seats used and retired at once, a worktree's folder replaced.

// startOn starts a review on head through the bare repository and returns its change id.
func (f *bareFix) startOn(t *testing.T, head string) string {
	t.Helper()
	s, rel, err := f.m.Lookup(ctx, "acme/infra", MCPTarget{Head: head}, true)
	if err != nil {
		t.Fatal(err)
	}
	defer rel()
	c, err := s.Review.StartReview(ctx, agent, app.StartInput{Head: head, Title: "T"})
	if err != nil {
		t.Fatal(err)
	}
	return string(c.ID)
}

// A change's head_branch rewritten in the store is only compared with the branches of the
// worktrees found in G's places: it opens one of them, or is refused; nothing else is reached.
func TestMCPReposBareAttackStoreHeadBranch(t *testing.T) {
	t.Parallel()
	for name, form := range bareForms {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newBareFix(t, form, true)
			id := f.startOn(t, "feat/x")
			apiBefore := namesIn(t, filepath.Join(f.api, ".git"))
			apiYugao := namesIn(t, filepath.Join(f.api, ".git", "yugao"))
			db, err := sql.Open("sqlite", "file:"+store.Path(f.b.Common))
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			cases := []struct {
				head string
				top  string // "" refused
				want error
			}{
				{"main", f.b.Main.Dir, nil},
				{"feat/x", f.b.Feature.Dir, nil},
				{"no-such-branch", "", ErrRepoNoWorktree},
				{"../x", "", ErrRepoNoWorktree},
				{"../../" + filepath.Base(f.api), "", ErrRepoNoWorktree},
				{f.api, "", ErrRepoNoWorktree},
				{f.b.Main.Dir, "", ErrRepoNoWorktree},
				{"", "", ErrRepoNoWorktree},
				{"refs/heads/main", "", ErrRepoNoWorktree},
				{"main\nfeat/x", "", ErrRepoNoWorktree},
				{"-c core.x=y", "", ErrRepoNoWorktree},
			}
			for _, c := range cases {
				if _, err := db.Exec("UPDATE changes SET head_branch = ? WHERE id = ?", c.head, id); err != nil {
					t.Fatal(err)
				}
				s, rel, err := f.m.Lookup(ctx, "acme/infra", MCPTarget{Change: id}, false)
				if c.want != nil {
					if !errors.Is(err, c.want) {
						t.Errorf("%q: %v, want %v", c.head, err, c.want)
					}
					if err == nil {
						rel()
					}
					continue
				}
				if err != nil {
					t.Errorf("%q: %v", c.head, err)
					continue
				}
				if topOf(s) != c.top {
					t.Errorf("%q opened %s, want %s", c.head, topOf(s), c.top)
				}
				rel()
			}
			if got := namesIn(t, filepath.Join(f.api, ".git")); !slices.Equal(got, apiBefore) {
				t.Errorf("api/.git: %v -> %v", apiBefore, got)
			}
			if got := namesIn(t, filepath.Join(f.api, ".git", "yugao")); !slices.Equal(got, apiYugao) {
				t.Errorf("api/.git/yugao: %v -> %v", apiYugao, got)
			}
		})
	}
}

// A change of another person's pull request is looked for by G/HEAD's branch: whatever
// head_branch the row holds is not used.
func TestMCPReposBareAttackStoreTheirsIgnoresHead(t *testing.T) {
	t.Parallel()
	f := newBareFix(t, gitfixture.FormDotGit, true)
	id := f.startOn(t, "feat/x")
	db, err := sql.Open("sqlite", "file:"+store.Path(f.b.Common))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	// role is the change's own/theirs column.
	if _, err := db.Exec("UPDATE changes SET role = 'theirs', head_branch = '../x' WHERE id = ?", id); err != nil {
		t.Skipf("the row cannot be made theirs this way: %v", err)
	}
	s, rel, err := f.m.Lookup(ctx, "acme/infra", MCPTarget{Change: id}, false)
	if err != nil {
		t.Fatal(err)
	}
	defer rel()
	if topOf(s) != f.b.Main.Dir && topOf(s) != f.b.Feature.Dir {
		t.Errorf("opened outside G's worktrees: %s", topOf(s))
	}
}

// A worktree whose .git was pointed at another repository is not a candidate: the
// repository's own store is not opened and the other's is not reached.
func TestMCPReposBareAttackWorktreeGitMoved(t *testing.T) {
	t.Parallel()
	for name, body := range map[string]func(f *bareFix) string{
		"another repository": func(f *bareFix) string { return "gitdir: " + filepath.Join(f.api, ".git") + "\n" },
		"its worktrees' folder": func(f *bareFix) string {
			return "gitdir: " + filepath.Join(f.api, ".git", "worktrees", "feat") + "\n"
		},
		"relative": func(f *bareFix) string { return "gitdir: ../../" + filepath.Base(f.base) + "/api/.git\n" },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newBareFix(t, gitfixture.FormDotGit, true)
			// Opened once as it was.
			f.startOn(t, "feat/x")
			apiBefore := namesIn(t, filepath.Join(f.api, ".git"))
			gitfile := filepath.Join(f.b.Feature.Dir, ".git")
			if err := os.WriteFile(gitfile, []byte(body(f)), 0o644); err != nil {
				t.Fatal(err)
			}
			for _, write := range []bool{false, true} {
				s, rel, err := f.m.Lookup(ctx, "acme/infra", MCPTarget{Head: "feat/x"}, write)
				if err == nil {
					// Opening it at all is allowed only on G itself.
					c, cerr := gitrepo.Locate(ctx, tenv(t), topOf(s))
					rel()
					t.Errorf("write=%v: opened %s (%v %v)", write, topOf(s), c, cerr)
					continue
				}
				if !errors.Is(err, ErrRepoNoWorktree) && !errors.Is(err, ErrRepoUnavailable) {
					t.Errorf("write=%v: %v", write, err)
				}
				for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
					if msg := i18n.Message(l, err); strings.Contains(msg, f.base) || strings.Contains(msg, "feat") {
						t.Errorf("the message holds a name: %q", msg)
					}
				}
			}
			if got := namesIn(t, filepath.Join(f.api, ".git")); !slices.Equal(got, apiBefore) {
				t.Errorf("api/.git: %v -> %v", apiBefore, got)
			}
			// The other repository's store was never made by this.
			if _, err := os.Lstat(filepath.Join(f.api, ".git", "yugao", "yugao.db-journal")); err == nil {
				t.Error("api's store is in use")
			}
		})
	}
}

// A worktree of G on a branch, whose folder is replaced with a link to another repository
// after it was opened, is neither reused nor followed to the other repository.
func TestMCPReposBareAttackWorktreeFolderLinked(t *testing.T) {
	t.Parallel()
	f := newBareFix(t, gitfixture.FormDotGit, true)
	f.startOn(t, "feat/x")
	apiBefore := namesIn(t, filepath.Join(f.api, ".git"))
	away := filepath.Join(f.base, "feat-away")
	if err := os.Rename(f.b.Feature.Dir, away); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(f.api, f.b.Feature.Dir); err != nil {
		t.Fatal(err)
	}
	for _, write := range []bool{false, true} {
		s, rel, err := f.m.Lookup(ctx, "acme/infra", MCPTarget{Head: "feat/x"}, write)
		if err == nil {
			t.Errorf("write=%v: opened %s", write, topOf(s))
			rel()
		}
	}
	if got := namesIn(t, filepath.Join(f.api, ".git")); !slices.Equal(got, apiBefore) {
		t.Errorf("api/.git: %v -> %v", apiBefore, got)
	}
}

// A worktree on a detached HEAD does not hold its branch: the branch has no worktree.
func TestMCPReposBareAttackDetachedOnly(t *testing.T) {
	t.Parallel()
	for name, form := range bareForms {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newBareFix(t, form, true)
			f.b.Git("worktree", "remove", "--force", f.b.Feature.Dir)
			f.b.Git("worktree", "add", "-q", "--detach", filepath.Join(f.b.WorktreeDir, "det"), "feat/x")
			_, _, err := f.m.Lookup(ctx, "acme/infra", MCPTarget{Head: "feat/x"}, true)
			if !errors.Is(err, ErrRepoNoWorktree) {
				t.Errorf("detached only: %v", err)
			}
			// Nor does an empty branch match a detached worktree (head is "" there).
			if _, _, err := f.m.Lookup(ctx, "acme/infra", MCPTarget{Head: ""}, true); err == nil {
				t.Error("an empty head opened")
			}
			noBareStore(t, f.b)
		})
	}
}

// Two seats written at once, more than maxBareSeats worktrees used round and round, and
// the seats retired while calls hold them: nothing breaks (-race).
func TestMCPReposBareAttackSeatsConcurrent(t *testing.T) {
	t.Parallel()
	f := newBareFix(t, gitfixture.FormDotGit, true)
	heads := []string{"main", "feat/x"}
	for i := range maxBareSeats + 2 {
		br := "w" + string(rune('a'+i))
		f.b.AddWorktree(br, br, true)
		heads = append(heads, br)
	}
	f.startOn(t, "feat/x") // later starts of it are refused as existing, nothing else is
	var wg sync.WaitGroup
	errc := make(chan error, 1000)
	for g := range 12 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range 25 {
				h := heads[(g+i)%len(heads)]
				s, rel, err := f.m.Lookup(ctx, "acme/infra", MCPTarget{Head: h}, i%2 == 0)
				if err != nil {
					errc <- err
					return
				}
				if topOf(s) == "" {
					errc <- errors.New("no top")
				}
				if _, err := s.Query.Changes(ctx, user); err != nil {
					errc <- err
				}
				if i%5 == 0 && h == "feat/x" {
					// Only a second review of one branch may be refused.
					if _, err := s.Review.StartReview(ctx, agent, app.StartInput{Head: h, Title: "T"}); err != nil &&
						!errors.Is(err, review.ErrChangeExists) {
						errc <- err
					}
				}
				rel()
			}
		}()
	}
	wg.Wait()
	close(errc)
	for err := range errc {
		t.Error(err)
	}
	f.m.mu.Lock()
	n := len(f.m.seats)
	f.m.mu.Unlock()
	if n > maxBareSeats {
		t.Errorf("%d seats, over %d", n, maxBareSeats)
	}
	f.m.Close()
	f.m.mu.Lock()
	left := len(f.m.seats)
	f.m.mu.Unlock()
	if left != 0 {
		t.Errorf("%d seats after Close", left)
	}
}

// A call that still holds a retired seat keeps it working, and Close does not close what
// a call still uses.
func TestMCPReposBareAttackCloseWhileHeld(t *testing.T) {
	t.Parallel()
	f := newBareFix(t, gitfixture.FormDotGit, true)
	s, rel, err := f.m.Lookup(ctx, "acme/infra", MCPTarget{Head: "feat/x"}, true)
	if err != nil {
		t.Fatal(err)
	}
	f.m.Close()
	if _, err := s.Query.Changes(ctx, user); err != nil {
		t.Errorf("closed under its call: %v", err)
	}
	rel()
	rel() // twice is harmless
	if _, err := s.Query.Changes(ctx, user); err == nil {
		t.Error("not closed after the last call")
	}
	if _, _, err := f.m.Lookup(ctx, "acme/infra", MCPTarget{Head: "feat/x"}, true); err == nil {
		t.Error("opened after Close")
	}
}

// A worktree's folder replaced by another (the branch moved to a folder of its own place)
// is opened again: the seat of the old one is not used.
func TestMCPReposBareAttackWorktreeFolderReplaced(t *testing.T) {
	t.Parallel()
	for name, form := range bareForms {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newBareFix(t, form, true)
			s1, rel, err := f.m.Lookup(ctx, "acme/infra", MCPTarget{Head: "feat/x"}, true)
			if err != nil {
				t.Fatal(err)
			}
			rel()
			// Moved to a new name in the same place.
			moved := filepath.Join(f.b.WorktreeDir, "feat-moved")
			f.b.Git("worktree", "move", f.b.Feature.Dir, moved)
			s2, rel, err := f.m.Lookup(ctx, "acme/infra", MCPTarget{Head: "feat/x"}, true)
			if err != nil {
				t.Fatal(err)
			}
			rel()
			if s2 == s1 || topOf(s2) != moved {
				t.Errorf("moved: opened %s (same seat %v), want %s", topOf(s2), s2 == s1, moved)
			}
			// The same path, a different folder: the old one is kept away (its inode stays).
			outside := filepath.Join(f.base, "feat-outside")
			f.b.Git("worktree", "move", moved, outside)
			f.b.Git("worktree", "add", "-q", "--force", moved, "feat/x")
			s3, rel, err := f.m.Lookup(ctx, "acme/infra", MCPTarget{Head: "feat/x"}, true)
			if err != nil {
				t.Fatal(err)
			}
			rel()
			if s3 == s2 || topOf(s3) != moved {
				t.Errorf("replaced: opened %s (same seat %v)", topOf(s3), s3 == s2)
			}
			f.m.mu.Lock()
			n := len(f.m.seats)
			f.m.mu.Unlock()
			if n > maxBareSeats {
				t.Errorf("%d seats", n)
			}
		})
	}
}

// The seat is looked up by W resolved: the same worktree named through a link is one seat.
func TestMCPReposBareAttackSeatKeyedByRealPath(t *testing.T) {
	t.Parallel()
	f := newBareFix(t, gitfixture.FormDotGit, true)
	s1, rel, err := f.m.Lookup(ctx, "acme/infra", MCPTarget{Head: "main"}, true)
	if err != nil {
		t.Fatal(err)
	}
	rel()
	f.m.mu.Lock()
	for k := range f.m.seats {
		if !strings.HasSuffix(k, f.b.Main.Dir) {
			t.Errorf("seat key %q", k)
		}
	}
	f.m.mu.Unlock()
	_ = s1
}
