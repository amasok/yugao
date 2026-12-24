package webui

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/testsupport/await"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
	"github.com/amasok/yugao/internal/wire"
)

// The cleanup after a merge approved in the browser (#258, openspec/changes/archive/2026-12-23-pr-followup
// design-merge.md 2・3・8 章).

// fakeCleaner counts the runs asked of it.
type fakeCleaner struct {
	mu   sync.Mutex
	runs int
	by   actor.Actor
	res  readmodel.CleanupResult
	err  error
}

func (c *fakeCleaner) Run(_ context.Context, by actor.Actor) (readmodel.CleanupResult, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.runs++
	c.by = by
	return c.res, c.err
}

func (c *fakeCleaner) ran() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.runs
}

// mergeableWeb is a change published in the browser, whose pull request may be merged: the
// merge makes the commit made on GitHub's main.
func mergeableWeb(t *testing.T) (f *fixture, head, made string) {
	t.Helper()
	f = newFixtureOf(t, []wire.Option{wire.WithCleanup(wire.CleanupSetup{Stay: true, OpenAt: func(context.Context, string) bool { return false }})})
	_, b := f.begin(f.approvable(readmodel.ScreenPublish))
	if code, out := f.finish(b); code != http.StatusOK || !out.Results[0].Approved || out.Results[0].Cleanup != "" {
		t.Fatalf("publish = %d %+v", code, out)
	}
	f.repo.Git("checkout", "-q", "main")
	head = f.repo.OID("feat/x")
	made = strings.TrimSpace(f.repo.Git("commit-tree", "-p", "main", "-p", "feat/x", "-m", "merge", "feat/x^{tree}"))
	f.repo.Git("push", "-q", f.bare, made+":refs/heads/main")
	f.pulls.EditReview(1, func(r *fakegithub.ReviewData) {
		r.HeadOID, r.MergeCommit = head, made
		r.ReviewDecision, r.ChecksState = "APPROVED", "SUCCESS"
		r.Latest = []fakegithub.Review{{Author: "rev", Association: "MEMBER", State: "APPROVED"}}
	})
	f.now.add(RefreshGap)
	if code, body := f.post("/api/screens/refresh", map[string]any{}); code != http.StatusOK {
		t.Fatalf("refresh = %d %s", code, body)
	}
	return f, head, made
}

func chosenSteps(sc screenJSON) string {
	var out []string
	for _, c := range sc.Screen.Choices.Cleanup {
		if c.Selected {
			out = append(out, c.Key)
		}
	}
	return strings.Join(out, " ")
}

// The screen offers the cleanup in its order, a pick of it changes the rev and the
// fingerprint, and what is chosen is signed and done by the web's process.
func TestMergeCleansUpInTheBrowser(t *testing.T) {
	t.Parallel()
	f, head, made := mergeableWeb(t)
	id := f.approvable(readmodel.ScreenMerge)
	sc := f.screenOf(id)
	var keys []string
	for _, c := range sc.Screen.Choices.Cleanup {
		keys = append(keys, c.Key)
	}
	if got := strings.Join(keys, " "); got != "worktree branch gh_branch base fix" {
		t.Fatalf("steps = %s", got)
	}
	if got := chosenSteps(sc); got != "branch gh_branch base" {
		t.Fatalf("chosen = %q of %+v", got, sc.Screen.Choices.Cleanup)
	}
	// Out and in again, and the branch out: three revs.
	code, out := f.pick(id, 0, map[string]any{"what": "cleanup", "key": "branch", "on": false})
	if code != http.StatusOK || out.Screen.Rev != 1 || out.Screen.ApprovalFP == sc.ApprovalFP || chosenSteps(out.Screen) != "gh_branch base" {
		t.Fatalf("pick = %d %+v", code, out)
	}
	if code, out := f.pick(id, 1, map[string]any{"what": "cleanup", "key": "worktree", "on": true}); code != http.StatusBadRequest {
		t.Fatalf("a worktree there is not = %d %+v", code, out)
	}
	f.now.add(RefreshGap)
	_, body := f.post("/api/approve/begin", beginRevs([]string{id}, map[string]int{id: 1}))
	var b beginOut
	if err := json.Unmarshal(body, &b); err != nil || len(b.Items) != 1 || len(b.Items[0].Cleanup) != 2 || b.Items[0].Cleanup[0].Key != "gh_branch" {
		t.Fatalf("begin = %s", body)
	}
	if len(f.pulls.Deletions()) != 0 {
		t.Fatal("deleted before the approval")
	}
	code, fo := f.finish(b)
	if code != http.StatusOK || !fo.Results[0].Approved || fo.Results[0].SentState != "sent" {
		t.Fatalf("finish = %d %+v", code, fo)
	}
	if want := "#1 の片付け: GitHub のブランチ ✓ feat/x → main を早送り ✓"; fo.Results[0].Cleanup != want {
		t.Errorf("result = %q, want %q", fo.Results[0].Cleanup, want)
	}
	ds := f.pulls.Deletions()
	if len(ds) != 1 || ds[0].Ref != "refs/heads/feat/x" || ds[0].BeforeOID != head {
		t.Errorf("deletions = %+v", ds)
	}
	if f.repo.OID("main") != made {
		t.Error("main was not fast-forwarded")
	}
	if f.repo.OID("feat/x") != head {
		t.Error("the local branch, picked out, is gone")
	}
}

