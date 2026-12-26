package wire

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// One pull request put in a stack of GitHub's with those below it, from the list of what to
// send (openspec/changes/archive/2026-12-26-stack-add-one design.md 2〜5 章), through the real store and git and
// the fake GitHub.

// onStack is a stack 9 of #40 and feat/x (#1), feat/y and feat/z on it without a pull request.
func onStack(t *testing.T) *layersFixture {
	t.Helper()
	f := layersOn(t, published(t))
	f.pulls.Add(fakegithub.PR{Number: 40, Head: "low", Base: "main", Title: "low"})
	f.pulls.SetStack(40, &fakegithub.Stack{Number: 9, Size: 2, Position: 1, Base: "main"})
	f.pulls.SetStack(1, &fakegithub.Stack{Number: 9, Size: 2, Position: 2, Base: "main"})
	return f
}

// listOf is the list of layer n, all of it seen.
func (f *layersFixture) listOf(t *testing.T, n int) readmodel.SendList {
	t.Helper()
	id := f.ids[n-1]
	for _, pr := range f.pulls.List() { // (GitHub knows the heads of those made)
		if oid, ok := f.remoteOID(pr.Head); ok {
			f.pulls.EditReview(pr.Number, func(r *fakegithub.ReviewData) { r.HeadOID = oid })
		}
	}
	for range 2 {
		l, err := f.s.Publish.SendList(ctx, user, id)
		if err != nil {
			t.Fatalf("the list: %v", err)
		}
		if !slices.ContainsFunc(l.Rows, func(r readmodel.SendRow) bool { return !r.AllSeen() }) {
			return l
		}
		for _, r := range l.Rows {
			if r.Item != "" {
				if err := f.s.Review.MarkSendSeen(ctx, user, id, r.Item, r.Digest); err != nil {
					t.Fatal(err)
				}
			}
			if r.RunsDigest != "" {
				if err := f.s.Review.MarkSendSeen(ctx, user, id, review.SendPushRuns, r.RunsDigest); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
	t.Fatal("not all of it seen")
	return readmodel.SendList{}
}

// stackRow is the list's row of the stack (nil: none).
func stackRow(l readmodel.SendList) *readmodel.SendRow {
	for i := range l.Rows {
		if l.Rows[i].Kind == readmodel.SendRowStack {
			return &l.Rows[i]
		}
	}
	return nil
}

// approveList is y on the list l: as the TUI has it, the approval and then the stack left.
func (f *layersFixture) approveList(l readmodel.SendList) error {
	if s := l.Screens(); len(s) > 0 {
		if _, err := f.s.Publish.ApproveAll(ctx, user, app.SendSelection{Screens: s}); err != nil {
			return err
		}
	}
	for _, op := range l.StackLeft() {
		if err := f.s.Publish.RetryStack(ctx, user, l.ChangeID, op); err != nil {
			return err
		}
	}
	return nil
}

func (f *layersFixture) yes(t *testing.T, l readmodel.SendList) {
	t.Helper()
	if err := f.approveList(l); err != nil {
		t.Fatalf("y: %v", err)
	}
}

// stackRefused is onStack with layer 2 made from the list and GitHub refusing the stack.
func stackRefused(t *testing.T) *layersFixture {
	t.Helper()
	f := onStack(t)
	f.hub.Next(fakegithub.StackFault{Status: 422, Message: "no"})
	f.yes(t, f.listOf(t, 2))
	if res := f.send(t); res.Stopped == "" || len(res.Published) != 1 || f.opOf(t, 2).State != "failed" {
		t.Fatalf("send = %+v, op %+v", res, f.opOf(t, 2))
	}
	return f
}

// On top of a stack it is in from the first, and one y makes the pull request and adds it.
func TestSendListAddsToStack(t *testing.T) {
	t.Parallel()
	f := onStack(t)
	l := f.listOf(t, 2)
	r := stackRow(l)
	st := l.Publish.Stack
	if r == nil || !r.Picked || r.Why != nil || st == nil || st.AddTo != 9 || st.Size != 3 || len(st.With) != 1 || st.With[0].Number != 1 {
		t.Fatalf("row %+v of %+v", r, st)
	}
	// It is not one thing more to send, on the list or on the overview.
	ov, err := f.s.Query.Overview(ctx, user, f.ids[1])
	if err != nil {
		t.Fatal(err)
	}
	if got := l.Count().Rows; got != 2 || ov.ToSend.Rows != got {
		t.Errorf("counted %d, on the overview %d", got, ov.ToSend.Rows)
	}
	f.yes(t, l)
	p, err := f.s.Publish.SendProgress(ctx, user, f.ids[1])
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Ops) != 2 || p.Ops[0].Kind != readmodel.SendRowPublish || p.Ops[1].Kind != readmodel.SendRowStack || p.Ops[1].Stack.Of != 1 || !p.Ops[1].Stack.Adds {
		t.Errorf("on its way: %+v", p.Ops)
	}
	if res := f.send(t); res.Stopped != "" || len(res.Published) != 1 || res.InStack != 2 {
		t.Fatalf("send = %+v", res)
	}
	if asks := f.hub.Asks(); len(asks) != 1 || asks[0].AddTo != 9 || len(asks[0].Pulls) != 1 {
		t.Errorf("asked %+v", asks)
	}
	if l := f.listOf(t, 2); stackRow(l) != nil || len(l.Sending.Ops) != 2 || l.Sending.Ops[1].State != "done" {
		t.Errorf("after: %+v, %+v", l.Rows, l.Sending)
	}
}

// Taken out, it is the plain pull request on the branch below as before.
func TestSendListStackTakenOut(t *testing.T) {
	t.Parallel()
	f := onStack(t)
	l := f.listOf(t, 2)
	stackRow(l).Picked = false
	f.yes(t, l)
	ov, err := f.s.Query.Overview(ctx, user, f.ids[1])
	if err != nil {
		t.Fatal(err)
	}
	if len(ov.Outbox) == 0 || ov.Outbox[0].Approval != "publish_pr" {
		t.Errorf("queued %+v", ov.Outbox)
	}
	if res := f.send(t); res.Stopped != "" || res.PRNumber == 0 || len(f.hub.Asks()) != 0 {
		t.Errorf("send = %+v, asked %+v", res, f.hub.Asks())
	}
}

// What the row is over what is right below, and whether it is in at first (design.md 2.3).
func TestSendListStackRows(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		n    int
		set  func(t *testing.T, f *layersFixture)
		row  bool
		in   bool
		add  int
		size int
		why  string
		warn string
	}{
		"nothing below": {n: 1},
		"in no stack":   {n: 2, set: func(t *testing.T, f *layersFixture) { t.Helper(); firstMade(t, f) }, row: true, size: 2},
		"in the middle": {n: 2, set: func(t *testing.T, f *layersFixture) {
			t.Helper()
			firstMade(t, f)
			f.pulls.Add(fakegithub.PR{Number: 41, Head: "over", Base: "feat/x", Title: "over"})
			f.pulls.SetStack(1, &fakegithub.Stack{Number: 9, Size: 2, Position: 1, Base: "main"})
			f.pulls.SetStack(41, &fakegithub.Stack{Number: 9, Size: 2, Position: 2, Base: "main"})
		}, row: true, why: "いちばん上ではない"},
		"GitHub does not tell of stacks": {n: 2, set: func(t *testing.T, f *layersFixture) {
			t.Helper()
			firstMade(t, f)
			f.fake.Fail("StackPulls", 502, "boom")
		}, row: true, why: "GitHub から読めません"},
		"not on its head": {n: 2, set: func(t *testing.T, f *layersFixture) {
			t.Helper()
			firstMade(t, f)
			f.pulls.SetStack(1, &fakegithub.Stack{Number: 9, Size: 1, Position: 1, Base: "main"})
			f.repo.Git("checkout", "-q", "feat/x")
			f.repo.Write("later.txt", "b\n")
			f.repo.Commit("later")
			f.repo.Git("checkout", "-q", "main")
			if _, err := f.s.Review.Refresh(ctx, user, f.ids[0]); err != nil {
				t.Fatal(err)
			}
		}, row: true, why: "積み直してください (TUI の b)"},
		"closed": {n: 2, set: func(t *testing.T, f *layersFixture) { t.Helper(); firstEnded(t, f, "CLOSED") }, warn: "#1 が閉じられています"},
		"merged": {n: 2, set: func(t *testing.T, f *layersFixture) { t.Helper(); firstEnded(t, f, "MERGED") }, warn: "#1 は merge 済み"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newLayers(t)
			if tc.set != nil {
				tc.set(t, f)
			}
			l := f.listOf(t, tc.n)
			r := stackRow(l)
			if l.Publish == nil {
				t.Fatalf("the pull request cannot be made: %v", l.Why)
			}
			var said []string
			for _, w := range l.Publish.Warnings {
				said = append(said, w.String())
			}
			if all := strings.Join(said, "\n"); !strings.Contains(all, tc.warn) {
				t.Errorf("says %q", all)
			}
			if (r != nil) != tc.row {
				t.Fatalf("row = %+v", r)
			}
			if r != nil {
				st := l.Publish.Stack
				why := i18n.Message(i18n.Ja, r.Why)
				if r.Picked != tc.in || (r.Why != nil) != (tc.why != "") || !strings.Contains(why, tc.why) || st.AddTo != tc.add || tc.size > 0 && st.Size != tc.size {
					t.Errorf("row = %+v (%q) of %+v", r, why, st)
				}
			}
			// Whatever is told of the stack, the pull request is made.
			f.yes(t, l)
			if res := f.send(t); res.Stopped != "" || res.PRNumber == 0 {
				t.Errorf("send = %+v", res)
			}
			if asks := f.hub.Asks(); len(asks) != 0 {
				t.Errorf("asked %+v", asks)
			}
		})
	}
}

