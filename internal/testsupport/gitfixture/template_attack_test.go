package gitfixture_test

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/testguard"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
	"github.com/amasok/yugao/internal/testsupport/testenv"
)

// panicTB turns a failure into a panic, so that a test can run New where it may fail.
type panicTB struct{ testing.TB }

func (p *panicTB) Helper()                      {}
func (p *panicTB) Fatal(args ...any)            { panic(fmt.Sprint(args...)) }
func (p *panicTB) Fatalf(f string, args ...any) { panic(fmt.Sprintf(f, args...)) }
func (p *panicTB) Error(args ...any)            { panic(fmt.Sprint(args...)) }
func (p *panicTB) Errorf(f string, args ...any) { panic(fmt.Sprintf(f, args...)) }

// gitLogger puts a git in front of PATH that logs its first argument to the returned file,
// and gives the test a PATH (so a template) of its own.
func gitLogger(t *testing.T) (logFile string) {
	t.Helper()
	real, err := exec.LookPath("git")
	if err != nil {
		t.Skip("no git")
	}
	bin := t.TempDir()
	logFile = filepath.Join(t.TempDir(), "git.log")
	testenv.WriteScript(t, filepath.Join(bin, "git"), "#!/bin/sh\necho \"$1\" >> '"+logFile+"'\nexec '"+real+"' \"$@\"\n")
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	return logFile
}

func readLog(t *testing.T, path string) []string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		t.Fatal(err)
	}
	return strings.Fields(string(b))
}

