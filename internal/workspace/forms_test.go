//go:build !windows

package workspace

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
	"github.com/amasok/yugao/internal/xdg"
)

// The forms of a repository and its worktrees (openspec/changes/archive/2026-12-14-ghq-anywhere
// design-bare.md 1・2・3・5 章), with real repositories made by git in temporary folders.

func repoErr(t *testing.T, err error) string {
	t.Helper()
	var re *RepoError
	if !errors.As(err, &re) {
		t.Fatalf("err = %v, want a *RepoError", err)
	}
	return re.Error()
}

func TestFindRepoForms(t *testing.T) {
	t.Parallel()
	normal := gitfixture.New(t)
	got, err := FindRepo(normal.Dir)
	if err != nil || got.Form != FormNormal || got.Common.String() != filepath.Join(normal.Dir, ".git") {
		t.Errorf("normal: %+v, %v", got, err)
	}
	for _, c := range []struct {
		form int
		want Form
	}{{gitfixture.FormDotGit, FormDotGit}, {gitfixture.FormDotBare, FormDotBare}, {gitfixture.FormNameGit, FormNameGit}} {
		b := gitfixture.NewBare(t, c.form)
		got, err := FindRepo(b.Dir)
		if err != nil || got.Form != c.want || got.Common.String() != b.Common || got.Dir != b.Dir {
			t.Errorf("form %d: %+v, %v (want common %s)", c.form, got, err, b.Common)
		}
		if !got.Form.Bare() {
			t.Errorf("form %d is not bare", c.form)
		}
		// A worktree of it is not a repository to register (its .git is a gitfile).
		if _, err := FindRepo(b.Feature.Dir); err == nil {
			t.Errorf("form %d: its worktree was found as a repository", c.form)
		}
	}
	if _, err := FindRepo(filepath.Join(t.TempDir(), "none")); !errors.Is(err, ErrMissing) {
		t.Errorf("missing: %v", err)
	}
}

// A bare repository registered by its folder P (forms 2 and 3; form 1 is wire's
// TestMCPRegisteredBareWorktreesAndMatching) is the repository of its worktrees: the
// entry read back from repos.toml leads, by FindRepo, to the common directory git gives in
// a worktree (os.SameFile), and not to the one of another clone of the same owner/name.
// wire's own match (registeredRepo: duplicates and two hits refused) is checked in these
// forms by mcpserver's TestAttackMCPRegisteredBoundaryEndToEnd and
// TestGetStatusReviewsRegisteredBareWorktree.
func TestRegisteredBareMatchesItsWorktrees(t *testing.T) {
	t.Parallel()
	for name, form := range map[string]int{"P/.bare": gitfixture.FormDotBare, "name.git": gitfixture.FormNameGit} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			b := gitfixture.NewBare(t, form)
			reg := NewRegistry(filepath.Join(t.TempDir(), "cfg"), "")
			if err := reg.Add(Entry{GitHub: "octo/hello", Path: b.Dir}, false); err != nil {
				t.Fatal(err)
			}
			es, err := reg.Load()
			if err != nil || es.Refused != "" || len(es.Repos) != 1 {
				t.Fatalf("load = %+v, %v", es, err)
			}
			e := es.Repos[0]
			if e.GitHub != "octo/hello" || e.Path != b.Dir || e.Duplicate {
				t.Fatalf("entry = %+v", e)
			}
			f, err := FindRepo(e.Path)
			if err != nil {
				t.Fatal(err)
			}
			entry, err := os.Stat(f.Common.String())
			if err != nil {
				t.Fatal(err)
			}
			for _, wt := range []*gitfixture.Repo{b.Feature, b.Main} {
				common := strings.TrimSpace(wt.Git("rev-parse", "--path-format=absolute", "--git-common-dir"))
				fi, err := os.Stat(common)
				if err != nil || !os.SameFile(entry, fi) {
					t.Errorf("%s: git's common %s is not the entry's %s (%v)", wt.Dir, common, f.Common, err)
				}
			}
			other := gitfixture.New(t)
			ofi, err := os.Stat(filepath.Join(other.Dir, ".git"))
			if err != nil {
				t.Fatal(err)
			}
			if os.SameFile(entry, ofi) {
				t.Error("another clone matches the entry")
			}
		})
	}
}

