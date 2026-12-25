package cli

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/spf13/cobra"
)

// With no terminal check at all (nil), every writing command stops with exit code 2 before
// the opener is even called.
func TestAttackReposNilTerminalCheck(t *testing.T) {
	for _, args := range [][]string{{"add", "a/b"}, {"remove", "a/b"}, {"set-worktrees", "x"}, {"get", "a/b"}} {
		opened := false
		root := &cobra.Command{Use: "yugao", SilenceUsage: true, SilenceErrors: true}
		root.AddCommand(ReposCommand(func(context.Context) (Repos, error) { opened = true; return &fakeRepos{}, nil }, nil, StoreMigrateGate{}))
		root.SetIn(strings.NewReader("y\n"))
		root.SetArgs(append([]string{"repos"}, args...))
		err := root.Execute()
		if ExitCode(err) != ExitUsage || opened {
			t.Errorf("%v: exit %d, opened %v", args, ExitCode(err), opened)
		}
	}
}

// Only y / yes (any case, with spaces) confirm; anything else, an end of input, a y without
// a newline after other text, or a second line, do not. For every writing command.
func TestAttackReposConfirmAnswers(t *testing.T) {
	for _, in := range []string{"", "\n", "n\n", "no\n", "yy\n", "y y\n", "ye\n", "yes!\n", "1\n", "true\n", "\x00y\n", "sure\ny\n", "-y\n", "‮y\n"} {
		for _, args := range [][]string{{"add", "acme/api"}, {"remove", "acme/api"}, {"set-worktrees", "x"}, {"get", "acme/web"}} {
			f := &fakeRepos{plan: []app.RepoAdd{{GitHub: "acme/api", Local: readmodel.LocalMissing}}, get: app.RepoGet{GitHub: "acme/web", Command: "ghq get"}}
			_, err := runRepos(t, f, true, in, args...)
			if err != nil {
				t.Errorf("%q %v: %v", in, args, err)
			}
			for _, c := range f.calls {
				if c == "add" || c == "remove" || c == "setworktrees" || c == "get" {
					t.Errorf("%q %v ran %s", in, args, c)
				}
			}
		}
	}
	for _, in := range []string{"y\n", "Y\n", "yes\n", " YES \n", "y"} {
		f := &fakeRepos{plan: []app.RepoAdd{{GitHub: "acme/api", Local: readmodel.LocalMissing}}}
		if _, err := runRepos(t, f, true, in, "add", "acme/api"); err != nil || !f.added {
			t.Errorf("%q: added %v, %v", in, f.added, err)
		}
	}
}

// A GiB or more: the first y alone does not fetch; a missing second answer does not either;
// exactly the threshold (BigConfirmation false) asks once.
func TestAttackReposGetBigNeedsBothAnswers(t *testing.T) {
	big := app.RepoGet{GitHub: "acme/big", SizeKnown: true, DiskKiB: app.GiBKiB + 1, BigConfirmation: true, Command: "ghq get"}
	for _, in := range []string{"y\n", "y", "y\n\n", "y\nyes please\n", "n\ny\n"} {
		f := &fakeRepos{get: big}
		if _, err := runRepos(t, f, true, in, "get", "acme/big"); err != nil || f.fetched {
			t.Errorf("%q: fetched %v, %v", in, f.fetched, err)
		}
	}
	f := &fakeRepos{get: app.RepoGet{GitHub: "acme/edge", SizeKnown: true, DiskKiB: app.GiBKiB, Command: "ghq get"}}
	if _, err := runRepos(t, f, true, "y\n", "get", "acme/edge"); err != nil || !f.fetched {
		t.Errorf("at the threshold: fetched %v, %v", f.fetched, err)
	}
}

// failingGet is a Repos whose get fails; the CLI says failure (exit 1), not done.
type failingGet struct{ fakeRepos }

func (f *failingGet) Get(context.Context, app.RepoGet, io.Reader, io.Writer, io.Writer, bool) error {
	return errors.New("ghq get failed")
}

