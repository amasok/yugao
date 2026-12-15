package wire

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/workspace"
	"github.com/amasok/yugao/internal/xdg"
)

// The other repositories of one yugao mcp (openspec/changes/archive/2026-12-15-mcp-repos design.md,
// design-mcp.md 4 章).

// syncBuffer is a log written from several calls at once.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// mcpFix are two registered repositories, acme/api (the server's own, with a store) and
// acme/web (no store yet), in a folder of the test's own.
type mcpFix struct {
	base, api, web string
	home           *Services
	log            *syncBuffer
}

func newMCPFix(t *testing.T, repos string) *mcpFix {
	t.Helper()
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	f := &mcpFix{base: base, api: filepath.Join(base, "api"), web: filepath.Join(base, "web"), log: &syncBuffer{}}
	mkRepo(t, f.api)
	mkRepo(t, f.web)
	registerMCP(t, workspace.Entry{GitHub: "acme/api", Path: f.api}, workspace.Entry{GitHub: "acme/web", Path: f.web})
	writeMCPConfig(t, repos)
	f.home, err = OpenMCP(ctx, f.api, WithEnv(tenv(t)))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.home.Close() })
	return f
}

func registerMCP(t *testing.T, es ...workspace.Entry) {
	t.Helper()
	reg := workspace.NewRegistry(xdg.ConfigDir(tenv(t)), tget(t, "HOME"))
	for _, e := range es {
		if err := reg.Add(e, false); err != nil {
			t.Fatal(err)
		}
	}
}

