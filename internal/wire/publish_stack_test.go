package wire

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
	"github.com/amasok/yugao/internal/testsupport/testenv"
)

// The publishing of several layers of a stack by one approval (openspec/changes/archive/2026-12-25-stacked-prs
// design-github.md 4 章), through the real store and git and the fake GitHub.

// layersFixture is feat/x (into main), feat/y on it and feat/z on that, one's own, each
// with one commit.
type layersFixture struct {
	*pubFixture
	hub *fakegithub.StackMakes
	ids []string // the changes, from the bottom
}

// layersOn adds feat/y and feat/z to f, whose change is feat/x.
func layersOn(t *testing.T, f *pubFixture) *layersFixture {
	t.Helper()
	l := &layersFixture{pubFixture: f, ids: []string{f.change}, hub: f.fake.ServeStackMakes(f.pulls)}
	for _, b := range [][2]string{{"feat/y", "feat/x"}, {"feat/z", "feat/y"}} {
		f.repo.Git("checkout", "-q", "-b", b[0], b[1])
		f.repo.Write(filepath.Base(b[0])+".txt", "a\n")
		f.repo.Commit("add " + b[0])
		c, err := f.s.Review.StartReview(ctx, agent, app.StartInput{Head: b[0], Base: b[1], Title: "変更 " + b[0]})
		if err != nil {
			t.Fatal(err)
		}
		l.ids = append(l.ids, string(c.ID))
	}
	f.repo.Git("checkout", "-q", "main")
	return l
}

func newLayers(t *testing.T) *layersFixture { t.Helper(); return layersOn(t, newPubFixture(t)) }

// screenOf is the screen to publish layer n (1 the bottom).
func (f *layersFixture) screenOf(t *testing.T, n int, again bool) readmodel.PublishPreview {
	t.Helper()
	pv, err := f.s.Publish.Prepare(ctx, user, f.ids[n-1], again)
	if err != nil {
		t.Fatalf("prepare: %v", err)
	}
	return pv
}

func (f *layersFixture) approveLayers(t *testing.T, n int, edit func(*readmodel.PublishPreview)) {
	t.Helper()
	pv := f.screenOf(t, n, false)
	if pv.Stack == nil {
		t.Fatal("not a screen of several layers")
	}
	if edit != nil {
		edit(&pv)
	}
	if _, err := f.s.approvePublish(ctx, user, app.ApproveInputOf(pv)); err != nil {
		t.Fatalf("approve: %v", err)
	}
}

// made is the pull requests GitHub has: number, head and base, in the order made.
func (f *layersFixture) made() string {
	var out []string
	for _, p := range f.pulls.List() {
		out = append(out, fmt.Sprintf("#%d %s>%s", p.Number, strings.TrimPrefix(p.Head, "feat/"), strings.TrimPrefix(p.Base, "feat/")))
	}
	return strings.Join(out, " ")
}

// opOf is the publishing as layer n shows it.
func (f *layersFixture) opOf(t *testing.T, n int) readmodel.PublishOp {
	t.Helper()
	ov, err := f.s.Query.Overview(ctx, user, f.ids[n-1])
	if err != nil {
		t.Fatal(err)
	}
	for _, o := range ov.Outbox {
		if o.Kind == "publish_stack" {
			return o
		}
	}
	t.Fatalf("layer %d shows none: %+v", n, ov.Outbox)
	return readmodel.PublishOp{}
}

