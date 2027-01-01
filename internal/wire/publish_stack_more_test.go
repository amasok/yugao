package wire

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// More of the publishing of several layers by one approval (openspec/changes/archive/2026-12-25-stacked-prs
// design-github.md 4 章): branches off a stack, an approval that stopped and what is left
// of it, and what GitHub shows when it is sent again.

// branchOff adds a change on feat/y beside feat/z, and gives its place as a layer.
func (f *layersFixture) branchOff(t *testing.T, commit bool) int {
	t.Helper()
	f.repo.Git("checkout", "-q", "-b", "feat/z2", "feat/y")
	f.repo.Write("z2.txt", "a\n")
	f.repo.Commit("add z2")
	c, err := f.s.Review.StartReview(ctx, agent, app.StartInput{Head: "feat/z2", Base: "feat/y", Title: "変更 feat/z2"})
	if err != nil {
		t.Fatal(err)
	}
	f.repo.Git("checkout", "-q", "main")
	if !commit {
		f.repo.Git("branch", "-f", "feat/z2", "feat/y")
	}
	f.ids = append(f.ids, string(c.ID))
	return len(f.ids)
}

func (f *layersFixture) retry(t *testing.T, n int) {
	t.Helper()
	if err := f.s.Publish.Retry(ctx, user, f.ids[n-1]); err != nil {
		t.Fatal(err)
	}
}

