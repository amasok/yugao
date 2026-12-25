package wire

import (
	"context"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// Attacks on the publishing of several layers by one approval (openspec/changes/archive/2026-12-25-stacked-prs
// design-github.md 4 章): tampering, faults of the stack's REST, two sends at once, a
// process that ended halfway, and approving again halfway.

// onePerHead fails the test when GitHub has two pull requests of one head, or not want.
func (f *layersFixture) onePerHead(t *testing.T, want int) {
	t.Helper()
	seen := map[string]bool{}
	for _, p := range f.pulls.List() {
		if seen[p.Head] {
			t.Errorf("two pull requests of %s: %s", p.Head, f.made())
		}
		seen[p.Head] = true
	}
	if len(seen) != want {
		t.Errorf("made %s, want %d", f.made(), want)
	}
}

// Rows of the store written from elsewhere: nothing is pushed and nothing is made.
func TestPublishLayersAttackStoreRewritten(t *testing.T) {
	t.Parallel()
	for name, q := range map[string]string{
		"the bottom's title":  `UPDATE outbox SET payload = json_set(payload, '$.layers[0].title', 'x')`,
		"a middle body":       `UPDATE outbox SET payload = json_set(payload, '$.layers[1].body', 'x')`,
		"the top made draft":  `UPDATE outbox SET payload = json_set(payload, '$.layers[2].draft', json('true'))`,
		"a reviewer put in":   `UPDATE outbox SET payload = json_set(payload, '$.layers[0].users', json('[{"id":"U_x","login":"x"}]'))`,
		"the layers swapped":  `UPDATE outbox SET payload = json_set(payload, '$.layers[0]', json_extract(payload, '$.layers[1]'), '$.layers[1]', json_extract(payload, '$.layers[0]'))`,
		"the top cut off":     `UPDATE outbox SET payload = json_remove(payload, '$.layers[2]')`,
		"no stack":            `UPDATE outbox SET payload = json_set(payload, '$.stack', json('false'))`,
		"another stack":       `UPDATE outbox SET payload = json_set(payload, '$.add_to', 9)`,
		"another push URL":    `UPDATE outbox SET payload = json_set(payload, '$.push_url', 'https://github.com/o/x.git')`,
		"a layer's row gone":  `DELETE FROM outbox_layers WHERE position = 1`,
		"a layer's row moved": `UPDATE outbox_layers SET position = position + 10 WHERE position = 1`,
		"as far as the end":   `UPDATE outbox SET payload = json_set(payload, '$.layers[0].head_oid', json_extract(payload, '$.layers[1].head_oid'), '$.layers[1].base_oid', json_extract(payload, '$.layers[1].head_oid'))`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newLayers(t)
			f.approveLayers(t, 3, nil)
			f.rewrite(t, q)
			f.s = f.open(t)
			_, _ = f.s.Publish.Send(ctx)
			if f.made() != "" || len(f.hub.Asks()) != 0 {
				t.Errorf("made %s, asked %+v", f.made(), f.hub.Asks())
			}
			for _, b := range []string{"feat/x", "feat/y", "feat/z"} {
				if _, ok := f.remoteOID(b); ok {
					t.Errorf("%s was pushed", b)
				}
			}
		})
	}
}

// Faults of the stack's REST: the pull requests stay, none is made again, and once the
// fault is over the same approval ends with one stack.
func TestPublishLayersAttackStackFaults(t *testing.T) {
	t.Parallel()
	for name, fault := range map[string]fakegithub.StackFault{
		"429":           {Status: 429, Message: "You have exceeded a secondary rate limit"},
		"500":           {Status: 500, Message: "boom"},
		"502":           {Status: 502, Message: "bad gateway"},
		"401":           {Status: 401, Message: "Bad credentials"},
		"307 elsewhere": {Redirect: "https://example.invalid/steal"},
		"a huge answer": {Status: 500, Body: strings.Repeat("x", 1<<20)},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newLayers(t)
			f.approveLayers(t, 2, nil)
			f.hub.Next(fault)
			res := f.send(t)
			if res.InStack != 0 {
				t.Errorf("said to be in a stack: %+v", res)
			}
			f.onePerHead(t, 2)
			o := f.opOf(t, 2)
			if o.State == "done" {
				t.Fatalf("done without a stack: %+v", o)
			}
			if o.State == "failed" {
				if err := f.s.Publish.Retry(ctx, user, f.ids[1]); err != nil {
					t.Fatal(err)
				}
			}
			if o.State == "held" {
				t.Fatalf("held: %+v", o)
			}
			f.s = f.open(t)
			res = f.send(t)
			if o := f.opOf(t, 2); o.State != "done" || res.InStack != 2 {
				t.Errorf("%+v, %+v", o, res)
			}
			f.onePerHead(t, 2)
			if n := len(f.hub.Asks()); n != 2 {
				t.Errorf("%d asks", n)
			}
		})
	}
}

