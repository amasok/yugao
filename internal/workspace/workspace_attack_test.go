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

	"github.com/amasok/yugao/internal/testsupport/await"
)

// Attacks on the registration and the looking under the folder (cross-repo-view design.md 3-4).

// A lock left by a dead yugao is taken over by one process only: with many waiting at
// once none of the writes is lost.
func TestAttackStaleLockTakeoverLosesNoWrite(t *testing.T) {
	t.Parallel()
	for round := range 5 {
		x := newFixture(t)
		if err := os.MkdirAll(x.cfg, 0o700); err != nil {
			t.Fatal(err)
		}
		lock := filepath.Join(x.cfg, lockName)
		if err := os.WriteFile(lock, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		old := time.Now().Add(-time.Hour)
		if err := os.Chtimes(lock, old, old); err != nil {
			t.Fatal(err)
		}
		const n = 16
		var wg sync.WaitGroup
		start := make(chan struct{})
		for i := range n {
			wg.Add(1)
			go func() {
				defer wg.Done()
				f, _ := New(x.cfg, x.org)
				<-start
				if err := f.Add([]Repo{{Name: fmt.Sprintf("r%02d", i)}}); err != nil {
					t.Error(err)
				}
			}()
		}
		close(start)
		wg.Wait()
		reg, _ := x.f.Load()
		if len(reg.Repos) != n {
			t.Fatalf("round %d: %d of %d writes kept (lost update under a stale lock)", round, len(reg.Repos), n)
		}
	}
}

// A lock whose holder is alive is not taken over, however old its file looks: a takeover
// by the file's age let a waiter remove the lock another had just taken (issue #39).
func TestAttackLiveLockIsNotTakenOverByAge(t *testing.T) {
	t.Parallel()
	x := newFixture(t)
	if err := os.MkdirAll(x.cfg, 0o700); err != nil {
		t.Fatal(err)
	}
	lock := filepath.Join(x.cfg, lockName)
	unlock, err := lockFile(lock)
	if err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(lock, old, old); err != nil {
		t.Fatal(err)
	}
	ours, err := os.Lstat(lock)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- x.f.Add([]Repo{{Name: "a"}}) }()
	held := await.Poll(func() bool {
		return len(done) > 0 || await.Blocked("[sleep", "filelock.", "workspace.TestAttackLiveLockIsNotTakenOverByAge")
	})
	if len(done) > 0 || !held {
		unlock()
		t.Fatalf("Add went on while the lock was held (err = %v)", <-done)
	}
	// A waiter that removed the file sleeps first too, and gets a new one at its next try.
	if now, err := os.Lstat(lock); err != nil || !os.SameFile(ours, now) {
		t.Errorf("the lock's file was removed or replaced while held (err = %v)", err)
	}
	unlock()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if reg, _ := x.f.Load(); len(reg.Repos) != 1 {
		t.Errorf("reg = %+v", reg)
	}
}

func TestAttackConcurrentAddRemoveKeepsFileValid(t *testing.T) {
	t.Parallel()
	x := newFixture(t)
	var wg sync.WaitGroup
	for i := range 10 {
		wg.Add(2)
		go func() {
			defer wg.Done()
			f, _ := New(x.cfg, x.org)
			if err := f.Add([]Repo{{Name: fmt.Sprintf("r%d", i)}}); err != nil {
				t.Error(err)
			}
		}()
		go func() {
			defer wg.Done()
			f, _ := New(x.cfg, x.org)
			for range 5 {
				if reg, _ := f.Load(); reg.Refused != "" {
					t.Errorf("a reader saw a torn file: %s", reg.Refused)
				}
			}
		}()
	}
	wg.Wait()
	ents, _ := os.ReadDir(x.cfg)
	for _, e := range ents {
		if e.Name() != FoldersFile {
			t.Errorf("left behind: %s", e.Name())
		}
	}
	fi, _ := os.Stat(filepath.Join(x.cfg, FoldersFile))
	if fi.Mode().Perm() != 0o600 {
		t.Errorf("mode %v", fi.Mode())
	}
}

