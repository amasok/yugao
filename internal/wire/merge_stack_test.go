package wire

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// The merge of the pull requests of a GitHub stack (openspec/changes/archive/2026-12-25-stacked-prs
// design-github.md 3 章), through the real store and git and the fake GitHub, whose merges
// end when the test says so.

// stackFixture is a stack of three pull requests of the user's, #1 (feat/x, into main), #2
// (feat/y) and #3 (feat/z), each a published change, approved and its checks passed.
type stackFixture struct {
	*pubFixture
	hub *fakegithub.StackMerges
	ids []string // the changes, from the bottom
}

const stackNo = 900

func stacked(t *testing.T) *stackFixture {
	t.Helper()
	f := &stackFixture{pubFixture: published(t)}
	f.ids = []string{f.change}
	f.hub = f.fake.ServeStackMerges(f.pulls)
	for i, l := range [][2]string{{"feat/y", "feat/x"}, {"feat/z", "feat/y"}} {
		n := i + 2
		f.repo.Git("checkout", "-q", "-b", l[0], l[1])
		f.repo.Write(l[0]+".txt", "a\n")
		f.repo.Commit("add " + l[0])
		f.repo.Git("push", "-q", f.bare, l[0])
		f.pulls.Add(fakegithub.PR{Number: n, Head: l[0], Base: l[1], Title: "PR " + l[0]})
		c, err := f.s.Review.StartReview(ctx, agent, app.StartInput{Head: l[0], Base: l[1], Title: "変更 " + l[0]})
		if err != nil {
			t.Fatal(err)
		}
		f.ids = append(f.ids, string(c.ID))
		f.ready(n, l[0], l[1])
		found, err := f.s.Sync.FindLink(ctx, user, string(c.ID))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.s.Sync.LinkPR(ctx, user, found.Choices[0].Candidate); err != nil {
			t.Fatal(err)
		}
	}
	f.repo.Git("checkout", "-q", "main")
	f.ready(1, "feat/x", "main")
	for i, id := range f.ids {
		f.pulls.SetStack(i+1, &fakegithub.Stack{Number: stackNo, Size: 3, Position: i + 1, Base: "main"})
		if _, err := f.s.Sync.SyncPR(ctx, user, id, app.SyncOptions{}); err != nil {
			t.Fatal(err)
		}
	}
	return f
}

// ready makes GitHub say pull request n may be merged at the local head.
func (f *stackFixture) ready(n int, head, base string) {
	f.pulls.EditReview(n, func(r *fakegithub.ReviewData) {
		r.HeadOID, r.BaseOID, r.HeadRepo, r.Commits = f.repo.OID(head), f.repo.OID(base), "octo/hello", 1
		r.ReviewDecision, r.ChecksState = "APPROVED", "SUCCESS"
		r.MergeCommit = strings.Repeat("c", 40)
		r.Latest = []fakegithub.Review{{Author: "rev", Association: "MEMBER", State: "APPROVED"}}
	})
}

// screen is the screen to merge the layer n (1 the bottom).
func (f *stackFixture) screen(t *testing.T, n int) readmodel.MergePreview {
	t.Helper()
	pv, err := f.s.Publish.PrepareMerge(ctx, user, f.ids[n-1])
	if err != nil {
		t.Fatalf("prepare merge: %v", err)
	}
	if pv.Stack == nil {
		t.Fatal("not the merge of a stack")
	}
	return pv
}

// asked is the merge of the lowest n layers approved and asked of GitHub.
func (f *stackFixture) approveStack(t *testing.T, n int) {
	t.Helper()
	if _, err := f.s.Publish.ApproveMerge(ctx, user, f.screen(t, n)); err != nil {
		t.Fatalf("approve: %v", err)
	}
}

// rewrite writes the store from elsewhere, and opens it again.
func (f *stackFixture) rewrite(t *testing.T, q string, args ...any) {
	t.Helper()
	f.pubFixture.rewrite(t, q, args...)
	f.s = f.open(t)
}

// layerStates are the changes' states, from the bottom.
func (f *stackFixture) layerStates(t *testing.T) string {
	t.Helper()
	var out []string
	for _, id := range f.ids {
		ov, err := f.s.Query.Overview(ctx, user, id)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, ov.State)
	}
	return strings.Join(out, ",")
}

// op is the merge as the change of layer n shows it.
func (f *stackFixture) op(t *testing.T, n int) readmodel.PublishOp {
	t.Helper()
	ov, err := f.s.Query.Overview(ctx, user, f.ids[n-1])
	if err != nil {
		t.Fatal(err)
	}
	for _, o := range ov.Outbox {
		if o.Kind == "merge_pr" {
			return o
		}
	}
	t.Fatalf("layer %d shows no merge: %+v", n, ov.Outbox)
	return readmodel.PublishOp{}
}

