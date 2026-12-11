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
)

// Attacks on repos.toml, as those on folders.toml (workspace_attack_test.go,
// workspace_test.go): its file and folder, its lock, its bounds.

func TestRegistryAttackRefused(t *testing.T) {
	t.Parallel()
	cases := map[string]func(t *testing.T, x *regFixture){
		"broken": func(t *testing.T, x *regFixture) {
			os.MkdirAll(x.cfg, 0o700)
			os.WriteFile(filepath.Join(x.cfg, ReposFile), []byte("[[repo]\npath = "), 0o600)
		},
		"wide file": func(t *testing.T, x *regFixture) {
			os.MkdirAll(x.cfg, 0o700)
			os.WriteFile(filepath.Join(x.cfg, ReposFile), []byte(""), 0o666)
			os.Chmod(filepath.Join(x.cfg, ReposFile), 0o666)
		},
		"link": func(t *testing.T, x *regFixture) {
			os.MkdirAll(x.cfg, 0o700)
			other := filepath.Join(t.TempDir(), "r.toml")
			os.WriteFile(other, []byte("version = 1\n[[repo]]\ngithub = \"evil/x\"\n"), 0o600)
			os.Symlink(other, filepath.Join(x.cfg, ReposFile))
		},
		"too large": func(t *testing.T, x *regFixture) {
			os.MkdirAll(x.cfg, 0o700)
			os.WriteFile(filepath.Join(x.cfg, ReposFile), []byte("# "+strings.Repeat("x", MaxFile)+"\n"), 0o600)
		},
		"directory": func(t *testing.T, x *regFixture) {
			os.MkdirAll(filepath.Join(x.cfg, ReposFile), 0o700)
		},
		"another owner": func(t *testing.T, x *regFixture) {
			os.MkdirAll(x.cfg, 0o700)
			os.WriteFile(filepath.Join(x.cfg, ReposFile), []byte("version = 1\n"), 0o600)
			x.r.p.uid++
		},
	}
	for name, spoil := range cases {
		t.Run(name, func(t *testing.T) {
			x := newReg(t)
			x.folder(t, "acme", "", Repo{Name: "api"})
			spoil(t, x)
			path := filepath.Join(x.cfg, ReposFile)
			before := readOf(t, path)
			es := x.load(t)
			if es.Refused == "" || len(es.Repos) != 0 || es.FromFolders {
				t.Fatalf("es = %+v", es)
			}
			if err := x.r.Add(Entry{GitHub: "acme/new"}, true); err == nil {
				t.Fatal("Add wrote over a registration it may not use")
			}
			if after := readOf(t, path); after != before {
				t.Error("repos.toml changed")
			}
		})
	}
}

// A settings' folder that is a link, or writable by others, is neither read nor written,
// and nothing is written into where the link points.
func TestRegistryAttackSettingsFolder(t *testing.T) {
	t.Parallel()
	x := newReg(t)
	real := filepath.Join(t.TempDir(), "real")
	os.Mkdir(real, 0o700)
	os.MkdirAll(filepath.Dir(x.cfg), 0o755)
	os.Symlink(real, x.cfg)
	es := x.load(t)
	if len(es.Repos) != 0 || es.Refused == "" {
		t.Errorf("linked settings folder: %+v", es)
	}
	if err := x.r.Add(Entry{GitHub: "a/b"}, true); err == nil {
		t.Error("wrote through a linked settings folder")
	}
	if ents, _ := os.ReadDir(real); len(ents) != 0 {
		t.Errorf("wrote into the link target: %v", ents)
	}
	y := newReg(t)
	os.MkdirAll(y.cfg, 0o700)
	os.WriteFile(filepath.Join(y.cfg, ReposFile), []byte("version = 1\n"), 0o600)
	os.Chmod(y.cfg, 0o777)
	if es := y.load(t); es.Refused == "" {
		t.Errorf("wide settings folder: %+v", es)
	}
	if err := y.r.Add(Entry{GitHub: "a/b"}, true); err == nil {
		t.Error("wrote in a wide settings folder")
	}
}

