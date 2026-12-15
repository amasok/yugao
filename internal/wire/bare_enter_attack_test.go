package wire

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/gitrepo"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/store"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
	"github.com/amasok/yugao/internal/workspace"
	"github.com/amasok/yugao/internal/xdg"
)

// The way into a bare repository of forms 1, 2 and 3 (openspec/changes/archive/2026-12-14-ghq-anywhere
// design-tui.md 3 章, design-bare.md 2・3・4.2): started inside it, its worktrees, the
// one chosen looked for again, and the planned PRs of its forms.

var attackForms = []struct {
	name string
	form int
}{
	{"P_.git", gitfixture.FormDotGit},
	{"P_.bare", gitfixture.FormDotBare},
	{"name.git", gitfixture.FormNameGit},
}

// crossFor is a view of the folder above the bare repository, with the registration's
// folder of this test.
func crossFor(t *testing.T, b *gitfixture.Bare) *CrossServices {
	t.Helper()
	cs, err := OpenCross(ctx, filepath.Dir(b.Dir), WithEnv(tenv(t)))
	if err != nil {
		t.Fatal(err)
	}
	return cs
}

func register(t *testing.T, cs *CrossServices, b *gitfixture.Bare, place string) {
	t.Helper()
	if err := cs.Cross.Register(ctx, user, []app.RegisteredRepo{{Key: b.Dir, Name: filepath.Base(b.Dir), Path: b.Dir}}); err != nil {
		t.Fatal(err)
	}
	if place != "" {
		if err := cs.Cross.SetRepoWorktrees(ctx, user, b.Dir, []string{place}); err != nil {
			t.Fatal(err)
		}
	}
}

func reposTOML(t *testing.T) string {
	return filepath.Join(xdg.ConfigDir(tenv(t)), workspace.ReposFile)
}

// LocateTUI in the bare repository (its common directory, and for form 2 its P too) is the
// global view with P; Locate (the CLI, MCP, web) is ErrBare as ever.
func TestAttackLocateTUIBareForms(t *testing.T) {
	t.Parallel()
	for _, f := range attackForms {
		t.Run(f.name, func(t *testing.T) {
			t.Parallel()
			b := gitfixture.NewBare(t, f.form)
			dirs := []string{b.Common}
			if f.form == gitfixture.FormDotBare {
				dirs = append(dirs, b.Dir)
			}
			for _, d := range dirs {
				p, err := LocateTUI(ctx, d, WithEnv(tenv(t)))
				if err != nil || !p.Cross || p.Bare != b.Dir || p.Notice != nil {
					t.Errorf("LocateTUI(%s) = %+v, %v; want Cross with Bare %s", d, p, err, b.Dir)
				}
				if p, err := Locate(ctx, d, WithEnv(tenv(t))); !errors.Is(err, gitrepo.ErrBare) || p.Cross || p.Bare != "" {
					t.Errorf("Locate(%s) = %+v, %v; want ErrBare", d, p, err)
				}
			}
			// A worktree is still the repository's screen.
			if p, err := LocateTUI(ctx, b.Feature.Dir, WithEnv(tenv(t))); err != nil || p.Cross || p.Bare != "" {
				t.Errorf("LocateTUI(worktree) = %+v, %v", p, err)
			}
		})
	}
}