func (f *stackFixture) wantOp(t *testing.T, state, message string) {
	t.Helper()
	for n := 1; n <= 2; n++ {
		if o := f.op(t, n); o.State != state || !strings.Contains(o.Message.String(), message) {
			t.Errorf("layer %d: %s (%q), want %s (%q)", n, o.State, o.Message, state, message)
		}
	}
}

const (
	noneIn = "published,published,published"
	twoIn  = "closed,closed,published"
)

// The screen has the layers from the bottom, those up to the one looked at chosen; the
// merge is asked once, waits while GitHub is at it, and closes each change it merged.
func TestStackMergeRoundTrip(t *testing.T) {
	t.Parallel()
	f := stacked(t)
	pv := f.screen(t, 2)
	s := pv.Stack
	if s.Number != stackNo || len(s.Layers) != 3 || s.Merging != 2 || s.Max != 3 || pv.Base != "main" || pv.Method != "SQUASH" || pv.Viewer != "me" {
		t.Fatalf("screen = %+v %+v", pv, s)
	}
	for i, l := range s.Layers {
		if l.Number != i+1 || l.ChangeID != f.ids[i] || l.Why != "" || l.ReviewDecision != "APPROVED" || l.ChecksState != "SUCCESS" || l.HeadOID != f.repo.OID(l.Head.String()) {
			t.Errorf("layer %d = %+v", i+1, l)
		}
	}
	if _, err := f.s.Publish.ApproveMerge(ctx, agent, pv); !errors.Is(err, actor.ErrUserOnly) {
		t.Fatalf("an agent approved: %v", err)
	}
	if _, err := f.s.Publish.ApproveMerge(ctx, user, pv); err != nil {
		t.Fatal(err)
	}
	res := f.send(t)
	if !slices.Equal(res.Waiting, f.ids[:2]) || len(res.Merged) != 0 || res.Stopped != "" {
		t.Fatalf("send = %+v", res)
	}
	asks := f.hub.Asks()
	if len(asks) != 1 || asks[0].Number != 2 || asks[0].SHA != f.repo.OID("feat/y") || asks[0].Method != "squash" || asks[0].Action != "direct_merge" || asks[0].Bypass {
		t.Fatalf("asked = %+v", asks)
	}
	f.wantOp(t, "waiting", "")

	// Still at it: a send looks, and asks nothing again. Another process as well.
	f.send(t)
	if res, err := f.open(t).Publish.Send(ctx); err != nil || len(res.Waiting) != 2 {
		t.Fatalf("another process: %+v, %v", res, err)
	}
	if n := f.hub.Gets(); n != 2 || f.layerStates(t) != noneIn {
		t.Errorf("%d looks, %s", n, f.layerStates(t))
	}
	f.hub.Finish()
	res = f.send(t)
	if !slices.Equal(res.Merged, f.ids[:2]) || len(res.Made) != 2 || len(res.Waiting) != 0 || res.Stopped != "" {
		t.Fatalf("send = %+v", res)
	}
	if got := f.layerStates(t); got != twoIn {
		t.Errorf("changes = %s", got)
	}
	f.wantOp(t, "done", "")
	f.send(t)
	if len(f.hub.Asks()) != 1 || len(f.pulls.Merges()) != 0 {
		t.Errorf("asked %d times, %d merges by GraphQL", len(f.hub.Asks()), len(f.pulls.Merges()))
	}
}

// Even the one at the bottom alone goes by the stack's merge, and the rest stay.
func TestStackMergeBottomAlone(t *testing.T) {
	t.Parallel()
	f := stacked(t)
	pv := f.screen(t, 3)
	if pv.Stack.Merging != 3 {
		t.Fatalf("%+v", pv.Stack)
	}
	pv.Stack.Merging = 1 // J twice
	if _, err := f.s.Publish.ApproveMerge(ctx, user, pv); err != nil {
		t.Fatal(err)
	}
	f.send(t)
	f.hub.Finish()
	if res := f.send(t); !slices.Equal(res.Merged, f.ids[:1]) {
		t.Fatalf("%+v", res)
	}
	if asks := f.hub.Asks(); len(asks) != 1 || asks[0].Number != 1 || asks[0].SHA != f.repo.OID("feat/x") {
		t.Errorf("asked %+v", asks)
	}
	if got := f.layerStates(t); got != "closed,published,published" {
		t.Errorf("changes = %s", got)
	}
}