// firstMade makes the pull request of the lowest layer, #1.
func firstMade(t *testing.T, f *layersFixture) {
	t.Helper()
	f.yes(t, f.listOf(t, 1))
	if res := f.send(t); res.PRNumber != 1 {
		t.Fatalf("send = %+v", res)
	}
}

func firstEnded(t *testing.T, f *layersFixture, state string) {
	t.Helper()
	firstMade(t, f)
	f.pulls.EditReview(1, func(r *fakegithub.ReviewData) { r.HeadOID = f.repo.OID("feat/x") })
	f.pulls.SetState(1, state)
	if _, err := f.s.Sync.SyncPR(ctx, user, f.ids[0], app.SyncOptions{Force: true}); err != nil {
		t.Fatal(err)
	}
}

// Put in by the user, a new stack is made with the one below.
func TestSendListNewStack(t *testing.T) {
	t.Parallel()
	f := newLayers(t)
	firstMade(t, f)
	l := f.listOf(t, 2)
	stackRow(l).Picked = true
	f.yes(t, l)
	if res := f.send(t); res.Stopped != "" || res.InStack != 2 {
		t.Fatalf("send = %+v", res)
	}
	if asks := f.hub.Asks(); len(asks) != 1 || asks[0].AddTo != 0 || !slices.Equal(asks[0].Pulls, []int{1, 2}) {
		t.Errorf("asked %+v", asks)
	}
}

