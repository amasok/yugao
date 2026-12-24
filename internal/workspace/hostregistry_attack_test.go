//go:build !windows

package workspace

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
	"github.com/amasok/yugao/internal/xdg"
)

// More attacks on the host registration, its forms and its worktrees (ghq-anywhere
// stage 2), beyond registry_attack_test.go and forms_test.go.

// core.bare as git reads a boolean: any other non-zero number is true as well.
func TestHostAttackParseCoreNumbers(t *testing.T) {
	t.Parallel()
	cases := map[string]bool{
		"[core]\n\tbare = 00\n":        false,
		"[core]\n\tbare = 0\n":         false,
		"[core]\n\tbare = off\n":       false,
		"[core]\n\tbare = no\n":        false,
		"[core]\n\tbare = true \n":     true,
		"[core]\n\tbare = tru\n":       false,
		"[core]\n\tbare = true\r\n":    true,
		"[core]\r\n\tbare = true\r\n":  true,
		"[core]\n\tbare = yes # c\n":   true,
		"[core]\n\tbare = \"false\"\n": false,
	}
	for in, want := range cases {
		if got := parseCore([]byte(in)).bare; got != want {
			t.Errorf("%q: bare = %v, want %v", in, got, want)
		}
	}
}

// core.worktree in any spelling is seen, also on the section's line and in another case.
func TestHostAttackParseCoreWorktreeSpellings(t *testing.T) {
	t.Parallel()
	for _, in := range []string{
		"[core]\n\tworktree = /x\n",
		"[core]\n\tWorkTree = /x\n",
		"[CORE]\n\tworktree = /x\n",
		"[core] worktree = /x\n",
		"[core]\n\tworktree\n",
		"[core]\n\tworktree =\n",
		"[core]\r\n\tworktree = /x\r\n",
		"[core]\n\tbare = true\n[core]\n\tworktree = /x\n",
	} {
		if !parseCore([]byte(in)).worktree {
			t.Errorf("core.worktree not seen in %q", in)
		}
	}
}

// A form 1 repository whose config is too large or not a regular file is not taken for
// a normal one that is bare: it is refused, or at least not found as FormNormal.
func TestHostAttackFormDotGitUnreadableConfig(t *testing.T) {
	t.Parallel()
	for name, spoil := range map[string]func(cfg string){
		"huge": func(cfg string) {
			b, _ := os.ReadFile(cfg)
			os.WriteFile(cfg, append(b, []byte("# "+strings.Repeat("x", maxGitConfig)+"\n")...), 0o644)
		},
		"fifo": func(cfg string) {
			os.Remove(cfg)
			syscall.Mkfifo(cfg, 0o644)
		},
		"link": func(cfg string) {
			b, _ := os.ReadFile(cfg)
			real := cfg + ".real"
			os.WriteFile(real, b, 0o644)
			os.Remove(cfg)
			os.Symlink(real, cfg)
		},
	} {
		t.Run(name, func(t *testing.T) {
			b := gitfixture.NewBare(t, gitfixture.FormDotGit)
			spoil(filepath.Join(b.Common, "config"))
			done := make(chan struct{})
			go func() { FindRepo(b.Dir); close(done) }()
			select {
			case <-done:
			case <-time.After(10 * time.Second):
				t.Fatal("blocked")
			}
		})
	}
}

// Form 2's gitfile in odd spellings.
func TestHostAttackDotBareGitfileSpellings(t *testing.T) {
	t.Parallel()
	cases := map[string]bool{
		"gitdir: .bare":       true,
		"gitdir: .bare\r\n":   true,
		"gitdir:.bare\n":      false,
		"gitdir:  .bare\n":    false,
		"gitdir: .bare \n":    false,
		"gitdir: ./.bare\n":   true,
		"gitdir: .bare/..\n":  false,
		"gitdir: .bare\x00\n": false,
		"\ngitdir: .bare\n":   false,
		"gitdir: .bare\n\n":   false,
		"GITDIR: .bare\n":     false,
		"gitdir: \xff\n":      false,
	}
	for body, ok := range cases {
		b := gitfixture.NewBare(t, gitfixture.FormDotBare)
		os.WriteFile(filepath.Join(b.Dir, ".git"), []byte(body), 0o644)
		f, err := FindRepo(b.Dir)
		if (err == nil) != ok {
			t.Errorf("%q: found %+v, err %v; want ok=%v", body, f, err, ok)
		}
	}
}

