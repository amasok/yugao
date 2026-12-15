package wire

import (
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
	"github.com/amasok/yugao/internal/workspace"
	"github.com/amasok/yugao/internal/xdg"
)

// Attacks on the other repositories of one yugao mcp (openspec/changes/archive/2026-12-15-mcp-repos
// design.md 6 章, design-mcp.md 4 章): the settings' way into a registered repository,
// stores of other versions, a .git moved to another repository, services kept open.

// namesIn is the names of dir's entries.
func namesIn(t *testing.T, dir string) []string {
	t.Helper()
	es, err := os.ReadDir(dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		t.Fatal(err)
	}
	var out []string
	for _, e := range es {
		out = append(out, e.Name())
	}
	slices.Sort(out)
	return out
}

// refusedAsNone checks what design.md 6 章 says of a refused setting: the name is not
// allowed to every call, nothing is listed or opened, and the user's log has one line, once,
// with no path.
func refusedAsNone(t *testing.T, f *mcpFix, m *MCPRepos) {
	t.Helper()
	if m.Enabled() {
		t.Error("enabled")
	}
	for i := 0; i < 3; i++ {
		for _, write := range []bool{false, true} {
			if _, _, err := m.Lookup(ctx, "acme/web", MCPTarget{}, write); !errors.Is(err, ErrRepoNotAllowed) {
				t.Errorf("lookup(write=%v): %v", write, err)
			}
		}
		if _, _, err := m.ReadOnly(ctx, "acme/web"); !errors.Is(err, ErrRepoNotAllowed) {
			t.Errorf("read only: %v", err)
		}
		if l, err := m.List(ctx); err != nil || len(l.Repos) != 0 || l.Repos == nil {
			t.Errorf("list = %+v, %v", l, err)
		}
	}
	log := f.log.String()
	if n := strings.Count(log, "\n"); n != 1 || !strings.HasSuffix(log, "\n") {
		t.Errorf("the log has %d lines: %q", n, log)
	}
	for _, p := range []string{f.base, tget(t, "HOME"), xdg.ConfigDir(tenv(t))} {
		if p != "" && strings.Contains(log, p) {
			t.Errorf("the log holds %q: %q", p, log)
		}
	}
	noStore(t, f.web)
}

// The way to config.toml passes a link placed inside a registered repository, a folder
// of the settings is a link into one, a link into the place of a registered repository's
// worktrees: all refused, the same way.
func TestMCPReposAttackGuardLinks(t *testing.T) {
	t.Parallel()
	cases := map[string]func(t *testing.T, f *mcpFix){
		// config.toml -> api/cfg-link -> outside/config.toml (the file itself is outside).
		"a link inside a repository to a file outside": func(t *testing.T, f *mcpFix) {
			real := filepath.Join(f.base, "outside", "config.toml")
			if err := os.MkdirAll(filepath.Dir(real), 0o700); err != nil {
				t.Fatal(err)
			}
			path := xdg.ConfigFile(tenv(t))
			if err := os.Rename(path, real); err != nil {
				t.Fatal(err)
			}
			mid := filepath.Join(f.api, "cfg-link")
			if err := os.Symlink(real, mid); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(mid, path); err != nil {
				t.Fatal(err)
			}
		},
		// the settings' folder yugao/ -> web/cfgdir (a folder of a registered repository).
		"the settings' folder a link into a repository": func(t *testing.T, f *mcpFix) {
			dir := xdg.ConfigDir(tenv(t))
			in := filepath.Join(f.web, "cfgdir")
			if err := os.Rename(dir, in); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(in, dir); err != nil {
				t.Fatal(err)
			}
		},
		// config.toml -> a file under the place of web's worktrees (outside web itself).
		"a link into a repository's worktrees": func(t *testing.T, f *mcpFix) {
			wts := filepath.Join(f.base, "wts")
			real := filepath.Join(wts, "x", "config.toml")
			if err := os.MkdirAll(filepath.Dir(real), 0o700); err != nil {
				t.Fatal(err)
			}
			path := xdg.ConfigFile(tenv(t))
			if err := os.Rename(path, real); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(real, path); err != nil {
				t.Fatal(err)
			}
			reg := workspace.NewRegistry(xdg.ConfigDir(tenv(t)), tget(t, "HOME"))
			if err := reg.SetWorktrees(f.web, workspace.Places{wts}, false); err != nil {
				t.Fatal(err)
			}
		},
	}
	for name, setup := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newMCPFix(t, `"acme/web"`)
			setup(t, f)
			refusedAsNone(t, f, f.repos(t))
		})
	}
}