// lockConfig keeps git from writing the repository's config, until what it gives is called.
func (f *layersFixture) lockConfig(t *testing.T) (open func()) {
	t.Helper()
	lock := filepath.Join(f.repo.Dir, ".git", "config.lock")
	if err := os.WriteFile(lock, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	return func() {
		if err := os.Remove(lock); err != nil {
			t.Fatal(err)
		}
	}
}

// A layer that branches off a stack goes with all that is under it, down to the trunk (M2).
func TestPublishLayersBranchOff(t *testing.T) {
	t.Parallel()
	t.Run("all here", func(t *testing.T) {
		t.Parallel()
		f := newLayers(t)
		n := f.branchOff(t, true)
		if s := f.screenOf(t, n, false).Stack; s == nil || len(s.Layers) != 3 || s.Trunk != "main" || !s.Stack || s.Layers[0].ChangeID != f.ids[0] {
			t.Fatalf("stack = %+v", s)
		}
		f.approveLayers(t, n, nil)
		if res := f.send(t); res.Stopped != "" || res.InStack != 3 {
			t.Fatalf("send = %+v", res)
		}
		if got := f.made(); got != "#1 x>main #2 y>x #3 z2>y" {
			t.Errorf("made %s", got)
		}
	})
	t.Run("over a pull request", func(t *testing.T) {
		t.Parallel()
		f := layersOn(t, published(t))
		n := f.branchOff(t, true)
		s := f.screenOf(t, n, false).Stack
		if s == nil || len(s.Layers) != 2 || s.Trunk != "main" || !s.CanStack || len(s.With) != 1 || s.With[0].Number != 1 {
			t.Fatalf("stack = %+v", s)
		}
		f.approveLayers(t, n, nil)
		if res := f.send(t); res.Stopped != "" || res.InStack != 3 {
			t.Fatalf("send = %+v", res)
		}
	})
}

// A layer with no commit of its own over the one below is not published, and says which (L3).
func TestPublishLayersNothingOver(t *testing.T) {
	t.Parallel()
	f := newLayers(t)
	n := f.branchOff(t, false)
	_, err := f.s.Publish.Prepare(ctx, user, f.ids[n-1], false)
	if err == nil || !strings.Contains(i18n.Message(i18n.Ja, err), "feat/z2 に、下の feat/y より先のコミットがありません") {
		t.Errorf("err = %v", err)
	}
	if got := app.ForLog(i18n.Ja, err).String(); got != "下の段より先のコミットがない段があります" {
		t.Errorf("logged %q", got)
	}
}

// What stops the layers names their branches on the screen, and not in a server's log.
func TestPublishLayersLogNoBranches(t *testing.T) {
	t.Parallel()
	refused := func(t *testing.T, f *layersFixture, words, logs string) {
		t.Helper()
		_, err := f.s.Publish.Prepare(ctx, user, f.ids[1], false)
		if err == nil || !strings.Contains(i18n.Message(i18n.Ja, err), words) {
			t.Fatalf("shown %v, want %q", err, words)
		}
		if got := app.ForLog(i18n.Ja, err).String(); got != logs {
			t.Errorf("logged %q, want %q", got, logs)
		}
	}
	t.Run("not on the one below", func(t *testing.T) {
		t.Parallel()
		f := newLayers(t)
		f.repo.Git("checkout", "-q", "feat/x")
		f.repo.Write("more.txt", "a\n")
		f.repo.Commit("more of x")
		refused(t, f, "feat/y が、下の feat/x の今の先頭の上にありません", "下の段の今の先頭の上にない段があります")
	})
	t.Run("the one below stopped", func(t *testing.T) {
		t.Parallel()
		f := newLayers(t)
		f.repo.Git("update-ref", "-d", "refs/remotes/origin/main")
		why := i18n.Message(i18n.Ja, app.ErrNoTrackingBase)
		refused(t, f, "feat/x: "+why+" (origin/main)", why)
	})
	t.Run("the one below the agent's turn", func(t *testing.T) {
		t.Parallel()
		f := newLayers(t)
		if _, err := f.s.Review.AddComment(ctx, user, app.CommentInput{Change: f.ids[0], Body: "直して"}); err != nil {
			t.Fatal(err)
		}
		if _, err := f.s.Review.HandOff(ctx, user, f.ids[0]); err != nil {
			t.Fatal(err)
		}
		why := i18n.Message(i18n.Ja, app.ErrAgentTurnPublish)
		refused(t, f, "feat/x: "+why, why)
	})
}

// oneLeft is f with feat/x made and feat/y stopped and changed since: held, to approve again.
func oneLeft(t *testing.T, f *layersFixture, n int, branch string) {
	t.Helper()
	f.refusePush(t, branch)
	f.send(t)
	f.allowPush(t)
	title := "べつの題"
	if _, err := f.s.Review.UpdateDescription(ctx, user, "", f.ids[n-1], &title, nil); err != nil {
		t.Fatal(err)
	}
	f.retry(t, n)
	f.send(t)
	if o := f.opOf(t, n); o.State != "held" {
		t.Fatalf("op = %+v", o)
	}
}

// One layer left of an approval with a stack: approved again it is put in the stack with
// those made, unless the user takes it off (M3).
func TestPublishLayersOneLeft(t *testing.T) {
	t.Parallel()
	t.Run("a new stack", func(t *testing.T) {
		t.Parallel()
		f := newLayers(t)
		f.approveLayers(t, 2, nil)
		oneLeft(t, f, 2, "feat/y")
		pv := f.screenOf(t, 2, true)
		if s := pv.Stack; s == nil || len(s.Layers) != 1 || !s.Stack || s.AddTo != 0 || len(s.With) != 1 || s.With[0].Number != 1 || s.Size != 2 || !pv.Reapprove {
			t.Fatalf("stack = %+v", s)
		}
		if _, err := f.s.approvePublish(ctx, user, app.ApproveInputOf(pv)); err != nil {
			t.Fatal(err)
		}
		if res := f.send(t); res.Stopped != "" || res.InStack != 2 {
			t.Fatalf("send = %+v", res)
		}
		if asks := f.hub.Asks(); len(asks) != 1 || !slices.Equal(asks[0].Pulls, []int{1, 2}) || f.made() != "#1 x>main #2 y>x" {
			t.Errorf("made %s, asked %+v", f.made(), asks)
		}
	})
	t.Run("taken off", func(t *testing.T) {
		t.Parallel()
		f := newLayers(t)
		f.approveLayers(t, 2, nil)
		oneLeft(t, f, 2, "feat/y")
		pv := f.screenOf(t, 2, true)
		pv.Stack.Stack = false
		in := app.ApproveInputOf(pv)
		if len(in.Layers) != 0 {
			t.Fatalf("not a publish_pr: %+v", in)
		}
		if _, err := f.s.approvePublish(ctx, user, in); err != nil {
			t.Fatal(err)
		}
		if res := f.send(t); res.Stopped != "" || len(f.hub.Asks()) != 0 || f.made() != "#1 x>main #2 y>x" {
			t.Fatalf("send = %+v, made %s, asked %+v", res, f.made(), f.hub.Asks())
		}
	})
	t.Run("never stacked", func(t *testing.T) {
		t.Parallel()
		f := newLayers(t)
		f.approveLayers(t, 2, func(pv *readmodel.PublishPreview) { pv.Stack.Stack = false })
		oneLeft(t, f, 2, "feat/y")
		if pv := f.screenOf(t, 2, true); pv.Stack != nil || !pv.Reapprove {
			t.Fatalf("stack = %+v", pv.Stack)
		}
	})
	t.Run("on a stack there", func(t *testing.T) {
		t.Parallel()
		f := layersOn(t, published(t))
		f.pulls.Add(fakegithub.PR{Number: 40, Head: "low", Base: "main", Title: "low"})
		f.pulls.SetStack(40, &fakegithub.Stack{Number: 9, Size: 2, Position: 1, Base: "main"})
		f.pulls.SetStack(1, &fakegithub.Stack{Number: 9, Size: 2, Position: 2, Base: "main"})
		f.approveLayers(t, 3, nil)
		oneLeft(t, f, 3, "feat/z")
		pv := f.screenOf(t, 3, true)
		s := pv.Stack
		if s == nil || len(s.Layers) != 1 || !s.Stack || s.AddTo != 9 || s.Size != 4 || len(s.With) != 2 || s.With[0].Number != 1 {
			t.Fatalf("stack = %+v", s)
		}
		middle := s.With[1].Number
		if _, err := f.s.approvePublish(ctx, user, app.ApproveInputOf(pv)); err != nil {
			t.Fatal(err)
		}
		res := f.send(t)
		if res.Stopped != "" {
			t.Fatalf("send = %+v", res)
		}
		if asks := f.hub.Asks(); len(asks) != 1 || asks[0].AddTo != 9 || !slices.Equal(asks[0].Pulls, []int{middle, res.PRNumber}) {
			t.Errorf("asked %+v", asks)
		}
	})
	t.Run("no stack there any more", func(t *testing.T) {
		t.Parallel()
		f := newLayers(t)
		f.approveLayers(t, 2, nil)
		oneLeft(t, f, 2, "feat/y")
		f.rewrite(t, `UPDATE changes SET pr_link_sig = NULL WHERE id = ?`, f.ids[0])
		f.s = f.open(t)
		pv := f.screenOf(t, 2, true)
		var said []string
		for _, w := range pv.Warnings {
			said = append(said, w.String())
		}
		if pv.Stack != nil || !strings.Contains(strings.Join(said, "\n"), "#1") {
			t.Errorf("stack = %+v, says %q", pv.Stack, said)
		}
	})
}

// What was sent of a layer is known once its pull request is made, also when the rest of
// the approval stopped or was thrown away (M4).
func TestPublishLayersSentKnown(t *testing.T) {
	t.Parallel()
	sent := func(t *testing.T, f *layersFixture, want ...bool) {
		t.Helper()
		for i, w := range want {
			ov, err := f.s.Query.Overview(ctx, user, f.ids[i])
			if err != nil {
				t.Fatal(err)
			}
			oid := ""
			if w {
				oid = f.repo.OID([]string{"feat/x", "feat/y", "feat/z"}[i])
			}
			if ov.SentOID != oid {
				t.Errorf("layer %d: sent %q, want %q", i+1, ov.SentOID, oid)
			}
			if _, err := f.s.Query.DiffRange(ctx, user, app.DiffInput{Change: f.ids[i], Range: app.RangeSent}); w && err != nil {
				t.Errorf("layer %d: the diff since: %v", i+1, err)
			}
		}
	}
	t.Run("stopped halfway", func(t *testing.T) {
		t.Parallel()
		f := newLayers(t)
		f.approveLayers(t, 3, nil)
		f.refusePush(t, "feat/y")
		f.send(t)
		sent(t, f, true, false, false)
	})
	t.Run("the stack thrown away", func(t *testing.T) {
		t.Parallel()
		f := newLayers(t)
		f.approveLayers(t, 2, nil)
		f.hub.Next(fakegithub.StackFault{Status: 422, Message: "no"})
		f.send(t)
		sent(t, f, true, true, false)
		if err := f.s.Publish.Discard(ctx, user, f.ids[1]); err != nil {
			t.Fatal(err)
		}
		sent(t, f, true, true, false)
	})
	t.Run("all of it", func(t *testing.T) {
		t.Parallel()
		f := newLayers(t)
		f.approveLayers(t, 2, nil)
		f.send(t)
		sent(t, f, true, true, false)
	})
}

// What went wrong of a layer though it was made is told when the operation is done, also by
// a send after the one that said it (M5).
func TestPublishLayersWarningKept(t *testing.T) {
	t.Parallel()
	for name, stop := range map[string]func(t *testing.T, f *layersFixture){
		"the stack refused": func(t *testing.T, f *layersFixture) {
			f.hub.Next(fakegithub.StackFault{Status: 422, Message: "Pull requests must form a stack"})
			f.send(t)
		},
		"the next push refused": func(t *testing.T, f *layersFixture) {
			f.refusePush(t, "feat/y")
			f.send(t)
			f.allowPush(t)
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newLayers(t)
			f.knows("hubot")
			f.pulls.Collaborators("octocat")
			if _, err := f.s.Review.ProposeReviewers(ctx, agent, f.ids[0], []string{"hubot"}); err != nil {
				t.Fatal(err)
			}
			f.approveLayers(t, 2, nil)
			// git cannot write the upstream of feat/x: the push is told to have gone, but.
			lock := f.lockConfig(t)
			stop(t, f)
			lock()
			f.retry(t, 2)
			f.s = f.open(t)
			f.send(t)
			o := f.opOf(t, 2)
			w := o.Warning.String()
			if o.State != "done" || strings.Count(w, "hubot") != 1 || !strings.Contains(w, "upstream") {
				t.Errorf("op = %+v", o)
			}
		})
	}
}