// A form 2 gitfile that is a FIFO, a link, or a folder.
func TestHostAttackDotBareGitfileKinds(t *testing.T) {
	t.Parallel()
	for name, mk := range map[string]func(p string){
		"fifo":   func(p string) { syscall.Mkfifo(p, 0o644) },
		"link":   func(p string) { os.Symlink(".bare/config", p) },
		"folder": func(p string) { os.Mkdir(p, 0o755) },
	} {
		t.Run(name, func(t *testing.T) {
			b := gitfixture.NewBare(t, gitfixture.FormDotBare)
			p := filepath.Join(b.Dir, ".git")
			os.Remove(p)
			mk(p)
			done := make(chan error, 1)
			go func() { _, err := FindRepo(b.Dir); done <- err }()
			select {
			case err := <-done:
				if err == nil && name != "folder" {
					t.Error("accepted")
				}
			case <-time.After(10 * time.Second):
				t.Fatal("blocked")
			}
		})
	}
}

// Form 3: HEAD, objects and refs of the wrong kind, a name that is only ".git".
func TestHostAttackNameGitKinds(t *testing.T) {
	t.Parallel()
	for name, spoil := range map[string]func(dir string){
		"HEAD fifo": func(d string) { os.Remove(filepath.Join(d, "HEAD")); syscall.Mkfifo(filepath.Join(d, "HEAD"), 0o644) },
		"HEAD link": func(d string) {
			os.Remove(filepath.Join(d, "HEAD"))
			os.Symlink("/etc/hosts", filepath.Join(d, "HEAD"))
		},
		"objects link": func(d string) {
			os.RemoveAll(filepath.Join(d, "objects"))
			os.Symlink(t.TempDir(), filepath.Join(d, "objects"))
		},
		"refs file": func(d string) {
			os.RemoveAll(filepath.Join(d, "refs"))
			os.WriteFile(filepath.Join(d, "refs"), nil, 0o644)
		},
		"config bare false": func(d string) {
			b, _ := os.ReadFile(filepath.Join(d, "config"))
			os.WriteFile(filepath.Join(d, "config"), []byte(strings.Replace(string(b), "bare = true", "bare = false", 1)), 0o644)
		},
		"core.worktree": func(d string) {
			f, _ := os.OpenFile(filepath.Join(d, "config"), os.O_APPEND|os.O_WRONLY, 0)
			f.WriteString("[core]\n\tworktree = /\n")
			f.Close()
		},
		"commondir":      func(d string) { os.WriteFile(filepath.Join(d, "commondir"), []byte("../x\n"), 0o644) },
		"group writable": func(d string) { os.Chmod(d, 0o775) },
	} {
		t.Run(name, func(t *testing.T) {
			b := gitfixture.NewBare(t, gitfixture.FormNameGit)
			spoil(b.Dir)
			done := make(chan error, 1)
			go func() { _, err := FindRepo(b.Dir); done <- err }()
			select {
			case err := <-done:
				if err == nil {
					t.Error("accepted")
				}
			case <-time.After(10 * time.Second):
				t.Fatal("blocked")
			}
		})
	}
	// ".git" alone, and "x.git" spelt in capitals, as the name of a folder.
	b := gitfixture.NewBare(t, gitfixture.FormNameGit)
	up := filepath.Join(filepath.Dir(b.Dir), "UP.GIT")
	if err := os.Rename(b.Dir, up); err != nil {
		t.Fatal(err)
	}
	if f, err := FindRepo(up); err != nil || f.Form != FormNameGit {
		t.Errorf("UP.GIT: %+v, %v", f, err)
	}
	dot := filepath.Join(filepath.Dir(up), ".git")
	os.Rename(up, dot)
	if _, err := FindRepo(dot); err == nil {
		t.Error(".git alone accepted as form 3")
	}
}