func TestAttackReposGetFailureIsExit1AndNotDone(t *testing.T) {
	f := &failingGet{fakeRepos{get: app.RepoGet{GitHub: "acme/web", Command: "ghq get"}}}
	root := &cobra.Command{Use: "yugao", SilenceUsage: true, SilenceErrors: true}
	root.AddCommand(ReposCommand(func(context.Context) (Repos, error) { return f, nil }, func() bool { return true }, StoreMigrateGate{}))
	var out strings.Builder
	root.SetOut(&out)
	root.SetIn(strings.NewReader("y\n"))
	root.SetArgs([]string{"repos", "get", "acme/web"})
	err := root.Execute()
	if err == nil || ExitCode(err) == ExitUsage || ExitCode(err) == 0 {
		t.Fatalf("err = %v, exit %d", err, ExitCode(err))
	}
	if strings.Contains(out.String(), "取ってきて登録しました") || strings.Contains(out.String(), "was fetched and registered") {
		t.Errorf("said done:\n%s", out.String())
	}
}

// A refused plan (usage error) on get stops before any confirmation is asked.
func TestAttackReposGetPlanRefusedAsksNothing(t *testing.T) {
	f := &planFails{}
	root := &cobra.Command{Use: "yugao", SilenceUsage: true, SilenceErrors: true}
	root.AddCommand(ReposCommand(func(context.Context) (Repos, error) { return f, nil }, func() bool { return true }, StoreMigrateGate{}))
	var out strings.Builder
	root.SetOut(&out)
	root.SetIn(strings.NewReader("y\ny\n"))
	root.SetArgs([]string{"repos", "get", "bad/y"})
	err := root.Execute()
	if ExitCode(err) != ExitUsage || f.fetched || strings.Contains(out.String(), "(y/n)") {
		t.Errorf("exit %d fetched %v\n%s", ExitCode(err), f.fetched, out.String())
	}
}

type planFails struct{ fakeRepos }

func (f *planFails) PlanGet(context.Context, string) (app.RepoGet, error) {
	return app.RepoGet{}, &app.UsageError{Err: errors.New("bad")}
}

// search of a refused query is exit code 2; a GitHub failure is not.
type searchFails struct {
	fakeRepos
	err error
}

func (f *searchFails) SearchOwner(context.Context, string, bool) (readmodel.OwnerRepos, error) {
	return readmodel.OwnerRepos{}, f.err
}

func TestAttackReposSearchExitCodes(t *testing.T) {
	for _, tc := range []struct {
		err  error
		want int
	}{{&app.UsageError{Err: errors.New("x")}, ExitUsage}, {errors.New("boom"), 1}} {
		root := &cobra.Command{Use: "yugao", SilenceUsage: true, SilenceErrors: true}
		f := &searchFails{err: tc.err}
		root.AddCommand(ReposCommand(func(context.Context) (Repos, error) { return f, nil }, func() bool { return false }, StoreMigrateGate{}))
		root.SetArgs([]string{"repos", "search", "acme"})
		if got := ExitCode(root.Execute()); got != tc.want {
			t.Errorf("%v: exit %d, want %d", tc.err, got, tc.want)
		}
	}
}

// What GitHub gave (names with control characters) never reaches the terminal raw in the
// listing.
func TestAttackReposListSearchPrintNoEscapes(t *testing.T) {
	f := &escRepos{}
	root := &cobra.Command{Use: "yugao", SilenceUsage: true, SilenceErrors: true}
	root.AddCommand(ReposCommand(func(context.Context) (Repos, error) { return f, nil }, func() bool { return false }, StoreMigrateGate{}))
	for _, sub := range []string{"list", "search"} {
		var out strings.Builder
		root.SetOut(&out)
		root.SetArgs([]string{"repos", sub, "acme"}[:map[string]int{"list": 2, "search": 3}[sub]])
		if err := root.Execute(); err != nil {
			t.Fatal(err)
		}
		if strings.ContainsAny(out.String(), "\x1b\x07\r‮") {
			t.Errorf("%s printed control characters: %q", sub, out.String())
		}
	}
}

type escRepos struct{ fakeRepos }

func (f *escRepos) List(context.Context) (readmodel.RegisteredRepos, error) {
	return readmodel.RegisteredRepos{SchemaVersion: 1, Refused: ""}, nil
}
func (f *escRepos) SearchOwner(context.Context, string, bool) (readmodel.OwnerRepos, error) {
	return readmodel.OwnerRepos{Owner: "ac\x1b[31mme", Total: 1, Read: 1,
		Repos: []readmodel.OwnerRepo{{GitHub: "ac\x1b[2Jme/we‮b\r", Local: "ok", Visibility: "PUBLIC"}}}, nil
}
