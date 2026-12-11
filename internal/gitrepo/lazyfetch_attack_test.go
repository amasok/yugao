package gitrepo

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
)

// armed makes a fetch from the clone's promisor remote create the mark file, by way of
// the settings the repository carries: its upload-pack (kind "upload-pack"), the ssh
// command of an ssh URL ("ssh") or a remote helper ("helper").
func (l *lazyClone) armed(t *testing.T, kind string) {
	t.Helper()
	g := gitfixture.At(t, l.dst)
	switch kind {
	case "upload-pack":
		g.Git("config", "remote.origin.uploadpack", "touch '"+l.mark+"'; git-upload-pack")
	case "ssh":
		g.Git("config", "remote.origin.url", "ssh://example.invalid/repo.git")
		g.Git("config", "core.sshCommand", "touch '"+l.mark+"'; false")
	case "helper":
		bin := t.TempDir()
		script := "#!/bin/sh\ntouch '" + l.mark + "'\nexit 1\n"
		if err := os.WriteFile(filepath.Join(bin, "git-remote-yugaotest"), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
		g.Git("config", "remote.origin.url", "yugaotest::x")
	}
}

// Every other read of the repository (its branches, its remotes, its settings, the
// fast-forward's and the pull request's looks) leaves the promisor remote alone.
func TestAttackOtherReadsDoNotFetchInPartialClone(t *testing.T) {
	for _, kind := range []string{"upload-pack", "ssh", "helper"} {
		t.Run(kind, func(t *testing.T) {
			l := newLazyClone(t)
			// The checked out branch has its file: the clone is a partial one.
			l.armed(t, kind)
			t.Setenv("GIT_ALLOW_PROTOCOL", "file:ssh:yugaotest")
			t.Setenv("GIT_NO_LAZY_FETCH", "0")
			repo, err := Open(ctx, osEnv, l.dst)
			if err != nil {
				t.Fatal(err)
			}
			check := func(what string) {
				t.Helper()
				if l.fetched() {
					t.Fatalf("%s ran the promisor remote's command", what)
				}
			}
			repo.CurrentBranch(ctx)
			check("CurrentBranch")
			repo.CheckBranch(ctx, "main")
			check("CheckBranch")
			repo.BranchOID(ctx, "main")
			check("BranchOID")
			repo.DefaultRemote(ctx)
			check("DefaultRemote")
			repo.DefaultBranch(ctx, "origin")
			check("DefaultBranch")
			repo.Identity(ctx, "origin")
			check("Identity")
			repo.TrackingOID(ctx, "origin", "main")
			check("TrackingOID")
			repo.Ahead(ctx, "main", l.c3)
			check("Ahead (missing commit)")
			repo.Ahead(ctx, "main", l.c2)
			check("Ahead")
			repo.PushURL(ctx, "origin", "octo", "hello")
			check("PushURL")
			repo.PushRuns(ctx, "origin")
			check("PushRuns")
			repo.PRFetchRuns(ctx)
			check("PRFetchRuns")
			repo.KeepPRRefs(ctx, 7, []string{l.c2, l.c3})
			check("KeepPRRefs")
			repo.DropPRRefs(ctx, 7)
			check("DropPRRefs")
			wt, _ := repo.BranchWorktree(ctx, "main")
			check("BranchWorktree")
			runs, _ := repo.FastForwardRuns(ctx, wt)
			check("FastForwardRuns")
			repo.PushPins(ctx, runs)
			check("PushPins")
			repo.WorktreeState(ctx, wt, runs)
			check("WorktreeState")
			repo.TaskFile(ctx, "main")
			check("TaskFile")
			repo.CleanFastForward(ctx)
			check("CleanFastForward")
			Locate(ctx, osEnv, l.dst)
			check("Locate")
			TopLevel(ctx, osEnv, l.dst)
			check("TopLevel")
			RepoName(ctx, osEnv, l.dst)
			check("RepoName")
			repo.Subjects(ctx, []string{l.c1, l.c2, l.c3})
			check("Subjects")
			repo.Commits(ctx, l.c1, l.c2)
			check("Commits")
			repo.IsAncestor(ctx, l.c3, l.c2)
			check("IsAncestor (missing commit)")

			// The test sees a fetch when git may make one.
			os.Unsetenv("GIT_ALLOW_PROTOCOL")
			os.Unsetenv("GIT_NO_LAZY_FETCH")
			gitfixture.At(t, l.dst).TryGit("cat-file", "-p", l.c2+":a.txt")
			if !l.fetched() {
				t.Fatal("a plain git did not run the promisor remote's command: the test proves nothing")
			}
		})
	}
}

// env is the same for every read: the two variables are last, so that the process's own
// values (and a caller's) do not turn them off.
func TestAttackEnvLastValueWins(t *testing.T) {
	t.Setenv("GIT_ALLOW_PROTOCOL", "file:ssh:https")
	t.Setenv("GIT_NO_LAZY_FETCH", "0")
	last := map[string]string{}
	for _, kv := range gitEnv(osEnv) {
		k, v, _ := strings.Cut(kv, "=")
		last[k] = v
	}
	if last["GIT_ALLOW_PROTOCOL"] != "none" || last["GIT_NO_LAZY_FETCH"] != "1" {
		t.Errorf("env() = ALLOW_PROTOCOL %q, NO_LAZY_FETCH %q", last["GIT_ALLOW_PROTOCOL"], last["GIT_NO_LAZY_FETCH"])
	}
	// runC's extra variables do not drop them either.
	last = map[string]string{}
	for _, kv := range append(gitEnv(osEnv), "LC_ALL=C", "LANGUAGE=") {
		k, v, _ := strings.Cut(kv, "=")
		last[k] = v
	}
	if last["GIT_ALLOW_PROTOCOL"] != "none" {
		t.Errorf("runC's environment ALLOW_PROTOCOL = %q", last["GIT_ALLOW_PROTOCOL"])
	}
}

// partialConfig is raw text added to a repository's config; the file is written as it
// is, so that spellings git accepts (and git config would normalize) reach the code.
func addConfig(t *testing.T, r *gitfixture.Repo, text string) {
	t.Helper()
	p := filepath.Join(r.CommonDir(), "config")
	f, err := os.OpenFile(p, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.WriteString(text); err != nil {
		t.Fatal(err)
	}
}

// A read of what is not there, in a repository with a given config: is it ErrNotFetched?
func TestAttackNotFetchedBoundaries(t *testing.T) {
	for _, c := range []struct {
		name string
		cfg  string
		want bool
	}{
		{"no promisor", "", false},
		{"promisor true", "[remote \"origin\"]\n\turl = x\n\tpromisor = true\n", true},
		{"promisor false", "[remote \"origin\"]\n\turl = x\n\tpromisor = false\n", false},
		{"promisor no", "[remote \"origin\"]\n\tpromisor = no\n", false},
		{"promisor off", "[remote \"origin\"]\n\tpromisor = off\n", false},
		{"promisor 0", "[remote \"origin\"]\n\tpromisor = 0\n", false},
		{"promisor 1", "[remote \"origin\"]\n\tpromisor = 1\n", true},
		{"promisor yes", "[remote \"origin\"]\n\tpromisor = yes\n", true},
		{"promisor on", "[remote \"origin\"]\n\tpromisor = on\n", true},
		{"promisor without a value", "[remote \"origin\"]\n\tpromisor\n", true},
		// Coarse by design (the error says "may"): git reads an empty value as false and the
		// last of several values as the one that counts; the code takes both as a partial clone.
		{"promisor empty value (git: false)", "[remote \"origin\"]\n\tpromisor =\n", true},
		{"upper case", "[REMOTE \"origin\"]\n\tPROMISOR = TRUE\n", true},
		{"upper case false", "[REMOTE \"origin\"]\n\tPROMISOR = FALSE\n", false},
		{"remote named with dots", "[remote \"a.b\"]\n\tpromisor = true\n", true},
		{"other key", "[remote \"origin\"]\n\tpromisorx = true\n", false},
		{"other section", "[branch \"origin\"]\n\tpromisor = true\n", false},
		{"partialclone", "[extensions]\n\tpartialClone = origin\n", true},
		{"partialclone empty", "[extensions]\n\tpartialClone =\n", false},
		{"partialclone with promisor false", "[extensions]\n\tpartialClone = origin\n[remote \"origin\"]\n\tpromisor = false\n", true},
		{"any promisor true among several (git: the last)", "[remote \"origin\"]\n\tpromisor = true\n\tpromisor = false\n", true},
		{"false then another true", "[remote \"a\"]\n\tpromisor = false\n[remote \"b\"]\n\tpromisor = true\n", true},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := gitfixture.New(t)
			oid := r.Head()
			addConfig(t, r, c.cfg)
			repo, err := Open(ctx, osEnv, r.Dir)
			if err != nil {
				t.Fatal(err)
			}
			// A commit that is not there, and a blob that is not there.
			_, err = repo.File(ctx, oid, "missing.txt", 100)
			if err == nil {
				t.Fatal("File of a missing path: no error")
			}
			if got := errors.Is(err, ErrNotFetched); got != c.want {
				t.Errorf("File: errors.Is(ErrNotFetched) = %v, want %v (%v)", got, c.want, err)
			}
			_, err = repo.Diff(ctx, oid, strings.Repeat("a", 40))
			if err == nil {
				t.Fatal("Diff to a missing commit: no error")
			}
			if got := errors.Is(err, ErrNotFetched); got != c.want {
				t.Errorf("Diff: errors.Is(ErrNotFetched) = %v, want %v (%v)", got, c.want, err)
			}
			if c.want && !strings.Contains(err.Error(), "取ってきて") {
				t.Errorf("the message does not say to fetch with git: %v", err)
			}
			if !c.want && strings.Contains(err.Error(), "取ってきて") {
				t.Errorf("the message says to fetch in a repository that is not partial: %v", err)
			}
		})
	}
}