// While one send is at GitHub, another sends nothing, and the operation can be neither
// thrown away nor approved again.
func TestPublishLayersAttackWhileSending(t *testing.T) {
	t.Parallel()
	f := newLayers(t)
	pv := f.screenOf(t, 2, false)
	f.approveLayers(t, 2, nil)
	other := f.open(t)
	ran := false
	f.hub.OnAsk(func() {
		ran = true
		if res, err := other.Publish.Send(ctx); err != nil || !res.Busy || len(res.Published) != 0 {
			t.Errorf("a second send: %+v %v", res, err)
		}
		for _, id := range f.ids[:2] {
			if err := other.Publish.Discard(ctx, user, id); err == nil {
				t.Errorf("discarded while sent")
			}
			if err := other.Publish.Retry(ctx, user, id); err == nil {
				t.Errorf("retried while sent")
			}
		}
		in := app.ApproveInputOf(pv)
		in.Again = true
		for i := range in.Layers {
			in.Layers[i].Again = true
		}
		if _, err := other.Publish.Approve(ctx, user, in); err == nil {
			t.Error("approved again while sent")
		}
		if _, err := other.Publish.Prepare(ctx, user, f.ids[0], true); err == nil {
			t.Error("the bottom alone was offered while sent")
		}
	})
	if res := f.send(t); !ran || res.Stopped != "" || res.InStack != 2 {
		t.Fatalf("send = %+v", res)
	}
	f.onePerHead(t, 2)
}

// The process ends while the stack is asked for, the operation left being sent: the next
// send makes nothing again.
func TestPublishLayersAttackEndedAtStack(t *testing.T) {
	t.Parallel()
	f := newLayers(t)
	f.approveLayers(t, 3, nil)
	sctx, cancel := context.WithCancel(ctx)
	f.hub.OnAsk(cancel)
	_, _ = f.s.Publish.Send(sctx)
	f.hub.OnAsk(nil)
	f.rewrite(t, `UPDATE outbox SET state = 'sending'`)
	f.s = f.open(t)
	res := f.send(t)
	if o := f.opOf(t, 3); o.State != "done" || res.Stopped != "" {
		t.Errorf("%+v, %+v", o, res)
	}
	f.onePerHead(t, 3)
	if len(f.pulls.Creates()) != 3 {
		t.Errorf("%d creates", len(f.pulls.Creates()))
	}
}

// Left being sent after the answer to a create was lost, at each of three layers: three
// pull requests, never more.
func TestPublishLayersAttackEndedAtCreate(t *testing.T) {
	t.Parallel()
	for name, branch := range map[string]string{"the first": "", "the second": "feat/y", "the third": "feat/z"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newLayers(t)
			f.approveLayers(t, 3, nil)
			if branch != "" {
				f.refusePush(t, branch)
				f.send(t)
				f.allowPush(t)
				if err := f.s.Publish.Retry(ctx, user, f.ids[2]); err != nil {
					t.Fatal(err)
				}
			}
			f.fake.CutAfter("CreatePullRequest", 1)
			f.send(t)
			f.rewrite(t, `UPDATE outbox SET state = 'sending', verify = 0`)
			f.s = f.open(t)
			// verify = 0: ended before the lost answer was written; being sent says the same.
			for range 2 {
				f.send(t)
			}
			if o := f.opOf(t, 3); o.State != "done" {
				t.Errorf("%+v", o)
			}
			f.onePerHead(t, 3)
			if len(f.pulls.Creates()) != 3 || len(f.hub.Asks()) != 1 {
				t.Errorf("%d creates, %d stacks", len(f.pulls.Creates()), len(f.hub.Asks()))
			}
		})
	}
}