// git's safe.bareRepository=explicit: LocateTUI is the global view with a notice and no
// Bare; Locate stays ErrBare. The setting is in the test's own global config. The form is
// name.git: newer git (as on CI) lets a bare repository named .git pass explicit, so the
// .git form is refused only by older git.
func TestAttackLocateTUISafeBareRepositoryExplicit(t *testing.T) {
	t.Parallel()
	b := gitfixture.NewBare(t, gitfixture.FormNameGit)
	cfg := filepath.Join(t.TempDir(), "gitconfig")
	if err := os.WriteFile(cfg, []byte("[safe]\n\tbareRepository = explicit\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	setVar(t, "GIT_CONFIG_GLOBAL", cfg)
	p, err := LocateTUI(ctx, b.Common, WithEnv(tenv(t)))
	if err != nil || !p.Cross || p.Bare != "" || !errors.Is(p.Notice, gitrepo.ErrBareRefused) {
		t.Errorf("LocateTUI = %+v, %v; want the view with ErrBareRefused as the notice", p, err)
	}
	if p, err := Locate(ctx, b.Common, WithEnv(tenv(t))); !errors.Is(err, gitrepo.ErrBare) || p.Cross {
		t.Errorf("Locate = %+v, %v; want ErrBare", p, err)
	}
	// The worktrees are not affected.
	if p, err := LocateTUI(ctx, b.Feature.Dir, WithEnv(tenv(t))); err != nil || p.Cross || p.Notice != nil {
		t.Errorf("LocateTUI(worktree) = %+v, %v", p, err)
	}
}

// StartBare: forms 1 and 2 not registered give P itself and write nothing; form 3 not
// registered, or registered with no place, is errBareNoPlace; registered ones give their
// key. A folder that is not a bare repository is refused.
func TestAttackStartBare(t *testing.T) {
	t.Parallel()
	for _, f := range attackForms {
		t.Run(f.name, func(t *testing.T) {
			t.Parallel()
			b := gitfixture.NewBare(t, f.form)
			cs := crossFor(t, b)
			key, err := cs.StartBare(b.Dir)
			if f.form == gitfixture.FormNameGit {
				if !errors.Is(err, errBareNoPlace) {
					t.Fatalf("StartBare(unregistered form 3) = %q, %v", key, err)
				}
			} else if err != nil || key != b.Dir {
				t.Fatalf("StartBare(unregistered) = %q, %v; want %s", key, err, b.Dir)
			}
			if _, err := os.Lstat(reposTOML(t)); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("repos.toml was written by StartBare: %v", err)
			}
			if _, err := os.Lstat(filepath.Join(b.Common, store.DirName)); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("a store was made: %v", err)
			}
			// Registered without a place.
			register(t, cs, b, "")
			key, err = cs.StartBare(b.Dir)
			switch {
			case f.form == gitfixture.FormNameGit && !errors.Is(err, errBareNoPlace):
				t.Errorf("StartBare(registered, no place) = %q, %v", key, err)
			case f.form != gitfixture.FormNameGit && (err != nil || key != b.Dir):
				t.Errorf("StartBare(registered) = %q, %v", key, err)
			}
			if f.form == gitfixture.FormNameGit {
				if err := cs.Cross.SetRepoWorktrees(ctx, user, b.Dir, []string{b.WorktreeDir}); err != nil {
					t.Fatal(err)
				}
				if key, err := cs.StartBare(b.Dir); err != nil || key != b.Dir {
					t.Errorf("StartBare(form 3 with a place) = %q, %v", key, err)
				}
			}
		})
	}
	t.Run("not bare", func(t *testing.T) {
		t.Parallel()
		b := gitfixture.NewBare(t, gitfixture.FormDotGit)
		cs := crossFor(t, b)
		if key, err := cs.StartBare(b.Feature.Dir); err == nil {
			t.Errorf("StartBare(worktree) = %q, nil", key)
		}
		if key, err := cs.StartBare(t.TempDir()); err == nil {
			t.Errorf("StartBare(empty folder) = %q, nil", key)
		}
	})
}

// Worktrees lists both worktrees in the order of their folders with their branches,
// G/HEAD, and reads nothing else: no store is made. A worktree without HEAD's branch, a
// gitfile pointing at another repository, a symlink and a name with terminal controls do
// not break the list (no ESC in what is shown, the others' paths not shown).
func TestAttackWorktreesRowsAndHostileFolders(t *testing.T) {
	t.Parallel()
	for _, f := range attackForms {
		t.Run(f.name, func(t *testing.T) {
			t.Parallel()
			b := gitfixture.NewBare(t, f.form)
			cs := crossFor(t, b)
			place := ""
			if f.form == gitfixture.FormNameGit {
				place = b.WorktreeDir
			}
			register(t, cs, b, place)

			// A worktree of the repository with controls in its folder's name.
			nasty := "ev\x1b[31m\x07il"
			b.AddWorktree(nasty, "evil/x", true)
			// A folder whose gitfile points at another repository (not ours).
			other := gitfixture.New(t)
			fake := filepath.Join(b.WorktreeDir, "foreign")
			if err := os.MkdirAll(fake, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(fake, ".git"), []byte("gitdir: "+filepath.Join(other.Dir, ".git")+"\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			// A symbolic link to a worktree, and to somewhere outside.
			if err := os.Symlink(b.Main.Dir, filepath.Join(b.WorktreeDir, "link-main")); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(other.Dir, filepath.Join(b.WorktreeDir, "link-out")); err != nil {
				t.Fatal(err)
			}

			w, err := cs.Worktrees(ctx, b.Dir)
			if err != nil {
				t.Fatal(err)
			}
			var dirs []string
			for _, r := range w.Rows {
				for _, s := range []string{r.Dir.String(), r.Branch.String(), r.Open.String()} {
					if strings.ContainsAny(s, "\x1b\x07") {
						t.Errorf("a control character in %q", s)
					}
				}
				dirs = append(dirs, r.Dir.String())
				if strings.Contains(r.Open.String(), other.Dir) || strings.Contains(r.Dir.String(), "link-out") || strings.Contains(r.Dir.String(), "foreign") {
					t.Errorf("a row that is not the repository's worktree: %+v", r)
				}
			}
			if !contains(dirs, "feat") || !contains(dirs, "main") {
				t.Errorf("rows = %v, want feat and main", dirs)
			}
			// Form 3's place is absolute: a gitfile that does not name this repository is
			// not a candidate, so not counted (openspec/changes/archive/2026-12-15-mcp-repos-bare design.md
			// 3 章 の 5).
			if f.form != gitfixture.FormNameGit && w.Excluded < 1 {
				t.Errorf("Excluded = %d, the foreign gitfile was not counted", w.Excluded)
			}
			if w.Head.String() != "main" {
				t.Errorf("Head = %q", w.Head)
			}
			if w.Store.Status != readmodel.CrossNoData {
				t.Errorf("Store.Status = %q, want no data", w.Store.Status)
			}
			if _, err := os.Lstat(filepath.Join(b.Common, store.DirName)); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("Worktrees made a store: %v", err)
			}
			if _, err := os.Lstat(filepath.Join(other.Dir, ".git", store.DirName)); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("a store in the other repository: %v", err)
			}
		})
	}
}