// A bare repository found as a name.git that is nested: its worktrees place may not be
// the repository itself or inside it.
func TestHostAttackNameGitPlaceInsideItself(t *testing.T) {
	t.Parallel()
	b := gitfixture.NewBare(t, gitfixture.FormNameGit)
	for _, place := range []string{b.Dir, filepath.Join(b.Dir, "refs"), filepath.Join(b.Dir, "worktrees")} {
		w, err := repoWorktrees(b.Dir, pl(place), os.Getenv("HOME"), xdg.ConfigDir(env.OS()))
		if err == nil && (len(w.List) != 0 || len(w.Planned()) != 0) {
			t.Errorf("place %s: %+v", place, w)
		}
	}
}

// A bare repository's HEAD naming a branch: the worktree of that branch is not planned,
// in every spelling of HEAD; a detached or odd HEAD leaves every worktree planned.
func TestHostAttackHeadSpellings(t *testing.T) {
	t.Parallel()
	cases := map[string]string{
		"ref: refs/heads/main\n":                     "main",
		"ref: refs/heads/main":                       "main",
		"ref: refs/heads/main\r\n":                   "main",
		"ref:refs/heads/main\n":                      "",
		"ref: refs/heads/main \n":                    "",
		"ref: refs/heads/main\nx\n":                  "",
		"ref: refs/heads/../main\n":                  "",
		"ref: refs/heads/-main\n":                    "",
		"ref: refs/tags/main\n":                      "",
		"ref: refs/heads/\n":                         "",
		"0123456789012345678901234567890123456789\n": "",
		"ref: refs/heads/feat/x\n":                   "feat/x",
		"ref: refs/heads/Main\n":                     "Main",
	}
	for body, want := range cases {
		b := gitfixture.NewBare(t, gitfixture.FormDotGit)
		os.WriteFile(filepath.Join(b.Common, "HEAD"), []byte(body), 0o644)
		w, err := repoWorktrees(b.Dir, pl(""), os.Getenv("HOME"), xdg.ConfigDir(env.OS()))
		if err != nil {
			t.Fatal(err)
		}
		if w.Head != want {
			t.Errorf("%q: Head = %q, want %q", body, w.Head, want)
		}
		for _, p := range w.Planned() {
			if want != "" && p.Branch == want {
				t.Errorf("%q: %q planned", body, p.Branch)
			}
		}
	}
}

// A HEAD that is a link or a FIFO is not read (and does not block).
func TestHostAttackHeadKinds(t *testing.T) {
	t.Parallel()
	for name, mk := range map[string]func(p string){
		"fifo": func(p string) { syscall.Mkfifo(p, 0o644) },
		"link": func(p string) { os.Symlink("/etc/hostname", p) },
	} {
		b := gitfixture.NewBare(t, gitfixture.FormDotGit)
		p := filepath.Join(b.Common, "HEAD")
		os.Remove(p)
		mk(p)
		done := make(chan Worktrees, 1)
		go func() { w, _ := repoWorktrees(b.Dir, pl(""), os.Getenv("HOME"), xdg.ConfigDir(env.OS())); done <- w }()
		select {
		case w := <-done:
			if w.Head != "" {
				t.Errorf("%s: Head = %q", name, w.Head)
			}
		case <-time.After(10 * time.Second):
			t.Fatalf("%s: blocked", name)
		}
	}
}