// core.bare is read as git reads it.
func TestParseCore(t *testing.T) {
	t.Parallel()
	cases := map[string]bool{
		"[core]\n\tbare = true\n":                  true,
		"[core]\n\tbare = yes\n":                   true,
		"[core]\n\tbare = ON\n":                    true,
		"[core]\n\tbare = 1\n":                     true,
		"[core]\n\tbare\n":                         true,
		"[Core]\n\tBare = True\n":                  true,
		"[core] bare = true\n":                     true,
		"[core]\n\tbare = \"true\" # yes\n":        true,
		"[core]\n\tbare = 0\n":                     false,
		"[core]\n\tbare = false\n":                 false,
		"[core]\n\tbare =\n":                       false,
		"[core]\n\tbare = true\n\tbare = false\n":  false,
		"[core]\n\tbare = false\n[core]\n\tbare\n": true,
		"[remote \"core\"]\n\tbare = true\n":       false,
		"[core \"x\"]\n\tbare = true\n":            false,
		"[other]\n\tbare = true\n":                 false,
		"; [core]\n\tbare = true\n":                false,
		"[include]\n\tpath = bare.cfg\n":           false,
		"[core]\n\tbarely = true\n":                false,
	}
	for in, want := range cases {
		if got := parseCore([]byte(in)).bare; got != want {
			t.Errorf("%q: bare = %v, want %v", in, got, want)
		}
	}
	if !parseCore([]byte("[core]\n\tworktree = /x\n")).worktree {
		t.Error("core.worktree not seen")
	}
}

// core.bare is not read through an include.
func TestFindRepoIncludeIsNotFollowed(t *testing.T) {
	t.Parallel()
	b := gitfixture.NewBare(t, gitfixture.FormDotGit)
	cfg := filepath.Join(b.Common, "config")
	body, _ := os.ReadFile(cfg)
	body = []byte(strings.Replace(string(body), "bare = true", "bare = false", 1))
	os.WriteFile(filepath.Join(b.Common, "bare.cfg"), []byte("[core]\n\tbare = true\n"), 0o644)
	os.WriteFile(cfg, append(body, []byte("[include]\n\tpath = bare.cfg\n")...), 0o644)
	got, err := FindRepo(b.Dir)
	if err != nil || got.Form != FormNormal {
		t.Errorf("include followed: %+v, %v", got, err)
	}
}

func TestFindRepoCoreWorktree(t *testing.T) {
	t.Parallel()
	for _, form := range []int{gitfixture.FormDotGit, gitfixture.FormDotBare, gitfixture.FormNameGit} {
		b := gitfixture.NewBare(t, form)
		f, _ := os.OpenFile(filepath.Join(b.Common, "config"), os.O_APPEND|os.O_WRONLY, 0)
		f.WriteString("[core]\n\tworktree = /elsewhere\n")
		f.Close()
		if _, err := FindRepo(b.Dir); !strings.Contains(repoErr(t, err), "core.worktree") {
			t.Errorf("form %d: %v", form, err)
		}
	}
	n := gitfixture.New(t)
	n.Git("config", "core.worktree", "/elsewhere")
	if _, err := FindRepo(n.Dir); !strings.Contains(repoErr(t, err), "core.worktree") {
		t.Errorf("normal: %v", err)
	}
}

// Form 2's gitfile names one folder right under P, a bare repository of the user's:
// anything else is refused.
func TestFindRepoDotBareGitfile(t *testing.T) {
	t.Parallel()
	other := gitfixture.NewBare(t, gitfixture.FormDotBare)
	cases := map[string]func(t *testing.T, b *gitfixture.Bare) string{
		"parent":    func(t *testing.T, b *gitfixture.Bare) string { return "gitdir: ../other/.bare\n" },
		"absolute":  func(t *testing.T, b *gitfixture.Bare) string { return "gitdir: " + other.Common + "\n" },
		"two names": func(t *testing.T, b *gitfixture.Bare) string { return "gitdir: sub/dir\n" },
		"dot git":   func(t *testing.T, b *gitfixture.Bare) string { return "gitdir: .git\n" },
		"dot":       func(t *testing.T, b *gitfixture.Bare) string { return "gitdir: .\n" },
		"dotdot":    func(t *testing.T, b *gitfixture.Bare) string { return "gitdir: ..\n" },
		"two lines": func(t *testing.T, b *gitfixture.Bare) string { return "gitdir: .bare\ngitdir: .bare\n" },
		"too long":  func(t *testing.T, b *gitfixture.Bare) string { return "gitdir: .bare" + strings.Repeat(" ", 1100) },
		"link": func(t *testing.T, b *gitfixture.Bare) string {
			os.Symlink(other.Common, filepath.Join(b.Dir, ".linked"))
			return "gitdir: .linked\n"
		},
		"not bare": func(t *testing.T, b *gitfixture.Bare) string {
			cfg := filepath.Join(b.Common, "config")
			body, _ := os.ReadFile(cfg)
			os.WriteFile(cfg, []byte(strings.Replace(string(body), "bare = true", "bare = false", 1)), 0o644)
			return "gitdir: ./.bare\n"
		},
		"no config bare": func(t *testing.T, b *gitfixture.Bare) string {
			os.Mkdir(filepath.Join(b.Dir, ".plain"), 0o755)
			return "gitdir: .plain\n"
		},
		"writable": func(t *testing.T, b *gitfixture.Bare) string {
			os.Chmod(b.Common, 0o777)
			return "gitdir: .bare\n"
		},
		"commondir": func(t *testing.T, b *gitfixture.Bare) string {
			os.WriteFile(filepath.Join(b.Common, "commondir"), []byte("..\n"), 0o644)
			return "gitdir: .bare\n"
		},
	}
	for name, spoil := range cases {
		t.Run(name, func(t *testing.T) {
			b := gitfixture.NewBare(t, gitfixture.FormDotBare)
			body := spoil(t, b)
			if err := os.WriteFile(filepath.Join(b.Dir, ".git"), []byte(body), 0o644); err != nil {
				t.Fatal(err)
			}
			if got, err := FindRepo(b.Dir); err == nil {
				t.Errorf("found %+v", got)
			}
		})
	}
	// "./.bare" and ".bare" are the same.
	b := gitfixture.NewBare(t, gitfixture.FormDotBare)
	os.WriteFile(filepath.Join(b.Dir, ".git"), []byte("gitdir: .bare\n"), 0o644)
	if got, err := FindRepo(b.Dir); err != nil || got.Form != FormDotBare {
		t.Errorf(".bare: %+v, %v", got, err)
	}
}