// More than 100 names, and a name with *: the whole list is refused.
func TestMCPReposAttackGuardList(t *testing.T) {
	t.Parallel()
	many := []string{`"acme/web"`}
	for i := 0; i < 100; i++ {
		many = append(many, `"acme/r`+strconv.Itoa(i)+`"`)
	}
	for name, repos := range map[string]string{
		"101 names": strings.Join(many, ", "),
		"a star":    `"acme/web", "acme/*"`,
		"star only": `"*/*", "acme/web"`,
		"a dot dot": `"acme/web", "../x"`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newMCPFix(t, repos)
			refusedAsNone(t, f, f.repos(t))
		})
	}
	// Exactly 100 are taken.
	t.Run("100 names", func(t *testing.T) {
		t.Parallel()
		f := newMCPFix(t, strings.Join(many[:100], ", "))
		m := f.repos(t)
		if !m.Enabled() {
			t.Fatalf("100 names refused: %q", f.log.String())
		}
		if _, _, err := m.Lookup(ctx, "acme/web", MCPTarget{}, false); !errors.Is(err, ErrRepoNoData) {
			t.Errorf("lookup: %v", err)
		}
	})
}

// A registration whose worktrees are under ~/ cannot be checked without a home folder:
// [mcp] repos is then used for none (closed), in fixed words without a path. With the home
// folder known, the same registration is allowed.
func TestMCPReposAttackHomelessWorktrees(t *testing.T) {
	t.Parallel()
	f := newMCPFix(t, `"acme/web"`)
	reg := workspace.NewRegistry(xdg.ConfigDir(tenv(t)), tget(t, "HOME"))
	if err := reg.SetWorktrees((workspace.Entry{GitHub: "acme/web", Path: f.web}).Key(), workspace.Places{"~/wt"}, false); err != nil {
		t.Fatal(err)
	}
	if m := f.repos(t); !m.Enabled() {
		t.Fatalf("with a home folder: refused: %q", f.log.String())
	}
	t.Run("no home", func(t *testing.T) {
		f.log = &syncBuffer{}
		setVar(t, "HOME", "")
		setVar(t, "USERPROFILE", "")
		m := NewMCPRepos(ctx, f.home, WithEnv(tenv(t)), WithMCPLog(f.log))
		t.Cleanup(m.Close)
		if m.o.home != "" {
			t.Fatalf("home %q", m.o.home)
		}
		refusedAsNone(t, f, m)
		if got, want := f.log.String(), tMCPLogNoHome.In(i18n.Default())+"\n"; got != want {
			t.Errorf("log = %q, want %q", got, want)
		}
	})
}

// withoutWAL drops SQLite's own -wal and -shm files (opening a database makes them).
func withoutWAL(names []string) []string {
	return slices.DeleteFunc(slices.Clone(names), func(n string) bool {
		return strings.HasSuffix(n, "-wal") || strings.HasSuffix(n, "-shm")
	})
}

func setUserVersion(t *testing.T, db string, v int) {
	t.Helper()
	d, err := sql.Open("sqlite", "file:"+db)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if _, err := d.Exec("PRAGMA user_version = " + strconv.Itoa(v)); err != nil {
		t.Fatal(err)
	}
}

// A store of an older version is neither migrated nor backed up (no backups/); one of a
// newer version is refused in its own words.
func TestMCPReposAttackStoreVersions(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name string
		diff int
		want error
	}{{"older", -1, ErrRepoOldStore}, {"newer", 1, ErrRepoNewStore}} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			f := newMCPFix(t, `"acme/web"`)
			newStore(t, f.web)
			db := filepath.Join(f.web, ".git", "yugao", "yugao.db")
			setUserVersion(t, db, StoreVersion()+c.diff)
			before := withoutWAL(namesIn(t, filepath.Dir(db)))
			m := f.repos(t)
			for _, write := range []bool{false, true, false} {
				_, _, err := m.Lookup(ctx, "acme/web", MCPTarget{}, write)
				if !errors.Is(err, c.want) {
					t.Errorf("lookup(write=%v) = %v", write, err)
				}
				for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
					if msg := i18n.Message(l, err); strings.Contains(msg, f.base) {
						t.Errorf("the message holds a path: %q", msg)
					}
				}
			}
			if v := userVersion(t, db); v != StoreVersion()+c.diff {
				t.Errorf("user_version = %d", v)
			}
			if got := withoutWAL(namesIn(t, filepath.Dir(db))); !slices.Equal(got, before) {
				t.Errorf(".git/yugao: %v -> %v", before, got)
			}
			if _, err := os.Lstat(filepath.Join(filepath.Dir(db), "backups")); err == nil {
				t.Error("backups/ was made")
			}
			// What the read-only status says of it is a row, not an error that opens it.
			if _, _, err := m.ReadOnly(ctx, "acme/web"); err != nil {
				t.Errorf("read only: %v", err)
			}
			if v := userVersion(t, db); v != StoreVersion()+c.diff {
				t.Errorf("user_version after read = %d", v)
			}
		})
	}
}

