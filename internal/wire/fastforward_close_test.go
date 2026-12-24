//go:build unix

package wire

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/github"
	"github.com/amasok/yugao/internal/testsupport/await"
	"github.com/amasok/yugao/internal/testsupport/testenv"
)

// The TUI closed (ctrl+c) while a fast-forward writes the files waits for it: the branch,
// the index and the files are together, and no lock is left. One that begins after it
// changes nothing.
func TestCloseWaitsForTheFastForward(t *testing.T) {
	t.Parallel()
	w := newFFWire(t)
	dir := t.TempDir()
	begun := filepath.Join(dir, "begun")
	global := filepath.Join(dir, "gitconfig")
	if err := os.WriteFile(global, []byte("[filter \"slow\"]\n\tsmudge = \"touch '"+begun+"'; sleep 2; cat\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	info := filepath.Join(w.repo.Dir, ".git", "info")
	if err := os.MkdirAll(info, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(info, "attributes"), []byte("b.go filter=slow\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	vars := testenv.Vars(t)
	vars["GIT_CONFIG_GLOBAL"] = global
	open := func() *Services {
		s, err := Open(ctx, w.repo.Dir, WithEnv(env.Map(vars)), WithPRLinks(fakeLinks{link: app.PRLink{Owner: "octo", Name: "hello", Number: 1}}),
			WithGitHubClient(func(context.Context) (*github.Client, error) {
				return github.New("gho_test", github.WithEndpoint(w.fake.URL+"/graphql"), github.WithHTTPClient(w.fake.Client()))
			}))
		if err != nil {
			t.Fatal(err)
		}
		return s
	}

	s := open()
	pv, err := s.FastForward.PrepareFastForward(ctx, user, w.change)
	if err != nil || pv.Guide != nil {
		t.Fatalf("%+v %v", pv.Guide, err)
	}
	s.Close()
	if res, err := s.FastForward.RunFastForward(ctx, user, pv); err == nil || res.Done || w.repo.OID("feat/x") != w.local {
		t.Fatalf("after the close: %+v %v", res, err)
	}

	s = open()
	if pv, err = s.FastForward.PrepareFastForward(ctx, user, w.change); err != nil {
		t.Fatal(err)
	}
	ended := make(chan struct{})
	go func() {
		defer close(ended)
		_, _ = s.FastForward.RunFastForward(ctx, user, pv)
	}()
	await.Until(t, "the file being written", func() bool {
		if _, err := os.Stat(begun); err == nil {
			return true
		}
		select {
		case <-ended:
			t.Fatal("the fast-forward ended without writing the file")
		default:
		}
		return false
	})
	s.Close()
	if got := w.repo.OID("feat/x"); got != w.remote {
		t.Errorf("feat/x = %s, want %s", got, w.remote)
	}
	if st := gitRun(t, w.repo.Dir, "diff", "--cached", "--name-only", "HEAD"); st != "" {
		t.Errorf("the index differs: %s", st)
	}
	for _, l := range []string{"HEAD.lock", "index.lock", "refs/heads/feat/x.lock"} {
		if _, err := os.Lstat(filepath.Join(w.repo.Dir, ".git", filepath.FromSlash(l))); err == nil {
			t.Errorf("%s is left", l)
		}
	}
	<-ended
}