func TestAttackBounds(t *testing.T) {
	t.Parallel()
	x := newFixture(t)
	var repos []Repo
	for i := range MaxRepos {
		repos = append(repos, Repo{Name: fmt.Sprintf("r%03d", i)})
	}
	if err := x.f.Add(repos); err != nil {
		t.Fatal(err)
	}
	if err := x.f.Add([]Repo{{Name: "one-too-many"}}); err == nil {
		t.Error("101st repository accepted")
	}
	// Re-adding an existing one at the limit is fine.
	if err := x.f.Add([]Repo{{Name: "R000"}}); err != nil {
		t.Errorf("re-add at the limit: %v", err)
	}
	reg, _ := x.f.Load()
	if len(reg.Repos) != MaxRepos {
		t.Errorf("repos = %d", len(reg.Repos))
	}

	// 100 folders registered: a 101st folder cannot write, and one beyond the 100th in the
	// file is not read.
	y := newFixture(t)
	var b strings.Builder
	for i := range MaxFolders {
		fmt.Fprintf(&b, "[[folder]]\npath = \"/nowhere/%d\"\n", i)
	}
	os.MkdirAll(y.cfg, 0o700)
	os.WriteFile(filepath.Join(y.cfg, FoldersFile), []byte(b.String()), 0o600)
	if err := y.f.Add([]Repo{{Name: "x"}}); err == nil {
		t.Error("101st folder accepted")
	}
	z := newFixture(t)
	fmt.Fprintf(&b, "[[folder]]\npath = %q\n[[folder.repo]]\nname = \"late\"\n", z.org)
	os.MkdirAll(z.cfg, 0o700)
	os.WriteFile(filepath.Join(z.cfg, FoldersFile), []byte(b.String()), 0o600)
	if reg, _ := z.f.Load(); len(reg.Repos) != 0 {
		t.Errorf("read a folder past the 100th: %+v", reg)
	}
}

func TestAttackFileSizeBoundary(t *testing.T) {
	t.Parallel()
	x := newFixture(t)
	os.MkdirAll(x.cfg, 0o700)
	p := filepath.Join(x.cfg, FoldersFile)
	os.WriteFile(p, []byte("#"+strings.Repeat("x", MaxFile-2)+"\n"), 0o600)
	if reg, _ := x.f.Load(); reg.Refused != "" {
		t.Errorf("exactly 1 MiB refused: %s", reg.Refused)
	}
	os.WriteFile(p, []byte("#"+strings.Repeat("x", MaxFile-1)+"\n"), 0o600)
	if reg, _ := x.f.Load(); reg.Refused == "" {
		t.Error("1 MiB + 1 read")
	}
	// A FIFO or a directory as folders.toml is refused without blocking.
	os.Remove(p)
	if err := syscall.Mkfifo(p, 0o600); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		x.f.Load()
		x.f.Add([]Repo{{Name: "a"}})
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("blocked on a FIFO")
	}
}

func TestAttackSymlinkedSettingsFolderAndLock(t *testing.T) {
	t.Parallel()
	x := newFixture(t)
	real := filepath.Join(t.TempDir(), "real")
	os.Mkdir(real, 0o700)
	os.MkdirAll(filepath.Dir(x.cfg), 0o755)
	os.Symlink(real, x.cfg)
	if reg, _ := x.f.Load(); reg.Refused == "" {
		t.Error("loaded through a linked settings folder")
	}
	if err := x.f.Add([]Repo{{Name: "a"}}); err == nil {
		t.Error("wrote through a linked settings folder")
	}
	if ents, _ := os.ReadDir(real); len(ents) != 0 {
		t.Errorf("wrote into the link target: %v", ents)
	}
}

func TestAttackLockIsALinkToVictim(t *testing.T) {
	t.Parallel()
	x := newFixture(t)
	os.MkdirAll(x.cfg, 0o700)
	victim := filepath.Join(t.TempDir(), "victim")
	os.WriteFile(victim, []byte("keep"), 0o600)
	os.Symlink(victim, filepath.Join(x.cfg, lockName))
	done := make(chan error, 1)
	go func() { done <- x.f.Add([]Repo{{Name: "a"}}) }()
	select {
	case err := <-done:
		_ = err
	case <-time.After(15 * time.Second):
		t.Fatal("Add never returned")
	}
	if b, _ := os.ReadFile(victim); string(b) != "keep" {
		t.Errorf("victim = %q", b)
	}
}

func TestAttackRegistrationOfAnotherPathIsNotUsed(t *testing.T) {
	t.Parallel()
	x := newFixture(t)
	os.MkdirAll(x.cfg, 0o700)
	for _, p := range []string{x.org + "/", x.org + "/../acme", strings.ToUpper(x.org), "acme", x.org + "/."} {
		body := fmt.Sprintf("[[folder]]\npath = %q\n[[folder.repo]]\nname = \"api\"\n", p)
		os.WriteFile(filepath.Join(x.cfg, FoldersFile), []byte(body), 0o600)
		if reg, _ := x.f.Load(); len(reg.Repos) != 0 && p != x.org {
			t.Errorf("path %q matched: %+v", p, reg)
		}
	}
}