func contains(l []string, s string) bool {
	for _, x := range l {
		if x == s {
			return true
		}
	}
	return false
}

// No worktree, and form 3 without a place: no rows, and a note for the latter; opening
// either is refused and makes nothing.
func TestAttackWorktreesNoneAndNoPlace(t *testing.T) {
	t.Parallel()
	t.Run("none", func(t *testing.T) {
		t.Parallel()
		b := gitfixture.NewBare(t, gitfixture.FormDotGit)
		b.Git("worktree", "remove", "--force", b.Main.Dir)
		b.Git("worktree", "remove", "--force", b.Feature.Dir)
		cs := crossFor(t, b)
		register(t, cs, b, "")
		w, err := cs.Worktrees(ctx, b.Dir)
		if err != nil || len(w.Rows) != 0 {
			t.Errorf("Worktrees = %+v, %v", w, err)
		}
		if _, err := cs.OpenWorktree(ctx, b.Dir, "main", WorktreeOpen{Create: true}, WithEnv(tenv(t))); err == nil {
			t.Error("opened a worktree that is not there")
		}
	})
	t.Run("form 3 no place", func(t *testing.T) {
		t.Parallel()
		b := gitfixture.NewBare(t, gitfixture.FormNameGit)
		cs := crossFor(t, b)
		register(t, cs, b, "")
		w, err := cs.Worktrees(ctx, b.Dir)
		// Registered already: the note says to set the place, not to register
		// (design-bare.md 2.1).
		if err != nil || len(w.Rows) != 0 || w.Note.String() != tBareNoPlaceSet.In(i18n.Default()) {
			t.Errorf("Worktrees = %+v, %v; want no rows and the note of no place", w, err)
		}
		if _, err := cs.OpenWorktree(ctx, b.Dir, b.Main.Dir, WorktreeOpen{Create: true}, WithEnv(tenv(t))); !errors.Is(err, errBareNoPlaceSet) {
			t.Errorf("OpenWorktree = %v, want errBareNoPlaceSet", err)
		}
		if _, err := os.Lstat(filepath.Join(b.Common, store.DirName)); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("a store was made: %v", err)
		}
	})
}

