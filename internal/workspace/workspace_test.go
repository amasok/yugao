//go:build !windows

package workspace

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

// The registration and what is right under the folder (openspec/changes/archive/2026-12-05-cross-repo-view
// design.md 3-4 章). The folder and the settings are temporary folders.

type fixture struct {
	org, cfg string
	f        *Folder
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	org := filepath.Join(base, "acme")
	cfg := filepath.Join(base, "config", "yugao")
	if err := os.Mkdir(org, 0o755); err != nil {
		t.Fatal(err)
	}
	f, err := New(cfg, org)
	if err != nil {
		t.Fatal(err)
	}
	return &fixture{org: org, cfg: cfg, f: f}
}

// repo makes a plain clone's shape under the folder (no git runs: only what Scan looks at).
func (x *fixture) repo(t *testing.T, name, config string) string {
	t.Helper()
	git := filepath.Join(x.org, name, ".git")
	if err := os.MkdirAll(git, 0o755); err != nil {
		t.Fatal(err)
	}
	if config != "" {
		if err := os.WriteFile(filepath.Join(git, "config"), []byte(config), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return filepath.Join(x.org, name)
}

func tree(t *testing.T, dir string) string {
	t.Helper()
	var out []string
	filepath.Walk(dir, func(p string, fi os.FileInfo, err error) error {
		if err == nil {
			out = append(out, p+" "+fi.Mode().String()+" "+fi.ModTime().String())
		}
		return nil
	})
	sort.Strings(out)
	return strings.Join(out, "\n")
}

func origin(url string) string {
	return "[core]\n\tbare = false\n[remote \"origin\"]\n\turl = " + url + "\n\tfetch = +refs/heads/*:refs/remotes/origin/*\n"
}

func TestScanLooksOnly(t *testing.T) {
	t.Parallel()
	x := newFixture(t)
	x.repo(t, "api", origin("git@github.com:acme/api.git"))
	x.repo(t, "web", origin("https://github.com/acme/web"))
	x.repo(t, "tools", origin("https://gitlab.com/acme/tools.git"))
	x.repo(t, "upstream", "[remote \"upstream\"]\n\turl = ssh://git@github.com/acme/up.git\n[remote \"zz\"]\n\turl = https://github.com/acme/zz\n")
	data := x.repo(t, "data", origin("https://github.com/acme/data.git"))
	if err := os.MkdirAll(filepath.Join(data, ".git", "yugao"), 0o700); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(data, ".git", "yugao", "yugao.db"), nil, 0o600)
	// Not candidates: a link to a repository, a gitfile, a commondir, a file, no .git, a
	// name with a control character, a writable .git.
	if err := os.Symlink(filepath.Join(x.org, "api"), filepath.Join(x.org, "link")); err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(filepath.Join(x.org, "wt"), 0o755)
	os.WriteFile(filepath.Join(x.org, "wt", ".git"), []byte("gitdir: ../api/.git/worktrees/wt\n"), 0o644)
	x.repo(t, "common", "")
	os.WriteFile(filepath.Join(x.org, "common", ".git", "commondir"), []byte("../api/.git\n"), 0o644)
	os.WriteFile(filepath.Join(x.org, "file"), nil, 0o644)
	os.MkdirAll(filepath.Join(x.org, "plain"), 0o755)
	x.repo(t, "bad\x1bname", "")
	wide := x.repo(t, "wide", "")
	os.Chmod(filepath.Join(wide, ".git"), 0o777)
	os.MkdirAll(filepath.Join(x.org, ".hidden", ".git"), 0o755)

	before := tree(t, x.org)
	s, err := x.f.Scan()
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]Candidate{}
	var names []string
	for _, c := range s.Candidates {
		got[c.Name] = c
		names = append(names, c.Name)
	}
	if strings.Join(names, ",") != "api,data,tools,upstream,web" {
		t.Fatalf("candidates = %v", names)
	}
	if got["api"].GitHub != "acme/api" || got["web"].GitHub != "acme/web" || got["tools"].GitHub != "" ||
		got["upstream"].GitHub != "acme/up" || got["data"].GitHub != "acme/data" {
		t.Errorf("github = %+v", got)
	}
	if !got["data"].HasData || got["api"].HasData {
		t.Errorf("data = %+v / %+v", got["data"], got["api"])
	}
	if s.Excluded != 7 || s.Truncated {
		t.Errorf("excluded = %d, truncated = %v", s.Excluded, s.Truncated)
	}
	if after := tree(t, x.org); after != before {
		t.Errorf("the folder changed:\n%s\n---\n%s", before, after)
	}
	if _, err := os.Lstat(x.cfg); !os.IsNotExist(err) {
		t.Errorf("the settings' folder was made: %v", err)
	}
}