// The copy keeps the sample hooks with their modes, and no file under .git (the index
// included) holds the path of the template, which is under testguard's private folder.
func TestNewCopyHasHooksAndNoTemplatePath(t *testing.T) {
	gitfixture.Env(t)
	r := gitfixture.New(t)
	hooks, err := os.ReadDir(filepath.Join(r.Dir, ".git", "hooks"))
	if err != nil || len(hooks) == 0 {
		t.Fatalf("hooks: %d %v", len(hooks), err)
	}
	want := oldNew(t)
	wantHooks, _ := os.ReadDir(filepath.Join(want.Dir, ".git", "hooks"))
	if len(hooks) != len(wantHooks) {
		t.Fatalf("hooks: %d, init made %d", len(hooks), len(wantHooks))
	}
	for i, h := range hooks {
		a, _ := h.Info()
		b, _ := wantHooks[i].Info()
		if h.Name() != wantHooks[i].Name() || a.Mode() != b.Mode() {
			t.Errorf("hook %s %v, init made %s %v", h.Name(), a.Mode(), wantHooks[i].Name(), b.Mode())
		}
	}
	base := testguard.Dir()
	if base == "" {
		t.Skip("no private directory")
	}
	root := filepath.Join(r.Dir, ".git")
	err = filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() {
			return err
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		if bytes.Contains(b, []byte(base)) || bytes.Contains(b, []byte("gitfixture-")) {
			t.Errorf("%s holds the template's path", p)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if out := r.Git("status", "--porcelain=v2"); out != "" && !strings.HasPrefix(out, "#") {
		t.Errorf("status: %q", out)
	}
	if out, err := r.TryGit("fsck", "--strict"); err != nil {
		t.Errorf("fsck: %v %s", err, out)
	}
}

// Many New calls at once, the first of an environment, make the template once, and a
// change to one copy (a file, config, an executable hook) reaches no other.
func TestNewFirstCallsRaceMakeOneTemplate(t *testing.T) {
	gitfixture.Env(t)
	logFile := gitLogger(t)
	const n = 24
	var mu sync.Mutex
	heads := map[string]bool{}
	t.Run("group", func(t *testing.T) {
		for i := range n {
			t.Run("", func(t *testing.T) {
				t.Parallel()
				r := gitfixture.New(t)
				r.Write("README", "changed\n")
				r.Write("new-"+string(rune('a'+i)), "x")
				r.Write(".git/hooks/post-commit", "#!/bin/sh\nexit 0\n")
				r.Git("config", "alias.zz", "status")
				r.Git("branch", "other")
				mu.Lock()
				heads[r.Head()] = true
				mu.Unlock()
			})
		}
	})
	inits := 0
	for _, a := range readLog(t, logFile) {
		if a == "init" {
			inits++
		}
	}
	if inits != 1 {
		t.Errorf("git init ran %d times for %d New calls, want 1", inits, n)
	}
	if len(heads) != 1 {
		t.Errorf("%d different heads", len(heads))
	}
	r := gitfixture.New(t)
	if out := r.Git("branch", "--list"); strings.Contains(out, "other") {
		t.Errorf("a branch reached a new copy: %q", out)
	}
	if out, _ := r.TryGit("config", "--local", "alias.zz"); out != "" {
		t.Errorf("config reached a new copy: %q", out)
	}
	if _, err := os.Stat(filepath.Join(r.Dir, "new-a")); !os.IsNotExist(err) {
		t.Errorf("a file reached a new copy: %v", err)
	}
	if _, err := os.Stat(filepath.Join(r.Dir, ".git", "hooks", "post-commit")); !os.IsNotExist(err) {
		t.Errorf("a hook reached a new copy: %v", err)
	}
}

// A test that changes the author or the dates with t.Setenv gets a repository made in that
// environment, and the next one, with the environment back, the usual one.
func TestNewFollowsEnvironmentChanges(t *testing.T) {
	gitfixture.Env(t)
	usual := gitfixture.New(t)
	usualHead := usual.Head()
	usualLog := usual.Git("log", "-1", "--format=%an %ae %aI %cI")

	t.Run("changed", func(t *testing.T) {
		t.Setenv("GIT_AUTHOR_DATE", "2030-05-06T07:08:09Z")
		t.Setenv("GIT_COMMITTER_DATE", "2030-05-06T07:08:09Z")
		t.Setenv("GIT_AUTHOR_NAME", "someone-else")
		r := gitfixture.New(t)
		// Unix seconds, not %aI: git 2.46 and later write a UTC date as "Z" instead of "+00:00".
		got := strings.TrimSpace(r.Git("log", "-1", "--format=%an %at %ct"))
		at := time.Date(2030, 5, 6, 7, 8, 9, 0, time.UTC).Unix()
		if got != fmt.Sprintf("someone-else %d %d", at, at) {
			t.Errorf("log: %q", got)
		}
		if r.Head() == usualHead {
			t.Error("same head as the usual environment")
		}
	})
	t.Run("back", func(t *testing.T) {
		r := gitfixture.New(t)
		if r.Head() != usualHead || r.Git("log", "-1", "--format=%an %ae %aI %cI") != usualLog {
			t.Errorf("the usual environment gave another repository: %s", r.Head())
		}
	})
}

// With GIT_DIR (or another variable that points git elsewhere) set, New does what it did
// before: it runs git init, add and commit itself, no template.
func TestNewWithGitDirRunsGitAsBefore(t *testing.T) {
	gitfixture.Env(t)
	for _, name := range []string{"GIT_DIR", "GIT_WORK_TREE", "GIT_COMMON_DIR", "GIT_INDEX_FILE"} {
		t.Run(name, func(t *testing.T) {
			logFile := gitLogger(t)
			gitfixture.New(t) // would make the template, if it were used
			if got := strings.Join(readLog(t, logFile), " "); !strings.HasPrefix(got, "init") {
				t.Fatalf("without %s: %q", name, got)
			}
			if err := os.Remove(logFile); err != nil {
				t.Fatal(err)
			}
			elsewhere := t.TempDir()
			val := filepath.Join(elsewhere, "x")
			if name == "GIT_WORK_TREE" {
				val = elsewhere
			}
			t.Setenv(name, val)
			// A repository may or may not come out (git sends the files elsewhere); what
			// counts is that git ran as init, add, commit, not as a copy.
			func() {
				defer func() { _ = recover() }()
				gitfixture.New(&panicTB{TB: t})
			}()
			got := readLog(t, logFile)
			if len(got) == 0 || got[0] != "init" {
				t.Errorf("with %s set, git ran %q, want init first", name, got)
			}
			for _, a := range got {
				if a == "update-index" {
					t.Errorf("with %s set, the copy path ran: %q", name, got)
				}
			}
		})
	}
}