// Another user's gitfile (or bare repository) is refused.
func TestFindRepoAnotherOwner(t *testing.T) {
	t.Parallel()
	b := gitfixture.NewBare(t, gitfixture.FormDotBare)
	p := osProbe()
	p.uid++
	if _, err := p.findRepo(b.Dir); err == nil {
		t.Error("another user's repository found")
	}
}

func TestFindRepoNameGit(t *testing.T) {
	t.Parallel()
	b := gitfixture.NewBare(t, gitfixture.FormNameGit)
	// Renamed so that it does not end with .git: not form 3.
	plain := strings.TrimSuffix(b.Dir, ".git") + "-plain"
	if err := os.Rename(b.Dir, plain); err != nil {
		t.Fatal(err)
	}
	if _, err := FindRepo(plain); err == nil {
		t.Error("a bare repository not named .git found")
	}
	os.Rename(plain, b.Dir)
	for name, spoil := range map[string]func(){
		"no HEAD":   func() { os.Rename(filepath.Join(b.Dir, "HEAD"), filepath.Join(b.Dir, "HEAD.x")) },
		"no refs":   func() { os.Rename(filepath.Join(b.Dir, "refs"), filepath.Join(b.Dir, "refs.x")) },
		"commondir": func() { os.WriteFile(filepath.Join(b.Dir, "commondir"), []byte(".\n"), 0o644) },
	} {
		spoil()
		if _, err := FindRepo(b.Dir); err == nil {
			t.Errorf("%s: found", name)
		}
		os.Rename(filepath.Join(b.Dir, "HEAD.x"), filepath.Join(b.Dir, "HEAD"))
		os.Rename(filepath.Join(b.Dir, "refs.x"), filepath.Join(b.Dir, "refs"))
		os.Remove(filepath.Join(b.Dir, "commondir"))
	}
	if _, err := FindRepo(b.Dir); err != nil {
		t.Errorf("restored: %v", err)
	}
}

// A folder's registration reads only the normal form (the bare forms through repos.toml).
func TestCheckRepoRefusesBare(t *testing.T) {
	t.Parallel()
	b := gitfixture.NewBare(t, gitfixture.FormDotGit)
	f, err := New(filepath.Join(t.TempDir(), "yugao"), filepath.Dir(b.Dir))
	if err != nil {
		t.Fatal(err)
	}
	if err := f.CheckRepo(filepath.Base(b.Dir)); !strings.Contains(repoErr(t, err), "bare") {
		t.Errorf("CheckRepo = %v", err)
	}
}

// repoWorktrees is Registry.RepoWorktrees for a registration kept in configDir, of the user
// whose home folder is home.
func repoWorktrees(dir string, places Places, home, configDir string) (Worktrees, error) {
	return NewRegistry(configDir, home).RepoWorktrees(dir, places)
}

func listOf(t *testing.T, w Worktrees, err error) string {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
	return branches(w)
}