// The layers under the one looked at must be the user's and in yugao; one not ready keeps
// those from it up out.
func TestStackMergeScreenRefuses(t *testing.T) {
	t.Parallel()
	refused := func(t *testing.T, f *stackFixture, n int, want ...string) {
		t.Helper()
		_, err := f.s.Publish.PrepareMerge(ctx, user, f.ids[n-1])
		msg := i18n.Message(i18n.Ja, err)
		for _, w := range want {
			if err == nil || !strings.Contains(msg, w) {
				t.Errorf("%q does not say %q", msg, w)
			}
		}
	}
	t.Run("another's below", func(t *testing.T) {
		t.Parallel()
		f := stacked(t)
		f.pulls.EditPull(1, func(p *fakegithub.PR) { p.AuthorID, p.AuthorLogin = "U_octocat", "octocat" })
		refused(t, f, 2, "#1", "octocat", "GitHub で merge します")
	})
	t.Run("not in yugao below", func(t *testing.T) {
		t.Parallel()
		f := stacked(t)
		f.rewrite(t, `UPDATE changes SET pr_link_sig = NULL WHERE id = ?`, f.ids[0])
		refused(t, f, 2, "#1", "先に yugao で開きます")
	})
	t.Run("the bottom not ready", func(t *testing.T) {
		t.Parallel()
		f := stacked(t)
		f.pulls.EditReview(1, func(r *fakegithub.ReviewData) { r.ReviewDecision = "CHANGES_REQUESTED" })
		refused(t, f, 2, "#1", "変更の依頼が残っています")
	})
	t.Run("one between not ready", func(t *testing.T) {
		t.Parallel()
		f := stacked(t)
		f.pulls.EditReview(2, func(r *fakegithub.ReviewData) { r.ReviewDecision = "CHANGES_REQUESTED" })
		pv := f.screen(t, 3)
		s := pv.Stack
		if s.Merging != 1 || s.Max != 1 || !strings.Contains(s.Layers[1].Why.String(), "変更の依頼") || s.Layers[2].Why == "" {
			t.Fatalf("%+v", s)
		}
		s.Merging = 2
		if _, err := f.s.Publish.ApproveMerge(ctx, user, pv); !errors.Is(err, app.ErrChanged) {
			t.Errorf("approved a layer not ready: %v", err)
		}
	})
	// GitHub says of each that it can be merged, and then merges none of them.
	t.Run("not on the head below", func(t *testing.T) {
		t.Parallel()
		f := stacked(t)
		f.repo.Git("checkout", "-q", "feat/x")
		f.repo.Write("fix.txt", "a\n")
		f.repo.Commit("fix the lowest")
		f.repo.Git("push", "-q", f.bare, "feat/x")
		f.ready(1, "feat/x", "main")
		pv := f.screen(t, 2)
		s := pv.Stack
		if s.Merging != 1 || s.Max != 1 || !strings.Contains(s.Layers[1].Why.String(), "下の #1 の今の先頭の上に載っていません") || s.Layers[2].Why == "" {
			t.Fatalf("%+v", s)
		}
		s.Merging = 2
		if _, err := f.s.Publish.ApproveMerge(ctx, user, pv); !errors.Is(err, app.ErrChanged) {
			t.Errorf("approved a layer not on the one below: %v", err)
		}
		// Stacked again, it can go in; the one above it is left behind in its turn.
		f.repo.Git("rebase", "-q", "feat/x", "feat/y")
		f.repo.Git("push", "-q", "--force", f.bare, "feat/y")
		f.ready(2, "feat/y", "feat/x")
		if s := f.screen(t, 2).Stack; s.Merging != 2 || s.Max != 2 || !strings.Contains(s.Layers[2].Why.String(), "下の #2 の") {
			t.Errorf("stacked again: %+v", s)
		}
	})
	t.Run("another's above", func(t *testing.T) {
		t.Parallel()
		f := stacked(t)
		f.pulls.EditPull(3, func(p *fakegithub.PR) { p.AuthorID, p.AuthorLogin = "U_octocat", "octocat" })
		s := f.screen(t, 1).Stack
		if s.Merging != 1 || s.Max != 2 || !strings.Contains(s.Layers[2].Why.String(), "octocat") {
			t.Fatalf("%+v", s)
		}
	})
}

