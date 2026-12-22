package wire

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/cli"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// Attacks on the review of another person's pull request (review-others stage 2,
// design-theirs.md 5 章) that go through the real git, the key's file and the fake GitHub:
// git's settings of the repository, a force push and a lie in refs/yugao/pr, an unrelated
// history, what ghsync refuses of GitHub's answer, the CLI, and no mutation on any path.
// The use case's rules (bad numbers, a rewritten store, the limits, an agent's
// confirmation, the refs and the send lock) are tested in internal/app on the ports' fakes
// (#137).

// The MCP server starts a theirs change only with the key the TUI made: without it it
// refuses, and never writes a v1 (own PR) signature.
func TestAttackMCPNeedsTheKeyAndNeverSignsV1(t *testing.T) {
	t.Parallel()
	w := newTheirs(t)
	w.register(t, "octo/hello")
	m := w.openMCP(t)
	_, _, err := m.Sync.StartTheirs(ctx, actor.AgentMCP("claude"), "", 2, nil)
	// Whether the key exists depends on the fixture (the TUI's open may have made it); when it
	// does not, the refusal must be ErrNoTheirsKey and nothing is written.
	if err != nil {
		if !errors.Is(err, app.ErrNoTheirsKey) {
			t.Fatalf("err = %v", err)
		}
		if _, err := w.s.Query.Detail(ctx, agent, "pr:2"); err == nil {
			t.Error("a change was made without a key")
		}
		return
	}
	// With a key: the MCP server cannot sign a link of its own PR (role mine) either.
	c, err := w.s.Query.Detail(ctx, agent, "pr:2")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.rawDB(t).Exec(`UPDATE changes SET role = 'mine' WHERE id = ?`, c.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Sync.SyncPR(ctx, actor.AgentMCP("claude"), c.ID, app.SyncOptions{Force: true}); err == nil {
		t.Error("the MCP server synced a change whose role was rewritten")
	}
}

// A repository setting that needs the user's confirmation stops every unconfirmed path: the
// MCP refuses, the follow only warns, and the marker is never made.
func TestAttackUnconfirmedSettingStopsAgentAndFollow(t *testing.T) {
	t.Parallel()
	w := newTheirs(t)
	c := w.start(t)
	marker := w.repo.Dir + "/../ran-marker"
	w.repo.Git("config", "core.sshCommand", "touch "+marker+" #")
	next := w.commit(t, "b.go", "parser\nmore\n", "More")
	w.answer(t, next)
	res, err := w.s.Sync.SyncPR(ctx, user, string(c.ID), app.SyncOptions{Force: true})
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, x := range res.Warnings {
		if strings.Contains(x, "F で取ってきます") {
			found = true
		}
	}
	if !found {
		t.Errorf("warnings = %v", res.Warnings)
	}
	if w.ref(t, "refs/yugao/pr/2/head") == next {
		t.Error("fetched with an unconfirmed repository setting")
	}
	if cur, _ := w.s.Query.Summary(ctx, user, string(c.ID)); cur.HeadOID != w.head {
		t.Errorf("head moved to %s", cur.HeadOID)
	}
	if err := w.s.Review.Close(ctx, user, string(c.ID)); err != nil {
		t.Fatal(err)
	}
	w.register(t, "octo/hello")
	m := w.openMCP(t)
	if _, _, err := m.Sync.StartTheirs(ctx, actor.AgentMCP("claude"), "", 2, nil); err == nil {
		t.Error("the MCP server started with an in-repository setting")
	}
	if out := w.ref(t, "refs/yugao/pr/2/head"); out == next {
		t.Error("fetched for the agent")
	}
	if _, err := os.Lstat(marker); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the repository's core.sshCommand ran: %v", err)
	}
}

// #138: with a repository setting the user confirmed, F fetches the new push and the
// change's head moves to it (the follow does not fetch again without the confirmation); a
// later L with no confirmation still only warns.
func TestAttackConfirmedFetchMovesTheHeadWithRealGit(t *testing.T) {
	t.Parallel()
	w := newTheirs(t)
	c := w.start(t)
	w.repo.Git("config", "core.sshCommand", "ssh -i other")
	next := w.commit(t, "b.go", "parser\nmore\n", "More")
	w.answer(t, next)
	_, runs, err := w.s.Sync.TheirsSettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	res, err := w.s.Sync.FetchTheirs(ctx, user, string(c.ID), &app.TheirsConfirm{Runs: runs})
	if err != nil {
		t.Fatal(err)
	}
	if got := w.ref(t, "refs/yugao/pr/2/head"); got != next {
		t.Fatalf("ref = %s, want %s", got, next)
	}
	if cur, _ := w.s.Query.Summary(ctx, user, string(c.ID)); cur.HeadOID != next {
		t.Errorf("the change's head = %s after F with the confirmed setting, want %s (warnings %v)", cur.HeadOID, next, res.Warnings)
	}

	// Another push: L (no confirmation) does not fetch it, and the head stays.
	third := w.commit(t, "b.go", "parser\nmore\nagain\n", "Again")
	w.answer(t, third)
	if _, err := w.s.Sync.SyncPR(ctx, user, string(c.ID), app.SyncOptions{Force: true}); err != nil {
		t.Fatal(err)
	}
	if got := w.ref(t, "refs/yugao/pr/2/head"); got != next {
		t.Errorf("ref = %s after an unconfirmed sync, want %s", got, next)
	}
	if cur, _ := w.s.Query.Summary(ctx, user, string(c.ID)); cur.HeadOID != next {
		t.Errorf("the change's head = %s after an unconfirmed sync, want %s", cur.HeadOID, next)
	}
}