// A wire-level way in: the rows' Open given back opens the worktree with the store in G;
// a made store is G/yugao/yugao.db and nothing is in the worktree's folder.
func TestAttackOpenWorktreeEveryForm(t *testing.T) {
	t.Parallel()
	for _, f := range attackForms {
		t.Run(f.name, func(t *testing.T) {
			t.Parallel()
			b := gitfixture.NewBare(t, f.form)
			cs := crossFor(t, b)
			place := ""
			if f.form == gitfixture.FormNameGit {
				place = b.WorktreeDir
			}
			register(t, cs, b, place)
			w, err := cs.Worktrees(ctx, b.Dir)
			if err != nil || len(w.Rows) != 2 {
				t.Fatalf("Worktrees = %+v, %v", w, err)
			}
			// Without a store and no Create: refused.
			if s, err := cs.OpenWorktree(ctx, b.Dir, w.Rows[0].Open.String(), WorktreeOpen{}, WithEnv(tenv(t))); err == nil {
				s.Close()
				t.Fatal("opened without a store and without Create")
			}
			if _, err := os.Lstat(filepath.Join(b.Common, store.DirName)); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("a store was made without Create: %v", err)
			}
			s, err := cs.OpenWorktree(ctx, b.Dir, w.Rows[0].Open.String(), WorktreeOpen{Create: true}, WithEnv(tenv(t)))
			if err != nil {
				t.Fatal(err)
			}
			s.Close()
			if _, err := os.Lstat(store.Path(b.Common)); err != nil {
				t.Errorf("no G/yugao/yugao.db: %v", err)
			}
			if _, err := os.Lstat(filepath.Join(b.Main.Dir, store.DirName)); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("yugao made in a worktree: %v", err)
			}
			// A name that is not a listed worktree is not opened.
			for _, bad := range []string{"", "..", "../" + filepath.Base(b.Dir), b.Main.Dir + "/..", "nope", "ma\x00in"} {
				if s, err := cs.OpenWorktree(ctx, b.Dir, bad, WorktreeOpen{}, WithEnv(tenv(t))); err == nil {
					s.Close()
					t.Errorf("opened %q", bad)
				}
			}
		})
	}
}

// After the list was read (Worktrees), the worktree's gitfile points at another
// repository: OpenWorktree (with or without Create) does not open it, and makes no store
// in either repository.
func TestAttackOpenWorktreeGitfileChangedAfterListing(t *testing.T) {
	t.Parallel()
	for _, f := range attackForms {
		for _, how := range []struct {
			name string
			w    WorktreeOpen
		}{{"create", WorktreeOpen{Create: true}}, {"plain", WorktreeOpen{}}, {"migrate", WorktreeOpen{Migrate: true, From: 1}}} {
			t.Run(f.name+"/"+how.name, func(t *testing.T) {
				t.Parallel()
				b := gitfixture.NewBare(t, f.form)
				cs := crossFor(t, b)
				place := ""
				if f.form == gitfixture.FormNameGit {
					place = b.WorktreeDir
				}
				register(t, cs, b, place)
				w, err := cs.Worktrees(ctx, b.Dir)
				if err != nil {
					t.Fatal(err)
				}
				var open string
				for _, r := range w.Rows {
					if r.Branch.String() == "main" {
						open = r.Open.String()
					}
				}
				other := gitfixture.New(t)
				if err := os.WriteFile(filepath.Join(b.Main.Dir, ".git"), []byte("gitdir: "+filepath.Join(other.Dir, ".git")+"\n"), 0o644); err != nil {
					t.Fatal(err)
				}
				s, err := cs.OpenWorktree(ctx, b.Dir, open, how.w, WithEnv(tenv(t)))
				if err == nil {
					s.Close()
					t.Fatal("opened a worktree whose gitfile points at another repository")
				}
				for _, d := range []string{filepath.Join(b.Common, store.DirName), filepath.Join(other.Dir, ".git", store.DirName)} {
					if _, err := os.Lstat(d); !errors.Is(err, os.ErrNotExist) {
						t.Errorf("%s was made: %v", d, err)
					}
				}
			})
		}
	}
}

// Replacing a worktree's folder with a symbolic link to another repository after the list
// was read is refused too.
func TestAttackOpenWorktreeSymlinkedAfterListing(t *testing.T) {
	t.Parallel()
	b := gitfixture.NewBare(t, gitfixture.FormDotGit)
	cs := crossFor(t, b)
	register(t, cs, b, "")
	w, err := cs.Worktrees(ctx, b.Dir)
	if err != nil {
		t.Fatal(err)
	}
	var open string
	for _, r := range w.Rows {
		if r.Branch.String() == "main" {
			open = r.Open.String()
		}
	}
	other := gitfixture.New(t)
	if err := os.RemoveAll(b.Main.Dir); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(other.Dir, b.Main.Dir); err != nil {
		t.Fatal(err)
	}
	if s, err := cs.OpenWorktree(ctx, b.Dir, open, WorktreeOpen{Create: true}, WithEnv(tenv(t))); err == nil {
		s.Close()
		t.Error("opened a symlink to another repository")
	}
	for _, d := range []string{filepath.Join(b.Common, store.DirName), filepath.Join(other.Dir, ".git", store.DirName)} {
		if _, err := os.Lstat(d); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s was made: %v", d, err)
		}
	}
}