// What the screen showed is compared again as it is approved, layer by layer.
func TestStackMergeApprovalCompares(t *testing.T) {
	t.Parallel()
	f := stacked(t)
	for name, edit := range map[string]func(s *readmodel.MergeStack){
		"another head":     func(s *readmodel.MergeStack) { s.Layers[0].HeadOID = strings.Repeat("d", 40) },
		"another branch":   func(s *readmodel.MergeStack) { s.Layers[0].Head = "feat/z" },
		"another change":   func(s *readmodel.MergeStack) { s.Layers[0].ChangeID = f.ids[2] },
		"another number":   func(s *readmodel.MergeStack) { s.Layers[0].Number = 3 },
		"another node":     func(s *readmodel.MergeStack) { s.Layers[0].PRNodeID = "PR_3" },
		"the bottom left":  func(s *readmodel.MergeStack) { s.Layers, s.Max, s.Merging = s.Layers[1:], 1, 1 },
		"another order":    func(s *readmodel.MergeStack) { s.Layers[0], s.Layers[1] = s.Layers[1], s.Layers[0] },
		"none":             func(s *readmodel.MergeStack) { s.Merging = 0 },
		"more than ready":  func(s *readmodel.MergeStack) { s.Merging = 4 },
		"a change not one": func(s *readmodel.MergeStack) { s.Layers[0].ChangeID = "x" },
	} {
		pv := f.screen(t, 2)
		edit(pv.Stack)
		if _, err := f.s.Publish.ApproveMerge(ctx, user, pv); !errors.Is(err, app.ErrChanged) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if res := f.send(t); len(f.hub.Asks()) != 0 || res.Sent != 0 {
		t.Errorf("asked %+v", f.hub.Asks())
	}
}

// Approved, and then something is not as it was: nothing is asked of GitHub.
func TestStackMergeMovedAfterApproval(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct {
		move  func(t *testing.T, f *stackFixture)
		state string
		says  string
	}{
		"pushed to the layer below": {func(_ *testing.T, f *stackFixture) {
			f.pulls.EditReview(1, func(r *fakegithub.ReviewData) { r.HeadOID = strings.Repeat("d", 40) })
		}, "held", "#1"},
		"the local branch below moved": {func(_ *testing.T, f *stackFixture) {
			f.repo.Git("update-ref", "refs/heads/feat/x", f.repo.OID("main"))
		}, "held", "承認したあとに内容が変わりました"},
		"another order": {func(_ *testing.T, f *stackFixture) {
			f.pulls.EditPull(1, func(p *fakegithub.PR) { p.Stack.Position = 2 })
			f.pulls.EditPull(2, func(p *fakegithub.PR) { p.Stack.Position = 1 })
		}, "held", "stack の並び"},
		"out of the stack": {func(_ *testing.T, f *stackFixture) { f.pulls.SetStack(2, nil) }, "held", "stack の並び"},
		"the one below closed": {func(_ *testing.T, f *stackFixture) {
			f.pulls.SetState(1, "CLOSED")
		}, "held", "#1"},
		"the one below a draft": {func(_ *testing.T, f *stackFixture) {
			f.pulls.EditPull(1, func(p *fakegithub.PR) { p.Draft = true })
		}, "held", "draft"},
		"the base below changed": {func(_ *testing.T, f *stackFixture) {
			f.pulls.EditPull(1, func(p *fakegithub.PR) { p.Base = "develop" })
		}, "discarded", ""},
		"another account": {func(_ *testing.T, f *stackFixture) { f.pulls.SetViewer("U_you", "you") }, "held", "アカウント"},
		"the rows of the layers": {func(t *testing.T, f *stackFixture) {
			f.rewrite(t, `DELETE FROM outbox_layers WHERE position = 1`)
		}, "held", ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := stacked(t)
			f.approveStack(t, 2)
			tt.move(t, f)
			f.send(t)
			o := f.op(t, 2)
			if o.State != tt.state || !strings.Contains(o.Message.String(), tt.says) {
				t.Errorf("%s (%q), want %s (%q)", o.State, o.Message, tt.state, tt.says)
			}
			if n := len(f.hub.Asks()); n != 0 {
				t.Errorf("asked %d times", n)
			}
			if got := f.layerStates(t); got != noneIn {
				t.Errorf("changes = %s", got)
			}
		})
	}
}