// Nothing goes unseen: ApproveAll asks for the push and the text of a layer as of a pull
// request, whatever stack it goes in, and the screen of layers does not take one alone.
func TestSendListStackNeedsSeen(t *testing.T) {
	t.Parallel()
	f := onStack(t)
	l, err := f.s.Publish.SendList(ctx, user, f.ids[1])
	if err != nil {
		t.Fatal(err)
	}
	for i := range l.Rows {
		l.Rows[i].Picked = l.Rows[i].Why == nil
	}
	pv, ok := l.Screens()[0].(readmodel.PublishPreview)
	if !ok || pv.Stack == nil || len(pv.Stack.Layers) != 1 {
		t.Fatalf("screens = %+v", l.Screens())
	}
	var not *app.NotSeenError
	if err := f.approveList(l); !errors.As(err, &not) || len(not.Items) < 2 {
		t.Errorf("unseen: %v", err)
	}
	if _, err := f.s.Publish.ApproveLayers(ctx, user, app.ApproveInputOf(pv)); !errors.Is(err, app.ErrNotSeen) {
		t.Errorf("on the screen of layers: %v", err)
	}
	f.listOf(t, 2) // seen now
	if _, err := f.s.Publish.ApproveLayers(ctx, user, app.ApproveInputOf(pv)); !errors.Is(err, app.ErrNotSeen) {
		t.Errorf("on the screen of layers, seen: %v", err)
	}
	// Two and more are not approved by the list.
	g := newLayers(t)
	if _, err := g.s.Publish.ApproveAll(ctx, user, app.SendSelection{Screens: []readmodel.Screen{g.screenOf(t, 2, false)}}); !errors.Is(err, app.ErrLayersAlone) {
		t.Errorf("two layers: %v", err)
	}
	if n := f.count(t, `SELECT count(*) FROM outbox WHERE approval_kind = 'publish_stack'`); n != 0 {
		t.Errorf("%d queued", n)
	}
}

