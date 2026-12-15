package wire

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/store"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
	"github.com/amasok/yugao/internal/workspace"
)

// A repository registered in bare form, named by repo, is opened in the worktree of the
// branch the tool names (openspec/changes/archive/2026-12-15-mcp-repos-bare design.md 4 章, design-mcp.md 5
// 章の段 b).

var bareForms = map[string]int{"P/.git": gitfixture.FormDotGit, "P/.bare": gitfixture.FormDotBare, "name.git": gitfixture.FormNameGit}

// bareFix is the MCP repositories of a server in acme/api allowing acme/infra, a bare
// repository of form (its feature worktree on feat/x one commit ahead of main).
type bareFix struct {
	*mcpFix
	b *gitfixture.Bare
	m *MCPRepos
}

func newBareFix(t *testing.T, form int, places bool) *bareFix {
	t.Helper()
	f := newMCPFix(t, `"acme/infra"`)
	b := gitfixture.NewBare(t, form)
	b.Feature.Write("a.go", lines(30, map[int]string{10: "changed 10"}))
	b.Feature.Commit("change a.go")
	e := workspace.Entry{GitHub: "acme/infra", Path: b.Dir}
	if places && form == gitfixture.FormNameGit {
		e.Worktrees = workspace.Places{b.WorktreeDir}
	}
	registerMCP(t, e)
	return &bareFix{mcpFix: f, b: b, m: f.repos(t)}
}

// topOf is where s was opened.
func topOf(s *Services) string { return s.top.String() }

func TestMCPReposBareOpensBranchWorktree(t *testing.T) {
	t.Parallel()
	for name, form := range bareForms {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newBareFix(t, form, true)
			s, rel, err := f.m.Lookup(ctx, "acme/infra", MCPTarget{Head: "feat/x"}, true)
			if err != nil {
				t.Fatal(err)
			}
			if topOf(s) != f.b.Feature.Dir {
				t.Errorf("opened in %s, want %s", topOf(s), f.b.Feature.Dir)
			}
			c, err := s.Review.StartReview(ctx, agent, app.StartInput{Head: "feat/x", Title: "X"})
			if err != nil {
				t.Fatal(err)
			}
			th, err := s.Review.AddComment(ctx, agent, app.CommentInput{Change: string(c.ID), Body: "note"})
			if err != nil {
				t.Fatal(err)
			}
			rel()
			if _, err := os.Lstat(store.Path(f.b.Common)); err != nil {
				t.Fatalf("no store in G: %v", err)
			}
			// The change (by id, its last 6, the branch's name) and the thread open the
			// same seat.
			id := string(c.ID)
			for _, tg := range []MCPTarget{{Change: id}, {Change: id[len(id)-6:]}, {Change: "feat/x"}, {Thread: string(th.ID)}} {
				s2, rel2, err := f.m.Lookup(ctx, "acme/infra", tg, false)
				if err != nil {
					t.Fatalf("%+v: %v", tg, err)
				}
				if s2 != s {
					t.Errorf("%+v: another seat (%s)", tg, topOf(s2))
				}
				rel2()
			}
			// A branch's name with no change is that branch: its worktree, or none.
			if s3, rel3, err := f.m.Lookup(ctx, "acme/infra", MCPTarget{Change: "main"}, false); err != nil || topOf(s3) != f.b.Main.Dir {
				t.Errorf("change main: %v", err)
			} else {
				rel3()
			}
			if _, _, err := f.m.Lookup(ctx, "acme/infra", MCPTarget{Change: "nosuchbranch"}, false); !errors.Is(err, ErrRepoNoWorktree) {
				t.Errorf("change nosuchbranch: %v", err)
			}
			if _, _, err := f.m.Lookup(ctx, "acme/infra", MCPTarget{Thread: "th_00000000000000000000000000"}, false); err == nil {
				t.Error("an unknown thread opened")
			}
			// Reading tools need no branch, and run no git.
			st, list, err := f.m.ReadOnly(ctx, "acme/infra")
			if err != nil || st == nil || list == nil {
				t.Fatalf("read only: %v", err)
			}
			l, err := list.List(ctx, "")
			if err != nil {
				t.Fatal(err)
			}
			for _, a := range l.Approvals {
				if a.WebPath != "" {
					t.Errorf("a bare form's row has web_path %q", a.WebPath)
				}
			}
		})
	}
}

// Another person's pull request opens G/HEAD's worktree (main), else the first found.
func TestMCPReposBareTheirs(t *testing.T) {
	t.Parallel()
	f := newBareFix(t, gitfixture.FormDotGit, true)
	s, rel, err := f.m.Lookup(ctx, "acme/infra", MCPTarget{PR: 7}, true)
	if err != nil {
		t.Fatal(err)
	}
	rel()
	if topOf(s) != f.b.Main.Dir {
		t.Errorf("opened in %s, want main's worktree", topOf(s))
	}
	// G/HEAD's worktree gone: the first found (feat).
	f.b.Git("worktree", "remove", "--force", f.b.Main.Dir)
	s, rel, err = f.m.Lookup(ctx, "acme/infra", MCPTarget{PR: 7}, true)
	if err != nil {
		t.Fatal(err)
	}
	rel()
	if topOf(s) != f.b.Feature.Dir {
		t.Errorf("opened in %s, want the first found", topOf(s))
	}
	f.b.Git("worktree", "remove", "--force", f.b.Feature.Dir)
	if _, _, err := f.m.Lookup(ctx, "acme/infra", MCPTarget{PR: 7}, true); !errors.Is(err, ErrRepoNoWorktree) {
		t.Errorf("no worktree: %v", err)
	}
}

