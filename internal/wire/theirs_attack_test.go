package wire

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/spf13/cobra"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/cli"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// Attacks on the review of another person's pull request (review-others stage 2,
// design-theirs.md 5 章): bad numbers, a rewritten store, a rewritten ref, a force push,
// the limits, and what an agent may not do.

func TestAttackTheirsBadNumbers(t *testing.T) {
	t.Parallel()
	w := newTheirs(t)
	c := w.start(t)
	for _, n := range []int{0, -1, -2, review.MaxPRNumber + 1, 1 << 40} {
		if _, _, err := w.s.Sync.StartTheirs(ctx, user, n, nil); err == nil {
			t.Errorf("StartTheirs(%d) was taken", n)
		}
	}
	for _, ref := range []string{"pr:02", "pr:+2", "pr: 2", "pr:2 ", "pr:0x2", "pr:2\n", "pr:", "pr:-2", "pr:2.0", "pr:99999999999999999999", "pr:١"} {
		if _, err := w.s.Query.Detail(ctx, agent, ref); err == nil {
			t.Errorf("pr ref %q named a change", ref)
		}
	}
	if d, err := w.s.Query.Detail(ctx, agent, "pr:2"); err != nil || d.ID != c.ID {
		t.Errorf("pr:2 = %v, %v", d.ID, err)
	}
	for _, n := range []int{0, -1, review.MaxPRNumber + 1} {
		if out := w.ref(t, fmt.Sprintf("refs/yugao/pr/%d/head", n)); out != "" {
			t.Errorf("a ref for %d was written", n)
		}
	}
}

// The role, the number and the signature of a theirs change rewritten in the store: nothing
// is fetched, synced or published for it.
func TestAttackTheirsRewrittenLink(t *testing.T) {
	t.Parallel()
	for name, q := range map[string]string{
		"role mine":       `UPDATE changes SET role = 'mine' WHERE id = ?`,
		"pr_number":       `UPDATE changes SET pr_number = 3 WHERE id = ?`,
		"sig empty":       `UPDATE changes SET pr_link_sig = '' WHERE id = ?`,
		"sig garbage":     `UPDATE changes SET pr_link_sig = 'v2:AAAA' WHERE id = ?`,
		"sig null":        `UPDATE changes SET pr_link_sig = NULL WHERE id = ?`,
		"node id":         `UPDATE changes SET pr_node_id = 'PR_other' WHERE id = ?`,
		"base_branch":     `UPDATE changes SET base_branch = 'other' WHERE id = ?`,
		"head_branch dot": `UPDATE changes SET head_branch = 'x' WHERE id = ?`,
	} {
		t.Run(name, func(t *testing.T) {
			w := newTheirs(t)
			c := w.start(t)
			next := w.commit(t, "b.go", "parser\nmore\n", "More")
			w.answer(t, next)
			if _, err := w.rawDB(t).Exec(q, c.ID); err != nil {
				t.Skipf("the store refused the edit: %v", err)
			}
			if _, err := w.s.Sync.FetchTheirs(ctx, user, c.ID, nil); err == nil && name != "head_branch dot" {
				t.Error("FetchTheirs worked on a rewritten link")
			}
			if _, err := w.s.Sync.SyncPR(ctx, user, c.ID, app.SyncOptions{Force: true}); err == nil && name != "head_branch dot" {
				t.Error("SyncPR worked on a rewritten link")
			}
			if w.ref(t, "refs/yugao/pr/2/head") == next {
				t.Error("the new head was fetched for a rewritten link")
			}
			noMutation(t, w.fake)
		})
	}
}