// What is approved is what was shown: another text, or another pull request below, since the
// list was read is refused.
func TestSendListStackChanged(t *testing.T) {
	t.Parallel()
	title := "べつの題"
	for name, change := range map[string]func(t *testing.T, f *layersFixture, l *readmodel.SendList){
		"the title": func(t *testing.T, f *layersFixture, _ *readmodel.SendList) {
			t.Helper()
			if _, err := f.s.Review.UpdateDescription(ctx, user, "", f.ids[1], &title, nil); err != nil {
				t.Fatal(err)
			}
		},
		"the one below": func(t *testing.T, _ *layersFixture, l *readmodel.SendList) {
			t.Helper()
			l.Publish.Stack.With[0].NodeID = "PR_other"
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := onStack(t)
			l := f.listOf(t, 2)
			change(t, f, &l)
			if err := f.approveList(l); err == nil {
				t.Error("approved")
			}
			f.send(t)
			if len(f.pulls.Creates()) != 1 {
				t.Errorf("made %s", f.made())
			}
		})
	}
}

// The stack refused, the pull request stays and only the stack is left: y sends that again
// and makes nothing twice, x gives it up.
func TestSendListStackLeft(t *testing.T) {
	t.Parallel()
	f := stackRefused(t)
	l := f.listOf(t, 2)
	r := stackRow(l)
	if r == nil || !r.Picked || r.Why != nil || r.Op == nil || r.Op.State != "failed" || !r.Op.Stack.Adds || r.Op.Stack.Of != 1 || l.Publish != nil || len(l.Rows) != 1 {
		t.Fatalf("rows = %+v", l.Rows)
	}
	if len(l.Sending.Ops) != 2 || l.Sending.Ops[0].State != "done" || l.Sending.Ops[1].State != "failed" {
		t.Errorf("sent = %+v", l.Sending.Ops)
	}
	ov, err := f.s.Query.Overview(ctx, user, f.ids[1])
	if err != nil {
		t.Fatal(err)
	}
	if n := l.Count(); n.Failed != 1 || ov.ToSend.Failed != 1 || n.Rows != ov.ToSend.Rows {
		t.Errorf("counted %+v, on the overview %+v", n, ov.ToSend)
	}
	if len(l.Screens()) != 0 {
		t.Errorf("screens = %+v", l.Screens())
	}
	// Not by an agent, nor of another change.
	if err := f.s.Publish.RetryStack(ctx, agent, f.ids[1], r.Op.ID); err == nil {
		t.Error("an agent sent it again")
	}
	if err := f.s.Publish.RetryStack(ctx, user, f.ids[2], r.Op.ID); !errors.Is(err, app.ErrNothingToRetry) {
		t.Errorf("of another change: %v", err)
	}
	f.yes(t, l)
	if res := f.send(t); res.Stopped != "" || res.InStack != 2 || len(res.Published) != 0 || res.PRNumber != 0 {
		t.Fatalf("send = %+v", res)
	}
	if asks := f.hub.Asks(); len(asks) != 2 || asks[1].AddTo != 9 || len(f.pulls.Creates()) != 2 {
		t.Errorf("asked %+v, %d made", asks, len(f.pulls.Creates()))
	}
	if err := f.s.Publish.RetryStack(ctx, user, f.ids[1], r.Op.ID); !errors.Is(err, app.ErrNothingToRetry) {
		t.Errorf("sent already: %v", err)
	}

	g := stackRefused(t)
	op := stackRow(g.listOf(t, 2)).Op.ID
	if n, err := g.s.Publish.StopSending(ctx, user, g.ids[1], op); err != nil || n != 1 {
		t.Fatalf("x: %d, %v", n, err)
	}
	if l := g.listOf(t, 2); stackRow(l) != nil || g.opOf(t, 2).State != "discarded" {
		t.Errorf("after x: %+v", l.Rows)
	}
}

