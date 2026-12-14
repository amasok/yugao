package tui

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/wire"
)

// The fast-forward from the overview (design.md 5.7, 10 章 TUI): F shows what comes in,
// y takes it in.

type ffLinks struct{}

func (ffLinks) LinkedPR(context.Context, review.ChangeID) (app.PRLink, error) {
	return app.PRLink{Owner: "octo", Name: "hello", Number: 1}, nil
}

func gitOut(t *testing.T, args ...string) string {
	t.Helper()
	out, err := exec.Command("git", args...).CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v %s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// suggest makes a commit on GitHub's feat/x (a suggestion applied) and the fake GitHub's
// answer for it; it returns the commit.
func (f *pubFixture) suggest(t *testing.T, local string, extraLocal bool) string {
	t.Helper()
	other := filepath.Join(t.TempDir(), "other")
	gitOut(t, "clone", "-q", "-b", "feat/x", f.bare, other)
	if err := os.WriteFile(filepath.Join(other, "b.go"), []byte("suggested\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitOut(t, "-C", other, "add", "b.go")
	gitOut(t, "-C", other, "commit", "-q", "-m", "Apply suggestions from code review")
	gitOut(t, "-C", other, "push", "-q", "origin", "feat/x")
	remote := gitOut(t, "-C", other, "rev-parse", "HEAD")
	data, _ := json.Marshal(map[string]any{
		"rateLimit": map[string]any{"remaining": 4999, "resetAt": "2030-01-01T00:00:00Z", "cost": 1},
		"repository": map[string]any{"pullRequest": map[string]any{
			"state": "OPEN", "headRefName": "feat/x", "headRefOid": remote,
			"headRepository": map[string]any{"nameWithOwner": "octo/hello"},
			"commits": map[string]any{"totalCount": 2, "nodes": []any{
				map[string]any{"commit": map[string]any{"oid": local, "messageHeadline": "change a.go", "author": nil}},
				map[string]any{"commit": map[string]any{"oid": remote, "messageHeadline": "Apply suggestions from code review",
					"author": map[string]any{"user": map[string]any{"login": "octocat"}}}},
			}},
		}},
	})
	f.fake.Answer("FastForwardHead", string(data))
	return remote
}

func (f *pubFixture) ffOptions(t *testing.T) Options {
	t.Helper()
	s, err := wire.Open(context.Background(), f.repo.Dir, wire.WithGitHubClient(f.client), wire.WithPRLinks(ffLinks{}), wire.WithEnv(f.env))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	o := f.options()
	o.FastForward = s.FastForward
	return o
}

// waitPublished waits until the overview has read the change back as published. "PR #1 を
// 作りました" is shown before the reload that follows the send comes back; F before that
// finds the change still open and only says so (#43 item 15: this failed under load).
// "F 早送り" is in the overview's keys only once the change is published.
func waitPublished(r *run) {
	r.t.Helper()
	r.waitFor("F 早送り")
}

func TestFastForwardFlow(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	r := start(t, f.ffOptions(t))
	r.waitFor("feat/x → main")
	r.key("enter")
	r.waitFor("P PR を出す")
	r.key("P")
	r.waitFor("PR を出す ─ octo/hello")
	r.key("y")
	r.waitFor("PR #1 を作りました")
	waitPublished(r)
	local := f.repo.OID("feat/x")
	remote := f.suggest(t, local, false)
	r.key("F")
	r.waitFor("GitHub のコミットを取り込む (早送り) ─ feat/x (octo/hello PR #1)")
	r.waitFor("取り込むコミット (1)")
	r.waitFor("Apply suggestions from code review")
	r.waitFor("○ github:octocat")
	r.waitFor("https://github.com/octo/hello.git (PR の結び付きから)")
	r.waitFor("フックは動かしません")
	r.key("y")
	r.waitFor("GitHub のコミットを 1 つ取り込みました")
	if got := f.repo.OID("feat/x"); got != remote {
		t.Errorf("feat/x = %s, want %s", got, remote)
	}
}

// A work tree with changes not committed: F shows why and what to do, and y does nothing.
func TestFastForwardGuideOnScreen(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	r := start(t, f.ffOptions(t))
	r.waitFor("feat/x → main")
	r.key("enter")
	r.waitFor("P PR を出す")
	r.key("P")
	r.waitFor("PR を出す ─ octo/hello")
	r.key("y")
	r.waitFor("PR #1 を作りました")
	waitPublished(r)
	local := f.repo.OID("feat/x")
	f.suggest(t, local, false)
	f.repo.Write("a.go", "dirty\n")
	r.key("F")
	r.waitFor("早送りできません")
	// The temporary path before it is long, and its length changes from run to run: the
	// line wraps at a place that changes too.
	r.waitUntil("the work tree's changes", 20*time.Second, func(s string) bool {
		return strings.Contains(strings.Join(strings.Fields(s), ""), "commitしていない変更があります")
	})
	r.key("y")
	if got := f.repo.OID("feat/x"); got != local {
		t.Errorf("feat/x moved to %s", got)
	}
	r.key("esc")
	r.waitFor("F 早送り")
}