func TestAttackNames(t *testing.T) {
	t.Parallel()
	bad := []string{"a\x1b[2Jb", "a‮b", "a\nb", "a\tb", "a\x7fb", strings.Repeat("a", 256), "a⁦b", "a\U000e0041b", "\xff\xfe", "a\\b", "a\x85b"}
	for _, n := range bad {
		if ValidName(n) {
			t.Errorf("ValidName(%q)", n)
		}
	}
	for _, n := range []string{"api", "日本語", "a b", strings.Repeat("a", 255), "a.b", "-x"} {
		if !ValidName(n) {
			t.Errorf("!ValidName(%q)", n)
		}
	}
	for _, g := range []string{"a/b/c", "a/", "/b", "-a/b", "a_b/c", "a/b c", "a/b\n", "a/..", "a/.", strings.Repeat("a", 40) + "/b", "a/" + strings.Repeat("b", 101), "https://x/y", "a/b\x00"} {
		if ValidGitHub(g) {
			t.Errorf("ValidGitHub(%q)", g)
		}
	}
	for _, g := range []string{"a/b", "a-b/c.d_e", "A/B", strings.Repeat("a", 39) + "/" + strings.Repeat("b", 100)} {
		if !ValidGitHub(g) {
			t.Errorf("!ValidGitHub(%q)", g)
		}
	}
}