// An answer that is lost, of the pull request or of the stack, is looked for on GitHub, and
// neither is made twice.
func TestSendListStackAnswerLost(t *testing.T) {
	t.Parallel()
	for name, cut := range map[string]func(f *layersFixture){
		"of the pull request": func(f *layersFixture) { f.fake.CutAfter("CreatePullRequest", 1) },
		"of the stack":        func(f *layersFixture) { f.hub.Next(fakegithub.StackFault{Cut: true}) },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := onStack(t)
			l := f.listOf(t, 2)
			cut(f)
			f.yes(t, l)
			f.send(t)
			f.send(t)
			if o := f.opOf(t, 2); o.State != "done" {
				t.Errorf("op = %+v", o)
			}
			n := 0
			for _, p := range f.pulls.List() {
				if p.Head == "feat/y" && p.Stack != nil && p.Stack.Number == 9 && p.Stack.Position == 3 {
					n++
				}
			}
			if n != 1 || len(f.pulls.List()) != 3 || len(f.hub.Asks()) != 1 {
				t.Errorf("made %s, asked %+v", f.made(), f.hub.Asks())
			}
		})
	}
}

// Another pull request was put on the one below after the approval: this one is made, and is
// put in no other stack than the one shown.
func TestSendListStackTopMoved(t *testing.T) {
	t.Parallel()
	f := onStack(t)
	f.yes(t, f.listOf(t, 2))
	f.pulls.Add(fakegithub.PR{Number: 41, Head: "over", Base: "feat/x", Title: "over"})
	f.pulls.SetStack(41, &fakegithub.Stack{Number: 9, Size: 3, Position: 3, Base: "main"})
	f.send(t)
	if len(f.pulls.Creates()) != 2 || len(f.hub.Asks()) != 0 {
		t.Errorf("made %s, asked %+v", f.made(), f.hub.Asks())
	}
	if r := stackRow(f.listOf(t, 2)); r == nil || r.Op == nil || !r.Op.Stuck() {
		t.Errorf("row = %+v", r)
	}
}

// A layer linked to its pull request by another way than its own send counts as made too, or
// what is left would ask for the pull request again.
func TestSendListStackLeftOfLinked(t *testing.T) {
	t.Parallel()
	f := stackRefused(t)
	f.rewrite(t, `UPDATE outbox SET state = 'pending', result = json_remove(result, '$.made', '$.through') WHERE kind = 'publish_stack'`)
	f.s = f.open(t)
	f.hub.Next(fakegithub.StackFault{Status: 422, Message: "no"})
	f.send(t)
	if r := stackRow(f.listOf(t, 2)); r == nil || r.Op == nil || r.Op.State != "failed" || len(f.pulls.Creates()) != 2 {
		t.Errorf("row = %+v, made %s", r, f.made())
	}
}