// Planned PRs: forms 1 and 2 are read right under the folder by default (no place set),
// without G/HEAD's branch (main); form 3 only where its entry says (none before).
func TestAttackPlannedBareForms(t *testing.T) {
	t.Parallel()
	for _, f := range attackForms {
		t.Run(f.name, func(t *testing.T) {
			t.Parallel()
			b := gitfixture.NewBare(t, f.form)
			cs := crossFor(t, b)
			register(t, cs, b, "")
			branches := func() []string {
				p, err := cs.Cross.Planned(ctx)
				if err != nil {
					t.Fatal(err)
				}
				var out []string
				for _, r := range p.Rows {
					out = append(out, r.Branch.String())
				}
				return out
			}
			if f.form == gitfixture.FormNameGit {
				if got := branches(); len(got) != 0 {
					t.Errorf("form 3 without a place: rows %v", got)
				}
				if err := cs.Cross.SetRepoWorktrees(ctx, user, b.Dir, []string{b.WorktreeDir}); err != nil {
					t.Fatal(err)
				}
			}
			got := branches()
			if len(got) != 1 || got[0] != "feat/x" {
				t.Errorf("planned = %v, want [feat/x] (not G/HEAD's main)", got)
			}
			// The global [planned] place does not move forms 1 and 2.
			if err := cs.Cross.SetWorktrees(ctx, user, ".worktrees"); err != nil {
				t.Fatal(err)
			}
			if got := branches(); len(got) != 1 || got[0] != "feat/x" {
				t.Errorf("planned with P set = %v, want [feat/x]", got)
			}
		})
	}
}

// p's place: a relative (or absolute) place for forms 1 and 2, an absolute one for form 3;
// form 3's relative place is ErrRepoPlaceForm, a place of the wrong form is refused for
// every form, and neither writes anything; "" takes the value away; only the user writes
// it.
func TestAttackSetRepoWorktreesForms(t *testing.T) {
	t.Parallel()
	for _, f := range attackForms {
		t.Run(f.name, func(t *testing.T) {
			t.Parallel()
			b := gitfixture.NewBare(t, f.form)
			cs := crossFor(t, b)
			register(t, cs, b, "")
			right, wrong := "wt-place", "../place"
			if f.form == gitfixture.FormNameGit {
				right, wrong = b.WorktreeDir, "rel/place"
			}
			err := cs.Cross.SetRepoWorktrees(ctx, user, b.Dir, []string{wrong})
			if err == nil || (f.form == gitfixture.FormNameGit && !errors.Is(err, app.ErrRepoPlaceForm)) {
				t.Errorf("wrong shape %q: %v", wrong, err)
			}
			if err := cs.Cross.SetRepoWorktrees(ctx, agent, b.Dir, []string{right}); err == nil {
				t.Error("an agent set the place")
			}
			read := func() string {
				raw, _ := os.ReadFile(reposTOML(t))
				return string(raw)
			}
			if strings.Contains(read(), wrong) || strings.Contains(read(), right) {
				t.Errorf("repos.toml holds a refused place:\n%s", read())
			}
			if err := cs.Cross.SetRepoWorktrees(ctx, user, b.Dir, []string{right}); err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(read(), right) {
				t.Errorf("repos.toml lacks %s:\n%s", right, read())
			}
			if err := cs.Cross.SetRepoWorktrees(ctx, user, b.Dir, []string{""}); err != nil {
				t.Fatal(err)
			}
			if strings.Contains(read(), right) {
				t.Errorf("the place was not taken away:\n%s", read())
			}
			// A key not in the registration is refused, also with "" (nothing written).
			for _, d := range []string{"", right} {
				if err := cs.Cross.SetRepoWorktrees(ctx, user, b.Dir+"-gone", []string{d}); !errors.Is(err, app.ErrRepoPlaceGone) {
					t.Errorf("unregistered key with %q: %v, want ErrRepoPlaceGone", d, err)
				}
			}
		})
	}
}

// Two worktrees whose folders are shown the same (differing only in a control
// character): the one shown is the plain folder, and its name leads only there, never
// into the other.
func TestAttackWorktreeShownAlikeIsNotChosen(t *testing.T) {
	t.Parallel()
	b := gitfixture.NewBare(t, gitfixture.FormDotGit)
	cs := crossFor(t, b)
	register(t, cs, b, "")
	b.AddWorktree("tw\x07in", "twin/a", true)
	b.AddWorktree("twin", "twin/b", true)
	w, err := cs.Worktrees(ctx, b.Dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range w.Rows {
		if r.Branch.String() == "twin/a" {
			t.Errorf("the folder with a control character is listed: %+v", r)
		}
	}
	dir, _, err := cs.worktreeAt(b.Dir, "twin")
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(dir) != "twin" {
		t.Errorf("worktreeAt(twin) = %q, want the plain folder", dir)
	}
}
