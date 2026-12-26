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

// An agent's proposal of the stack on the list of what to send (openspec/changes/archive/2026-12-26-stack-add-one
// design-agent.md 3・4 章), through the real store and git and the fake GitHub.

// ask puts the agent's proposal on layer n.
func (f *layersFixture) ask(t *testing.T, n int, choice string) {
	t.Helper()
	if _, err := f.s.Review.ProposeStack(ctx, agent, "", f.ids[n-1], app.ProposeStackInput{Choice: choice}); err != nil {
		t.Fatalf("propose %s: %v", choice, err)
	}
}

func (f *layersFixture) setBase(t *testing.T, n int, base string) {
	t.Helper()
	if _, err := f.s.Review.SetBase(ctx, agent, f.ids[n-1], base); err != nil {
		t.Fatal(err)
	}
}

// inStack puts #1 in a stack of GitHub's, at its top or not.
func inStack(f *layersFixture, top bool) {
	n := 1
	if !top {
		n = 2
		f.pulls.Add(fakegithub.PR{Number: 41, Head: "over", Base: "feat/x", Title: "over"})
		f.pulls.SetStack(41, &fakegithub.Stack{Number: 9, Size: n, Position: 2, Base: "main"})
	}
	f.pulls.SetStack(1, &fakegithub.Stack{Number: 9, Size: n, Position: 1, Base: "main"})
}

