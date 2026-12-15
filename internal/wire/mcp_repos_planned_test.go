package wire

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
	"github.com/amasok/yugao/internal/workspace"
	"github.com/amasok/yugao/internal/xdg"
)

// The planned branches of an allowed repository whose store is not read (its .git/yugao
// made a link by the sandbox) carry the reason in fixed words, as the rows do: the
// store's own words, which may hold a path, are not shown (openspec/changes/archive/2026-12-15-mcp-repos
// design.md 8 章, design-mcp.md 2.2).
func TestMCPReposPlannedReasonIsFixed(t *testing.T) {
	t.Parallel()
	f := newMCPFix(t, `"acme/web"`)
	gitfixture.At(t, f.web).Git("worktree", "add", "-q", "-b", "feat/search", filepath.Join(".worktrees", "search"))
	reg := workspace.NewRegistry(xdg.ConfigDir(tenv(t)), tget(t, "HOME"))
	if err := reg.SetPlanned(".worktrees", false); err != nil {
		t.Fatal(err)
	}
	elsewhere := filepath.Join(f.base, "elsewhere")
	if err := os.MkdirAll(elsewhere, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(elsewhere, filepath.Join(f.web, ".git", "yugao")); err != nil {
		t.Fatal(err)
	}
	m := f.repos(t)
	want := say(tListUnreadable).String()

	check := func(t *testing.T, st *app.Status) {
		t.Helper()
		s, err := st.ReadWith(ctx, app.StatusAsk{Planned: true})
		if err != nil {
			t.Fatal(err)
		}
		if s.Planned == nil || len(s.Planned.Notes) != 1 {
			t.Fatalf("not one note of the store not read: %s", plannedRows(s.Planned))
		}
		if got := s.Planned.Notes[0].Text.String(); got != want {
			t.Errorf("note = %q, want %q", got, want)
		}
		b, err := json.Marshal(s)
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range []string{f.base, tget(t, "HOME"), ".git"} {
			if strings.Contains(string(b), p) {
				t.Errorf("the status holds %q: %s", p, b)
			}
		}
	}
	t.Run("repo", func(t *testing.T) {
		st, _, err := m.ReadOnly(ctx, "acme/web")
		if err != nil {
			t.Fatal(err)
		}
		check(t, st)
	})
	t.Run("outside", func(t *testing.T) {
		st, err := m.FolderStatus(ctx)
		if err != nil {
			t.Fatal(err)
		}
		check(t, st)
	})
}

// A registered folder gone is missing in list_repos, as get_review {repo} says.
func TestMCPReposListGoneIsMissing(t *testing.T) {
	t.Parallel()
	f := newMCPFix(t, `"acme/web"`)
	if err := os.RemoveAll(f.web); err != nil {
		t.Fatal(err)
	}
	m := f.repos(t)
	l, err := m.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(l.Repos) != 1 || !l.Repos[0].Missing {
		t.Errorf("list = %+v, want acme/web missing", l.Repos)
	}
	if _, _, err := m.Lookup(ctx, "acme/web", MCPTarget{}, false); err != ErrRepoMissing {
		t.Errorf("lookup = %v, want ErrRepoMissing", err)
	}
}

// Not opening a repository is written once while the reason stays the same.
func TestMCPReposOpenLoggedOnce(t *testing.T) {
	t.Parallel()
	f := newMCPFix(t, `"acme/web"`)
	if err := os.MkdirAll(filepath.Join(f.web, ".git", "yugao"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(f.web, ".git", "yugao", "yugao.db"), []byte("not a database"), 0o600); err != nil {
		t.Fatal(err)
	}
	m := f.repos(t)
	for range 3 {
		if _, _, err := m.Lookup(ctx, "acme/web", MCPTarget{}, false); err == nil {
			t.Fatal("opened")
		}
	}
	if n := strings.Count(f.log.String(), "acme/web"); n != 1 {
		t.Errorf("written %d times: %q", n, f.log.String())
	}
}