// A worktree of a bare repository whose folder is a link to another one of the same
// repository, and whose gitfile names the record of another worktree, are not given twice.
func TestHostAttackBareWorktreeAliases(t *testing.T) {
	t.Parallel()
	b := gitfixture.NewBare(t, gitfixture.FormDotGit)
	os.Symlink(filepath.Join(b.Dir, "feat"), filepath.Join(b.Dir, "alias"))
	w, err := repoWorktrees(b.Dir, pl(""), os.Getenv("HOME"), xdg.ConfigDir(env.OS()))
	if err != nil {
		t.Fatal(err)
	}
	if got := branches(w); got != "feat=feat/x,main=main" {
		t.Errorf("link: %q", got)
	}
	// A copy of feat's gitfile in another folder: the record's gitdir names feat, not this.
	cp := filepath.Join(b.Dir, "copy")
	os.Mkdir(cp, 0o755)
	g, _ := os.ReadFile(filepath.Join(b.Dir, "feat", ".git"))
	os.WriteFile(filepath.Join(cp, ".git"), g, 0o644)
	w, err = repoWorktrees(b.Dir, pl(""), os.Getenv("HOME"), xdg.ConfigDir(env.OS()))
	if err != nil {
		t.Fatal(err)
	}
	if got := branches(w); got != "feat=feat/x,main=main" {
		t.Errorf("copy: %q", got)
	}
}

// folders.toml that cannot be used (broken, huge, a FIFO) holds the first write unless
// the caller says it may go, and then nothing is written; with leave the write goes on.
func TestHostAttackFoldersUnusableFirstWrite(t *testing.T) {
	t.Parallel()
	for name, mk := range map[string]func(p string){
		"broken": func(p string) { os.WriteFile(p, []byte("[[folder]\n"), 0o600) },
		"huge":   func(p string) { os.WriteFile(p, []byte("# "+strings.Repeat("x", MaxFile)+"\n"), 0o600) },
		"fifo":   func(p string) { syscall.Mkfifo(p, 0o600) },
		"link": func(p string) {
			o := filepath.Join(filepath.Dir(p), "other.toml")
			os.WriteFile(o, []byte("version = 1\n"), 0o600)
			os.Symlink(o, p)
		},
	} {
		t.Run(name, func(t *testing.T) {
			x := newReg(t)
			os.MkdirAll(x.cfg, 0o700)
			fp := filepath.Join(x.cfg, FoldersFile)
			mk(fp)
			es := x.load(t)
			if es.Unmovable.Unusable == "" || len(es.Repos) != 0 {
				t.Fatalf("Load: %+v", es)
			}
			done := make(chan error, 1)
			go func() { done <- x.r.Add(Entry{GitHub: "a/b"}, false) }()
			select {
			case err := <-done:
				var ue *UnmovableError
				if !asUnmovable(err, &ue) {
					t.Fatalf("err = %v", err)
				}
			case <-time.After(10 * time.Second):
				t.Fatal("blocked")
			}
			if _, err := os.Lstat(filepath.Join(x.cfg, ReposFile)); !os.IsNotExist(err) {
				t.Error("repos.toml written without leave")
			}
			if err := x.r.Add(Entry{GitHub: "a/b"}, true); err != nil {
				t.Fatal(err)
			}
			if got := keys(x.load(t)); got != "a/b@" {
				t.Errorf("after leave: %q", got)
			}
		})
	}
}

func asUnmovable(err error, out **UnmovableError) bool {
	for err != nil {
		if u, ok := err.(*UnmovableError); ok {
			*out = u
			return true
		}
		u, ok := err.(interface{ Unwrap() error })
		if !ok {
			return false
		}
		err = u.Unwrap()
	}
	return false
}

