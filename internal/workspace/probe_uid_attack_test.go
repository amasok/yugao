//go:build !windows

package workspace

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/amasok/yugao/internal/testsupport/gitfixture"
)

// The owner check goes through the probe's uid at every door of Folder and Registry: with
// another user's uid in the probe, each of them refuses what it accepted with the user's.

func TestProbeUIDFolderDoors(t *testing.T) {
	t.Parallel()
	doors := map[string]func(f *Folder) error{
		"Load": func(f *Folder) error { _, err := f.Load(); return err },
		"Scan": func(f *Folder) error {
			s, err := f.Scan()
			if err == nil && len(s.Candidates) == 0 {
				return errors.New("excluded") // the repository is left out, not listed
			}
			return err
		},
		"Add":          func(f *Folder) error { return f.Add([]Repo{{Name: "api"}}) },
		"Remove":       func(f *Folder) error { return f.Remove("api") },
		"SetWorktrees": func(f *Folder) error { return f.SetWorktrees(".w") },
		"CheckRepo":    func(f *Folder) error { return f.CheckRepo("api") },
		"Worktrees": func(f *Folder) error {
			_, err := f.Worktrees("api", ".worktrees")
			return err
		},
	}
	for name, door := range doors {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			x := newFixture(t)
			x.repo(t, "api", "")
			if err := x.f.Add([]Repo{{Name: "api"}}); err != nil {
				t.Fatal(err)
			}
			if name == "Worktrees" {
				// A real repository: the worktrees' door needs one.
				x = nil
				w := newWT(t)
				if _, err := w.f.Worktrees("repo", ".worktrees"); err != nil {
					t.Fatalf("with the user's uid: %v", err)
				}
				w.f.p.uid++
				if _, err := w.f.Worktrees("repo", ".worktrees"); err == nil {
					t.Error("Worktrees: another user's repository was read")
				}
				return
			}
			if err := door(x.f); name != "Remove" && name != "Add" && name != "SetWorktrees" && err != nil {
				t.Fatalf("with the user's uid: %v", err)
			}
			before := readOf(t, filepath.Join(x.cfg, FoldersFile))
			x.f.p.uid++
			err := door(x.f)
			if err == nil && name != "Load" {
				t.Errorf("%s: another user's files were used", name)
			}
			x.f.p.uid--
			if got := readOf(t, filepath.Join(x.cfg, FoldersFile)); got != before {
				t.Errorf("%s: folders.toml changed:\n%s\n--\n%s", name, before, got)
			}
		})
	}
}

// Load of another user's folders.toml gives nothing of it.
func TestProbeUIDFolderLoadGivesNothing(t *testing.T) {
	t.Parallel()
	x := newFixture(t)
	x.repo(t, "api", "")
	if err := x.f.Add([]Repo{{Name: "api"}}); err != nil {
		t.Fatal(err)
	}
	x.f.p.uid++
	reg, err := x.f.Load()
	if err == nil && len(reg.Repos) != 0 {
		t.Errorf("another user's registration was read: %+v", reg)
	}
}

func TestProbeUIDRegistryDoors(t *testing.T) {
	t.Parallel()
	doors := map[string]func(x *regFixture, repo string) error{
		"Add": func(x *regFixture, repo string) error { return x.r.Add(Entry{Path: repo}, false) },
		"Remove": func(x *regFixture, repo string) error {
			return x.r.Remove(repo, false)
		},
		"SetWorktrees": func(x *regFixture, repo string) error { return x.r.SetWorktrees(repo, pl(".w"), false) },
		"SetPlanned":   func(x *regFixture, repo string) error { return x.r.SetPlanned(".p", false) },
		"RepoWorktrees": func(x *regFixture, repo string) error {
			_, err := x.r.RepoWorktrees(repo, pl(".worktrees"))
			return err
		},
	}
	for name, door := range doors {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			x := newReg(t)
			g := gitfixture.New(t)
			if err := x.r.Add(Entry{Path: g.Dir}, false); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(x.cfg, ReposFile)
			if err := door(x, g.Dir); name == "RepoWorktrees" && err != nil {
				t.Fatalf("with the user's uid: %v", err)
			}
			before := readOf(t, path)
			x.r.p.uid++
			if err := door(x, g.Dir); err == nil {
				t.Errorf("%s: another user's files were used", name)
			}
			x.r.p.uid--
			if got := readOf(t, path); got != before {
				t.Errorf("%s: repos.toml changed:\n%s\n--\n%s", name, before, got)
			}
		})
	}
}

// The registry's folders (the old folders.toml, read while no repos.toml is) are looked at
// with the registry's uid too, and the Folder it makes keeps the registry's probe.
func TestProbeUIDRegistryFromFolders(t *testing.T) {
	t.Parallel()
	x := newReg(t)
	x.folder(t, "acme", "", Repo{Name: "api"})
	if err := os.MkdirAll(filepath.Join(x.base, "acme", "api", ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	x.r.p.uid++
	es, err := x.r.Load()
	if err == nil && len(es.Repos) != 0 {
		t.Errorf("another user's folders.toml was read: %+v", es)
	}
	if _, err := os.Lstat(filepath.Join(x.cfg, ReposFile)); err == nil {
		t.Error("repos.toml was made from another user's folders.toml")
	}
}

// The functions with no owner (FindRepo, RepoWorktrees, Locate) look as the user, and a
// probe with another uid sees nothing of what they find.
func TestProbeUIDOsProbeIsTheUser(t *testing.T) {
	t.Parallel()
	if got := osProbe().uid; got != os.Getuid() {
		t.Fatalf("osProbe().uid = %d, want %d", got, os.Getuid())
	}
	base, _ := filepath.EvalSymlinks(t.TempDir())
	p := filepath.Join(base, "github.com", "acme", "api")
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	n := gitfixture.New(t)
	if err := os.Rename(n.Dir, p); err != nil {
		t.Fatal(err)
	}
	if _, err := FindRepo(p); err != nil {
		t.Errorf("FindRepo: %v", err)
	}
	if got := Locate([]string{base}, "acme/api"); len(got) != 1 || got[0].Err != nil {
		t.Errorf("Locate = %+v", got)
	}
	if _, err := RepoWorktrees(p, pl(".worktrees"), os.Getenv("HOME"), ""); err != nil {
		t.Errorf("RepoWorktrees: %v", err)
	}

	other := osProbe()
	other.uid++
	if _, err := other.findRepo(p); err == nil {
		t.Error("findRepo: another user's repository found")
	}
	if got := other.locate([]string{base}, "acme/api"); len(got) != 0 {
		t.Errorf("locate with another uid = %+v", got)
	}
	if _, err := other.findWorktrees(p, pl(".worktrees"), os.Getenv("HOME"), "", ""); err == nil {
		t.Error("findWorktrees: another user's repository was read")
	}
}