func (f *layersFixture) changeStates(t *testing.T) string {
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

// refusePush makes the bare repository refuse the pushes of branch, until allowPush.
func (f *layersFixture) refusePush(t *testing.T, branch string) {
	t.Helper()
	hook := "#!/bin/sh\nif [ \"$1\" = refs/heads/" + branch + " ]; then echo no >&2; exit 1; fi\n"
	testenv.WriteScript(t, filepath.Join(f.bare, "hooks", "update"), hook)
}

func (f *layersFixture) allowPush(t *testing.T) {
	t.Helper()
	if err := os.Remove(filepath.Join(f.bare, "hooks", "update")); err != nil {
		t.Fatal(err)
	}
}

// One approval publishes them from the bottom, each on the one below, and puts them in a
// new stack of GitHub's.
func TestPublishLayersRoundTrip(t *testing.T) {
	t.Parallel()
	f := newLayers(t)
	pv := f.screenOf(t, 2, false)
	s := pv.Stack
	if s == nil || len(s.Layers) != 2 || !s.CanStack || !s.Stack || s.AddTo != 0 || len(s.With) != 0 || s.Size != 2 || s.Why != "" || s.Trunk != "main" {
		t.Fatalf("screen = %+v", s)
	}
	for i, l := range s.Layers {
		if l.ChangeID != f.ids[i] || len(l.Commits) != 1 || l.Viewer != "me" || l.RemoteHas {
			t.Errorf("layer %d = %+v", i+1, l)
		}
	}
	if s.Layers[0].BaseRef != "origin/main" || s.Layers[1].BaseRef != "feat/x" || s.Layers[1].BaseOID != f.repo.OID("feat/x") || pv.HeadOID != f.repo.OID("feat/y") {
		t.Errorf("bases = %+v", s.Layers)
	}
	if _, err := f.s.approvePublish(ctx, agent, app.ApproveInputOf(pv)); !errors.Is(err, actor.ErrUserOnly) {
		t.Fatalf("an agent approved: %v", err)
	}
	if _, err := f.s.approvePublish(ctx, user, app.ApproveInputOf(pv)); err != nil {
		t.Fatal(err)
	}
	for n := 1; n <= 2; n++ {
		if o := f.opOf(t, n); o.State != "pending" {
			t.Errorf("layer %d: %+v", n, o)
		}
	}
	res := f.send(t)
	if res.Stopped != "" || res.Sent != 1 || len(res.Published) != 2 || res.PRNumber != 2 || res.InStack != 2 ||
		res.Published[0].ChangeID != f.ids[0] || res.Published[0].Number != 1 {
		t.Fatalf("send = %+v", res)
	}
	if got := f.made(); got != "#1 x>main #2 y>x" {
		t.Errorf("made %s", got)
	}
	for _, b := range []string{"feat/x", "feat/y"} {
		if oid, _ := f.remoteOID(b); oid != f.repo.OID(b) {
			t.Errorf("%s is at %q on GitHub", b, oid)
		}
	}
	if _, ok := f.remoteOID("feat/z"); ok {
		t.Error("the layer above was pushed")
	}
	if asks := f.hub.Asks(); len(asks) != 1 || asks[0].AddTo != 0 || !slices.Equal(asks[0].Pulls, []int{1, 2}) {
		t.Errorf("stack asked %+v", asks)
	}
	if got := f.changeStates(t); got != "published,published,open" {
		t.Errorf("changes = %s", got)
	}
	if o := f.opOf(t, 1); o.State != "done" {
		t.Errorf("op = %+v", o)
	}
	f.send(t)
	if len(f.pulls.Creates()) != 2 || len(f.hub.Asks()) != 1 {
		t.Errorf("sent again: %s, %+v", f.made(), f.hub.Asks())
	}
	// The one above, alone now, is published as ever.
	if pv := f.screenOf(t, 3, false); pv.Stack != nil || pv.BaseRef != "origin/feat/y" {
		t.Errorf("the one above: %+v", pv)
	}
}

// Without the stack of GitHub's (s), nothing asks for one.
func TestPublishLayersWithoutStack(t *testing.T) {
	t.Parallel()
	f := newLayers(t)
	f.approveLayers(t, 3, func(pv *readmodel.PublishPreview) { pv.Stack.Stack = false })
	if res := f.send(t); res.Stopped != "" || len(res.Published) != 3 || res.InStack != 0 {
		t.Fatalf("send = %+v", res)
	}
	if got := f.made(); got != "#1 x>main #2 y>x #3 z>y" || len(f.hub.Asks()) != 0 {
		t.Errorf("made %s, asked %+v", got, f.hub.Asks())
	}
}

// The second push refused: the first pull request stays, nothing goes above it, and the
// same approval goes on from there.
func TestPublishLayersStopAndGoOn(t *testing.T) {
	t.Parallel()
	f := newLayers(t)
	f.approveLayers(t, 3, nil)
	f.refusePush(t, "feat/y")
	res := f.send(t)
	if !strings.Contains(res.Stopped, "feat/y") || len(res.Published) != 1 || res.Sent != 0 {
		t.Fatalf("send = %+v", res)
	}
	if got := f.made(); got != "#1 x>main" || len(f.hub.Asks()) != 0 {
		t.Errorf("made %s", got)
	}
	if got := f.changeStates(t); got != "published,open,open" {
		t.Errorf("changes = %s", got)
	}
	if o := f.opOf(t, 3); o.State != "failed" || !strings.Contains(o.Message.String(), "feat/y") {
		t.Errorf("op = %+v", o)
	}
	f.allowPush(t)
	if err := f.s.Publish.Retry(ctx, user, f.ids[2]); err != nil {
		t.Fatal(err)
	}
	if res := f.send(t); res.Stopped != "" || len(res.Published) != 2 {
		t.Fatalf("send = %+v", res)
	}
	if got := f.made(); got != "#1 x>main #2 y>x #3 z>y" || len(f.pulls.Creates()) != 3 {
		t.Errorf("made %s", got)
	}
	if asks := f.hub.Asks(); len(asks) != 1 || !slices.Equal(asks[0].Pulls, []int{1, 2, 3}) {
		t.Errorf("stack asked %+v", asks)
	}
}

// What stopped says which changes it is of only while its row is as it was approved: else the
// stop is told of every change.
func TestPublishLayersStoppedOf(t *testing.T) {
	t.Parallel()
	for name, written := range map[string]bool{"as approved": false, "written since": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newLayers(t)
			f.approveLayers(t, 3, nil)
			f.refusePush(t, "feat/y")
			if written {
				if _, err := f.rawDB(t).ExecContext(ctx, `UPDATE outbox SET payload = replace(payload, ?, 'chg_other')`, f.ids[0]); err != nil {
					t.Fatal(err)
				}
			}
			res := f.send(t)
			if res.Stopped == "" {
				t.Fatalf("send = %+v", res)
			}
			if written {
				if len(res.StackLeft) != 0 || res.StoppedElse != res.Stopped {
					t.Errorf("send = %+v", res)
				}
				return
			}
			if len(res.StackLeft) != 1 || res.StoppedElse != "" || !res.StackLeft[0].Making || !slices.Equal(res.StackLeft[0].Changes, f.ids) {
				t.Errorf("send = %+v", res)
			}
		})
	}
}