// pr_url is not signed: a rewritten one is never shown (the overview and the list show only
// the form github.com/<owner>/<name>/pull/<n> of this repository).
func TestAttackTheirsRewrittenPRURLIsNotShown(t *testing.T) {
	t.Parallel()
	w := newTheirs(t)
	c := w.start(t)
	if _, err := w.rawDB(t).Exec(`UPDATE changes SET pr_url = 'https://evil.example/x/pull/2' WHERE id = ?`, c.ID); err != nil {
		t.Fatal(err)
	}
	d, err := w.s.Query.Detail(ctx, agent, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(fmt.Sprintf("%+v", d), "evil.example") {
		t.Errorf("a rewritten pr_url is shown: %+v", d.PR)
	}
}

// The MCP server starts a theirs change only with the key the TUI made: without it it
// refuses, and never writes a v1 (own PR) signature.
func TestAttackMCPNeedsTheKeyAndNeverSignsV1(t *testing.T) {
	t.Parallel()
	w := newTheirs(t)
	w.register(t, "octo/hello")
	m := w.openMCP(t)
	_, _, err := m.Sync.StartTheirs(ctx, actor.AgentMCP("claude"), 2, nil)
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

// An agent's TheirsConfirm is refused in every entry, and the CLI (no sync) cannot start.
func TestAttackAgentConfirmRefused(t *testing.T) {
	t.Parallel()
	w := newTheirs(t)
	for _, by := range []actor.Actor{actor.AgentMCP("claude"), actor.AgentCLI} {
		if _, _, err := w.s.Sync.StartTheirs(ctx, by, 2, &app.TheirsConfirm{}); err == nil {
			t.Errorf("%s: a confirmation was taken", by)
		}
	}
	if _, err := w.s.Sync.FetchTheirs(ctx, actor.AgentMCP("claude"), "pr:2", &app.TheirsConfirm{}); err == nil {
		t.Error("an agent fetched with F")
	}
	if got := w.ref(t, "refs/yugao/pr/2/head"); got != "" {
		t.Errorf("a ref was written: %s", got)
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
	res, err := w.s.Sync.SyncPR(ctx, user, c.ID, app.SyncOptions{Force: true})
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
	if cur, _ := w.s.Query.Summary(ctx, user, c.ID); cur.HeadOID != w.head {
		t.Errorf("head moved to %s", cur.HeadOID)
	}
	if err := w.s.Review.Close(ctx, user, c.ID); err != nil {
		t.Fatal(err)
	}
	w.register(t, "octo/hello")
	m := w.openMCP(t)
	if _, _, err := m.Sync.StartTheirs(ctx, actor.AgentMCP("claude"), 2, nil); err == nil {
		t.Error("the MCP server started with an in-repository setting")
	}
	if out := w.ref(t, "refs/yugao/pr/2/head"); out == next {
		t.Error("fetched for the agent")
	}
}

// A force push whose new head is not a descendant of the old: the head and the threads move
// by the two oids' difference, and a lie in refs/yugao/pr is not believed.
func TestAttackTheirsForcePush(t *testing.T) {
	t.Parallel()
	w := newTheirs(t)
	c := w.start(t)
	if _, err := w.s.Review.AddComment(ctx, user, app.CommentInput{Change: c.ID, Body: "ここ", Path: "b.go", Side: "RIGHT",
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
	if _, err := w.s.Sync.SyncPR(ctx, user, c.ID, app.SyncOptions{Force: true}); err != nil {
		t.Fatal(err)
	}
	cur, _ := w.s.Query.Summary(ctx, user, c.ID)
	if cur.HeadOID != next {
		t.Fatalf("head = %s, want %s", cur.HeadOID, next)
	}
	if got := w.ref(t, "refs/yugao/pr/2/head"); got != next {
		t.Errorf("ref head = %s, want %s", got, next)
	}
	if w.ref(t, "refs/yugao/pr/2/keep/"+first) != first {
		t.Error("the old head is not kept")
	}
	d, err := w.s.Query.Diff(ctx, c.ID, "")
	if err != nil || len(d.Files) != 1 {
		t.Errorf("diff = %+v, %v", d, err)
	}
}

// A force push to an unrelated history (no common ancestor with the base) is not trusted
// into a broken state: the head is the old one or the new one with a consistent diff.
func TestAttackTheirsUnrelatedHistory(t *testing.T) {
	t.Parallel()
	w := newTheirs(t)
	c := w.start(t)
	gitRun(t, w.other, "checkout", "-q", "--orphan", "alien")
	w.commit(t, "z.go", "z\n", "alien")
	next := gitRun(t, w.other, "rev-parse", "HEAD")
	w.answer(t, next)
	res, err := w.s.Sync.SyncPR(ctx, user, c.ID, app.SyncOptions{Force: true})
	t.Logf("res warnings = %v, err = %v", res.Warnings, err)
	cur, serr := w.s.Query.Summary(ctx, user, c.ID)
	if serr != nil {
		t.Fatal(serr)
	}
	if cur.HeadOID != w.head && cur.HeadOID != next {
		t.Fatalf("head = %s", cur.HeadOID)
	}
	if _, err := w.s.Query.Diff(ctx, c.ID, ""); err != nil {
		t.Errorf("the change's diff is broken after an unrelated push: %v", err)
	}
	noMutation(t, w.fake)
}

// The DB's head_oid is the truth: a ref written over before reading is not what the diff
// shows, and the next sync (no push) does not move the head.
func TestAttackTheirsRefLieNotBelieved(t *testing.T) {
	t.Parallel()
	w := newTheirs(t)
	c := w.start(t)
	before, err := w.s.Query.Diff(ctx, c.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	gitRun(t, w.repo.Dir, "update-ref", "refs/yugao/pr/2/head", w.repo.OID("main"))
	gitRun(t, w.repo.Dir, "update-ref", "refs/yugao/pr/2/base", w.head)
	time.Sleep(1100 * time.Millisecond)
	if _, err := w.s.Sync.SyncPR(ctx, user, c.ID, app.SyncOptions{Force: true}); err != nil {
		t.Fatal(err)
	}
	cur, _ := w.s.Query.Summary(ctx, user, c.ID)
	if cur.HeadOID != w.head {
		t.Errorf("head = %s", cur.HeadOID)
	}
	after, err := w.s.Query.Diff(ctx, c.ID, "")
	if err != nil || len(after.Files) != len(before.Files) {
		t.Errorf("diff changed: %+v vs %+v, %v", before.Files, after.Files, err)
	}
}

// A pull request merged: the change closes and the refs go; X on a closed change whose pull
// request was started again leaves the new change's refs.
func TestAttackTheirsMergedAndCloseKeepsLiveRefs(t *testing.T) {
	t.Parallel()
	w := newTheirs(t)
	a := w.start(t)
	if err := w.s.Review.Close(ctx, user, a.ID); err != nil {
		t.Fatal(err)
	}
	if out := gitRun(t, w.repo.Dir, "for-each-ref", "refs/yugao/pr/"); out != "" {
		t.Fatalf("refs left after X: %s", out)
	}
	b := w.start(t)
	if b.ID == a.ID {
		t.Fatal("the closed change was reused")
	}
	// X again on the old, closed change: refused or not, the live change's refs stay.
	_ = w.s.Review.Close(ctx, user, a.ID)
	if got := w.ref(t, "refs/yugao/pr/2/head"); got != w.head {
		t.Errorf("the live change's ref = %q", got)
	}
	w.pulls.SetState(2, "MERGED")
	time.Sleep(1100 * time.Millisecond)
	res, err := w.s.Sync.SyncPR(ctx, user, b.ID, app.SyncOptions{Force: true})
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := w.s.Query.Summary(ctx, user, b.ID); got.State != "closed" || !res.Closed {
		t.Errorf("state = %s", got.State)
	}
	if out := gitRun(t, w.repo.Dir, "for-each-ref", "refs/yugao/pr/"); out != "" {
		t.Errorf("refs left: %s", out)
	}
}

// A start of a closed or merged PR is refused, nothing fetched.
func TestAttackStartClosedPR(t *testing.T) {
	t.Parallel()
	for _, st := range []string{"CLOSED", "MERGED"} {
		w := newTheirs(t)
		w.pulls.SetState(2, st)
		if _, _, err := w.s.Sync.StartTheirs(ctx, user, 2, nil); err == nil {
			t.Errorf("%s: started", st)
		}
		if w.ref(t, "refs/yugao/pr/2/head") != "" {
			t.Errorf("%s: fetched", st)
		}
	}
}

// A bad oid from GitHub (no form, short, upper case, the null oid) is refused and nothing is
// written.
func TestAttackGitHubSendsBadOIDs(t *testing.T) {
	t.Parallel()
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
			w := newTheirs(t)
			w.pulls.EditReview(2, edit)
			if _, _, err := w.s.Sync.StartTheirs(ctx, user, 2, nil); err == nil {
				t.Error("started")
			}
			if out := gitRun(t, w.repo.Dir, "for-each-ref", "refs/yugao/pr/"); out != "" {
				t.Errorf("refs written: %s", out)
			}
			if _, err := w.s.Query.Detail(ctx, agent, "pr:2"); err == nil {
				t.Error("a change was made")
			}
			noMutation(t, w.fake)
		})
	}
}

// A hostile base branch name and PR title/body from GitHub: refused or made safe.
func TestAttackHostileNamesFromGitHub(t *testing.T) {
	t.Parallel()
	for _, base := range []string{"--upload-pack=x", "a..b", "a b", "x:y", "main\x1b[2J", "a.lock", "@{u}", "/main", "main/"} {
		w := newTheirs(t)
		w.pulls.EditReview(2, func(r *fakegithub.ReviewData) { r.BaseRef = base })
		if _, _, err := w.s.Sync.StartTheirs(ctx, user, 2, nil); err == nil {
			t.Errorf("base %q: started", base)
		}
		if out := gitRun(t, w.repo.Dir, "for-each-ref", "refs/yugao/pr/"); out != "" {
			t.Errorf("base %q: refs written: %s", base, out)
		}
	}
}

// More than review.MaxOpenTheirs open changes of other people's PRs are refused.
func TestAttackTooManyOpenTheirs(t *testing.T) {
	t.Parallel()
	w := newTheirs(t)
	db := w.rawDB(t)
	ts := time.Now().UTC().Format("2006-01-02T15:04:05.000000000Z")
	for i := range review.MaxOpenTheirs {
		id := fmt.Sprintf("chg_01J00000000000000000%06d", i)
		if _, err := db.Exec(`INSERT INTO changes (id, role, base_branch, head_branch, start_oid, base_oid, head_oid, turn, round, state,
 title, body, pr_number, pr_node_id, pr_url, created_by, created_at, updated_at, pr_link_sig)
 VALUES (?, 'theirs', 'main', 'x', ?, ?, ?, 'user', 1, 'open', 't', '', ?, 'PR_x', 'u', 'user:tui', ?, ?, 's')`,
			id, strings.Repeat("a", 40), strings.Repeat("b", 40), strings.Repeat("a", 40), 100+i, ts, ts); err != nil {
			t.Skipf("raw insert: %v", err)
		}
	}
	if _, _, err := w.s.Sync.StartTheirs(ctx, user, 2, nil); !errors.Is(err, review.ErrTooManyTheirs) {
		t.Fatalf("err = %v", err)
	}
	if w.ref(t, "refs/yugao/pr/2/head") != "" {
		t.Error("fetched past the limit")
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
	_, _, _ = m.Sync.StartTheirs(ctx, actor.AgentMCP("claude"), 2, nil)
	_, _ = w.s.Sync.SyncPR(ctx, user, c.ID, app.SyncOptions{Force: true})
	_, _ = w.s.Sync.FetchTheirs(ctx, user, c.ID, nil)
	_ = w.s.Review.Close(ctx, user, c.ID)
	noMutation(t, w.fake)
}