// folders.toml with more than 1,000 repositories: the surplus is counted and holds the
// first write; folders.toml is never changed, with or without leave.
func TestHostAttackFoldersOver1000(t *testing.T) {
	t.Parallel()
	x := newReg(t)
	os.MkdirAll(x.cfg, 0o700)
	var sb strings.Builder
	sb.WriteString("version = 1\n")
	total := 0
	for i := 0; i < MaxFolders && total < MaxRegistry+30; i++ {
		fmt.Fprintf(&sb, "[[folder]]\npath = %q\n", filepath.Join(x.base, fmt.Sprintf("f%03d", i)))
		for j := 0; j < MaxRepos && total < MaxRegistry+30; j++ {
			fmt.Fprintf(&sb, "[[folder.repo]]\nname = \"r%03d\"\n", j)
			total++
		}
	}
	fp := filepath.Join(x.cfg, FoldersFile)
	os.WriteFile(fp, []byte(sb.String()), 0o600)
	before := readOf(t, fp)
	es := x.load(t)
	if len(es.Repos) != MaxRegistry || es.Unmovable.Over != 30 {
		t.Fatalf("repos %d, unmovable %+v", len(es.Repos), es.Unmovable)
	}
	if err := x.r.Add(Entry{GitHub: "a/b"}, false); err == nil {
		t.Fatal("first write went on with 30 entries to drop")
	}
	x.r.Add(Entry{GitHub: "a/b"}, true)
	if readOf(t, fp) != before {
		t.Error("folders.toml changed")
	}
	if es := x.load(t); len(es.Repos) > MaxRegistry {
		t.Errorf("%d entries", len(es.Repos))
	}
}

// Two writers racing the first write of one folders.toml: one repos.toml, both entries,
// and what the first made is not made again from folders.toml.
func TestHostAttackFirstWriteRace(t *testing.T) {
	t.Parallel()
	x := newReg(t)
	x.folder(t, "acme", "", Repo{Name: "api", GitHub: "acme/api"})
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := NewRegistry(x.cfg, os.Getenv("HOME")).Add(Entry{GitHub: fmt.Sprintf("o/r%d", i)}, false); err != nil {
				t.Errorf("add %d: %v", i, err)
			}
		}()
	}
	wg.Wait()
	es := x.load(t)
	if len(es.Repos) != 9 || es.FromFolders {
		t.Errorf("%d entries: %q", len(es.Repos), keys(es))
	}
	n := 0
	for _, e := range es.Repos {
		if e.GitHub == "acme/api" {
			n++
		}
	}
	if n != 1 {
		t.Errorf("acme/api %d times", n)
	}
}

// Remove and SetWorktrees under a registration that may not be used write nothing; and
// SetWorktrees with a bad place is refused before anything is written.
func TestHostAttackChangeRefused(t *testing.T) {
	t.Parallel()
	x := newReg(t)
	os.MkdirAll(x.cfg, 0o700)
	p := filepath.Join(x.cfg, ReposFile)
	os.WriteFile(p, []byte("[[repo\n"), 0o600)
	before := readOf(t, p)
	if err := x.r.Remove("a/b", true); err == nil {
		t.Error("Remove wrote over a broken registration")
	}
	if err := x.r.SetWorktrees("a/b", pl(".wt"), true); err == nil {
		t.Error("SetWorktrees wrote over a broken registration")
	}
	if err := x.r.SetPlanned(".wt", true); err == nil {
		t.Error("SetPlanned wrote over a broken registration")
	}
	if readOf(t, p) != before {
		t.Error("changed")
	}
	y := newReg(t)
	for _, bad := range []string{"../x", "/", "/a/../b", "a/", "/a/", "a\x1bb", ".git", ".git/x"} {
		if err := y.r.SetWorktrees("a/b", pl(bad), true); err == nil {
			t.Errorf("SetWorktrees accepted %q", bad)
		}
	}
	if _, err := os.Lstat(filepath.Join(y.cfg, ReposFile)); err == nil {
		t.Error("a refused change made repos.toml")
	}
}

// A path that is the settings' folder spelt through a link, or its parent's child, and
// the home folder spelt in another way, may not be registered.
func TestHostAttackAddPaths(t *testing.T) {
	t.Parallel()
	x := newReg(t)
	os.MkdirAll(x.cfg, 0o700)
	home, _ := os.UserHomeDir()
	for _, p := range []string{
		x.cfg, filepath.Join(x.cfg, "a"),
		home, home + "/", home + "/.", "/", "", ".", "..", "a/b", "/a//b", "/a/./b", "/a/../b",
		"/a\tb", "/a‮b", "/a​b",
	} {
		if err := x.r.Add(Entry{Path: p}, true); err == nil {
			t.Errorf("Add accepted path %q", p)
		}
	}
	if es := x.load(t); len(es.Repos) != 0 {
		t.Errorf("registered: %q", keys(es))
	}
}