// The same of one pull request alone; the remote not reached, the create behind the push says
// so too.
func TestPublishStoppedOf(t *testing.T) {
	t.Parallel()
	for name, written := range map[string]bool{"as approved": false, "written since": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := approved(t)
			if written {
				if _, err := f.rawDB(t).ExecContext(ctx, `UPDATE outbox SET payload = replace(payload, 'feat/x', 'feat/w')`); err != nil {
					t.Fatal(err)
				}
			} else if err := os.Rename(f.bare, f.bare+".gone"); err != nil {
				t.Fatal(err)
			}
			res := f.send(t)
			if res.Stopped == "" || len(res.Created) != 0 {
				t.Fatalf("send = %+v", res)
			}
			if written {
				if len(res.Stops) != 0 || res.StoppedElse != res.Stopped || res.StopOf([]string{"chg_other"}) == "" {
					t.Errorf("send = %+v", res)
				}
				return
			}
			if res.StoppedElse != "" || res.StopOf([]string{f.change}) != res.Stopped || res.StopOf([]string{"chg_other"}) != "" {
				t.Errorf("send = %+v", res)
			}
		})
	}
}

// The answer to a create lost: the pull request is found and linked, not made twice.
func TestPublishLayersAnswerLost(t *testing.T) {
	t.Parallel()
	for n := 1; n <= 2; n++ {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			t.Parallel()
			f := newLayers(t)
			f.approveLayers(t, 2, nil)
			if n == 2 { // the first goes, and the second alone is lost
				f.refusePush(t, "feat/y")
				f.send(t)
				f.allowPush(t)
				if err := f.s.Publish.Retry(ctx, user, f.ids[1]); err != nil {
					t.Fatal(err)
				}
			}
			f.fake.CutAfter("CreatePullRequest", 1)
			if res := f.send(t); res.Stopped == "" || len(res.Published) != 0 {
				t.Fatalf("send = %+v", res)
			}
			f.s = f.open(t) // another process goes on
			if res := f.send(t); res.Stopped != "" || len(res.Published) != 3-n {
				t.Fatalf("send = %+v", res)
			}
			if got := f.made(); got != "#1 x>main #2 y>x" || len(f.pulls.Creates()) != 2 {
				t.Errorf("made %s by %d creates", got, len(f.pulls.Creates()))
			}
			if got := f.changeStates(t); got != "published,published,open" {
				t.Errorf("changes = %s", got)
			}
		})
	}
}