// What the proposal makes of the row: used where it fits, and where it does not the value of
// the table with the reason; put alone, it sends nothing. y sends what the row shows.
func TestStackProposalRows(t *testing.T) {
	t.Parallel()
	type fix = layersFixture
	for name, tc := range map[string]struct {
		n      int // the layer (0: 2)
		choice string
		set    func(t *testing.T, f *fix) // before the proposal (#1 is made)
		then   func(t *testing.T, f *fix) // after it
		in     bool
		used   bool
		why    string // why it is not used
		cannot bool   // the row cannot be picked
		noRow  bool
		asks   int
	}{
		"new":             {choice: "new", in: true, used: true, asks: 1},
		"add":             {choice: "add", set: func(_ *testing.T, f *fix) { inStack(f, true) }, in: true, used: true, asks: 1},
		"none":            {choice: "none", set: func(_ *testing.T, f *fix) { inStack(f, true) }, used: true},
		"none, no stack":  {choice: "none", used: true},
		"add, not in one": {choice: "add", why: "#1 は stack に入っていません"},
		"new, in one already": {choice: "new", then: func(_ *testing.T, f *fix) { inStack(f, true) }, in: true, asks: 1,
			why: "#1 はもう stack に入っています"},
		"add, in the middle": {choice: "add", then: func(_ *testing.T, f *fix) { inStack(f, false) }, cannot: true, why: "いちばん上ではない"},
		"new, in the middle": {choice: "new", then: func(_ *testing.T, f *fix) { inStack(f, false) }, cannot: true, why: "いちばん上ではない"},
		"the base moved": {choice: "new", then: func(t *testing.T, f *fix) {
			t.Helper()
			f.setBase(t, 2, "main")
		}, cannot: true, why: "base が変わりました"},
		"none, the base moved": {choice: "none", then: func(t *testing.T, f *fix) {
			t.Helper()
			f.setBase(t, 2, "main")
		}, noRow: true},
		"none, moved onto another": {n: 3, choice: "none", set: func(_ *testing.T, f *fix) { inStack(f, true) }, then: func(t *testing.T, f *fix) {
			t.Helper()
			f.setBase(t, 3, "feat/x")
		}, in: true, asks: 1, why: "base が変わりました"},
		"the change below is another": {choice: "new", then: func(t *testing.T, f *fix) {
			t.Helper()
			f.exec(t, `UPDATE stack_proposals SET under_change = '`+f.ids[2]+`'`)
		}, why: "下の変更が変わりました"},
		"the one below merged":       {choice: "add", then: func(t *testing.T, f *fix) { t.Helper(); endFirst(t, f, "MERGED") }, cannot: true, why: "#1 は merge 済み"},
		"the one below closed":       {choice: "new", then: func(t *testing.T, f *fix) { t.Helper(); endFirst(t, f, "CLOSED") }, cannot: true, why: "#1 が閉じられています"},
		"none, the one below merged": {choice: "none", then: func(t *testing.T, f *fix) { t.Helper(); endFirst(t, f, "MERGED") }, noRow: true},
		"GitHub does not tell":       {choice: "add", then: func(_ *testing.T, f *fix) { f.fake.Fail("StackPulls", 502, "boom") }, cannot: true, why: "GitHub から読めません"},
		"a row of no form": {choice: "new", then: func(t *testing.T, f *fix) {
			t.Helper()
			f.exec(t, `UPDATE stack_proposals SET base_branch = 'send it' || char(27) || '[2J'`)
		}},
		"taken away": {choice: "new", then: func(t *testing.T, f *fix) { t.Helper(); f.ask(t, 2, "clear") }},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newLayers(t)
			firstMade(t, f)
			made := len(f.pulls.Creates())
			if tc.set != nil {
				tc.set(t, f)
			}
			n := max(tc.n, 2)
			f.ask(t, n, tc.choice)
			// Nothing goes, and nothing waits to.
			if res := f.send(t); len(f.pulls.Creates()) != made || len(f.hub.Asks()) != 0 || f.count(t, `SELECT count(*) FROM outbox WHERE state <> 'done'`) != 0 {
				t.Fatalf("the proposal alone sent %+v", res)
			}
			if tc.then != nil {
				tc.then(t, f)
			}
			l := f.listOf(t, n)
			r := stackRow(l)
			if (r == nil) != tc.noRow {
				t.Fatalf("row = %+v", r)
			}
			if r != nil {
				if why := r.Advice.Why.String(); r.Picked != tc.in || (r.Why != nil) != tc.cannot || r.Advice.Used() != tc.used ||
					(why != "") != (tc.why != "") || !strings.Contains(why, tc.why) || r.Agent != (tc.used && tc.choice != "none") || r.Advice.Kept {
					t.Errorf("row = %+v", r)
				}
				if tc.cannot && i18n.Message(i18n.Ja, r.Why) == "" {
					t.Error("it does not say why it cannot be picked")
				}
			}
			f.yes(t, l)
			if res := f.send(t); res.Stopped != "" || res.PRNumber == 0 {
				t.Fatalf("send = %+v", res)
			}
			if asks := f.hub.Asks(); len(asks) != tc.asks {
				t.Errorf("asked %+v", asks)
			}
			// With the pull request it is gone.
			if c := f.count(t, `SELECT count(*) FROM stack_proposals`); c != 0 {
				t.Errorf("%d proposals left", c)
			}
			if d, err := f.s.Query.Detail(ctx, agent, f.ids[n-1]); err != nil || d.ProposedStack != nil {
				t.Errorf("%+v, %v", d.ProposedStack, err)
			}
		})
	}
}

// endFirst ends #1 on GitHub, and syncs it.
func endFirst(t *testing.T, f *layersFixture, state string) {
	t.Helper()
	f.pulls.EditReview(1, func(r *fakegithub.ReviewData) { r.HeadOID = f.repo.OID("feat/x") })
	f.pulls.SetState(1, state)
	if _, err := f.s.Sync.SyncPR(ctx, user, f.ids[0], app.SyncOptions{}); err != nil {
		t.Fatal(err)
	}
}

// Over one that is in none, over one in a stack, neither fits: what is there is not changed
// by a proposal meant for another.
func TestStackProposalFurtherDown(t *testing.T) {
	t.Parallel()
	f := onStack(t)
	l := f.listOf(t, 2)
	stackRow(l).Picked = false
	f.yes(t, l)
	f.send(t)
	for choice, why := range map[string]string{"add": "は stack に入っていません", "new": "#1 はもう stack に入っています"} {
		f.ask(t, 3, choice)
		if r := stackRow(f.listOf(t, 3)); r == nil || r.Picked || r.Why != nil || !strings.Contains(r.Advice.Why.String(), why) {
			t.Errorf("%s: row = %+v", choice, r)
		}
	}
}