// The answer to the asking was lost. The next send looks first: all in is done, and still
// going is taken over by GitHub's 409, never asked for as another merge.
func TestStackMergeAnswerLost(t *testing.T) {
	t.Parallel()
	t.Run("merged meanwhile", func(t *testing.T) {
		t.Parallel()
		f := stacked(t)
		f.approveStack(t, 2)
		f.hub.NextAsk(fakegithub.StackFault{Cut: true})
		f.send(t)
		if s := f.op(t, 1).State; s != "pending" {
			t.Fatalf("after the cut: %s", s)
		}
		f.hub.Finish()
		if res := f.send(t); !slices.Equal(res.Merged, f.ids[:2]) || len(f.hub.Asks()) != 1 {
			t.Errorf("%+v, asked %d times", res, len(f.hub.Asks()))
		}
	})
	t.Run("still going", func(t *testing.T) {
		t.Parallel()
		f := stacked(t)
		f.approveStack(t, 2)
		f.hub.NextAsk(fakegithub.StackFault{Cut: true})
		f.send(t)
		f.send(t)
		f.wantOp(t, "waiting", "")
		asks := f.hub.Asks()
		if len(asks) != 2 || asks[1].Existing == "" {
			t.Fatalf("asks = %+v", asks)
		}
		f.hub.Finish()
		f.send(t)
		if got := f.layerStates(t); got != twoIn {
			t.Errorf("changes = %s", got)
		}
	})
}

// A 409 naming a request that is not the approved one is not taken over: not another
// head's, method's or action's, and never one that bypasses the rules.
func TestStackMergeOthersRequest(t *testing.T) {
	t.Parallel()
	for name, edit := range map[string]func(d map[string]any){
		"another head":       func(d map[string]any) { d["expected_head_sha"] = strings.Repeat("d", 40) },
		"another method":     func(d map[string]any) { d["merge_method"] = "rebase" },
		"another action":     func(d map[string]any) { d["merge_action"] = "merge_queue" },
		"bypasses the rules": func(d map[string]any) { d["bypass_rules"] = true },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := stacked(t)
			f.approveStack(t, 2)
			d := map[string]any{"message": "Merge in progress", "uuid": "0a1b2c3d-0000-4000-8000-000000000009", "merge_method": "squash",
				"merge_action": "direct_merge", "expected_head_sha": f.repo.OID("feat/y"), "bypass_rules": false}
			edit(d)
			f.hub.NextAsk(fakegithub.StackFault{Details: d})
			f.send(t)
			f.wantOp(t, "failed", "ほかの merge の依頼")
			if f.hub.Gets() != 0 || f.layerStates(t) != noneIn {
				t.Errorf("%d looks, %s", f.hub.Gets(), f.layerStates(t))
			}
		})
	}
}

// GitHub refuses the asking, or says the merge failed: failed, and no change is closed.
func TestStackMergeFails(t *testing.T) {
	t.Parallel()
	t.Run("refused", func(t *testing.T) {
		t.Parallel()
		f := stacked(t)
		f.approveStack(t, 2)
		f.pulls.EditReview(2, func(r *fakegithub.ReviewData) { r.MergeRefusal = "Required status check\x1b]52;c;aGk=\x07‮" })
		f.send(t)
		f.wantOp(t, "failed", "Required status check")
		if m := f.op(t, 1).Message.String(); strings.ContainsAny(m, "\x1b\x07‮") {
			t.Errorf("%q", m)
		}
	})
	t.Run("failed", func(t *testing.T) {
		t.Parallel()
		f := stacked(t)
		f.approveStack(t, 2)
		f.send(t)
		f.hub.FailMerge("Merge conflict")
		if res := f.send(t); len(res.Merged) != 0 || !strings.Contains(res.Stopped, "1 枚も入っていません") {
			t.Errorf("%+v", res)
		}
		f.wantOp(t, "failed", "Merge conflict")
		if got := f.layerStates(t); got != noneIn {
			t.Errorf("changes = %s", got)
		}
		// Each layer may be approved again: the failed one is thrown away.
		if pv := f.screen(t, 1); pv.Stack.Max != 3 || !pv.Stack.Layers[0].Reapprove {
			t.Errorf("%+v", pv.Stack)
		}
	})
	t.Run("said to have failed, but in", func(t *testing.T) {
		t.Parallel()
		f := stacked(t)
		f.approveStack(t, 2)
		f.send(t)
		f.hub.FailMerge("x")
		f.pulls.MergeStack(2)
		if res := f.send(t); !slices.Equal(res.Merged, f.ids[:2]) {
			t.Errorf("%+v", res)
		}
	})
	t.Run("said to be merged, but not in", func(t *testing.T) {
		t.Parallel()
		f := stacked(t)
		f.approveStack(t, 2)
		f.send(t)
		f.hub.NextGet(fakegithub.StackFault{Body: `{"status":"merged","details":{"message":"ok","sha":"` + strings.Repeat("c", 40) + `"}}`})
		f.send(t)
		f.wantOp(t, "waiting", "")
		if got := f.layerStates(t); got != noneIn {
			t.Errorf("changes = %s", got)
		}
	})
}