// RetryStack takes only what has nothing but the stack left: not one stopped before its pull
// request was made.
func TestRetryStackOnlyTheStack(t *testing.T) {
	t.Parallel()
	f := onStack(t)
	f.refusePush(t, "feat/y")
	f.yes(t, f.listOf(t, 2))
	f.send(t)
	f.allowPush(t)
	l := f.listOf(t, 2)
	i := slices.IndexFunc(l.Rows, func(r readmodel.SendRow) bool { return r.Kind == readmodel.SendRowPublish })
	if i < 0 || l.Rows[i].Op == nil || l.Rows[i].Op.State != "failed" || !l.Publish.Reapprove {
		t.Fatalf("rows = %+v", l.Rows)
	}
	if err := f.s.Publish.RetryStack(ctx, user, f.ids[1], l.Rows[i].Op.ID); !errors.Is(err, app.ErrNothingToRetry) {
		t.Errorf("sent again: %v", err)
	}
	// Approved again it keeps the choice of the approval that stopped.
	if r := stackRow(l); r == nil || r.Op != nil || !r.Picked {
		t.Errorf("row = %+v", r)
	}
	f.yes(t, l)
	if res := f.send(t); res.Stopped != "" || res.InStack != 2 || len(f.pulls.Creates()) != 2 {
		t.Errorf("send = %+v, made %s", res, f.made())
	}
}

// The choice of the approval that stopped stays: one taken out, or never there, is out.
func TestSendListStackKeepsOut(t *testing.T) {
	t.Parallel()
	f := onStack(t)
	f.refusePush(t, "feat/y")
	l := f.listOf(t, 2)
	stackRow(l).Picked = false
	f.yes(t, l)
	f.send(t)
	f.allowPush(t)
	if r := stackRow(f.listOf(t, 2)); r == nil || r.Picked || r.Why != nil {
		t.Errorf("row = %+v", r)
	}
}

// What is left of a stack is not thrown away by an answer approved after it, on its change
// or on one of a layer below (design.md 5.3); one still being sent is waited for.
func TestStackLeftSurvivesAnswers(t *testing.T) {
	t.Parallel()
	for name, by := range map[string]func(t *testing.T, f *layersFixture, id string) error{
		"the TUI": func(_ *testing.T, f *layersFixture, id string) error {
			pv, err := f.s.Publish.PrepareRespond(ctx, user, id, false)
			if err == nil {
				_, err = f.s.approveScreen(ctx, user, pv)
			}
			return err
		},
		"the browser": func(t *testing.T, f *layersFixture, id string) error {
			t.Helper()
			webCreds(f.s.Publish, &memCreds{counts: map[string]uint32{}})
			pv, err := f.s.Publish.PrepareRespond(ctx, web, id, false)
			if err == nil {
				proof, _ := webApprove(t, f.pubFixture, newSoftKey(t), pv.Repo, pv)
				_, err = f.s.Publish.ApproveVerified(ctx, web, pv, proof)
			}
			return err
		},
	} {
		for n := 1; n <= 2; n++ {
			t.Run(fmt.Sprint(name, " ", n), func(t *testing.T) {
				t.Parallel()
				f := newLayers(t)
				f.hub.Next(fakegithub.StackFault{Status: 422, Message: "no"})
				f.approveLayers(t, 2, nil)
				f.send(t)
				if o := f.opOf(t, 2); o.State != "failed" {
					t.Fatalf("op = %+v", o)
				}
				branch := []string{"feat/x", "feat/y"}[n-1]
				f.pulls.EditReview(n, func(r *fakegithub.ReviewData) { r.HeadOID = f.repo.OID(branch) })
				f.repo.Git("checkout", "-q", branch)
				f.repo.Write("fix.txt", "b\n")
				f.repo.Commit("fix")
				f.repo.Git("checkout", "-q", "main")
				if _, err := f.s.Review.Refresh(ctx, user, f.ids[n-1]); err != nil {
					t.Fatal(err)
				}
				if err := by(t, f, f.ids[n-1]); err != nil {
					t.Fatalf("approve: %v", err)
				}
				f.send(t)
				if n := f.count(t, `SELECT count(*) FROM outbox WHERE kind = 'publish_stack' AND state = 'failed'`); n != 1 {
					t.Error("what was left is gone")
				}
				if oid, _ := f.remoteOID(branch); oid != f.repo.OID(branch) {
					t.Error("the answer's push did not go")
				}
				if r := stackRow(f.listOf(t, 2)); r == nil || r.Op == nil {
					t.Error("not on the list of the topmost")
				}
				if r := stackRow(f.listOf(t, 1)); r != nil {
					t.Errorf("on the list of the layer below: %+v", r)
				}
			})
		}
	}
}