func TestRepoWorktreesBareForms(t *testing.T) {
	t.Parallel()
	for _, form := range []int{gitfixture.FormDotGit, gitfixture.FormDotBare} {
		b := gitfixture.NewBare(t, form)
		w, err := repoWorktrees(b.Dir, pl(""), os.Getenv("HOME"), xdg.ConfigDir(env.OS()))
		if got := listOf(t, w, err); got != "feat=feat/x,main=main" {
			t.Errorf("form %d: %q", form, got)
		}
		if w.Head != "main" || w.Excluded != 0 {
			t.Errorf("form %d: head %q, excluded %d", form, w.Head, w.Excluded)
		}
		if p := w.Planned(); len(p) != 1 || p[0].Branch != "feat/x" {
			t.Errorf("form %d: planned %+v", form, p)
		}
		w2, err := repoWorktrees(b.Dir, pl("."), os.Getenv("HOME"), xdg.ConfigDir(env.OS()))
		if listOf(t, w2, err) != "feat=feat/x,main=main" {
			t.Errorf("form %d with .: %+v", form, w2)
		}
		// The entry's place is looked in after P itself (openspec/changes/archive/2026-12-15-mcp-repos-bare
		// design.md 1 章).
		b.WorktreeDir = filepath.Join(b.Dir, "wt")
		b.AddWorktree("third", "third", true)
		w3, err := repoWorktrees(b.Dir, pl("wt"), os.Getenv("HOME"), xdg.ConfigDir(env.OS()))
		if got := listOf(t, w3, err); got != "feat=feat/x,main=main,wt/third=third" {
			t.Errorf("form %d with wt: %q", form, got)
		}
	}
}

// Form 2's bare repository, named without a dot, is not taken for a worktree.
func TestRepoWorktreesDotBareUndotted(t *testing.T) {
	t.Parallel()
	b := gitfixture.NewBare(t, gitfixture.FormDotBare)
	if err := os.Rename(b.Common, filepath.Join(b.Dir, "bare")); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(b.Dir, ".git"), []byte("gitdir: bare\n"), 0o644)
	w, err := repoWorktrees(b.Dir, pl(""), os.Getenv("HOME"), xdg.ConfigDir(env.OS()))
	if err != nil {
		t.Fatal(err)
	}
	// The worktrees' records still name .bare, so they no longer check out; the bare
	// folder is not counted at all.
	if w.Excluded != 2 || len(w.List) != 0 {
		t.Errorf("w = %+v", w)
	}
}

func TestRepoWorktreesNameGit(t *testing.T) {
	t.Parallel()
	b := gitfixture.NewBare(t, gitfixture.FormNameGit)
	if _, err := repoWorktrees(b.Dir, pl(""), os.Getenv("HOME"), xdg.ConfigDir(env.OS())); !strings.Contains(repoErr(t, err), "p で決めて") {
		t.Errorf("no place: %v", err)
	}
	w, err := repoWorktrees(b.Dir, pl(b.WorktreeDir), os.Getenv("HOME"), xdg.ConfigDir(env.OS()))
	want := filepath.Join(b.WorktreeDir, "feat") + "=feat/x," + filepath.Join(b.WorktreeDir, "main") + "=main"
	if got := listOf(t, w, err); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	if w.Head != "main" {
		t.Errorf("head %q", w.Head)
	}
	for _, bad := range []string{"relative", "/", b.WorktreeDir + "/", b.WorktreeDir + "/../x"} {
		if _, err := repoWorktrees(b.Dir, pl(bad), os.Getenv("HOME"), xdg.ConfigDir(env.OS())); err == nil {
			t.Errorf("place %q accepted", bad)
		}
	}
	// A place through a link is not used.
	link := b.WorktreeDir + "-link"
	os.Symlink(b.WorktreeDir, link)
	if _, err := repoWorktrees(b.Dir, pl(link), os.Getenv("HOME"), xdg.ConfigDir(env.OS())); err == nil {
		t.Error("a linked place accepted")
	}
	// A place not made yet is no worktree.
	if w, err := repoWorktrees(b.Dir, pl(b.WorktreeDir+"-none"), os.Getenv("HOME"), xdg.ConfigDir(env.OS())); err != nil || len(w.List) != 0 {
		t.Errorf("missing place: %+v, %v", w, err)
	}
}