// The pull request below is closed or merged on GitHub, its branch left there as approved:
// nothing is put on it, and it says why.
func TestPublishLayersBelowEnded(t *testing.T) {
	t.Parallel()
	for state, want := range map[string]string{"CLOSED": "#1 が閉じられています", "MERGED": "#1 は merge 済み"} {
		t.Run(state, func(t *testing.T) {
			t.Parallel()
			f := newLayers(t)
			f.approveLayers(t, 2, nil)
			f.refusePush(t, "feat/y")
			f.send(t)
			f.allowPush(t)
			f.pulls.SetState(1, state)
			f.retry(t, 2)
			f.send(t)
			if o := f.opOf(t, 2); o.State != "held" || !strings.Contains(o.Message.String(), want) {
				t.Errorf("op = %+v", o)
			}
			if _, ok := f.remoteOID("feat/y"); ok || f.made() != "#1 x>main" {
				t.Errorf("the layer above went: %s", f.made())
			}
		})
	}
}

// The same for the pull request there before the approval, under the lowest layer; and for
// the one made, when the layer left was approved again.
func TestPublishLayersUnderEnded(t *testing.T) {
	t.Parallel()
	for state, want := range map[string]string{"CLOSED": "#1 が閉じられています", "MERGED": "#1 は merge 済み"} {
		t.Run(state, func(t *testing.T) {
			t.Parallel()
			f := layersOn(t, published(t))
			f.approveLayers(t, 3, nil)
			f.pulls.SetState(1, state)
			f.send(t)
			if o := f.opOf(t, 3); o.State != "held" || !strings.Contains(o.Message.String(), want) || f.made() != "#1 x>main" || len(f.hub.Asks()) != 0 {
				t.Errorf("op = %+v, made %s", o, f.made())
			}
		})
		t.Run(state+", one left", func(t *testing.T) {
			t.Parallel()
			f := newLayers(t)
			f.approveLayers(t, 2, nil)
			oneLeft(t, f, 2, "feat/y")
			if _, err := f.s.approvePublish(ctx, user, app.ApproveInputOf(f.screenOf(t, 2, true))); err != nil {
				t.Fatal(err)
			}
			f.pulls.SetState(1, state)
			f.send(t)
			if o := f.opOf(t, 2); o.State != "held" || !strings.Contains(o.Message.String(), want) || f.made() != "#1 x>main" {
				t.Errorf("op = %+v, made %s", o, f.made())
			}
		})
	}
}