// The .git of an allowed repository made a link or a gitfile to another repository:
// refused, with no path, and the other repository's store is not touched.
func TestMCPReposAttackGitSwapped(t *testing.T) {
	t.Parallel()
	for name, swap := range map[string]func(t *testing.T, f *mcpFix){
		"a link": func(t *testing.T, f *mcpFix) {
			if err := os.Symlink(filepath.Join(f.api, ".git"), filepath.Join(f.web, ".git")); err != nil {
				t.Fatal(err)
			}
		},
		"a gitfile": func(t *testing.T, f *mcpFix) {
			body := "gitdir: " + filepath.Join(f.api, ".git") + "\n"
			if err := os.WriteFile(filepath.Join(f.web, ".git"), []byte(body), 0o644); err != nil {
				t.Fatal(err)
			}
		},
		"a relative gitfile": func(t *testing.T, f *mcpFix) {
			if err := os.WriteFile(filepath.Join(f.web, ".git"), []byte("gitdir: ../api/.git\n"), 0o644); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newMCPFix(t, `"acme/web"`)
			m := f.repos(t)
			// It is opened once as it was, then swapped.
			if _, rel, err := m.Lookup(ctx, "acme/web", MCPTarget{}, true); err != nil {
				t.Fatal(err)
			} else {
				rel()
			}
			if err := os.Rename(filepath.Join(f.web, ".git"), filepath.Join(f.base, "web-git-away")); err != nil {
				t.Fatal(err)
			}
			swap(t, f)
			before := namesIn(t, filepath.Join(f.api, ".git"))
			beforeYugao := namesIn(t, filepath.Join(f.api, ".git", "yugao"))
			for _, write := range []bool{false, true} {
				s, rel, err := m.Lookup(ctx, "acme/web", MCPTarget{}, write)
				if err == nil {
					rel()
					t.Errorf("write=%v: opened (home? %v)", write, s == f.home)
					continue
				}
				for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
					if msg := i18n.Message(l, err); strings.Contains(msg, f.base) {
						t.Errorf("the message holds a path: %q", msg)
					}
				}
			}
			if st, _, err := m.ReadOnly(ctx, "acme/web"); err == nil {
				// Read only is allowed to answer, but never with the other repository's reviews.
				if s, rerr := st.Read(ctx); rerr == nil {
					for _, r := range s.Repos {
						if len(r.Rows) != 0 {
							t.Errorf("read only read the other repository: %+v", r)
						}
					}
				}
			}
			if got := namesIn(t, filepath.Join(f.api, ".git")); !slices.Equal(got, before) {
				t.Errorf("api/.git: %v -> %v", before, got)
			}
			if got := namesIn(t, filepath.Join(f.api, ".git", "yugao")); !slices.Equal(got, beforeYugao) {
				t.Errorf("api/.git/yugao: %v -> %v", beforeYugao, got)
			}
		})
	}
}

// mkRepoAgain makes a repository in dir where only its .git was moved away.
func mkRepoAgain(t *testing.T, dir string) {
	t.Helper()
	r := gitfixture.At(t, dir)
	r.Git("init", "-q", "-b", "main")
	r.Git("add", "README")
	r.Commit("init")
}