// GitHub no longer knows the request (24 hours): the pull requests say what became of it.
// The merge's row is made old, as time does.
func TestStackMergeForgotten(t *testing.T) {
	t.Parallel()
	forgotten := func(t *testing.T) *stackFixture {
		f := stacked(t)
		f.approveStack(t, 2)
		f.send(t)
		f.hub.Forget()
		f.rewrite(t, `UPDATE outbox SET updated_at = '2026-12-01T00:00:00.000000000Z' WHERE state = 'waiting'`)
		return f
	}
	t.Run("all in", func(t *testing.T) {
		t.Parallel()
		f := forgotten(t)
		f.pulls.MergeStack(2)
		f.send(t)
		f.wantOp(t, "done", "")
		if got := f.layerStates(t); got != twoIn {
			t.Errorf("changes = %s", got)
		}
	})
	t.Run("none in", func(t *testing.T) {
		t.Parallel()
		f := forgotten(t)
		f.send(t)
		f.wantOp(t, "failed", "1 枚も入っていません")
		if got := f.layerStates(t); got != noneIn {
			t.Errorf("changes = %s", got)
		}
	})
	t.Run("a part in", func(t *testing.T) {
		t.Parallel()
		f := forgotten(t)
		f.pulls.SetState(1, "MERGED")
		if res := f.send(t); !slices.Equal(res.Merged, f.ids[:1]) || !strings.Contains(res.Stopped, "#2 は入っていません") || res.StoppedElse != "" ||
			len(res.Stops) != 1 || res.Stops[0].Why != res.Stopped || !slices.Equal(res.Stops[0].Changes, f.ids[:2]) {
			t.Errorf("%+v", res)
		}
		if got := f.layerStates(t); got != "closed,published,published" {
			t.Errorf("changes = %s", got)
		}
		if o := f.op(t, 2); o.State != "failed" {
			t.Errorf("%+v", o)
		}
	})
	t.Run("just asked", func(t *testing.T) {
		t.Parallel()
		f := stacked(t)
		f.approveStack(t, 2)
		f.send(t)
		f.hub.Forget()
		f.send(t)
		f.wantOp(t, "waiting", "")
	})
}

// In GitHub's merge queue: it waits, with words, until the pull requests are in.
func TestStackMergeQueued(t *testing.T) {
	t.Parallel()
	f := stacked(t)
	f.approveStack(t, 2)
	f.hub.NextAsk(fakegithub.StackFault{Enqueue: true})
	if res := f.send(t); len(res.Waiting) != 2 || res.Stopped != "" {
		t.Fatalf("%+v", res)
	}
	f.wantOp(t, "waiting", "merge queue")
	f.pulls.EditPull(2, func(p *fakegithub.PR) { p.Stack.Queued = true })
	f.rewrite(t, `UPDATE outbox SET updated_at = '2026-12-01T00:00:00.000000000Z' WHERE state = 'waiting'`)
	f.send(t)
	f.wantOp(t, "waiting", "merge queue")
	f.pulls.MergeStack(2)
	if res := f.send(t); !slices.Equal(res.Merged, f.ids[:2]) {
		t.Errorf("%+v", res)
	}
}

// Another head than the approved one went in below (GitHub holds the top's alone): the
// changes are closed, and it is said, for as long as the operation is read.
func TestStackMergeOtherHeadIn(t *testing.T) {
	t.Parallel()
	f := stacked(t)
	f.approveStack(t, 2)
	f.send(t)
	f.pulls.EditReview(1, func(r *fakegithub.ReviewData) { r.HeadOID = strings.Repeat("d", 40) })
	f.hub.Finish()
	f.send(t)
	if got := f.layerStates(t); got != twoIn {
		t.Errorf("changes = %s", got)
	}
	want := "#1 は、承認した " + f.repo.OID("feat/x")[:7] + " ではなく ddddddd が入りました"
	if o := f.op(t, 1); !strings.Contains(o.Warning.String(), want) {
		t.Errorf("warning = %q, want %q", o.Warning, want)
	}
}