// A repository whose config cannot be read does not make the failure a NotFetched one,
// and the original git message is kept either way.
func TestAttackNotFetchedKeepsGitsMessage(t *testing.T) {
	r := gitfixture.New(t)
	oid := r.Head()
	addConfig(t, r, "[remote \"origin\"]\n\tpromisor = true\n")
	repo, err := Open(ctx, osEnv, r.Dir)
	if err != nil {
		t.Fatal(err)
	}
	_, err = repo.File(ctx, oid, "missing.txt", 100)
	var ge *Error
	if !errors.As(err, &ge) {
		t.Fatalf("err = %v, want a *Error", err)
	}
	if !ge.NotFetched || ge.Msg == "" || !strings.Contains(err.Error(), ge.Msg) {
		t.Errorf("Error = %+v; the git message must stay in %q", ge, err)
	}
}

// The error of a read in a partial clone reaches the callers as it is: errors.Is works
// through the wrapping a caller may add (fmt.Errorf with %w).
func TestAttackNotFetchedThroughWrapping(t *testing.T) {
	l := newLazyClone(t)
	repo, err := Open(ctx, osEnv, l.dst)
	if err != nil {
		t.Fatal(err)
	}
	_, err = repo.Diff(ctx, l.c1, l.c2)
	if !errors.Is(err, ErrNotFetched) {
		t.Fatalf("Diff = %v", err)
	}
	var ge *Error
	if !errors.As(err, &ge) || ge.Exit == 0 {
		t.Errorf("Diff's error is not a *Error with git's exit code: %+v", ge)
	}
	if !strings.HasPrefix(err.Error(), ErrNotFetched.Error()) {
		t.Errorf("the message does not begin with the explanation: %v", err)
	}
}