// writeMCPConfig writes config.toml with [mcp] repos = [repos] (repos as TOML strings).
func writeMCPConfig(t *testing.T, repos string) {
	t.Helper()
	path := xdg.ConfigFile(tenv(t))
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("[mcp]\nrepos = ["+repos+"]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
}

func (f *mcpFix) repos(t *testing.T) *MCPRepos {
	t.Helper()
	m := NewMCPRepos(ctx, f.home, WithEnv(tenv(t)), WithMCPLog(f.log))
	t.Cleanup(m.Close)
	return m
}

func noStore(t *testing.T, dir string) {
	t.Helper()
	if _, err := os.Lstat(filepath.Join(dir, ".git", "yugao")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("%s: .git/yugao is there (%v)", dir, err)
	}
}

func TestMCPReposListAndLog(t *testing.T) {
	t.Parallel()
	f := newMCPFix(t, `"acme/web", "ACME/WEB", "acme/gone"`)
	m := f.repos(t)
	if !m.Enabled() {
		t.Fatal("not enabled")
	}
	l, err := m.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if l.SchemaVersion != 1 || len(l.Repos) != 1 || l.Repos[0] != (readmodel.MCPRepo{Scope: "acme/web"}) {
		t.Errorf("list = %+v", l)
	}
	if _, err := m.List(ctx); err != nil {
		t.Fatal(err)
	}
	log := f.log.String()
	if strings.Count(log, "acme/gone") != 1 || strings.Contains(log, f.base) {
		t.Errorf("log = %q", log)
	}
	noStore(t, f.web)
}

// A reading tool never makes a store; a writing one does, once, and both get the same
// services after.
func TestMCPReposLookup(t *testing.T) {
	t.Parallel()
	f := newMCPFix(t, `"acme/web"`)
	m := f.repos(t)
	if _, _, err := m.Lookup(ctx, "acme/web", MCPTarget{}, false); !errors.Is(err, ErrRepoNoData) {
		t.Fatalf("read without a store: %v", err)
	}
	st, list, err := m.ReadOnly(ctx, "acme/web")
	if err != nil {
		t.Fatal(err)
	}
	s, err := st.Read(ctx)
	if err != nil || len(s.Repos) != 1 || s.Repos[0].Status != readmodel.CrossNoData || s.Repos[0].Scope != "acme/web" {
		t.Errorf("status = %+v, %v", s, err)
	}
	if _, err := list.List(ctx, ""); err != nil {
		t.Errorf("list: %v", err)
	}
	noStore(t, f.web)

	s1, rel1, err := m.Lookup(ctx, "acme/web", MCPTarget{}, true)
	if err != nil {
		t.Fatal(err)
	}
	defer rel1()
	if _, err := os.Stat(filepath.Join(f.web, ".git", "yugao", "yugao.db")); err != nil {
		t.Fatalf("no store made: %v", err)
	}
	s2, rel2, err := m.Lookup(ctx, "ACME/Web", MCPTarget{}, false)
	if err != nil {
		t.Fatal(err)
	}
	defer rel2()
	if s1 != s2 || s1 == f.home {
		t.Error("not the same services")
	}
	// The server's own scope is its own, listed or not.
	if h, rel, err := m.Lookup(ctx, "acme/api", MCPTarget{}, true); err != nil || h != f.home {
		t.Errorf("home: %v", err)
	} else {
		rel()
	}
}

// What is not allowed is refused in the same words, and nothing of it is opened.
func TestMCPReposRefused(t *testing.T) {
	t.Parallel()
	f := newMCPFix(t, `"acme/web"`)
	other := filepath.Join(f.base, "other")
	mkRepo(t, other)
	registerMCP(t, workspace.Entry{GitHub: "acme/other", Path: other})
	m := f.repos(t)
	for _, repo := range []string{"acme/other", "acme/none", "nobody/web"} {
		if _, _, err := m.Lookup(ctx, repo, MCPTarget{}, true); !errors.Is(err, ErrRepoNotAllowed) {
			t.Errorf("%s: %v", repo, err)
		}
	}
	noStore(t, other)
	for _, repo := range []string{"../x", "acme/*", "acme", strings.Repeat("a", 200) + "/" + strings.Repeat("b", 60), "acme/web\x1b", "acme/web.git"} {
		_, _, err := m.Lookup(ctx, repo, MCPTarget{}, false)
		if !errors.Is(err, ErrRepoArg) {
			t.Errorf("%q: %v", repo, err)
		}
	}
}

// The settings are read again on every call: a repository taken out is refused at once.
func TestMCPReposReadAgain(t *testing.T) {
	t.Parallel()
	f := newMCPFix(t, `"acme/web"`)
	m := f.repos(t)
	if l, _ := m.List(ctx); len(l.Repos) != 1 {
		t.Fatalf("list = %+v", l)
	}
	writeMCPConfig(t, `"acme/api"`)
	if _, _, err := m.Lookup(ctx, "acme/web", MCPTarget{}, true); !errors.Is(err, ErrRepoNotAllowed) {
		t.Errorf("taken out: %v", err)
	}
	// Broken settings are as none.
	if err := os.WriteFile(xdg.ConfigFile(tenv(t)), []byte("[mcp\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if l, _ := m.List(ctx); len(l.Repos) != 0 {
		t.Errorf("broken: %+v", l)
	}
	if !m.Enabled() {
		t.Error("Enabled changed after the start")
	}
}

// The guards of design.md 6 章: the state's folder inside an allowed repository, and
// config.toml a link into a registered one.
func TestMCPReposGuards(t *testing.T) {
	t.Parallel()
	t.Run("state", func(t *testing.T) {
		f := newMCPFix(t, `"acme/web"`)
		setVar(t, "XDG_STATE_HOME", filepath.Join(f.web, "state"))
		m := f.repos(t)
		if m.Enabled() {
			t.Error("enabled")
		}
		if _, _, err := m.Lookup(ctx, "acme/web", MCPTarget{}, false); !errors.Is(err, ErrRepoNotAllowed) {
			t.Errorf("lookup: %v", err)
		}
		if log := f.log.String(); strings.Count(log, "\n") != 1 || strings.Contains(log, f.base) {
			t.Errorf("log = %q", log)
		}
	})
	t.Run("link", func(t *testing.T) {
		f := newMCPFix(t, `"acme/web"`)
		path := xdg.ConfigFile(tenv(t))
		inside := filepath.Join(f.api, "dotfiles", "config.toml")
		if err := os.MkdirAll(filepath.Dir(inside), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(path, inside); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(inside, path); err != nil {
			t.Fatal(err)
		}
		m := f.repos(t)
		if l, _ := m.List(ctx); m.Enabled() || len(l.Repos) != 0 {
			t.Errorf("enabled %v, list %+v", m.Enabled(), l)
		}
		if log := f.log.String(); !strings.Contains(log, "config.toml") || strings.Contains(log, f.base) {
			t.Errorf("log = %q", log)
		}
	})
}

// A registration moved to another repository is opened again; the one before is closed
// once no call uses it, and the new one's store is the one written.
func TestMCPReposReopen(t *testing.T) {
	t.Parallel()
	f := newMCPFix(t, `"acme/web"`)
	m := f.repos(t)
	s1, rel1, err := m.Lookup(ctx, "acme/web", MCPTarget{}, true)
	if err != nil {
		t.Fatal(err)
	}
	web2 := filepath.Join(f.base, "web2")
	mkRepo(t, web2)
	reg := workspace.NewRegistry(xdg.ConfigDir(tenv(t)), tget(t, "HOME"))
	if err := reg.Remove(f.web, false); err != nil {
		t.Fatal(err)
	}
	registerMCP(t, workspace.Entry{GitHub: "acme/web", Path: web2})
	s2, rel2, err := m.Lookup(ctx, "acme/web", MCPTarget{}, true)
	if err != nil {
		t.Fatal(err)
	}
	defer rel2()
	if s1 == s2 {
		t.Fatal("not opened again")
	}
	if _, err := os.Stat(filepath.Join(web2, ".git", "yugao", "yugao.db")); err != nil {
		t.Errorf("web2: %v", err)
	}
	rel1()
	rel1() // twice is once
	if _, err := s1.store.DataVersion(ctx); err == nil {
		t.Error("the services before are still open")
	}
}

// Outside a repository: the status of every repository allowed, in fixed words.
func TestMCPReposFolderStatus(t *testing.T) {
	t.Parallel()
	f := newMCPFix(t, `"acme/web", "acme/api"`)
	m := NewMCPRepos(ctx, nil, WithEnv(tenv(t)))
	t.Cleanup(m.Close)
	st, err := m.FolderStatus(ctx)
	if err != nil {
		t.Fatal(err)
	}
	s, err := st.ReadWith(ctx, app.StatusAsk{})
	if err != nil {
		t.Fatal(err)
	}
	if s.Mode != readmodel.StatusFolder || len(s.Repos) != 2 {
		t.Fatalf("status = %+v", s)
	}
	for _, r := range s.Repos {
		if r.Scope == "" {
			t.Errorf("%s: no scope", r.Name)
		}
	}
	if _, _, err := m.Lookup(ctx, "acme/api", MCPTarget{}, false); err != nil {
		t.Errorf("api: %v", err)
	}
	noStore(t, f.web)
}