// A .git/config made a FIFO after it was looked at does not stop the looking.
func TestScanDoesNotWaitForAFIFO(t *testing.T) {
	t.Parallel()
	x := newFixture(t)
	x.repo(t, "api", origin("git@github.com:acme/api.git"))
	x.f.p.opening = func(path string) {
		os.Remove(path)
		if err := syscall.Mkfifo(path, 0o644); err != nil {
			t.Error(err)
		}
	}
	done := make(chan Scan, 1)
	go func() { s, _ := x.f.Scan(); done <- s }()
	select {
	case s := <-done:
		if len(s.Candidates) != 1 || s.Candidates[0].GitHub != "" {
			t.Errorf("scan = %+v", s)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Scan waited for the FIFO")
	}
}

func TestGitHubOf(t *testing.T) {
	t.Parallel()
	for url, want := range map[string]string{
		"https://github.com/acme/api.git":     "acme/api",
		"https://github.com/acme/api/":        "acme/api",
		"git@github.com:acme/api":             "acme/api",
		"ssh://git@github.com/acme/a.b-c.git": "acme/a.b-c",
		"https://github.com.evil/acme/api":    "",
		"https://github.com/acme/api/extra":   "",
		"https://github.com/-acme/api":        "",
		"https://github.com/acme/..":          "",
		"file:///tmp/x":                       "",
		"https://github.com/acme/a%2Fb":       "",
	} {
		if got := GitHubOf(url); got != want {
			t.Errorf("GitHubOf(%q) = %q, want %q", url, got, want)
		}
	}
}

// Taking a name out of a folder with nothing registered writes nothing.
func TestRemoveUnregistered(t *testing.T) {
	t.Parallel()
	x := newFixture(t)
	if err := x.f.Remove("api"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(filepath.Join(x.cfg, FoldersFile)); !os.IsNotExist(err) {
		t.Errorf("folders.toml was written: %v", err)
	}
}

// Forget takes the folder's whole entry out, which frees its place among the MaxFolders;
// the other folders' entries are kept.
func TestForgetFreesTheFolder(t *testing.T) {
	t.Parallel()
	x := newFixture(t)
	var b strings.Builder
	for i := range MaxFolders - 1 {
		fmt.Fprintf(&b, "[[folder]]\npath = \"/nowhere/%d\"\n", i)
	}
	if err := os.MkdirAll(x.cfg, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(x.cfg, FoldersFile), []byte(b.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := x.f.Add([]Repo{{Name: "api"}}); err != nil {
		t.Fatal(err)
	}
	if err := x.f.Remove("api"); err != nil {
		t.Fatal(err)
	}
	otherDir := filepath.Join(filepath.Dir(x.org), "other")
	if err := os.Mkdir(otherDir, 0o755); err != nil {
		t.Fatal(err)
	}
	other, err := New(x.cfg, otherDir)
	if err != nil {
		t.Fatal(err)
	}
	if err := other.Add([]Repo{{Name: "x"}}); err == nil {
		t.Fatal("Remove freed the folder's place")
	}
	if err := x.f.Forget(); err != nil {
		t.Fatal(err)
	}
	if err := other.Add([]Repo{{Name: "x"}}); err != nil {
		t.Fatalf("after Forget: %v", err)
	}
	got, err := os.ReadFile(filepath.Join(x.cfg, FoldersFile))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(got), x.org+"\"") || !strings.Contains(string(got), "/nowhere/98") {
		t.Errorf("folders.toml = %s", got)
	}
	// Forgetting a folder with no entry writes nothing and is no error.
	if err := x.f.Forget(); err != nil {
		t.Error(err)
	}
}

func TestAddAndRemove(t *testing.T) {
	t.Parallel()
	x := newFixture(t)
	x.repo(t, "api", "")
	before := tree(t, x.org)
	if err := x.f.Add([]Repo{{"api", "acme/api"}, {"web", "acme/web"}}); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(filepath.Join(x.cfg, FoldersFile))
	if err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("folders.toml = %v, %v", fi, err)
	}
	if di, _ := os.Stat(x.cfg); di.Mode().Perm() != 0o700 {
		t.Errorf("settings' folder mode = %v", di.Mode().Perm())
	}
	reg, err := x.f.Load()
	if err != nil || reg.Refused != "" || len(reg.Repos) != 2 || reg.Repos[0] != (Repo{"api", "acme/api"}) {
		t.Fatalf("reg = %+v, %v", reg, err)
	}
	// The same name again (another case) is not added twice.
	if err := x.f.Add([]Repo{{"API", "acme/other"}}); err != nil {
		t.Fatal(err)
	}
	if err := x.f.Remove("web"); err != nil {
		t.Fatal(err)
	}
	reg, _ = x.f.Load()
	if len(reg.Repos) != 1 || reg.Repos[0].Name != "api" {
		t.Errorf("reg = %+v", reg)
	}
	if after := tree(t, x.org); after != before {
		t.Errorf("the folder changed")
	}
	if _, err := os.Lstat(filepath.Join(x.cfg, lockName)); !os.IsNotExist(err) {
		t.Errorf("the lock is left: %v", err)
	}
}

// Two writers at once keep both of their names.
func TestAddConcurrently(t *testing.T) {
	t.Parallel()
	x := newFixture(t)
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			f, _ := New(x.cfg, x.org)
			if err := f.Add([]Repo{{Name: "r" + string(rune('a'+i))}}); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	reg, _ := x.f.Load()
	if len(reg.Repos) != 8 {
		t.Errorf("reg = %+v", reg)
	}
}

func TestLoadSkipsBadEntries(t *testing.T) {
	t.Parallel()
	x := newFixture(t)
	os.MkdirAll(x.cfg, 0o700)
	body := `[[folder]]
path = "` + x.org + `"
[[folder.repo]]
name = "../other"
[[folder.repo]]
name = "a/b"
[[folder.repo]]
name = "ok"
github = "acme/ok"
[[folder.repo]]
name = "OK"
[[folder.repo]]
name = "bad-github"
github = "https://evil/x"
[[folder.repo]]
name = ""
[[folder]]
path = "` + x.org + `"
[[folder.repo]]
name = "second"
`
	os.WriteFile(filepath.Join(x.cfg, FoldersFile), []byte(body), 0o600)
	reg, err := x.f.Load()
	if err != nil || reg.Refused != "" {
		t.Fatalf("reg = %+v, %v", reg, err)
	}
	if len(reg.Repos) != 2 || reg.Repos[0] != (Repo{"ok", "acme/ok"}) || reg.Repos[1] != (Repo{"bad-github", ""}) {
		t.Errorf("repos = %+v", reg.Repos)
	}
	if reg.Skipped != 4 {
		t.Errorf("skipped = %d", reg.Skipped)
	}
}

func TestRefusedRegistrations(t *testing.T) {
	t.Parallel()
	cases := map[string]func(t *testing.T, x *fixture){
		"broken": func(t *testing.T, x *fixture) {
			os.MkdirAll(x.cfg, 0o700)
			os.WriteFile(filepath.Join(x.cfg, FoldersFile), []byte("[[folder]\npath = "), 0o600)
		},
		"wide file": func(t *testing.T, x *fixture) {
			os.MkdirAll(x.cfg, 0o700)
			os.WriteFile(filepath.Join(x.cfg, FoldersFile), []byte(""), 0o666)
			os.Chmod(filepath.Join(x.cfg, FoldersFile), 0o666)
		},
		"link": func(t *testing.T, x *fixture) {
			os.MkdirAll(x.cfg, 0o700)
			other := filepath.Join(t.TempDir(), "f.toml")
			os.WriteFile(other, nil, 0o600)
			os.Symlink(other, filepath.Join(x.cfg, FoldersFile))
		},
		"too large": func(t *testing.T, x *fixture) {
			os.MkdirAll(x.cfg, 0o700)
			os.WriteFile(filepath.Join(x.cfg, FoldersFile), []byte("# "+strings.Repeat("x", MaxFile)+"\n"), 0o600)
		},
		"wide folder": func(t *testing.T, x *fixture) {
			os.MkdirAll(x.cfg, 0o700)
			os.Chmod(x.cfg, 0o777)
		},
	}
	for name, spoil := range cases {
		t.Run(name, func(t *testing.T) {
			x := newFixture(t)
			spoil(t, x)
			path := filepath.Join(x.cfg, FoldersFile)
			before, _ := os.ReadFile(path)
			reg, err := x.f.Load()
			if err != nil || reg.Refused == "" || len(reg.Repos) != 0 {
				t.Fatalf("reg = %+v, %v", reg, err)
			}
			if err := x.f.Add([]Repo{{Name: "api"}}); err == nil {
				t.Fatal("Add wrote over a registration it may not use")
			}
			if after, _ := os.ReadFile(path); string(after) != string(before) {
				t.Error("folders.toml changed")
			}
		})
	}
}

// The settings' folder inside the opened folder (XDG_CONFIG_HOME pointed under it, where a
// sandbox can write) is not used.
func TestSettingsInsideTheFolder(t *testing.T) {
	t.Parallel()
	x := newFixture(t)
	cfg := filepath.Join(x.org, "api", ".config", "yugao")
	f, err := New(cfg, x.org)
	if err != nil {
		t.Fatal(err)
	}
	reg, _ := f.Load()
	if !strings.Contains(reg.Refused, "このフォルダの中") {
		t.Errorf("refused = %q", reg.Refused)
	}
	if err := f.Add([]Repo{{Name: "api"}}); err == nil {
		t.Error("Add wrote inside the folder")
	}
	if _, err := os.Lstat(cfg); !os.IsNotExist(err) {
		t.Errorf("made %s: %v", cfg, err)
	}
}

func TestCheckRepo(t *testing.T) {
	t.Parallel()
	x := newFixture(t)
	x.repo(t, "api", "")
	if err := x.f.CheckRepo("api"); err != nil {
		t.Errorf("api: %v", err)
	}
	if err := x.f.CheckRepo("nope"); err != ErrMissing {
		t.Errorf("nope: %v", err)
	}
	for _, name := range []string{"../acme", "a/b", "", "..", "x\x00y"} {
		if err := x.f.CheckRepo(name); err == nil {
			t.Errorf("%q: no error", name)
		}
	}
}