// Synced as ended, the one below leaves the layer left a pull request of its own: the
// screen says what became of it, and can be approved.
func TestPublishLayersOneLeftOverEnded(t *testing.T) {
	t.Parallel()
	for state, want := range map[string]string{"CLOSED": "#1 が閉じられています", "MERGED": "#1 は merge 済み"} {
		t.Run(state, func(t *testing.T) {
			t.Parallel()
			f := newLayers(t)
			f.approveLayers(t, 2, nil)
			oneLeft(t, f, 2, "feat/y")
			f.pulls.EditReview(1, func(r *fakegithub.ReviewData) { r.HeadOID = f.repo.OID("feat/x") })
			f.pulls.SetState(1, state)
			if _, err := f.s.Sync.SyncPR(ctx, user, f.ids[0], app.SyncOptions{Force: true}); err != nil {
				t.Fatal(err)
			}
			pv := f.screenOf(t, 2, true)
			var said []string
			for _, w := range pv.Warnings {
				said = append(said, w.String())
			}
			if pv.Stack != nil || !strings.Contains(strings.Join(said, "\n"), want) {
				t.Errorf("stack = %+v, says %q", pv.Stack, said)
			}
			if _, err := f.s.approvePublish(ctx, user, app.ApproveInputOf(pv)); err != nil {
				t.Errorf("approve: %v", err)
			}
		})
	}
}

