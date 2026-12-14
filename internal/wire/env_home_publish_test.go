package wire

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/github"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
	"github.com/amasok/yugao/internal/testsupport/testenv"
)

// testVarsWithout are the test's variables (a copy), without the names in drop.
func testVarsWithout(t *testing.T, drop ...string) map[string]string {
	t.Helper()
	v := varsOf(t)
	v.mu.Lock()
	m := make(map[string]string, len(v.m))
	for k, val := range v.m {
		m[k] = val
	}
	v.mu.Unlock()
	for _, k := range drop {
		delete(m, k)
	}
	return m
}

func hookRun(t *testing.T, runs []readmodel.PushRun) string {
	t.Helper()
	for _, r := range runs {
		if r.Kind == outbox.RunHook {
			return string(r.Name)
		}
	}
	t.Fatalf("no hook among the push runs: %+v", runs)
	return ""
}

// The confirmation screens write the home as ~ with the home of the Env given: the
// approval reader (RepoApproval, through OpenApproval) and Publish (WithHome, through
// Open). An Env without HOME has none, whatever the process's HOME is (design.md 2.1).
func TestApprovalAndPublishHomeFromTheEnv(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	// The process's HOME (testguard's private folder) holds the hooks, in a folder of this
	// test's own (its real path, as git gives the hooks folder): a reading that fell back to
	// it would write them under ~. The process's HOME is read, not set: the test runs in
	// parallel.
	home, err := filepath.EvalSymlinks(os.Getenv("HOME"))
	if err != nil {
		t.Fatal(err)
	}
	hooks, err := os.MkdirTemp(home, "hooks")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(hooks) })
	testenv.WriteScript(t, filepath.Join(hooks, "pre-push"), "#!/bin/sh\nexit 0\n")
	f.repo.Git("config", "core.hooksPath", hooks)

	// The test's own folders (its approval key and the rest), with the process's HOME or
	// none.
	noHome := env.Map(testVarsWithout(t, "HOME"))
	withHome := testVarsWithout(t)
	withHome["HOME"] = home
	client := WithGitHubClient(func(context.Context) (*github.Client, error) {
		return github.New("gho_test", github.WithEndpoint(f.fake.URL+"/graphql"), github.WithHTTPClient(f.fake.Client()))
	})

	approvalHook := func(e env.Env) string {
		s, err := OpenApproval(ctx, f.repo.Dir, WithEnv(e))
		if err != nil {
			t.Fatal(err)
		}
		a, err := s.Show(ctx, "feat/x")
		if err != nil {
			t.Fatal(err)
		}
		sc := screenOf(t, a, readmodel.ScreenPublish)
		if sc.Push == nil {
			t.Fatalf("no push on the screen: %+v", sc)
		}
		var runs []readmodel.PushRun
		for _, r := range sc.Push.PushRuns {
			runs = append(runs, readmodel.PushRun{Kind: r.Kind, Name: termsafe.Text(r.Path)})
		}
		return hookRun(t, runs)
	}
	publishHook := func(e env.Env) string {
		s, err := Open(ctx, f.repo.Dir, WithEnv(e), client)
		if err != nil {
			t.Fatal(err)
		}
		defer s.Close()
		p, err := s.Publish.Prepare(ctx, user, f.change, false)
		if err != nil {
			t.Fatal(err)
		}
		return hookRun(t, p.PushRuns)
	}

	for name, hook := range map[string]func(env.Env) string{"OpenApproval": approvalHook, "Open's Publish": publishHook} {
		if got := hook(noHome); strings.HasPrefix(got, "~") || !strings.Contains(got, hooks) {
			t.Errorf("%s without HOME in the Env: hook %q, want the full path", name, got)
		}
		if got := hook(env.Map(withHome)); !strings.HasPrefix(got, "~"+string(filepath.Separator)+filepath.Base(hooks)) {
			t.Errorf("%s with the Env's HOME: hook %q, want it under ~", name, got)
		}
	}
}