// A begin made before the picks changed approves nothing.
func TestCleanupPickDropsTheChallenge(t *testing.T) {
	t.Parallel()
	f, _, _ := mergeableWeb(t)
	id := f.approvable(readmodel.ScreenMerge)
	_, b := f.begin(id)
	if code, _ := f.pick(id, 0, map[string]any{"what": "cleanup", "key": "gh_branch", "on": false}); code != http.StatusOK {
		t.Fatalf("pick = %d", code)
	}
	if code, out := f.finish(b); code != http.StatusBadRequest {
		t.Errorf("finish = %d %+v", code, out)
	}
	if len(f.pulls.Merges()) != 0 || len(f.pulls.Deletions()) != 0 {
		t.Error("merged")
	}
}

// What may be cleaned up changed since the screen was shown: it is not approved.
func TestCleanupChangedSinceShown(t *testing.T) {
	t.Parallel()
	f, _, _ := mergeableWeb(t)
	id := f.approvable(readmodel.ScreenMerge)
	f.pulls.EditReview(1, func(r *fakegithub.ReviewData) { r.Branch.Protected = true })
	if _, b := f.begin(id); b.Session != "" || len(b.Excluded) != 1 || b.Excluded[0].Message != ja(msgChanged) {
		t.Errorf("begin = %+v", b)
	}
}

// A repository's cleanup runs only for a merge approved, as the browser's user, and its
// failure does not make the approval one that failed.
func TestCleanupRunsAfterAMergeOnly(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		kind, want string
		runs       int
		left       bool
		err        error
	}{
		{kind: readmodel.ScreenPublish},
		{kind: readmodel.ScreenMerge, runs: 1, want: "#7 の片付け: worktree ✓ ~/w"},
		{kind: readmodel.ScreenMerge, runs: 1, left: true, want: "#7 の片付け: worktree ✓ ~/w  " + ja(tCleanLeft)},
		{kind: readmodel.ScreenMerge, runs: 1, err: errors.New("x"), want: "#7 の片付け: worktree ✓ ~/w  片付けを終えられませんでした: x"},
	} {
		mine := readmodel.CleanupChange{ChangeID: crossChange, Number: 7, Steps: []readmodel.CleanupDone{
			{Step: review.CleanupWorktree, State: review.CleanupDone, Shown: "~/w"}}}
		other := mine
		other.ChangeID, other.Number = "chg_other", 8
		c := &fakeCleaner{err: tc.err, res: readmodel.CleanupResult{Changes: []readmodel.CleanupChange{other, mine}, Left: tc.left}}
		s := &Server{opt: Options{Log: discard{}}, gate: &gate{}}
		repo := &fakeRepo{pub: &fakePub{scope: "acme/api"}, clean: c}
		rs := make([]result, 1)
		s.sendAndClean(bg, repo, []sessionItem{{change: crossChange, kind: tc.kind}}, []int{0}, rs)
		if c.ran() != tc.runs || rs[0].Cleanup != tc.want || rs[0].SentState != "sent" {
			t.Errorf("%+v: ran %d, %+v", tc, c.ran(), rs[0])
		}
		if tc.runs > 0 && c.by != actor.UserWeb {
			t.Errorf("run by %v", c.by)
		}
	}
}

type discard struct{}

func (discard) Write(b []byte) (int, error) { return len(b), nil }

// What was left is looked at again while the section is open, and not once it is closed.
func TestCleanupLookedAtAgain(t *testing.T) {
	t.Parallel()
	c := newCross(t, func(o *Options) { o.CleanupPoll = 5 * time.Millisecond })
	c.api.clean, c.web.clean = &fakeCleaner{}, &fakeCleaner{}
	c.open("acme/api")
	await.Until(t, "a second look", func() bool { return c.api.clean.ran() >= 2 })
	if c.web.clean.ran() != 0 {
		t.Error("a closed section was cleaned up")
	}
	c.srv.Close()
	n := c.api.clean.ran()
	// The loop ends at the stop: one begun now returns, with no look.
	ended := make(chan struct{})
	go func() { defer close(ended); c.srv.cleanAgain() }()
	await.Closed(t, "the end of the looks after the stop", ended)
	if c.api.clean.ran() != n {
		t.Error("cleaned up after the stop")
	}
}

// The look each minute does not take the steps of a merge just approved: how they went is
// said with the approval's result.
func TestCleanupResultWhileLookedAtAgain(t *testing.T) {
	t.Parallel()
	f, _, _ := mergeableWeb(t)
	f.srv.Close()
	f.srv = f.start(Options{Publish: f.s.Publish, Groups: f.s.Groups, Credentials: f.creds, Now: f.now.Now,
		Cleanup: f.s.Cleanup, CleanupPoll: 100 * time.Microsecond})
	f.hc, f.csrf = f.login(f.srv)
	_, b := f.begin(f.approvable(readmodel.ScreenMerge))
	code, out := f.finish(b)
	if code != http.StatusOK || !out.Results[0].Approved || !strings.Contains(out.Results[0].Cleanup, "main を早送り ✓") {
		t.Fatalf("finish = %d %+v", code, out)
	}
}

// The page draws the steps, their reasons and what the dialog's answer says is signed.
func TestPageShowsTheCleanup(t *testing.T) {
	t.Parallel()
	js, err := assets.ReadFile("assets/app.js")
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"cleanBox(box, sc, c)", `what: "cleanup"`, "c.cleanup_unread", "x.why", "c.ignored_names", "c.url", "c.runs",
		"it.cleanup", "x.cleanup", `t("clean_note_open")`, `t("clean_note_shell")`, `t("clean_note_when")`} {
		if !strings.Contains(string(js), key) {
			t.Errorf("the page does not have %s", key)
		}
	}
}