// What is refused, in fixed words: no input, no path, no worktree's name.
func TestMCPReposBareRefused(t *testing.T) {
	t.Parallel()
	f := newBareFix(t, gitfixture.FormDotGit, true)
	f.b.Git("worktree", "add", "-q", "--detach", filepath.Join(f.b.WorktreeDir, "loose"), "main")
	cases := []struct {
		name string
		t    MCPTarget
		want error
	}{
		{"none", MCPTarget{}, ErrRepoNeedsBranch},
		{"bad head", MCPTarget{Head: "-x..y"}, ErrRepoBranchArg},
		{"no worktree", MCPTarget{Head: "nosuchbranch"}, ErrRepoNoWorktree},
		{"a change with no store", MCPTarget{Change: "nosuchbranch"}, ErrRepoNoData},
	}
	for _, c := range cases {
		_, _, err := f.m.Lookup(ctx, "acme/infra", c.t, true)
		if !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", c.name, err, c.want)
			continue
		}
		for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
			msg := i18n.Message(l, err)
			if strings.Contains(msg, f.b.Dir) || strings.Contains(msg, "nosuchbranch") || strings.Contains(msg, "loose") ||
				strings.Contains(msg, "feat") || strings.Contains(msg, "/tmp") {
				t.Errorf("%s: %q holds the input or a path", c.name, msg)
			}
		}
	}
	var ie *app.InputError
	if _, _, err := f.m.Lookup(ctx, "acme/infra", MCPTarget{}, true); !errors.As(err, &ie) {
		t.Errorf("no branch is not an argument's error: %v", err)
	}
	if _, _, err := f.m.Lookup(ctx, "acme/infra", MCPTarget{Head: "a b"}, true); !errors.As(err, &ie) || ie.Field != "head" {
		t.Errorf("a bad head is not head's error: %v", err)
	}
	// Two worktrees on one branch.
	f.b.Git("worktree", "add", "-q", "--force", filepath.Join(f.b.WorktreeDir, "feat2"), "feat/x")
	if _, _, err := f.m.Lookup(ctx, "acme/infra", MCPTarget{Head: "feat/x"}, true); !errors.Is(err, ErrRepoWorktreeTwice) {
		t.Errorf("twice: %v", err)
	}
	// No store yet: a change id cannot be read.
	if _, _, err := f.m.Lookup(ctx, "acme/infra", MCPTarget{Change: "chg_00000000000000000000000000"}, false); !errors.Is(err, ErrRepoNoData) {
		t.Errorf("no store: %v", err)
	}
	noBareStore(t, f.b)
}

func noBareStore(t *testing.T, b *gitfixture.Bare) {
	t.Helper()
	if _, err := os.Lstat(filepath.Join(b.Common, "yugao")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("G/yugao is there (%v)", err)
	}
}

// Form 3 without a place for its worktrees is refused.
func TestMCPReposBareNoPlace(t *testing.T) {
	t.Parallel()
	f := newBareFix(t, gitfixture.FormNameGit, false)
	if _, _, err := f.m.Lookup(ctx, "acme/infra", MCPTarget{Head: "feat/x"}, true); !errors.Is(err, ErrRepoNoPlace) {
		t.Errorf("no place: %v", err)
	}
	noBareStore(t, f.b)
}

// One scope keeps at most maxBareSeats worktrees open: the one used least recently gives
// way, closed when no call uses it.
func TestMCPReposBareSeats(t *testing.T) {
	t.Parallel()
	f := newBareFix(t, gitfixture.FormDotGit, true)
	heads := []string{"main", "feat/x"}
	for i := range maxBareSeats - 1 {
		br := "w" + string(rune('a'+i))
		f.b.AddWorktree(br, br, true)
		heads = append(heads, br)
	}
	var first *Services
	var firstRel func()
	for i, h := range heads {
		s, rel, err := f.m.Lookup(ctx, "acme/infra", MCPTarget{Head: h}, true)
		if err != nil {
			t.Fatalf("%s: %v", h, err)
		}
		if i == 0 {
			first, firstRel = s, rel // still in use when it gives way
		} else {
			rel()
		}
	}
	f.m.mu.Lock()
	n := len(f.m.seats)
	f.m.mu.Unlock()
	if n != maxBareSeats {
		t.Errorf("%d seats, want %d", n, maxBareSeats)
	}
	// The retired seat still works for the call that holds it, and is closed after.
	if _, err := first.Query.Changes(ctx, user); err != nil {
		t.Errorf("the retired seat closed under its call: %v", err)
	}
	firstRel()
	if _, err := first.Query.Changes(ctx, user); err == nil {
		t.Error("the retired seat was not closed")
	}
	// main again: a new seat.
	s, rel, err := f.m.Lookup(ctx, "acme/infra", MCPTarget{Head: "main"}, true)
	if err != nil {
		t.Fatal(err)
	}
	rel()
	if s == first {
		t.Error("the retired seat was used again")
	}
}