// What cannot be read leaves the merge waiting, whatever could not be: it is never taken
// for failed, and never asked again.
func TestStackMergeUnreadable(t *testing.T) {
	t.Parallel()
	for name, fault := range map[string]fakegithub.StackFault{
		"a 500":             {Status: 500, Message: "boom"},
		"a 401":             {Status: 401, Message: "Bad credentials"},
		"no JSON":           {Body: "<html>"},
		"an unknown word":   {Body: `{"status":"resting","details":{}}`},
		"a cut":             {Cut: true},
		"sent to elsewhere": {Redirect: "https://example.com/x"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := stacked(t)
			f.approveStack(t, 2)
			f.send(t)
			f.hub.NextGet(fault)
			f.send(t)
			f.wantOp(t, "waiting", "")
			f.hub.Finish()
			f.send(t)
			if got := f.layerStates(t); got != twoIn || len(f.hub.Asks()) != 1 {
				t.Errorf("changes = %s, asked %d times", got, len(f.hub.Asks()))
			}
		})
	}
}

// While GitHub is at it, no change of its layers takes another approval, is closed, or
// throws the merge away; another change is sent to as ever.
func TestStackMergeWaitingHoldsItsLayers(t *testing.T) {
	t.Parallel()
	f := stacked(t)
	pv := f.screen(t, 1)
	f.approveStack(t, 2)
	f.send(t)
	for n, id := range f.ids[:2] {
		if _, err := f.s.Publish.PrepareRespond(ctx, user, id, false); !errors.Is(err, app.ErrUnfinished) {
			t.Errorf("layer %d: respond: %v", n+1, err)
		}
		if _, err := f.s.Publish.PrepareMerge(ctx, user, id); err == nil {
			t.Errorf("layer %d: the merge screen opened", n+1)
		}
		if err := f.s.Review.Close(ctx, user, id); !errors.Is(err, app.ErrUnfinished) {
			t.Errorf("layer %d: closed: %v", n+1, err)
		}
		if err := f.s.Publish.Discard(ctx, user, id); !errors.Is(err, app.ErrNothingToDiscard) {
			t.Errorf("layer %d: discarded: %v", n+1, err)
		}
		if err := f.s.Publish.Retry(ctx, user, id); !errors.Is(err, app.ErrNothingToRetry) {
			t.Errorf("layer %d: sent again: %v", n+1, err)
		}
	}
	if _, err := f.s.Publish.ApproveMerge(ctx, user, pv); err == nil {
		t.Error("an earlier screen of the bottom was approved")
	}
	f.wantOp(t, "waiting", "")
	if _, err := f.s.Publish.PrepareRespond(ctx, user, f.ids[2], false); errors.Is(err, app.ErrUnfinished) {
		t.Errorf("the layer above is held too: %v", err)
	}
	if len(f.hub.Asks()) != 1 {
		t.Errorf("asked %d times", len(f.hub.Asks()))
	}
}

// The pull requests are gone and so is the request: held, so that the user can throw it
// away and close the changes.
func TestStackMergeGone(t *testing.T) {
	t.Parallel()
	f := stacked(t)
	f.approveStack(t, 2)
	f.send(t)
	f.hub.Forget()
	f.rewrite(t, `UPDATE outbox SET updated_at = '2026-12-01T00:00:00.000000000Z' WHERE state = 'waiting'`)
	f.pulls.EditPull(1, func(p *fakegithub.PR) { p.ID = "PR_elsewhere" })
	f.send(t)
	f.wantOp(t, "held", "読めません")
	if err := f.s.Publish.Discard(ctx, user, f.ids[0]); err != nil {
		t.Fatal(err)
	}
	f.wantOp(t, "discarded", "")
}

// A row written from elsewhere asks nothing after a request of its own choosing: the
// reference must be one, and a changed payload is held.
func TestStackMergeForgedRows(t *testing.T) {
	t.Parallel()
	f := stacked(t)
	f.approveStack(t, 2)
	f.send(t)
	f.rewrite(t, `UPDATE outbox SET request_ref = '../../../../user' WHERE state = 'waiting'`)
	f.send(t)
	f.wantOp(t, "waiting", "")
	if f.hub.Gets() != 0 {
		t.Errorf("%d looks with a reference that is none", f.hub.Gets())
	}
	f.rewrite(t, `UPDATE outbox SET payload = replace(payload, '"feat/x"', '"feat/w"') WHERE state = 'waiting'`)
	f.send(t)
	if o := f.op(t, 2); o.State != "held" {
		t.Errorf("%+v", o)
	}
	if got := f.layerStates(t); got != noneIn {
		t.Errorf("changes = %s", got)
	}
}

