package webui

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
	"github.com/amasok/yugao/internal/wire"
)

// The merge of a GitHub stack approved in the browser (openspec/changes/archive/2026-12-25-stacked-prs design.md
// 12 章の C), through the real store and git and the fake GitHub.

// stackWeb is a stack of three pull requests of the user's: #1 (feat/x, into main), #2
// (feat/y) and #3 (feat/z), all ready. Each wait between two looks at a merge is given to
// looks, and goes on once a value is sent to it.
type stackWeb struct {
	*fixture
	hub   *fakegithub.StackMerges
	ids   []string // the changes, from the bottom
	looks chan chan struct{}
	ended chan struct{} // a merge is followed no more
}

func stackedWeb(t *testing.T, opts ...func(*Options)) *stackWeb {
	t.Helper()
	f := &stackWeb{looks: make(chan chan struct{}), ended: make(chan struct{}, 8)}
	opts = append([]func(*Options){func(o *Options) {
		o.mergeFollowed = func() { f.ended <- struct{}{} }
		o.mergeWait = func(ctx context.Context, _ time.Duration) error {
			on := make(chan struct{})
			select {
			case f.looks <- on:
			case <-ctx.Done():
				return ctx.Err()
			}
			select {
			case <-on:
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		}
	}}, opts...)
	f.fixture = newFixtureOf(t, []wire.Option{wire.WithCleanup(wire.CleanupSetup{Stay: true, OpenAt: func(context.Context, string) bool { return false }})}, opts...)
	f.ids = []string{f.change}
	_, b := f.begin(f.approvable(readmodel.ScreenPublish))
	if code, out := f.fixture.finish(b); code != http.StatusOK || !out.Results[0].Approved {
		t.Fatalf("publish = %d %+v", code, out)
	}
	f.hub = f.fake.ServeStackMerges(f.pulls)
	heads := []string{"feat/x", "feat/y", "feat/z"}
	for i, h := range heads[1:] {
		f.repo.Git("checkout", "-q", "-b", h, heads[i])
		f.repo.Write(strings.ReplaceAll(h, "/", "-")+".txt", "a\n")
		f.repo.Commit("add " + h)
		f.repo.Git("push", "-q", f.bare, h)
		f.pulls.Add(fakegithub.PR{Number: i + 2, Head: h, Base: heads[i], Title: "PR " + h})
	}
	f.repo.Git("checkout", "-q", "main")
	made := strings.TrimSpace(f.repo.Git("commit-tree", "-p", "main", "-m", "merge", "feat/y^{tree}"))
	f.repo.Git("push", "-q", f.bare, made+":refs/heads/main")
	base := "main"
	for i, h := range heads {
		f.pulls.EditReview(i+1, func(r *fakegithub.ReviewData) {
			r.HeadOID, r.BaseOID, r.HeadRepo, r.Commits, r.MergeCommit = f.repo.OID(h), f.repo.OID(base), "octo/hello", 1, made
			r.ReviewDecision, r.ChecksState = "APPROVED", "SUCCESS"
			r.Latest = []fakegithub.Review{{Author: "rev", Association: "MEMBER", State: "APPROVED"}}
		})
		f.pulls.SetStack(i+1, &fakegithub.Stack{Number: 900, Size: 3, Position: i + 1, Base: "main"})
		if i > 0 {
			c, err := f.s.Review.StartReview(bg, actor.AgentCLI, app.StartInput{Head: h, Base: base, Title: "変更 " + h})
			if err != nil {
				t.Fatal(err)
			}
			f.ids = append(f.ids, string(c.ID))
			found, err := f.s.Sync.FindLink(bg, actor.UserTUI, string(c.ID))
			if err != nil {
				t.Fatal(err)
			}
			if _, err := f.s.Sync.LinkPR(bg, actor.UserTUI, found.Choices[0].Candidate); err != nil {
				t.Fatal(err)
			}
		}
		base = h
	}
	for _, id := range f.ids {
		if _, err := f.s.Sync.SyncPR(bg, actor.UserTUI, id, app.SyncOptions{Force: true}); err != nil {
			t.Fatal(err)
		}
	}
	f.now.add(RefreshGap)
	if code, body := f.post("/api/screens/refresh", map[string]any{}); code != http.StatusOK {
		t.Fatalf("refresh = %d %s", code, body)
	}
	return f
}

// mergeScreen is the screen to merge layer n (1 the lowest).
func (f *stackWeb) mergeScreen(n int) screenJSON {
	f.t.Helper()
	for _, s := range f.screens().Screens {
		if s.Change == f.ids[n-1] && s.Screen.Kind == readmodel.ScreenMerge {
			return s
		}
	}
	f.t.Fatalf("no screen to merge #%d: %+v", n, f.screens())
	return screenJSON{}
}

// beginAt is begin of the screen sc at its rev.
func (f *stackWeb) beginAt(scs ...screenJSON) beginOut {
	f.t.Helper()
	f.now.add(RefreshGap)
	ids, revs := []string{}, map[string]int{}
	for _, sc := range scs {
		ids = append(ids, sc.ID)
		revs[sc.ID] = sc.Rev
	}
	_, body := f.post("/api/approve/begin", beginRevs(ids, revs))
	var b beginOut
	if err := json.Unmarshal(body, &b); err != nil {
		f.t.Fatalf("%s: %v", body, err)
	}
	return b
}

func (f *stackWeb) results(b beginOut) []result {
	f.t.Helper()
	_, body := f.req(f.hc, f.srv, http.MethodGet, "/api/results/"+b.Session, nil)
	var out finishOut
	if err := json.Unmarshal(body, &out); err != nil || !out.Done || len(out.Results) == 0 {
		f.t.Fatalf("results = %s", body)
	}
	return out.Results
}

// look has the merge looked at once: the wait before it ends, and the next begins (or the
// following ended).
func (f *stackWeb) look(wait chan struct{}) (next chan struct{}) {
	f.t.Helper()
	close(wait)
	select {
	case next = <-f.looks:
	case <-f.ended:
	}
	return next
}

func deletedOf(f *fixture) []string {
	var out []string
	for _, d := range f.pulls.Deletions() {
		out = append(out, strings.TrimPrefix(d.Ref, "refs/heads/"))
	}
	return out
}

// The layers picked are what the dialog says, what is signed and what GitHub is asked for;
// the result waits for GitHub, and each layer that went in is cleaned up after.
func TestStackMergeInThePage(t *testing.T) {
	t.Parallel()
	f := stackedWeb(t)
	sc := f.mergeScreen(3)
	if !sc.WebApprovable || sc.Screen.Choices.Stack == nil || sc.Screen.Choices.Stack.Merging != 3 {
		t.Fatalf("screen = %+v", sc)
	}
	code, out := f.pick(sc.ID, 0, map[string]any{"what": "layers", "value": "2"})
	if code != http.StatusOK || out.Screen.ApprovalFP == sc.ApprovalFP || out.Screen.Screen.Choices.Stack.Merging != 2 {
		t.Fatalf("pick = %d %+v", code, out)
	}
	if code, out := f.pick(sc.ID, 1, map[string]any{"what": "layers", "value": "4"}); code != http.StatusBadRequest {
		t.Fatalf("a layer there is not = %d %+v", code, out)
	}
	b := f.beginAt(out.Screen)
	if len(b.Items) != 1 || b.Items[0].Stack == nil || b.Items[0].Stack.Merging != 2 || !b.Items[0].Stack.Layers[1].In || b.Items[0].Stack.Layers[2].In {
		t.Fatalf("begin = %+v", b)
	}
	for _, c := range b.Items[0].Cleanup {
		if c.Number > 2 {
			t.Errorf("a cleanup of #%d, which stays: %+v", c.Number, c)
		}
	}
	code, fo := f.finish(b)
	if code != http.StatusOK || !fo.Results[0].Approved || !fo.Results[0].Waiting || fo.Results[0].Message != ja(tMerging) || fo.Results[0].Cleanup != "" {
		t.Fatalf("finish = %d %+v", code, fo)
	}
	asks := f.hub.Asks()
	if len(asks) != 1 || asks[0].Number != 2 || asks[0].SHA != f.repo.OID("feat/y") {
		t.Fatalf("asked %+v", asks)
	}
	wait := f.look(<-f.looks) // GitHub is at it still
	if wait == nil || !f.results(b)[0].Waiting || len(deletedOf(f.fixture)) != 0 {
		t.Fatalf("after a look: %+v, deleted %v", f.results(b), deletedOf(f.fixture))
	}
	f.hub.Finish()
	if f.look(wait) != nil {
		t.Fatal("looked at again once it ended")
	}
	r := f.results(b)[0]
	if r.Waiting || !strings.Contains(r.Message, "#1, #2 を merge しました ・ 残り 1 枚: #3") || !strings.Contains(r.Cleanup, "#1 の片付け") || !strings.Contains(r.Cleanup, "#2 の片付け") {
		t.Errorf("result = %+v", r)
	}
	// (#3 was read to be on main, so the branch under it went too)
	if got := deletedOf(f.fixture); !slices.Equal(got, []string{"feat/x", "feat/y"}) {
		t.Errorf("deleted %v", got)
	}
	if len(f.hub.Asks()) != 1 {
		t.Errorf("asked %d times", len(f.hub.Asks()))
	}
}

// GitHub's refusal is the result, and nothing is cleaned up.
func TestStackMergeRefusedInThePage(t *testing.T) {
	t.Parallel()
	f := stackedWeb(t)
	b := f.beginAt(f.mergeScreen(2))
	if code, fo := f.finish(b); code != http.StatusOK || !fo.Results[0].Waiting {
		t.Fatalf("finish = %d %+v", code, fo)
	}
	f.hub.FailMerge("a check failed")
	if f.look(<-f.looks) != nil {
		t.Fatal("looked at again")
	}
	r := f.results(b)[0]
	if r.Waiting || r.SentState != "stopped" || r.Cleanup != "" || len(deletedOf(f.fixture)) != 0 {
		t.Errorf("result = %+v, deleted %v", r, deletedOf(f.fixture))
	}
}

// Only a part went in: the result says which, and why.
func TestStackMergeOfAHalfInThePage(t *testing.T) {
	t.Parallel()
	f := stackedWeb(t)
	b := f.beginAt(f.mergeScreen(2))
	if code, fo := f.finish(b); code != http.StatusOK || !fo.Results[0].Waiting {
		t.Fatalf("finish = %d %+v", code, fo)
	}
	f.pulls.EditPull(1, func(p *fakegithub.PR) { p.State = "MERGED" })
	f.hub.FailMerge("boom")
	if f.look(<-f.looks) != nil {
		t.Fatal("looked at again")
	}
	r := f.results(b)[0]
	if r.Waiting || !strings.Contains(r.Message, "#1 だけが merge されました") || !strings.Contains(r.Message, "#2 は入っていません") || len(deletedOf(f.fixture)) != 0 {
		t.Errorf("result = %+v, deleted %v", r, deletedOf(f.fixture))
	}
}

// A server started again goes on with the merge the one before asked for.
func TestStackMergeFollowedAfterRestart(t *testing.T) {
	t.Parallel()
	f := stackedWeb(t)
	if code, fo := f.finish(f.beginAt(f.mergeScreen(2))); code != http.StatusOK || !fo.Results[0].Waiting {
		t.Fatalf("finish = %d %+v", code, fo)
	}
	<-f.looks
	f.srv.Close()
	<-f.ended
	f.hub.Finish()
	srv := f.start(Options{Publish: f.s.Publish, Groups: f.s.Groups, Credentials: f.creds, Now: f.now.Now, Cleanup: f.s.Cleanup})
	srv.lookAgain()
	srv.lookAgain() // (the branch under #3, once it was read to be on main)
	if got := deletedOf(f.fixture); !slices.Equal(got, []string{"feat/x", "feat/y"}) || len(f.hub.Asks()) != 1 {
		t.Errorf("deleted %v, asked %+v", got, f.hub.Asks())
	}
	gets := f.hub.Gets()
	if srv.lookAgain(); f.hub.Gets() != gets {
		t.Error("looked at still, with nothing left")
	}
}

// Two screens of one stack chosen together ask GitHub for one merge.
func TestStackTwoScreensOneMerge(t *testing.T) {
	t.Parallel()
	f := stackedWeb(t)
	b := f.beginAt(f.mergeScreen(1), f.mergeScreen(2))
	code, fo := f.finish(b)
	if code != http.StatusOK || len(fo.Results) != 2 {
		t.Fatalf("finish = %d %+v", code, fo)
	}
	n := 0
	for _, r := range fo.Results {
		if r.Approved {
			n++
		}
	}
	if n != 1 || len(f.hub.Asks()) != 1 {
		t.Errorf("%d approved, asked %+v", n, f.hub.Asks())
	}
}

// A layer pushed to since the page drew the screen is not approved, one that stays too.
func TestStackLayerChangedSinceShown(t *testing.T) {
	t.Parallel()
	f := stackedWeb(t)
	sc := f.mergeScreen(1)
	f.pulls.EditReview(3, func(r *fakegithub.ReviewData) { r.ReviewDecision = "CHANGES_REQUESTED" })
	if b := f.beginAt(sc); b.Session != "" || len(b.Excluded) != 1 || b.Excluded[0].Message != ja(msgChanged) {
		t.Errorf("begin = %+v", b)
	}
}

// A merge that takes longer than it is followed for is left to the look of each minute.
func TestStackMergeFollowedByTheMinute(t *testing.T) {
	t.Parallel()
	f := stackedWeb(t)
	b := f.beginAt(f.mergeScreen(2))
	if code, fo := f.finish(b); code != http.StatusOK || !fo.Results[0].Waiting {
		t.Fatalf("finish = %d %+v", code, fo)
	}
	n := 0
	for wait := <-f.looks; wait != nil; n++ {
		wait = f.look(wait)
	}
	if r := f.results(b)[0]; n < 5 || r.Waiting || r.Message != ja(tMergingStill) {
		t.Fatalf("after %d looks: %+v", n, r)
	}
	f.srv.mu.Lock()
	later := len(f.srv.looks)
	f.srv.mu.Unlock()
	if later != 1 {
		t.Fatal("not looked at later")
	}
	f.hub.Finish()
	f.srv.lookAgain()
	f.srv.lookAgain() // (the branch under #3, once it was read to be on main)
	if got := deletedOf(f.fixture); !slices.Equal(got, []string{"feat/x", "feat/y"}) {
		t.Errorf("deleted %v", got)
	}
	f.srv.mu.Lock()
	later = len(f.srv.looks)
	f.srv.mu.Unlock()
	if later != 0 {
		t.Error("looked at still, with nothing left")
	}
}

// The page draws the layers, what goes and what stays, and what the dialog's answer has.
func TestPageShowsTheLayers(t *testing.T) {
	t.Parallel()
	js, err := assets.ReadFile("assets/app.js")
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"layersBox(box, sc, c.stack)", `what: "layers"`, "x.why", "it.stack.layers", `t("layers_left"`, `t("rv_layers_left"`, "e.stack",
		"x.waiting", `t("clean_when_all")`} {
		if !strings.Contains(string(js), key) {
			t.Errorf("the page does not have %s", key)
		}
	}
}