// GitHub's branch below is no longer at the approved commit: nothing is put on it.
func TestPublishLayersBelowMoved(t *testing.T) {
	t.Parallel()
	f := newLayers(t)
	f.approveLayers(t, 2, nil)
	f.refusePush(t, "feat/y")
	f.send(t)
	f.allowPush(t)
	gitRun(t, f.bare, "update-ref", "refs/heads/feat/x", f.repo.OID("main"))
	if err := f.s.Publish.Retry(ctx, user, f.ids[1]); err != nil {
		t.Fatal(err)
	}
	f.send(t)
	if o := f.opOf(t, 2); o.State != "held" || !strings.Contains(o.Message.String(), "feat/x") {
		t.Errorf("op = %+v", o)
	}
	if _, ok := f.remoteOID("feat/y"); ok || f.made() != "#1 x>main" {
		t.Errorf("the layer above went: %s", f.made())
	}
}

// Anything of any layer changed since the approval: nothing is sent, not even of a layer
// below it, and approving again takes the change.
func TestPublishLayersChanged(t *testing.T) {
	t.Parallel()
	title := "べつの題"
	for name, change := range map[string]func(t *testing.T, f *layersFixture){
		"the bottom's title": func(t *testing.T, f *layersFixture) {
			if _, err := f.s.Review.UpdateDescription(ctx, user, "", f.ids[0], &title, nil); err != nil {
				t.Fatal(err)
			}
		},
		"the top's title": func(t *testing.T, f *layersFixture) {
			if _, err := f.s.Review.UpdateDescription(ctx, user, "", f.ids[1], &title, nil); err != nil {
				t.Fatal(err)
			}
		},
		"the top's commits": func(t *testing.T, f *layersFixture) {
			f.repo.Git("checkout", "-q", "feat/y")
			f.repo.Write("more.txt", "b\n")
			f.repo.Commit("more")
			f.repo.Git("checkout", "-q", "main")
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newLayers(t)
			pv := f.screenOf(t, 2, false)
			f.approveLayers(t, 2, nil)
			change(t, f)
			f.send(t)
			if o := f.opOf(t, 1); o.State != "held" {
				t.Errorf("op = %+v", o)
			}
			if got := f.made(); got != "" {
				t.Errorf("made %s", got)
			}
			if _, ok := f.remoteOID("feat/x"); ok {
				t.Error("the bottom was pushed")
			}
			in := app.ApproveInputOf(pv)
			for i := range in.Layers {
				in.Layers[i].Again = true
			}
			in.Again = true
			if _, err := f.s.approvePublish(ctx, user, in); !errors.Is(err, app.ErrChanged) {
				t.Errorf("the old screen approved: %v", err)
			}
			again := f.screenOf(t, 2, true)
			if again.Stack == nil || !again.Stack.Stack {
				t.Fatalf("again = %+v", again.Stack)
			}
			if _, err := f.s.approvePublish(ctx, user, app.ApproveInputOf(again)); err != nil {
				t.Fatal(err)
			}
			if res := f.send(t); res.Stopped != "" || len(res.Published) != 2 {
				t.Errorf("send = %+v", res)
			}
		})
	}
}