// The browser's screen has every layer, and what its passkey's check is of changes with the
// layers picked, named by the change the screen is of whichever is on top.
func TestStackMergeInTheBrowser(t *testing.T) {
	t.Parallel()
	f := stacked(t)
	seen := map[string]bool{}
	for _, n := range []int{0, 1, 3} {
		s, err := f.s.Publish.WebScreenAgain(ctx, actor.UserWeb, f.ids[1], readmodel.ScreenMerge, app.WebPicks{Layers: n})
		if err != nil || !s.Screen.Opens || s.Screen.Choices == nil || s.Screen.Choices.Stack == nil {
			t.Fatalf("%d: %+v, %v", n, s.Screen, err)
		}
		want := n
		if n == 0 {
			want = 2 // up to the one it was opened on
		}
		if st := s.Screen.Choices.Stack; st.Merging != want || st.Max != 3 || len(st.Layers) != 3 || st.Layers[2].Title != "PR feat/z" ||
			st.Layers[0].HeadOID != f.repo.OID("feat/x") || len(st.Layers[0].Approvers) != 1 {
			t.Errorf("%d: %+v", n, st)
		}
		item, err := f.s.Publish.ApprovalDigests(ctx, actor.UserWeb, s.Preview)
		if err != nil || item.Change != f.ids[1] || item.Kind != readmodel.ScreenMerge || seen[item.Fingerprint] {
			t.Errorf("%d: %+v, %v", n, item, err)
		}
		seen[item.Fingerprint] = true
	}
	// One that may not go in (GitHub says so now) makes no screen of the picks.
	f.pulls.EditReview(3, func(r *fakegithub.ReviewData) { r.ReviewDecision = "CHANGES_REQUESTED"; r.MergeState = "BLOCKED" })
	s, err := f.s.Publish.WebScreenAgain(ctx, actor.UserWeb, f.ids[1], readmodel.ScreenMerge, app.WebPicks{Layers: 3})
	if err != nil || s.Screen.Opens || s.Preview != nil {
		t.Errorf("one not ready: %+v, %v", s.Screen, err)
	}
}

// A failed merge whose signature is not this host's, of a layer other than the screen's own,
// is not the browser's to approve again.
func TestStackMergeHeldOfALayer(t *testing.T) {
	t.Parallel()
	f := stacked(t)
	f.approveStack(t, 1)
	f.rewrite(t, `UPDATE outbox SET state = 'held', signature = 'x' WHERE state = 'pending'`)
	s, err := f.s.Publish.WebScreenAgain(ctx, actor.UserWeb, f.ids[1], readmodel.ScreenMerge, app.WebPicks{})
	if err != nil || !s.Screen.Opens || !s.SignatureHeld {
		t.Errorf("%+v held %v, %v", s.Screen, s.SignatureHeld, err)
	}
}

// SyncAbove reads the pull requests on the branch of one merged, and no other.
func TestSyncAbove(t *testing.T) {
	t.Parallel()
	f := stacked(t)
	if err := f.s.Publish.SyncAbove(ctx, user); !errors.Is(err, app.ErrWebOnly) {
		t.Errorf("the TUI's: %v", err)
	}
	read := func() string {
		ov, err := f.s.Query.Overview(ctx, user, f.ids[2])
		if err != nil {
			t.Fatal(err)
		}
		if ov.BaseMoved == nil {
			return ""
		}
		return ov.BaseMoved.To.String()
	}
	f.pulls.SetBase(3, "main")
	if err := f.s.Publish.SyncAbove(ctx, actor.UserWeb); err != nil || read() != "" {
		t.Errorf("before the merge: %v, %q", err, read())
	}
	f.pulls.SetBase(3, "feat/y")
	f.approveStack(t, 2)
	f.send(t)
	f.hub.Finish()
	f.send(t)
	if err := f.s.Publish.SyncAbove(ctx, actor.UserWeb); err != nil || read() != "main" {
		t.Errorf("after it: %v, %q", err, read())
	}
}

// Approved once with another choice of layers, the fingerprint is another.
func TestStackMergeDigestOfLayers(t *testing.T) {
	t.Parallel()
	f := stacked(t)
	seen := map[string]bool{}
	for n := 1; n <= 3; n++ {
		pv := f.screen(t, 3)
		pv.Stack.Merging = n
		ops, err := f.s.Publish.ApproveMerge(ctx, user, pv)
		if err != nil {
			t.Fatal(err)
		}
		if len(ops) != 1 || ops[0].ChangeID != f.ids[n-1] || len(ops[0].Merge.Layers) != n || seen[ops[0].Digest] {
			t.Errorf("%d layers: %+v", n, ops)
		}
		seen[ops[0].Digest] = true
		f.rewrite(t, `UPDATE outbox SET state = 'held' WHERE state = 'pending'`)
	}
}