// A fast-forward in a partial clone, whose settings would run a command on a fetch: no
// command runs. (The local steps run in the user's repository and work tree.)
func TestAttackFastForwardInPartialCloneDoesNotFetch(t *testing.T) {
	f := newFF(t)
	// The user's repository is a partial clone of work: the commits and trees, not the blobs.
	gitIn(t, f.work, "config", "uploadpack.allowFilter", "true")
	pc := filepath.Join(f.root, "pc")
	gitIn(t, f.root, "clone", "-q", "--no-checkout", "--filter=blob:none", "file://"+f.work, pc)
	gitIn(t, pc, "branch", "feat/x", f.local)
	mark := filepath.Join(f.root, "fetched")
	gitIn(t, pc, "config", "remote.origin.uploadpack", "touch '"+mark+"'; git-upload-pack")
	t.Setenv("GIT_ALLOW_PROTOCOL", "file:ssh:https")
	t.Setenv("GIT_NO_LAZY_FETCH", "0")
	repo, err := Open(ctx, osEnv, pc)
	if err != nil {
		t.Fatal(err)
	}
	f.repo = repo
	f.work = pc
	req := f.req(t)
	err = repo.FastForward(ctx, req)
	if _, e := os.Lstat(mark); e == nil {
		t.Fatalf("FastForward ran the promisor remote's command (err %v)", err)
	}
	var stop *outbox.FFStop
	if err != nil && !errors.As(err, &stop) {
		t.Logf("FastForward in a partial clone: %v", err)
	}
	// The repository has no refs/yugao/incoming left.
	if out := gitIn(t, pc, "for-each-ref", IncomingRefs); out != "" {
		t.Errorf("incoming refs left: %s", out)
	}
}