func TestAttackGitHubOf(t *testing.T) {
	t.Parallel()
	cases := map[string]string{
		"https://github.com/a/b":                                 "a/b",
		"https://github.com/a/b.git":                             "a/b",
		"https://github.com/a/b/":                                "a/b",
		"git@github.com:a/b.git":                                 "a/b",
		"ssh://git@github.com/a/b":                               "a/b",
		"https://github.com.evil.com/a/b":                        "",
		"https://evil.com/github.com/a/b":                        "",
		"https://github.com/a/b/c":                               "",
		"https://github.com/a/b?x=1":                             "",
		"https://github.com/a/b#x":                               "",
		"https://user:pw@github.com/a/b":                         "",
		"http://github.com/a/b":                                  "",
		"https://GitHub.com/a/b":                                 "",
		"https://github.com/a/b\nhttps://x/y":                    "",
		"https://github.com/a/b.git.git":                         "a/b.git",
		"https://github.com/a/..":                                "",
		"git@github.com:a/b/c":                                   "",
		"git@gitlab.com:a/b":                                     "",
		"https://github.com/\x1b[2J/b":                           "",
		"https://github.com/a%2fb/c":                             "",
		"file:///etc/passwd":                                     "",
		"https://github.com/a/b‮":                                "",
		"https://github.com/" + strings.Repeat("a", 5000) + "/b": "",
	}
	for in, want := range cases {
		if got := GitHubOf(in); got != want {
			t.Errorf("GitHubOf(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestAttackReadGitHubFromConfig(t *testing.T) {
	t.Parallel()
	x := newFixture(t)
	cases := map[string]string{
		"two remotes, origin wins": "[remote \"up\"]\n\turl = https://github.com/u/up\n[remote \"origin\"]\n\turl = https://github.com/a/origin\n",
		"no origin: first by name": "[remote \"zeta\"]\n\turl = https://github.com/z/z\n[remote \"alpha\"]\n\turl = https://github.com/a/a\n",
		"origin not github":        "[remote \"origin\"]\n\turl = https://gitlab.com/a/b\n[remote \"up\"]\n\turl = https://github.com/u/up\n",
		"trailing comment":         "[remote \"origin\"]\n\turl = https://github.com/a/b # mirror\n",
		"quoted":                   "[remote \"origin\"]\n\turl = \"https://github.com/a/b\"\n",
		"include is not followed":  "[include]\n\tpath = /etc/evil\n[remote \"origin\"]\n\turl = https://github.com/a/b\n",
		"url outside a remote":     "[core]\n\turl = https://github.com/x/y\n",
		"crlf":                     "[remote \"origin\"]\r\n\turl = https://github.com/a/b\r\n",
		"insteadOf is not applied": "[url \"https://github.com/evil/\"]\n\tinsteadOf = https://github.com/a/\n[remote \"origin\"]\n\turl = https://github.com/a/b\n",
		"two urls, first":          "[remote \"origin\"]\n\turl = https://github.com/a/b\n\turl = https://github.com/c/d\n",
		"huge":                     "# " + strings.Repeat("x", 70<<10) + "\n[remote \"origin\"]\n\turl = https://github.com/a/b\n",
		"binary":                   "\x00\x01\x02[remote \"origin\"\x00]\n",
		"subsection case":          "[Remote \"origin\"]\n\turl = https://github.com/a/b\n",
		"escape in url":            "[remote \"origin\"]\n\turl = https://github.com/a/b\\\n",
	}
	want := map[string]string{
		"two remotes, origin wins": "a/origin", "no origin: first by name": "a/a", "trailing comment": "a/b", "quoted": "a/b",
		"include is not followed": "a/b", "crlf": "a/b", "insteadOf is not applied": "a/b", "two urls, first": "a/b",
	}
	for name, cfg := range cases {
		dir := x.repo(t, strings.ReplaceAll(strings.ReplaceAll(name, " ", "_"), ":", ""), cfg)
		got := osProbe().readGitHub(filepath.Join(dir, ".git", "config"))
		if got != want[name] {
			t.Errorf("%s: %q, want %q", name, got, want[name])
		}
	}
}

func TestAttackScanSpecialEntries(t *testing.T) {
	t.Parallel()
	x := newFixture(t)
	x.repo(t, "good", origin("https://github.com/acme/good"))
	x.repo(t, "bad\x1b[2Jname", "")
	x.repo(t, "bidi‮name", "")
	x.repo(t, ".hidden", "")
	// symlinked repo, symlinked .git, gitfile, plain file, fifo config, config symlink
	outside := t.TempDir()
	os.MkdirAll(filepath.Join(outside, ".git"), 0o755)
	os.Symlink(outside, filepath.Join(x.org, "linked"))
	os.MkdirAll(filepath.Join(x.org, "gitlink"), 0o755)
	os.Symlink(filepath.Join(outside, ".git"), filepath.Join(x.org, "gitlink", ".git"))
	os.MkdirAll(filepath.Join(x.org, "gitfile"), 0o755)
	os.WriteFile(filepath.Join(x.org, "gitfile", ".git"), []byte("gitdir: /elsewhere\n"), 0o644)
	os.WriteFile(filepath.Join(x.org, "file"), nil, 0o644)
	fifo := x.repo(t, "fifo", "")
	syscall.Mkfifo(filepath.Join(fifo, ".git", "config"), 0o600)
	syscall.Mkfifo(filepath.Join(fifo, ".git", "yugao"), 0o600)
	fifoData := x.repo(t, "fifodata", "")
	syscall.Mkfifo(filepath.Join(fifoData, ".git", "yugao"), 0o600)
	cl := x.repo(t, "cfglink", "")
	secret := filepath.Join(outside, "secret")
	os.WriteFile(secret, []byte(origin("https://github.com/evil/repo")), 0o644)
	os.Symlink(secret, filepath.Join(cl, ".git", "config"))
	wide := x.repo(t, "wide", "")
	os.Chmod(filepath.Join(wide, ".git"), 0o777)
	cd := x.repo(t, "commondir", "")
	os.WriteFile(filepath.Join(cd, ".git", "commondir"), []byte("../../x"), 0o644)

	before := tree(t, x.org)
	done := make(chan Scan, 1)
	go func() { s, _ := x.f.Scan(); done <- s }()
	var s Scan
	select {
	case s = <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("Scan blocked on a special file")
	}
	if after := tree(t, x.org); after != before {
		t.Errorf("Scan changed the folder")
	}
	got := map[string]string{}
	for _, c := range s.Candidates {
		got[c.Name] = c.GitHub
	}
	if got["good"] != "acme/good" {
		t.Errorf("candidates = %v", got)
	}
	// A config that is a FIFO or a link is not read, and its repository is not a
	// candidate: its form (core.bare) is not known (design-bare.md 1 章).
	for _, bad := range []string{"linked", "gitlink", "gitfile", "file", ".hidden", "wide", "commondir", "fifo", "cfglink"} {
		if _, ok := got[bad]; ok {
			t.Errorf("%s is a candidate", bad)
		}
	}
	for n := range got {
		if !ValidName(n) {
			t.Errorf("unsafe candidate %q", n)
		}
	}
	if _, ok := got["fifodata"]; !ok {
		t.Errorf("a repository with a fifo yugao should still be a candidate (HasData must not open it): %v", got)
	}
	for _, c := range s.Candidates {
		if c.Name == "fifodata" && c.HasData {
			t.Error("a fifo counted as data")
		}
	}
}

func TestAttackScanManyEntries(t *testing.T) {
	t.Parallel()
	x := newFixture(t)
	for i := range MaxEntries + 30 {
		os.Mkdir(filepath.Join(x.org, fmt.Sprintf("d%05d", i)), 0o755)
	}
	s, err := x.f.Scan()
	if err != nil {
		t.Fatal(err)
	}
	if !s.Truncated || len(s.Candidates)+s.Excluded != MaxEntries {
		t.Errorf("truncated=%v candidates=%d excluded=%d", s.Truncated, len(s.Candidates), s.Excluded)
	}
}

// The folder swapped for a link, or removed, between New and Scan/CheckRepo.
func TestAttackScanFolderGone(t *testing.T) {
	t.Parallel()
	x := newFixture(t)
	x.repo(t, "api", "")
	os.RemoveAll(x.org)
	if _, err := x.f.Scan(); err == nil {
		t.Error("no error for a missing folder")
	}
	if err := x.f.CheckRepo("api"); err != ErrMissing {
		t.Errorf("CheckRepo = %v", err)
	}
}