// Form 3's absolute worktrees place is refused when it is the home folder or the
// settings' folder (or inside it, even before it exists or through a link).
func TestRepoWorktreesNameGitHomeAndSettings(t *testing.T) {
	t.Parallel()
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	home := filepath.Join(base, "home")
	if err := os.MkdirAll(home, 0o755); err != nil {
		t.Fatal(err)
	}
	cfgHome := filepath.Join(base, "xdg")
	cfg := xdg.ConfigDir(env.Map(map[string]string{"HOME": home, "XDG_CONFIG_HOME": cfgHome}))

	b := gitfixture.NewBare(t, gitfixture.FormNameGit)
	// Even before cfg exists on disk, cfg and cfg/wt are refused as *RepoError.
	for _, bad := range []string{home, cfg, filepath.Join(cfg, "wt"), filepath.Join(base, "esc\x1b")} {
		if _, err := repoWorktrees(b.Dir, pl(bad), home, cfg); err == nil {
			t.Errorf("place %q accepted", bad)
		} else {
			repoErr(t, err)
		}
	}
	// Once cfg and links exist, cfg, cfg/wt and links to them or home are refused.
	if err := os.MkdirAll(filepath.Join(cfg, "wt"), 0o700); err != nil {
		t.Fatal(err)
	}
	cfgLink := filepath.Join(base, "cfglink")
	if err := os.Symlink(cfg, cfgLink); err != nil {
		t.Fatal(err)
	}
	homeLink := filepath.Join(base, "homelink")
	if err := os.Symlink(home, homeLink); err != nil {
		t.Fatal(err)
	}
	badPlaces := []string{home, homeLink, cfg, filepath.Join(cfg, "wt"), cfgLink, filepath.Join(cfgLink, "wt")}
	if runtime.GOOS == "darwin" {
		badPlaces = append(badPlaces, strings.ToUpper(cfg), filepath.Join(strings.ToUpper(cfg), "wt"))
	}
	for _, bad := range badPlaces {
		if _, err := repoWorktrees(b.Dir, pl(bad), home, cfg); err == nil {
			t.Errorf("place %q accepted", bad)
		} else {
			repoErr(t, err)
		}
	}
	// A folder inside home (not home itself, not cfg) is allowed.
	inHome := filepath.Join(home, "wt")
	b.WorktreeDir = inHome
	b.AddWorktree("topic", "topic", true)
	w, err := repoWorktrees(b.Dir, pl(inHome), home, cfg)
	if got := listOf(t, w, err); got != filepath.Join(inHome, "topic")+"=topic" {
		t.Errorf("inHome: %q", got)
	}
}

// A worktree whose gitfile names another repository's record, a record written in G
// alone, and a worktree outside the place are not given.
func TestRepoWorktreesBareAttacks(t *testing.T) {
	t.Parallel()
	b := gitfixture.NewBare(t, gitfixture.FormDotGit)
	other := gitfixture.NewBare(t, gitfixture.FormDotGit)
	// A folder right under P whose gitfile names the other repository's worktree record.
	x := filepath.Join(b.Dir, "alien")
	os.Mkdir(x, 0o755)
	os.WriteFile(filepath.Join(x, ".git"), []byte("gitdir: "+filepath.Join(other.Common, "worktrees", "feat")+"\n"), 0o644)
	// A record in G for a worktree elsewhere (no folder right under P).
	b.WorktreeDir = filepath.Join(filepath.Dir(b.Dir), "elsewhere")
	b.AddWorktree("far", "far", true)
	w, err := repoWorktrees(b.Dir, pl(""), os.Getenv("HOME"), xdg.ConfigDir(env.OS()))
	if got := listOf(t, w, err); got != "feat=feat/x,main=main" {
		t.Errorf("got %q", got)
	}
	if w.Excluded != 1 {
		t.Errorf("excluded %d", w.Excluded)
	}
}

// Without a readable G/HEAD every worktree is a planned one.
func TestRepoWorktreesHeadUnreadable(t *testing.T) {
	t.Parallel()
	b := gitfixture.NewBare(t, gitfixture.FormDotGit)
	os.WriteFile(filepath.Join(b.Common, "HEAD"), []byte(strings.Repeat("x", 300)), 0o644)
	w, err := repoWorktrees(b.Dir, pl(""), os.Getenv("HOME"), xdg.ConfigDir(env.OS()))
	if err != nil {
		t.Fatal(err)
	}
	if w.Head != "" || len(w.Planned()) != 2 {
		t.Errorf("head %q planned %+v", w.Head, w.Planned())
	}
	n := gitfixture.New(t)
	n.Git("worktree", "add", "-q", "-b", "x", filepath.Join(".worktrees", "x"))
	w, err = repoWorktrees(n.Dir, pl(".worktrees"), os.Getenv("HOME"), xdg.ConfigDir(env.OS()))
	if err != nil || w.Head != "" || len(w.Planned()) != 1 {
		t.Errorf("normal: %+v, %v", w, err)
	}
}