// A force push whose new head is not a descendant of the old: the head and the threads move
// by the two oids' difference, and a lie in refs/yugao/pr is not believed.
func TestAttackTheirsForcePush(t *testing.T) {
	t.Parallel()
	w := newTheirs(t)
	c := w.start(t)
	if _, err := w.s.Review.AddComment(ctx, user, app.CommentInput{Change: string(c.ID), Body: "ここ", Path: "b.go", Side: "RIGHT",
		StartLine: 1, Line: 1}); err != nil {
		t.Fatal(err)
	}
	first := w.head
	// amend: the new head is a sibling of the old one.
	gitRun(t, w.other, "commit", "-q", "--amend", "-m", "Fix parser (amended)")
	gitRun(t, w.other, "push", "-q", "-f", w.bare, "HEAD:refs/pull/2/head")
	next := gitRun(t, w.other, "rev-parse", "HEAD")
	if next == first {
		t.Fatal("the amend did not change the head")
	}
	// A sandbox lies in the ref before the sync.
	gitRun(t, w.repo.Dir, "update-ref", "refs/yugao/pr/2/head", w.repo.OID("main"))
	w.answer(t, next)
	if _, err := w.s.Sync.SyncPR(ctx, user, string(c.ID), app.SyncOptions{Force: true}); err != nil {
		t.Fatal(err)
	}
	cur, _ := w.s.Query.Summary(ctx, user, string(c.ID))
	if cur.HeadOID != next {
		t.Fatalf("head = %s, want %s", cur.HeadOID, next)
	}
	if got := w.ref(t, "refs/yugao/pr/2/head"); got != next {
		t.Errorf("ref head = %s, want %s", got, next)
	}
	if w.ref(t, "refs/yugao/pr/2/keep/"+first) != first {
		t.Error("the old head is not kept")
	}
	d, err := w.s.Query.Diff(ctx, string(c.ID), "")
	if err != nil || len(d.Files) != 1 {
		t.Errorf("diff = %+v, %v", d, err)
	}
}

// A force push to an unrelated history (no common ancestor with the base, which only the
// real git's merge-base tells) is not trusted into a broken state: the head is the old one
// or the new one with a consistent diff.
func TestAttackTheirsUnrelatedHistory(t *testing.T) {
	t.Parallel()
	w := newTheirs(t)
	c := w.start(t)
	gitRun(t, w.other, "checkout", "-q", "--orphan", "alien")
	w.commit(t, "z.go", "z\n", "alien")
	next := gitRun(t, w.other, "rev-parse", "HEAD")
	w.answer(t, next)
	res, err := w.s.Sync.SyncPR(ctx, user, string(c.ID), app.SyncOptions{Force: true})
	t.Logf("res warnings = %v, err = %v", res.Warnings, err)
	cur, serr := w.s.Query.Summary(ctx, user, string(c.ID))
	if serr != nil {
		t.Fatal(serr)
	}
	if cur.HeadOID != w.head && cur.HeadOID != next {
		t.Fatalf("head = %s", cur.HeadOID)
	}
	if _, err := w.s.Query.Diff(ctx, string(c.ID), ""); err != nil {
		t.Errorf("the change's diff is broken after an unrelated push: %v", err)
	}
	noMutation(t, w.fake)
}

// A bad oid from GitHub (no form, short, upper case, the null oid) is refused and nothing is
// written.
func TestAttackGitHubSendsBadOIDs(t *testing.T) {
	t.Parallel()
	w := newTheirs(t)
	for name, edit := range map[string]func(r *fakegithub.ReviewData){
		"head short":   func(r *fakegithub.ReviewData) { r.HeadOID = "abc123" },
		"head upper":   func(r *fakegithub.ReviewData) { r.HeadOID = strings.ToUpper(r.HeadOID) },
		"head option":  func(r *fakegithub.ReviewData) { r.HeadOID = "--upload-pack=x" },
		"head null":    func(r *fakegithub.ReviewData) { r.HeadOID = strings.Repeat("0", 40) },
		"base garbage": func(r *fakegithub.ReviewData) { r.BaseOID = "HEAD" },
		"base empty":   func(r *fakegithub.ReviewData) { r.BaseOID = "" },
		"head moved":   func(r *fakegithub.ReviewData) { r.HeadOID = strings.Repeat("a", 40) },
	} {
		t.Run(name, func(t *testing.T) {
			s, _ := w.refusedStart(t, edit)
			if _, err := s.Query.Detail(ctx, agent, "pr:2"); err == nil {
				t.Error("a change was made")
			}
			noMutation(t, w.fake)
		})
	}
	w.startsAsMade(t)
}