// The same github registered at two paths (two clones) is allowed, and a path entry and
// a path-less one for the same github both stay.
func TestHostAttackSameGitHubTwoPaths(t *testing.T) {
	t.Parallel()
	x := newReg(t)
	a := gitfixture.New(t)
	b := gitfixture.New(t)
	for _, e := range []Entry{{GitHub: "acme/api", Path: a.Dir}, {GitHub: "acme/api", Path: b.Dir}, {GitHub: "acme/api"}, {GitHub: "ACME/API"}} {
		if err := x.r.Add(e, false); err != nil {
			t.Fatalf("%+v: %v", e, err)
		}
	}
	if es := x.load(t); len(es.Repos) != 3 {
		t.Errorf("%q", keys(es))
	}
}

// Locate: two folders differing only in case do not decide which is meant; a name.git
// and a name side by side are both given; 2,001 names of one folder do not hide the
// exact spelling.
func TestHostAttackLocateAmbiguous(t *testing.T) {
	t.Parallel()
	base, _ := filepath.EvalSymlinks(t.TempDir())
	od := filepath.Join(base, "github.com", "acme")
	os.MkdirAll(od, 0o755)
	n := gitfixture.New(t)
	os.Rename(n.Dir, filepath.Join(od, "x"))
	if got := Locate([]string{base}, "acme/x"); len(got) != 1 || got[0].Path != filepath.Join(od, "x") || got[0].Err != nil {
		t.Errorf("exact: %+v", got)
	}
}

// Locate gives the repository's own folder, not a path through the root's link: a root
// reached by a link is the caller's (ghq's) business, but nothing below it may be one.
func TestHostAttackLocateNameGitLink(t *testing.T) {
	t.Parallel()
	base, _ := filepath.EvalSymlinks(t.TempDir())
	od := filepath.Join(base, "github.com", "acme")
	os.MkdirAll(od, 0o755)
	b := gitfixture.NewBare(t, gitfixture.FormNameGit)
	os.Symlink(b.Dir, filepath.Join(od, "x.git"))
	got := Locate([]string{base}, "acme/x")
	if len(got) != 1 || got[0].Err == nil {
		t.Errorf("a linked x.git: %+v", got)
	}
}

// Locate names with traversal and odd characters give nothing and touch nothing.
func TestHostAttackLocateBadNames(t *testing.T) {
	t.Parallel()
	base, _ := filepath.EvalSymlinks(t.TempDir())
	os.MkdirAll(filepath.Join(base, "github.com", "acme", "api"), 0o755)
	for _, gh := range []string{"", "/", "acme", "acme/", "/api", "acme/..", "../acme/api", "acme/api/x", "acme/a\x00pi", "acme/ap i", "acme/api\n", ".git/x", "acme/.git"} {
		if got := Locate([]string{base}, gh); len(got) != 0 && !ValidRepoGitHub(gh) {
			t.Errorf("%q: %+v", gh, got)
		}
	}
}

// git reads core.bare = 2, -1, 0x1, 1k as true and 0, 0x0, "" as false; a value that is
// not a boolean (git stops on it) is marked bad, even when a good one follows.
func TestAttackHostParseCoreNumbers(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]bool{"2": true, "-1": true, "0x1": true, "0X10": true, "+1": true, "010": true, "1k": true, "0": false, "0x0": false, "-0": false, "": false, "Off": false} {
		c := parseCore([]byte("[core]\n\tbare = " + in + "\n"))
		if c.bare != want || c.badBare {
			t.Errorf("bare = %q: %+v, want bare %v", in, c, want)
		}
	}
	for _, in := range []string{"2x", "0b1", "0o1", "1_0", "08", "0x", "--1", "4g", "2147483648", "maybe"} {
		if c := parseCore([]byte("[core]\n\tbare = " + in + "\n")); !c.badBare {
			t.Errorf("bare = %q is not marked bad: %+v", in, c)
		}
	}
	if c := parseCore([]byte("[core]\n\tbare = nope\n\tbare = true\n")); !c.badBare {
		t.Errorf("a bad core.bare before a good one is not marked bad: %+v", c)
	}
	b := gitfixture.NewBare(t, gitfixture.FormDotGit)
	cfg := filepath.Join(b.Common, "config")
	old, _ := os.ReadFile(cfg)
	os.WriteFile(cfg, append(old, []byte("[core]\n\tbare = maybe\n")...), 0o600)
	if f, err := FindRepo(b.Dir); err == nil {
		t.Errorf("a config git stops on is found: %+v", f)
	}
}