// A .git made again and again: every Services opened before is closed once its calls are
// done, so that the open ones do not grow.
func TestMCPReposAttackReopenLoop(t *testing.T) {
	t.Parallel()
	f := newMCPFix(t, `"acme/web"`)
	m := f.repos(t)
	var all []*Services
	for i := 0; i < 12; i++ {
		s, rel, err := m.Lookup(ctx, "acme/web", MCPTarget{}, true)
		if err != nil {
			t.Fatalf("round %d: %v", i, err)
		}
		all = append(all, s)
		rel()
		// The same .git is the same services.
		if s2, rel2, err := m.Lookup(ctx, "acme/web", MCPTarget{}, false); err != nil || s2 != s {
			t.Fatalf("round %d: again: %v", i, err)
		} else {
			rel2()
		}
		// Make .git again (the old one kept under another name, so that no inode is reused).
		away := filepath.Join(f.base, fmt.Sprintf("git-%d", i))
		if err := os.Rename(filepath.Join(f.web, ".git"), away); err != nil {
			t.Fatal(err)
		}
		mkRepoAgain(t, f.web)
	}
	open := 0
	for i, s := range all {
		if _, err := s.store.DataVersion(ctx); err == nil {
			open++
			if i != len(all)-1 {
				t.Errorf("services %d of %d are still open", i, len(all))
			}
		}
	}
	m.mu.Lock()
	seats := len(m.seats)
	m.mu.Unlock()
	if open > 1 || seats > 1 {
		t.Errorf("open %d, seats %d", open, seats)
	}
	m.Close()
	for i, s := range all {
		if _, err := s.store.DataVersion(ctx); err == nil {
			t.Errorf("services %d open after Close", i)
		}
	}
}

// Calls at once, with .git made again meanwhile: nothing fails but in the agent's words,
// each call's services stay open until it releases them, and all are closed after Close.
func TestMCPReposAttackConcurrentReopen(t *testing.T) {
	t.Parallel()
	f := newMCPFix(t, `"acme/web"`)
	m := f.repos(t)
	var wg sync.WaitGroup
	stop := make(chan struct{})
	var mu sync.Mutex
	var seen []*Services
	for g := 0; g < 6; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-stop:
					return
				default:
				}
				s, rel, err := m.Lookup(ctx, "acme/web", MCPTarget{}, true)
				if err != nil {
					if !errors.Is(err, ErrRepoUnavailable) && !errors.Is(err, ErrRepoNoData) && !errors.Is(err, ErrRepoMissing) {
						t.Errorf("lookup: %v", err)
					}
					continue
				}
				if _, err := s.store.DataVersion(ctx); err != nil {
					t.Errorf("services closed while in use: %v", err)
				}
				mu.Lock()
				seen = append(seen, s)
				mu.Unlock()
				rel()
			}
		}()
	}
	for i := 0; i < 5; i++ {
		away := filepath.Join(f.base, fmt.Sprintf("cgit-%d", i))
		if err := os.Rename(filepath.Join(f.web, ".git"), away); err != nil {
			t.Fatal(err)
		}
		mkRepoAgain(t, f.web)
	}
	close(stop)
	wg.Wait()
	m.Close()
	mu.Lock()
	defer mu.Unlock()
	for i, s := range seen {
		if _, err := s.store.DataVersion(ctx); err == nil {
			t.Fatalf("services %d open after Close", i)
		}
	}
}

// A store that is not a database: the agent's words, no path; the user's log has it.
func TestMCPReposAttackBrokenStore(t *testing.T) {
	t.Parallel()
	f := newMCPFix(t, `"acme/web"`)
	newStore(t, f.web)
	db := filepath.Join(f.web, ".git", "yugao", "yugao.db")
	if err := os.WriteFile(db, []byte("this is not a database, "+f.base), 0o600); err != nil {
		t.Fatal(err)
	}
	m := f.repos(t)
	for _, write := range []bool{false, true} {
		_, _, err := m.Lookup(ctx, "acme/web", MCPTarget{}, write)
		if err == nil {
			t.Fatalf("write=%v: opened", write)
		}
		for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
			for _, p := range []string{f.base, tget(t, "HOME")} {
				if msg := i18n.Message(l, err); strings.Contains(msg, p) {
					t.Errorf("write=%v: the message holds %q: %q", write, p, msg)
				}
			}
		}
	}
	st, _, err := m.ReadOnly(ctx, "acme/web")
	if err != nil {
		return
	}
	s, err := st.Read(ctx)
	if err != nil {
		return
	}
	for _, r := range s.Repos {
		reason := string(r.Reason)
		if strings.Contains(reason, f.base) || strings.Contains(reason, tget(t, "HOME")) {
			t.Errorf("the reason holds a path: %q", reason)
		}
	}
}