// A hostile base branch name and PR title/body from GitHub: refused or made safe.
func TestAttackHostileNamesFromGitHub(t *testing.T) {
	t.Parallel()
	w := newTheirs(t)
	for _, base := range []string{"--upload-pack=x", "a..b", "a b", "x:y", "main\x1b[2J", "a.lock", "@{u}", "/main", "main/"} {
		t.Run(fmt.Sprintf("%q", base), func(t *testing.T) {
			w.refusedStart(t, func(r *fakegithub.ReviewData) { r.BaseRef = base })
		})
	}
	w.startsAsMade(t)
}

// refusedStart edits what GitHub says of pull request #2 and checks that starting its review
// (from a newly opened store) is refused and writes no refs. Before, it checks that nothing
// is left of an earlier case; after, it puts GitHub's answer back as newTheirs made it. It
// gives the services it started with and why the start was refused.
func (w *theirsFixture) refusedStart(t *testing.T, edit func(r *fakegithub.ReviewData)) (*Services, error) {
	t.Helper()
	if out := gitRun(t, w.repo.Dir, "for-each-ref", "refs/yugao/pr/"); out != "" {
		t.Fatalf("refs left by an earlier case: %s", out)
	}
	s := w.open(t)
	if _, err := s.Query.Detail(ctx, agent, "pr:2"); err == nil {
		t.Fatal("a change left by an earlier case")
	}
	made := w.pulls.ReviewOf(2)
	t.Cleanup(func() { w.pulls.EditReview(2, func(r *fakegithub.ReviewData) { *r = made }) })
	w.pulls.EditReview(2, edit)
	_, _, err := s.Sync.StartTheirs(ctx, user, "", 2, nil)
	if err == nil {
		t.Error("started")
	}
	if out := gitRun(t, w.repo.Dir, "for-each-ref", "refs/yugao/pr/"); out != "" {
		t.Errorf("refs written: %s", out)
	}
	return s, err
}

// startsAsMade checks, after the refused cases, that GitHub's answer was put back: the
// review starts.
func (w *theirsFixture) startsAsMade(t *testing.T) {
	t.Helper()
	if c, _, err := w.open(t).Sync.StartTheirs(ctx, user, "", 2, nil); err != nil || c.HeadOID != w.head {
		t.Errorf("start after the cases = %+v, %v", c, err)
	}
}

// The CLI refuses --pr in every form (it runs in the sandbox and cannot reach GitHub), and
// reads a theirs change by pr:<n> with its output marked external.
func TestAttackCLIRefusesPRAndReadsTheirs(t *testing.T) {
	t.Parallel()
	w := newTheirs(t)
	w.start(t)
	run := func(args ...string) (string, error) {
		root := &cobra.Command{Use: "yugao", SilenceUsage: true, SilenceErrors: true}
		root.AddCommand(cli.Commands(func(context.Context) (*cli.Services, error) {
			return &cli.Services{Review: w.s.Review, Query: w.s.Query, Close: func() error { return nil }}, nil
		})...)
		var buf bytes.Buffer
		root.SetOut(&buf)
		root.SetErr(io.Discard)
		root.SetArgs(args)
		err := root.ExecuteContext(ctx)
		return buf.String(), err
	}
	for _, args := range [][]string{
		{"review", "start", "--pr", "2"},
		{"review", "start", "--pr=2", "--title", "x"},
		{"review", "start", "--pr", "0"},
		{"review", "start", "--pr", "-1", "--title", "x"},
	} {
		if out, err := run(args...); err == nil {
			t.Errorf("%v worked: %s", args, out)
		}
	}
	if w.ref(t, "refs/heads/fix") != "" {
		t.Error("a branch was made")
	}
	out, err := run("review", "show", "pr:2", "--json")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, `"external": true`) && !strings.Contains(out, `"external":true`) {
		t.Errorf("theirs output is not marked external: %s", out)
	}
	for _, ref := range []string{"pr:02", "pr:0", "pr:-1", "pr:x"} {
		if _, err := run("review", "show", ref, "--json"); err == nil {
			t.Errorf("show %s worked", ref)
		}
	}
	noMutation(t, w.fake)
}

// A mutation never reaches GitHub through any path of the stage.
func TestAttackNoMutationAnyPath(t *testing.T) {
	t.Parallel()
	w := newTheirs(t)
	w.register(t, "octo/hello")
	m := w.openMCP(t)
	c := w.start(t)
	_, _, _ = m.Sync.StartTheirs(ctx, actor.AgentMCP("claude"), "", 2, nil)
	_, _ = w.s.Sync.SyncPR(ctx, user, string(c.ID), app.SyncOptions{Force: true})
	_, _ = w.s.Sync.FetchTheirs(ctx, user, string(c.ID), nil)
	_ = w.s.Review.Close(ctx, user, string(c.ID))
	noMutation(t, w.fake)
}
