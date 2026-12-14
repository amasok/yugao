package wire

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/github"
)

// The fast-forward end to end (design.md 5.7, 10 章 早送り): a published change whose
// GitHub branch got a commit (a suggestion applied), taken in through F and y.

type fakeLinks struct {
	link app.PRLink
	err  error
}

func (l fakeLinks) LinkedPR(context.Context, review.ChangeID) (app.PRLink, error) {
	return l.link, l.err
}

type ffWire struct {
	*pubFixture
	s      *Services
	other  string // a clone of GitHub's repository, where the suggestion is made
	local  string
	remote string
}

func newFFWire(t *testing.T) *ffWire {
	t.Helper()
	f := published(t)
	w := &ffWire{pubFixture: f, local: f.repo.OID("feat/x")}
	w.other = filepath.Join(t.TempDir(), "other")
	gitRun(t, "", "clone", "-q", "-b", "feat/x", f.bare, w.other)
	if err := os.WriteFile(filepath.Join(w.other, "b.go"), []byte("suggested\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitRun(t, w.other, "add", "b.go")
	gitRun(t, w.other, "commit", "-q", "-m", "Apply suggestions from code review")
	gitRun(t, w.other, "push", "-q", "origin", "feat/x")
	w.remote = gitRun(t, w.other, "rev-parse", "HEAD")
	w.s = w.openWith(t, fakeLinks{link: app.PRLink{Owner: "octo", Name: "hello", Number: 1}})
	w.answerHead(t, "OPEN", w.remote, []string{w.local, w.remote})
	return w
}

func gitRun(t *testing.T, dir string, args ...string) string {
	t.Helper()
	if dir != "" {
		args = append([]string{"-C", dir}, args...)
	}
	out, err := exec.Command("git", args...).CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v %s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func (w *ffWire) openWith(t *testing.T, links app.PRLinks) *Services {
	t.Helper()
	s, err := Open(ctx, w.repo.Dir, WithEnv(tenv(t)), WithPRLinks(links), WithGitHubClient(func(context.Context) (*github.Client, error) {
		return github.New("gho_test", github.WithEndpoint(w.fake.URL+"/graphql"), github.WithHTTPClient(w.fake.Client()))
	}))

	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

// answerHead makes the fake GitHub answer the fast-forward's read of PR #1.
func (w *ffWire) answerHead(t *testing.T, state, head string, commits []string) {
	t.Helper()
	var nodes []map[string]any
	for _, c := range commits {
		nodes = append(nodes, map[string]any{"commit": map[string]any{"oid": c, "messageHeadline": "commit " + c[:7],
			"author": map[string]any{"user": map[string]any{"login": "octocat"}}}})
	}
	data := map[string]any{
		"rateLimit": map[string]any{"remaining": 4999, "resetAt": "2030-01-01T00:00:00Z", "cost": 1},
		"repository": map[string]any{"pullRequest": map[string]any{
			"state": state, "headRefName": "feat/x", "headRefOid": head,
			"headRepository": map[string]any{"nameWithOwner": "octo/hello"},
			"commits":        map[string]any{"totalCount": len(commits), "nodes": nodes},
		}},
	}
	b, err := json.Marshal(data)
	if err != nil {
		t.Fatal(err)
	}
	w.fake.Answer("FastForwardHead", string(b))
}

func TestFastForwardTakesInTheSuggestion(t *testing.T) {
	t.Parallel()
	w := newFFWire(t)
	mutations := len(w.pulls.Creates())
	pv, err := w.s.FastForward.PrepareFastForward(ctx, user, w.change)
	if err != nil {
		t.Fatal(err)
	}
	if pv.Guide != nil {
		t.Fatalf("guide: %+v", pv.Guide)
	}
	if len(pv.Commits) != 1 || pv.Commits[0].OID != w.remote || pv.Commits[0].Author != "octocat" {
		t.Errorf("commits = %+v", pv.Commits)
	}
	if pv.URL != "https://github.com/octo/hello.git" || !pv.CheckedOut || pv.Worktree == "" {
		t.Errorf("url %q, checked out %v, worktree %q", pv.URL, pv.CheckedOut, pv.Worktree)
	}
	res, err := w.s.FastForward.RunFastForward(ctx, user, pv)
	if err != nil {
		t.Fatal(err)
	}
	if !res.Done {
		t.Fatalf("result = %+v", res)
	}
	if got := w.repo.OID("feat/x"); got != w.remote {
		t.Errorf("feat/x = %s, want %s", got, w.remote)
	}
	if _, err := os.Stat(filepath.Join(w.repo.Dir, "b.go")); err != nil {
		t.Errorf("the work tree did not move: %v", err)
	}
	if len(w.pulls.Creates()) != mutations {
		t.Error("a mutation reached GitHub")
	}
	for _, q := range w.fake.Queries() {
		if strings.HasPrefix(strings.TrimSpace(q.Query), "mutation") && q.Operation != "CreatePullRequest" {
			t.Errorf("a mutation reached GitHub: %s", q.Operation)
		}
	}
}

// The refusals but the open change's read GitHub's answer and change nothing: they share
// one fixture, each with GitHub's answer put back first.
func TestFastForwardRefusals(t *testing.T) {
	t.Parallel()
	w := newFFWire(t)
	t.Run("agents", func(t *testing.T) {
		w.answerHead(t, "OPEN", w.remote, []string{w.local, w.remote})
		for _, a := range []actor.Actor{actor.AgentCLI, actor.AgentMCP("claude-code")} {
			if _, err := w.s.FastForward.PrepareFastForward(ctx, a, w.change); !errors.Is(err, actor.ErrUserOnly) {
				t.Errorf("%s: %v", a, err)
			}
		}
	})
	t.Run("no signed link", func(t *testing.T) {
		w.answerHead(t, "OPEN", w.remote, []string{w.local, w.remote})
		s := w.openWith(t, fakeLinks{err: app.ErrNoPRLink})
		if _, err := s.FastForward.PrepareFastForward(ctx, user, w.change); !errors.Is(err, app.ErrNoPRLink) {
			t.Errorf("err = %v", err)
		}
	})
	t.Run("closed", func(t *testing.T) {
		w.answerHead(t, "CLOSED", w.remote, []string{w.local, w.remote})
		if _, err := w.s.FastForward.PrepareFastForward(ctx, user, w.change); !errors.Is(err, app.ErrPRClosed) {
			t.Errorf("err = %v", err)
		}
	})
	t.Run("nothing only on GitHub", func(t *testing.T) {
		w.answerHead(t, "OPEN", w.local, []string{w.local})
		if _, err := w.s.FastForward.PrepareFastForward(ctx, user, w.change); !errors.Is(err, app.ErrNothingToFastForward) {
			t.Errorf("err = %v", err)
		}
	})
	t.Run("open change", func(t *testing.T) {
		w := newFFWire(t)
		c, err := w.s.Review.StartReview(ctx, agent, app.StartInput{Head: "main", Title: "t"})
		if err != nil {
			t.Skip(err)
		}
		if _, err := w.s.FastForward.PrepareFastForward(ctx, user, string(c.ID)); !errors.Is(err, app.ErrNotPublished) {
			t.Errorf("err = %v", err)
		}
	})
}

func TestFastForwardGuides(t *testing.T) {
	t.Parallel()
	t.Run("diverged", func(t *testing.T) {
		w := newFFWire(t)
		w.repo.Write("a.go", "local fix\n")
		w.repo.Commit("local fix")
		pv, err := w.s.FastForward.PrepareFastForward(ctx, user, w.change)
		if err != nil {
			t.Fatal(err)
		}
		if pv.Guide == nil || pv.Guide.Reason != string(outbox.FFDiverged) || !strings.Contains(pv.Guide.Text.String(), "git pull --rebase") ||
			!strings.Contains(pv.Guide.Text.String(), w.repo.Dir) {
			t.Errorf("guide = %+v", pv.Guide)
		}
		if _, err := w.s.FastForward.RunFastForward(ctx, user, pv); err == nil {
			t.Error("a guide's screen ran")
		}
	})
	t.Run("dirty", func(t *testing.T) {
		w := newFFWire(t)
		w.repo.Write("a.go", "not committed\n")
		pv, err := w.s.FastForward.PrepareFastForward(ctx, user, w.change)
		if err != nil {
			t.Fatal(err)
		}
		if pv.Guide == nil || pv.Guide.Reason != string(outbox.FFDirty) {
			t.Errorf("guide = %+v", pv.Guide)
		}
	})
	t.Run("settings changed after the screen", func(t *testing.T) {
		w := newFFWire(t)
		pv, err := w.s.FastForward.PrepareFastForward(ctx, user, w.change)
		if err != nil {
			t.Fatal(err)
		}
		w.repo.Git("config", "core.sshCommand", "ssh -i other")
		res, err := w.s.FastForward.RunFastForward(ctx, user, pv)
		if err != nil {
			t.Fatal(err)
		}
		if res.Done || res.Guide == nil || res.Guide.Reason != string(outbox.FFRunsChanged) {
			t.Errorf("result = %+v", res)
		}
		if got := w.repo.OID("feat/x"); got != w.local {
			t.Error("the branch moved")
		}
	})
	t.Run("in-repo sshCommand is shown", func(t *testing.T) {
		w := newFFWire(t)
		w.repo.Git("config", "core.sshCommand", "ssh -i ~/.ssh/work")
		pv, err := w.s.FastForward.PrepareFastForward(ctx, user, w.change)
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, r := range pv.Runs {
			if r.Name == "core.sshcommand" {
				found = r.InRepo && r.Command && r.Use == string(outbox.FFPinned)
			}
		}
		if !found {
			t.Errorf("runs = %+v", pv.Runs)
		}
	})
}