// GitHub refuses the stack: the pull requests stay, one on another, and the operation says
// what is left.
func TestPublishLayersStackRefused(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		faults []fakegithub.StackFault
		state  string
		asks   int
	}{
		"404":           {[]fakegithub.StackFault{{Status: 404, Message: "Not Found"}}, "failed", 1},
		"422":           {[]fakegithub.StackFault{{Status: 422, Message: "Pull requests must form a stack"}}, "failed", 1},
		"409 once":      {[]fakegithub.StackFault{{Status: 409, Message: "busy"}}, "done", 2},
		"409 twice":     {[]fakegithub.StackFault{{Status: 409, Message: "busy"}, {Status: 409, Message: "busy"}}, "pending", 2},
		"made and lost": {[]fakegithub.StackFault{{Cut: true}}, "done", 1},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newLayers(t)
			f.approveLayers(t, 2, nil)
			f.hub.Next(tc.faults...)
			res := f.send(t)
			o := f.opOf(t, 2)
			if o.State != tc.state || len(res.Published) != 2 || len(f.hub.Asks()) != tc.asks {
				t.Fatalf("%+v, %+v, %d asks", o, res, len(f.hub.Asks()))
			}
			if got := f.changeStates(t); got != "published,published,open" || f.made() != "#1 x>main #2 y>x" {
				t.Errorf("changes = %s, made %s", got, f.made())
			}
			if tc.state == "done" {
				return
			}
			if !strings.Contains(o.Message.String(), "stack にする所だけ") {
				t.Errorf("message = %q", o.Message)
			}
			if tc.state == "failed" {
				if err := f.s.Publish.Retry(ctx, user, f.ids[1]); err != nil {
					t.Fatal(err)
				}
			}
			if res := f.send(t); res.Stopped != "" || len(res.Published) != 0 || len(f.pulls.Creates()) != 2 {
				t.Errorf("send again = %+v", res)
			}
		})
	}
}