// The user's choice at the approval that stopped comes before the proposal, either way.
func TestStackProposalKeepsTheUsersChoice(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		picked bool
		choice string
		add    bool
	}{
		"taken out, proposed add": {choice: "add", add: true},
		"put in, proposed none":   {picked: true, choice: "none", add: true},
		"put in, proposed new":    {picked: true, choice: "new"},
		"left out, proposed new":  {choice: "new"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newLayers(t)
			firstMade(t, f)
			if tc.add {
				inStack(f, true)
			}
			f.refusePush(t, "feat/y")
			l := f.listOf(t, 2)
			stackRow(l).Picked = tc.picked
			f.yes(t, l)
			f.send(t)
			f.allowPush(t)
			f.ask(t, 2, tc.choice)
			if r := stackRow(f.listOf(t, 2)); r == nil || r.Picked != tc.picked || r.Why != nil || !r.Advice.Kept || r.Agent {
				t.Errorf("row = %+v", r)
			}
		})
	}
}

// What is approved does not change with a proposal put, changed or taken away after the list
// was read, nor after the approval: it is of what was shown, and no word of the proposal is in
// it.
func TestStackProposalAfterTheList(t *testing.T) {
	t.Parallel()
	for _, then := range []string{"", "none", "new", "clear"} {
		f := onStack(t)
		if then == "clear" {
			f.ask(t, 2, "add")
		}
		l := f.listOf(t, 2)
		if then != "" {
			f.ask(t, 2, then)
		}
		// (what the row is told by is the stack alone: the user's own pick of it stays)
		if was, now := stackRow(l), stackRow(f.listOf(t, 2)); was.Digest != now.Digest {
			t.Errorf("%q: the digest is of the proposal: %s, %s", then, was.Digest, now.Digest)
		}
		f.yes(t, l)
		if o := f.opOf(t, 2); o.State != "pending" || o.Kind != "publish_stack" {
			t.Errorf("%q: op = %+v", then, o)
		}
		if n := f.count(t, `SELECT count(*) FROM outbox WHERE payload LIKE '%dvice%' OR payload LIKE '%agent:%'`); n != 0 {
			t.Errorf("%q: the payload has the proposal", then)
		}
		f.ask(t, 2, "none") // (approved: what is queued stays as it is)
		if res := f.send(t); res.Stopped != "" || res.InStack != 2 {
			t.Errorf("%q: send = %+v", then, res)
		}
		if asks := f.hub.Asks(); len(asks) != 1 || asks[0].AddTo != 9 {
			t.Errorf("%q: asked %+v", then, asks)
		}
	}
}

// The base moved by the agent asks for what is seen again: the text goes to another branch.
func TestSetBaseUnsees(t *testing.T) {
	t.Parallel()
	f := onStack(t)
	f.ask(t, 2, "add")
	was := f.listOf(t, 2) // (all of it seen)
	f.setBase(t, 2, "main")
	l, err := f.s.Publish.SendList(ctx, user, f.ids[1])
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(l.Rows, func(r readmodel.SendRow) bool { return r.Kind == readmodel.SendRowPublish })
	if i < 0 || l.Rows[i].AllSeen() {
		t.Errorf("rows = %+v", l.Rows)
	}
	for i := range l.Rows {
		l.Rows[i].Picked = l.Rows[i].Why == nil
	}
	var not *app.NotSeenError
	if err := f.approveList(l); !errors.As(err, &not) {
		t.Errorf("the list as it is now: %v", err)
	}
	if err := f.approveList(was); err == nil {
		t.Error("the list of before is approved")
	}
	if n := f.count(t, `SELECT count(*) FROM outbox WHERE state = 'pending'`); n != 0 {
		t.Errorf("%d queued", n)
	}
}