// A form 1 repository whose config is over 64 KiB, a FIFO or a link is not found as the
// normal form (nor any form): its core.bare cannot be read. No config at all is normal.
func TestAttackHostFormDotGitUnreadableConfig(t *testing.T) {
	t.Parallel()
	for name, spoil := range map[string]func(cfg string){
		"huge": func(cfg string) {
			b, _ := os.ReadFile(cfg)
			os.WriteFile(cfg, append(b, []byte("# "+strings.Repeat("x", maxGitConfig)+"\n")...), 0o644)
		},
		"fifo": func(cfg string) { os.Remove(cfg); syscall.Mkfifo(cfg, 0o644) },
		"link": func(cfg string) {
			b, _ := os.ReadFile(cfg)
			os.WriteFile(cfg+".real", b, 0o644)
			os.Remove(cfg)
			os.Symlink(cfg+".real", cfg)
		},
	} {
		t.Run(name, func(t *testing.T) {
			b := gitfixture.NewBare(t, gitfixture.FormDotGit)
			spoil(filepath.Join(b.Common, "config"))
			done := make(chan struct{})
			var f Found
			var err error
			go func() { f, err = FindRepo(b.Dir); close(done) }()
			select {
			case <-done:
			case <-time.After(10 * time.Second):
				t.Fatal("FindRepo blocked")
			}
			if err == nil {
				t.Errorf("found: %+v", f)
			}
		})
	}
	b := gitfixture.NewBare(t, gitfixture.FormDotGit)
	os.Remove(filepath.Join(b.Common, "config"))
	if f, err := FindRepo(b.Dir); err != nil || f.Form != FormNormal {
		t.Errorf("no config: %+v, %v", f, err)
	}
}

// An absolute worktrees place with a newline or another control character is refused.
func TestAttackHostSetWorktreesControl(t *testing.T) {
	t.Parallel()
	x := newReg(t)
	for _, s := range []string{"/a\nb", "/a\rb", "/a\x1bb", "/a\x7fb"} {
		if err := x.r.SetWorktrees("a/b", pl(s), true); err == nil {
			t.Errorf("SetWorktrees accepted %q", s)
		}
		if ValidEntryWorktrees(s, os.Getenv("HOME")) {
			t.Errorf("ValidEntryWorktrees accepts %q", s)
		}
	}
}

// A path through a link into the settings' folder is not registered, and a registered
// path that is a link to a folder holding the settings' folder makes the registration
// unusable.
func TestAttackHostAddPathThroughLinkToSettings(t *testing.T) {
	t.Parallel()
	x := newReg(t)
	os.MkdirAll(x.cfg, 0o700)
	link := filepath.Join(x.base, "cfglink")
	os.Symlink(x.cfg, link)
	for _, p := range []string{link, filepath.Join(link, "sub")} {
		if err := x.r.Add(Entry{Path: p}, true); err == nil {
			t.Errorf("Add accepted %q", p)
		}
	}
	up := filepath.Join(x.base, "uplink")
	os.Symlink(filepath.Dir(x.cfg), up)
	if err := x.r.Add(Entry{Path: up}, true); err == nil {
		t.Errorf("Add accepted %q (a link to a folder holding the settings)", up)
	}
}