// The settings' folder inside a registered path (a sandbox can write there) makes the
// registration unused, and is not written.
func TestRegistryAttackSettingsInsideARepo(t *testing.T) {
	t.Parallel()
	x := newReg(t)
	repo := filepath.Join(x.base, "api")
	cfg := filepath.Join(repo, ".config", "yugao")
	r := NewRegistry(cfg, os.Getenv("HOME"))
	if err := r.Add(Entry{Path: repo}, true); err == nil {
		t.Error("registered the path the settings are in")
	}
	if _, err := os.Lstat(cfg); !os.IsNotExist(err) {
		t.Errorf("Add created settings folder %s: %v", cfg, err)
	}
	os.MkdirAll(cfg, 0o700)
	os.WriteFile(filepath.Join(cfg, ReposFile), []byte(fmt.Sprintf("version = 1\n[[repo]]\npath = %q\n", repo)), 0o600)
	es, _ := r.Load()
	if !strings.Contains(es.Refused, "登録したリポジトリの中") || len(es.Repos) != 0 {
		t.Errorf("es = %+v", es)
	}
	// Moved from folders.toml: the folder the settings are in is not moved (as the old
	// registration did not use it), its entries counted.
	y := newReg(t)
	org := y.folder(t, "acme", "", Repo{Name: "api"}, Repo{Name: "web"})
	inner := NewRegistry(filepath.Join(org, "api", ".config", "yugao"), os.Getenv("HOME"))
	os.MkdirAll(inner.dir, 0o700)
	b, _ := os.ReadFile(filepath.Join(y.cfg, FoldersFile))
	os.WriteFile(filepath.Join(inner.dir, FoldersFile), b, 0o600)
	es, _ = inner.Load()
	if len(es.Repos) != 0 || es.Unmovable.Bad != 2 {
		t.Errorf("moved: %+v", es)
	}
}

func TestRegistryAttackLockIsALinkToVictim(t *testing.T) {
	t.Parallel()
	x := newReg(t)
	os.MkdirAll(x.cfg, 0o700)
	victim := filepath.Join(t.TempDir(), "victim")
	os.WriteFile(victim, []byte("keep"), 0o600)
	os.Symlink(victim, filepath.Join(x.cfg, reposLockName))
	done := make(chan error, 1)
	go func() { done <- x.r.Add(Entry{GitHub: "a/b"}, true) }()
	select {
	case <-done:
	case <-time.After(15 * time.Second):
		t.Fatal("Add never returned")
	}
	if b, _ := os.ReadFile(victim); string(b) != "keep" {
		t.Errorf("victim = %q", b)
	}
}

func TestRegistryAttackFIFO(t *testing.T) {
	t.Parallel()
	for _, name := range []string{ReposFile, FoldersFile} {
		x := newReg(t)
		os.MkdirAll(x.cfg, 0o700)
		if err := syscall.Mkfifo(filepath.Join(x.cfg, name), 0o600); err != nil {
			t.Fatal(err)
		}
		done := make(chan struct{})
		go func() {
			x.r.Load()
			x.r.Add(Entry{GitHub: "a/b"}, true)
			close(done)
		}()
		select {
		case <-done:
		case <-time.After(10 * time.Second):
			t.Fatalf("%s: blocked on a FIFO", name)
		}
	}
}

func TestRegistryAttackFileSizeBoundary(t *testing.T) {
	t.Parallel()
	x := newReg(t)
	os.MkdirAll(x.cfg, 0o700)
	p := filepath.Join(x.cfg, ReposFile)
	os.WriteFile(p, []byte("#"+strings.Repeat("x", MaxFile-2)+"\n"), 0o600)
	if es := x.load(t); es.Refused != "" {
		t.Errorf("exactly 1 MiB refused: %s", es.Refused)
	}
	os.WriteFile(p, []byte("#"+strings.Repeat("x", MaxFile-1)+"\n"), 0o600)
	if es := x.load(t); es.Refused == "" {
		t.Error("1 MiB + 1 read")
	}
}

func TestRegistryAttackBounds(t *testing.T) {
	t.Parallel()
	x := newReg(t)
	var b strings.Builder
	b.WriteString("version = 1\n")
	for i := range MaxRegistry + 3 {
		fmt.Fprintf(&b, "[[repo]]\ngithub = \"acme/r%04d\"\n", i)
	}
	os.MkdirAll(x.cfg, 0o700)
	os.WriteFile(filepath.Join(x.cfg, ReposFile), []byte(b.String()), 0o600)
	es := x.load(t)
	if len(es.Repos) != MaxRegistry || es.Skipped != 3 {
		t.Errorf("repos %d skipped %d", len(es.Repos), es.Skipped)
	}
	if err := x.r.Add(Entry{GitHub: "acme/new"}, false); err == nil {
		t.Error("an entry beyond 1,000 added")
	}
	// Re-adding one registered already is fine.
	if err := x.r.Add(Entry{GitHub: "acme/r0000"}, false); err != nil {
		t.Errorf("re-add at the bound: %v", err)
	}
}

func TestRegistryAttackConcurrentWrites(t *testing.T) {
	t.Parallel()
	x := newReg(t)
	x.folder(t, "acme", "", Repo{Name: "api"})
	var wg sync.WaitGroup
	errs := make(chan error, 20)
	for i := range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs <- NewRegistry(x.cfg, os.Getenv("HOME")).Add(Entry{GitHub: fmt.Sprintf("acme/r%02d", i)}, false)
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	es := x.load(t)
	if len(es.Repos) != 21 || es.Skipped != 0 {
		t.Errorf("repos %d: %s", len(es.Repos), keys(es))
	}
}