// Several layers are made a stack from the first: only none says more, on their own screen
// in the TUI and in the browser alike.
func TestStackProposalOfLayers(t *testing.T) {
	t.Parallel()
	f := newLayers(t)
	for _, tc := range []struct {
		choice   string
		on, used bool
	}{{"add", true, false}, {"new", true, false}, {"none", false, true}} {
		f.ask(t, 3, tc.choice)
		st := f.screenOf(t, 3, false).Stack
		if st == nil || len(st.Layers) != 3 || !st.CanStack || st.Stack != tc.on || st.Advice.Used() != tc.used {
			t.Errorf("%s: %+v", tc.choice, st)
		}
	}
	// Of a layer below it says nothing.
	f.ask(t, 3, "clear")
	f.ask(t, 2, "none")
	if st := f.screenOf(t, 3, false).Stack; !st.Stack || st.Advice != (readmodel.StackAdvice{}) {
		t.Errorf("of the one below: %+v", st)
	}
	f.ask(t, 3, "none")
	if pv, err := f.s.Publish.Prepare(ctx, actor.UserWeb, f.ids[2], false); err != nil || pv.Stack.Stack || !pv.Stack.Advice.Used() {
		t.Errorf("in the browser: %+v, %v", pv.Stack, err)
	}
	f.approveLayers(t, 3, nil)
	if res := f.send(t); res.Stopped != "" || len(res.Published) != 3 || len(f.hub.Asks()) != 0 {
		t.Errorf("send = %+v, asked %+v", res, f.hub.Asks())
	}
	if n := f.count(t, `SELECT count(*) FROM stack_proposals`); n != 0 {
		t.Errorf("%d proposals left", n)
	}
}

// approval show says where the stack is chosen, and the proposal there is, from the store
// alone; with nothing of one's own below and no proposal it says nothing.
func TestApprovalShowSaysOfTheStack(t *testing.T) {
	t.Parallel()
	one := func(t *testing.T) *layersFixture { return layersOn(t, published(t)) }
	const chosen, asked = "GitHub の stack に足すかは、承認の画面で選びます", "agent の案: "
	for name, tc := range map[string]struct {
		f    func(t *testing.T) *layersFixture
		n    int
		set  func(t *testing.T, f *layersFixture)
		want string // how the one warning of the stack begins ("": there is none)
	}{
		"over a pull request":  {f: one, n: 2, want: chosen},
		"add":                  {f: one, n: 2, set: func(t *testing.T, f *layersFixture) { f.ask(t, 2, "add") }, want: asked + "GitHub の stack に足す"},
		"new":                  {f: one, n: 2, set: func(t *testing.T, f *layersFixture) { f.ask(t, 2, "new") }, want: asked + "新しい GitHub の stack を作る"},
		"none":                 {f: one, n: 2, set: func(t *testing.T, f *layersFixture) { f.ask(t, 2, "none") }, want: asked + "GitHub の stack にしない"},
		"several":              {f: one, n: 3},
		"several, none":        {f: one, n: 3, set: func(t *testing.T, f *layersFixture) { f.ask(t, 3, "none") }, want: asked + "GitHub の stack にしない"},
		"nothing below":        {f: newLayers, n: 1},
		"nothing below, none":  {f: newLayers, n: 1, set: func(t *testing.T, f *layersFixture) { f.ask(t, 1, "none") }},
		"moved, still told of": {f: one, n: 2, set: func(t *testing.T, f *layersFixture) { f.ask(t, 2, "add"); f.setBase(t, 2, "main") }, want: asked + "GitHub の stack に足す"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := tc.f(t)
			if tc.set != nil {
				tc.set(t, f)
			}
			from := len(f.fake.Queries())
			s := screenOf(t, showApproval(t, f.repo.Dir, f.ids[tc.n-1]), readmodel.ScreenPublish)
			if ops, _ := queriesOf(f.pubFixture, from); len(ops) != 0 {
				t.Errorf("GitHub was asked: %v", ops)
			}
			var got []string
			for _, w := range s.Warnings {
				if strings.Contains(w.String(), "GitHub の stack") {
					got = append(got, w.String())
				}
			}
			if !s.Opens || tc.want == "" && len(got) != 0 || tc.want != "" && (len(got) != 1 || !strings.HasPrefix(got[0], tc.want)) {
				t.Errorf("warnings = %q (opens %v, %v)", got, s.Opens, s.WhyNot)
			}
		})
	}
}