// Over a pull request of one's own: it goes in the new stack too, or, the top of a stack of
// GitHub's, theirs is added to.
func TestPublishLayersOverMine(t *testing.T) {
	t.Parallel()
	t.Run("in no stack", func(t *testing.T) {
		t.Parallel()
		f := layersOn(t, published(t))
		s := f.screenOf(t, 3, false).Stack
		if s == nil || len(s.Layers) != 2 || !s.CanStack || s.AddTo != 0 || len(s.With) != 1 || s.With[0].Number != 1 || s.Size != 3 ||
			len(s.Under) != 1 || s.Under[0].Number != 1 || !s.Under[0].Mine {
			t.Fatalf("stack = %+v", s)
		}
		f.approveLayers(t, 3, nil)
		if res := f.send(t); res.Stopped != "" || res.InStack != 3 {
			t.Fatalf("send = %+v", res)
		}
		if asks := f.hub.Asks(); len(asks) != 1 || asks[0].AddTo != 0 || !slices.Equal(asks[0].Pulls, []int{1, 2, 3}) {
			t.Errorf("stack asked %+v", asks)
		}
	})
	t.Run("the top of a stack", func(t *testing.T) {
		t.Parallel()
		f := layersOn(t, published(t))
		f.pulls.Add(fakegithub.PR{Number: 40, Head: "low", Base: "main", Title: "low"})
		f.pulls.SetStack(40, &fakegithub.Stack{Number: 9, Size: 2, Position: 1, Base: "main"})
		f.pulls.SetStack(1, &fakegithub.Stack{Number: 9, Size: 2, Position: 2, Base: "main"})
		s := f.screenOf(t, 3, false).Stack
		if s == nil || !s.CanStack || s.AddTo != 9 || len(s.With) != 1 || s.Size != 4 {
			t.Fatalf("stack = %+v", s)
		}
		f.approveLayers(t, 3, nil)
		if res := f.send(t); res.Stopped != "" {
			t.Fatalf("send = %+v", res)
		}
		asks := f.hub.Asks()
		if len(asks) != 1 || asks[0].AddTo != 9 || len(asks[0].Pulls) != 2 || slices.Contains(asks[0].Pulls, 1) {
			t.Errorf("stack asked %+v", asks)
		}
	})
	t.Run("the middle of a stack", func(t *testing.T) {
		t.Parallel()
		f := layersOn(t, published(t))
		f.pulls.Add(fakegithub.PR{Number: 40, Head: "up", Base: "feat/x", Title: "up"})
		f.pulls.SetStack(1, &fakegithub.Stack{Number: 9, Size: 2, Position: 1, Base: "main"})
		f.pulls.SetStack(40, &fakegithub.Stack{Number: 9, Size: 2, Position: 2, Base: "main"})
		s := f.screenOf(t, 3, false).Stack
		if s == nil || s.CanStack || s.Stack || !strings.Contains(s.Why.String(), "#1") {
			t.Fatalf("stack = %+v", s)
		}
	})
	t.Run("another person's", func(t *testing.T) {
		t.Parallel()
		f := layersOn(t, published(t))
		f.rewrite(t, `UPDATE changes SET role = 'theirs' WHERE id = ?`, f.ids[0])
		f.s = f.open(t)
		s := f.screenOf(t, 3, false).Stack
		if s == nil || len(s.Layers) != 2 || s.CanStack || s.Stack || !strings.Contains(s.Why.String(), "#1 がほかの人の PR") ||
			len(s.Under) != 1 || s.Under[0].Mine {
			t.Fatalf("stack = %+v", s)
		}
		// Asked for all the same, it is not approved.
		pv := f.screenOf(t, 3, false)
		pv.Stack.CanStack, pv.Stack.Stack = true, true
		if _, err := f.s.approvePublish(ctx, user, app.ApproveInputOf(pv)); err == nil {
			t.Error("a stack over another person's was approved")
		}
		f.approveLayers(t, 3, nil)
		if res := f.send(t); res.Stopped != "" || len(f.hub.Asks()) != 0 {
			t.Fatalf("send = %+v, asked %+v", res, f.hub.Asks())
		}
	})
	t.Run("a link not signed", func(t *testing.T) {
		t.Parallel()
		f := layersOn(t, published(t))
		f.rewrite(t, `UPDATE changes SET pr_link_sig = NULL WHERE id = ?`, f.ids[0])
		f.s = f.open(t)
		s := f.screenOf(t, 3, false).Stack
		if s == nil || s.CanStack || s.Stack || !strings.Contains(s.Why.String(), "#1") {
			t.Fatalf("stack = %+v", s)
		}
	})
}

// The agent's look at what waits says what is under it goes first, and approves nothing.
func TestPublishLayersShown(t *testing.T) {
	t.Parallel()
	f := newLayers(t)
	for n, want := range map[int]string{1: "", 3: "下の feat/x、feat/y (2 枚) に PR がありません"} {
		var notes []string
		for _, w := range screenOf(t, showApproval(t, f.repo.Dir, f.ids[n-1]), readmodel.ScreenPublish).Warnings {
			notes = append(notes, w.String())
		}
		if got := strings.Join(notes, "\n"); !strings.Contains(got, want) || (want == "") == strings.Contains(got, "に PR がありません") {
			t.Errorf("layer %d says %q, want %q", n, got, want)
		}
	}
}