// Halfway, a layer not made changes: approving again sends what is left and only that.
func TestPublishLayersAttackApprovedAgainHalfway(t *testing.T) {
	t.Parallel()
	title := "べつの題"
	for name, tc := range map[string]struct {
		stop   string // the branch whose push is refused at first
		change int    // the layer whose title changes then
	}{
		"two left": {"feat/y", 3},
		"one left": {"feat/z", 3},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newLayers(t)
			f.approveLayers(t, 3, nil)
			f.refusePush(t, tc.stop)
			f.send(t)
			f.allowPush(t)
			if _, err := f.s.Review.UpdateDescription(ctx, user, "", f.ids[tc.change-1], &title, nil); err != nil {
				t.Fatal(err)
			}
			pv := f.screenOf(t, 3, true)
			if _, err := f.s.Publish.Approve(ctx, user, app.ApproveInputOf(pv)); err != nil {
				t.Fatal(err)
			}
			res := f.send(t)
			if res.Stopped != "" {
				t.Fatalf("send = %+v", res)
			}
			f.onePerHead(t, 3)
			if got := f.pulls.List(); got[len(got)-1].Title != title {
				t.Errorf("the top's title = %q", got[len(got)-1].Title)
			}
			if got := f.changeStates(t); got != "published,published,published" {
				t.Errorf("changes = %s", got)
			}
		})
	}
}

// The answer to a create lost, then that layer changed and approved again: the pull request
// made is found, not made twice.
func TestPublishLayersAttackLostThenApprovedAgain(t *testing.T) {
	t.Parallel()
	title := "べつの題"
	for _, lost := range []int{1, 2} {
		t.Run([]string{"the bottom", "the top"}[lost-1], func(t *testing.T) {
			t.Parallel()
			f := newLayers(t)
			f.approveLayers(t, 2, nil)
			if lost == 2 {
				f.refusePush(t, "feat/y")
				f.send(t)
				f.allowPush(t)
				if err := f.s.Publish.Retry(ctx, user, f.ids[1]); err != nil {
					t.Fatal(err)
				}
			}
			f.fake.CutAfter("CreatePullRequest", 1)
			f.fake.Fail("FindPullRequests", 502, "bad gateway")
			// Sent until it gives up: it cannot be seen whether the pull request was made.
			for range outbox.MaxAttempts {
				f.send(t)
			}
			f.fake.Clear("FindPullRequests")
			if o := f.opOf(t, 2); o.State != "failed" {
				t.Fatalf("%+v", o)
			}
			if _, err := f.s.Review.UpdateDescription(ctx, user, "", f.ids[lost-1], &title, nil); err != nil {
				t.Fatal(err)
			}
			pv := f.screenOf(t, 2, true)
			if _, err := f.s.Publish.Approve(ctx, user, app.ApproveInputOf(pv)); err != nil {
				t.Fatal(err)
			}
			res := f.send(t)
			if res.Stopped != "" {
				t.Fatalf("send = %+v", res)
			}
			f.onePerHead(t, 2)
		})
	}
}

// Another person's pull request of the same branch, with the marker copied: not taken for
// the one of this approval, and nothing goes above it.
func TestPublishLayersAttackOthersMarker(t *testing.T) {
	t.Parallel()
	f := newLayers(t)
	f.approveLayers(t, 3, nil)
	f.refusePush(t, "feat/y")
	f.send(t)
	f.allowPush(t)
	body := f.pulls.List()[0].Body // (the marker is one for all layers)
	f.pulls.Add(fakegithub.PR{Head: "feat/y", Base: "feat/x", Title: "theirs", Body: body, AuthorID: "U_them", AuthorLogin: "them"})
	if err := f.s.Publish.Retry(ctx, user, f.ids[2]); err != nil {
		t.Fatal(err)
	}
	f.send(t)
	if o := f.opOf(t, 3); o.State == "done" {
		t.Errorf("%+v", o)
	}
	if got := f.changeStates(t); got != "published,open,open" {
		t.Errorf("changes = %s", got)
	}
	if _, ok := f.remoteOID("feat/z"); ok {
		t.Error("the layer above went")
	}
}

// GitHub's branch below is gone, or holds another commit, when the rest is sent again.
func TestPublishLayersAttackBelowGone(t *testing.T) {
	t.Parallel()
	f := newLayers(t)
	f.approveLayers(t, 3, nil)
	f.refusePush(t, "feat/z")
	f.send(t)
	f.allowPush(t)
	gitRun(t, f.bare, "update-ref", "-d", "refs/heads/feat/y")
	if err := f.s.Publish.Retry(ctx, user, f.ids[2]); err != nil {
		t.Fatal(err)
	}
	f.send(t)
	if o := f.opOf(t, 3); o.State != "held" || !strings.Contains(o.Message.String(), "feat/y") {
		t.Errorf("%+v", o)
	}
	if _, ok := f.remoteOID("feat/z"); ok {
		t.Error("the top went")
	}
	f.onePerHead(t, 2)
}