// GitHub, or something before it, answers 200 without a stack: it is not said to be one,
// and the next send makes it.
func TestPublishLayersStackNotSeen(t *testing.T) {
	t.Parallel()
	for name, body := range map[string]string{"a proxy's page": "<html>proxy</html>", "an answer of its form": `{"number":7,"pull_requests":[]}`} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newLayers(t)
			f.approveLayers(t, 2, nil)
			f.hub.Next(fakegithub.StackFault{Status: 200, Body: body})
			res := f.send(t)
			if o := f.opOf(t, 2); o.State == "done" || res.InStack != 0 {
				t.Fatalf("done: %+v, %+v", o, res)
			}
			res = f.send(t)
			if o := f.opOf(t, 2); o.State != "done" || res.InStack != 2 || len(f.hub.Asks()) != 2 {
				t.Errorf("%+v, %+v", o, res)
			}
			f.onePerHead(t, 2)
		})
	}
}

// Each layer with no pull request yet has the failure in the events, those made do not (L5).
func TestPublishLayersFailedEvents(t *testing.T) {
	t.Parallel()
	f := newLayers(t)
	f.approveLayers(t, 3, nil)
	f.refusePush(t, "feat/y")
	f.send(t)
	for i, want := range []int{0, 1, 1} {
		if n := f.count(t, `SELECT count(*) FROM events WHERE kind = 'approval_failed' AND change_id = ?`, f.ids[i]); n != want {
			t.Errorf("layer %d: %d failures told, want %d", i+1, n, want)
		}
	}
}

// A branch whose name the store shows otherwise than git has it is published by no one: it
// is refused before anything is sent.
func TestPublishLayersNameNotShown(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	l := layersOn(t, f)
	name := "feat/\u202ew"
	f.repo.Git("checkout", "-q", "-b", name, "feat/z")
	f.repo.Write("w.txt", "a\n")
	f.repo.Commit("add w")
	f.repo.Git("checkout", "-q", "main")
	c, err := f.s.Review.StartReview(ctx, agent, app.StartInput{Head: name, Base: "feat/z", Title: "w"})
	if err == nil {
		_, err = f.s.Publish.Prepare(ctx, user, string(c.ID), false)
	}
	if err == nil || l.made() != "" {
		t.Errorf("err = %v, made %s", err, l.made())
	}
	t.Log(err)
}