// What the screen did not offer is not approved: other layers, another order, one of them
// alone, a pull request to stack with that is not the user's.
func TestPublishLayersForgedScreen(t *testing.T) {
	t.Parallel()
	f := newLayers(t)
	pv := f.screenOf(t, 3, false)
	for name, edit := range map[string]func(in *app.ApproveInput){
		"the bottom left out": func(in *app.ApproveInput) { in.Layers = in.Layers[1:] },
		"one between left out": func(in *app.ApproveInput) {
			in.Layers = []app.ApproveInput{in.Layers[0], in.Layers[2]}
		},
		"turned over":   func(in *app.ApproveInput) { in.Layers[0], in.Layers[1] = in.Layers[1], in.Layers[0] },
		"twice":         func(in *app.ApproveInput) { in.Layers[0] = in.Layers[1] },
		"another top":   func(in *app.ApproveInput) { in.Layers = in.Layers[:2] },
		"another title": func(in *app.ApproveInput) { in.Layers[0].Title = "x" },
		"another base":  func(in *app.ApproveInput) { in.Layers[1].BaseOID = in.Layers[0].BaseOID },
		"another push":  func(in *app.ApproveInput) { in.Layers[1].PushURL = "https://example.com/x.git" },
		"another's below": func(in *app.ApproveInput) {
			in.With = []readmodel.PublishWith{{Number: 5, NodeID: "PR_5", Head: "main"}}
		},
	} {
		in := app.ApproveInputOf(pv)
		edit(&in)
		if _, err := f.s.approvePublish(ctx, user, in); err == nil {
			t.Errorf("%s: approved", name)
		}
	}
	if n := f.count(t, `SELECT count(*) FROM outbox`); n != 0 {
		t.Errorf("%d operations", n)
	}
}

// Each layer asks its own reviewers, of its own pull request; one refused is told, and does
// not keep those above.
func TestPublishLayersReviewers(t *testing.T) {
	t.Parallel()
	f := newLayers(t)
	f.knows("hubot", "octocat")
	f.pulls.Collaborators("octocat")
	for i, n := range []string{"hubot", "octocat"} {
		if _, err := f.s.Review.ProposeReviewers(ctx, agent, f.ids[i], []string{n}); err != nil {
			t.Fatal(err)
		}
	}
	f.approveLayers(t, 2, nil)
	res := f.send(t)
	if res.Stopped != "" || len(res.Published) != 2 {
		t.Fatalf("send = %+v", res)
	}
	o := f.opOf(t, 2)
	if o.State != "done" || !strings.Contains(o.Warning.String(), "feat/x") || !strings.Contains(o.Warning.String(), "hubot") {
		t.Errorf("op = %+v", o)
	}
	var asked []string
	for _, w := range f.pulls.Writes() {
		asked = append(asked, fmt.Sprint(w))
	}
	if len(asked) != 2 || !strings.Contains(asked[0], "hubot") || !strings.Contains(asked[1], "octocat") {
		t.Errorf("asked %q", asked)
	}
}

// A layer not on the head of the one below is stacked again first, and what a layer below
// is refused for names it.
func TestPublishLayersRefused(t *testing.T) {
	t.Parallel()
	f := newLayers(t)
	refused := func(what string, want ...string) {
		t.Helper()
		_, err := f.s.Publish.Prepare(ctx, user, f.ids[1], false)
		for _, w := range want {
			if err == nil || !strings.Contains(i18n.Message(i18n.Ja, err), w) {
				t.Errorf("%s: %v does not say %q", what, err, w)
			}
		}
	}
	f.repo.Git("checkout", "-q", "feat/x")
	f.repo.Write("more.txt", "b\n")
	f.repo.Commit("more")
	f.repo.Git("checkout", "-q", "main")
	refused("the one below moved", "feat/y", "feat/x", "積み直し")
	f.repo.Git("checkout", "-q", "feat/y")
	f.repo.Git("rebase", "-q", "feat/x")
	f.repo.Git("checkout", "-q", "main")
	f.repo.Git("remote", "set-url", "origin", "https://github.com/octo/other.git")
	refused("another repository", "feat/x")
}