// Merging and bringing the base in line, which would leave it behind, are refused while it is
// there, on every layer, saying on which change it is settled.
func TestStackLeftKeepsMergeWaiting(t *testing.T) {
	t.Parallel()
	f := newLayers(t)
	f.hub.Next(fakegithub.StackFault{Status: 422, Message: "no"})
	f.approveLayers(t, 2, nil)
	f.send(t)
	for n := 1; n <= 2; n++ {
		f.listOf(t, n) // (GitHub knows the heads)
		if _, err := f.s.Sync.SyncPR(ctx, user, f.ids[n-1], app.SyncOptions{Force: true}); err != nil {
			t.Fatal(err)
		}
		_, err := f.s.Publish.PrepareMerge(ctx, user, f.ids[n-1])
		says := i18n.Message(i18n.Ja, err)
		// (The upper one waits for #1 to be merged first.)
		if err == nil || n == 1 && !strings.Contains(says, "feat/y の GitHub の stack に入れる所が残っています") {
			t.Errorf("merge on layer %d: %v", n, err)
		}
		f.pulls.EditReview(n, func(r *fakegithub.ReviewData) { r.BaseRef = "low" })
		if _, err := f.s.Sync.SyncPR(ctx, user, f.ids[n-1], app.SyncOptions{Force: true}); err != nil {
			t.Fatal(err)
		}
		_, err = f.s.Publish.PrepareAlignBase(ctx, user, f.ids[n-1])
		if !errors.Is(err, app.ErrAlignUnfinished) || !strings.Contains(i18n.Message(i18n.Ja, err), "feat/y の GitHub の stack に入れる所が残っています") {
			t.Errorf("align on layer %d: %v", n, err)
		}
	}
	if o := f.opOf(t, 2); o.State != "failed" {
		t.Errorf("op = %+v", o)
	}
}

// Only a pull request further down is in a stack: the row says so and is out; put in, both are
// added.
func TestSendListAddsTheOneBelowToo(t *testing.T) {
	t.Parallel()
	f := onStack(t)
	l := f.listOf(t, 2)
	stackRow(l).Picked = false
	f.yes(t, l)
	f.send(t)
	l = f.listOf(t, 3)
	r, st := stackRow(l), l.Publish.Stack
	if r == nil || r.Picked || r.Why != nil || st.AddTo != 9 || len(st.With) != 2 || st.Size != 4 {
		t.Fatalf("row %+v of %+v", r, st)
	}
	r.Picked = true
	f.yes(t, l)
	if res := f.send(t); res.Stopped != "" {
		t.Fatalf("send = %+v", res)
	}
	if asks := f.hub.Asks(); len(asks) != 1 || asks[0].AddTo != 9 || len(asks[0].Pulls) != 2 || asks[0].Pulls[0] != st.With[1].Number {
		t.Errorf("asked %+v", asks)
	}
}
