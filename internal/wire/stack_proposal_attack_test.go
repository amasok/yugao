package wire

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/readmodel"
)

// Putting, reading and taking away a proposal asks GitHub nothing: it goes while GitHub
// answers nothing but errors, and nothing waits to be sent.
func TestAttackStackProposalAsksGitHubNothing(t *testing.T) {
	t.Parallel()
	f := newLayers(t)
	firstMade(t, f)
	asked := len(f.fake.Queries())
	for _, op := range []string{"StackPulls", "Viewer", "RepoMeta", "PullRequest"} {
		f.fake.Fail(op, 429, "slow down")
	}
	for _, choice := range []string{"add", "new", "none", "clear", "add"} {
		f.ask(t, 2, choice)
		if _, err := f.s.Query.Detail(ctx, agent, f.ids[1]); err != nil {
			t.Fatal(err)
		}
		if _, err := f.s.Query.Describe(ctx, agent, f.ids[1]); err != nil {
			t.Fatal(err)
		}
	}
	if n := len(f.fake.Queries()); n != asked {
		t.Errorf("%d requests to GitHub: %+v", n-asked, f.fake.Queries()[asked:])
	}
	if n := f.count(t, `SELECT count(*) FROM outbox WHERE state <> 'done'`); n != 0 {
		t.Errorf("%d waiting to be sent", n)
	}
}

// The row rewritten past the store, of the form all the same: whoever it says put it, and
// when, no word of it is on the list, and what is approved is what the row shows.
func TestAttackStackProposalRowRewritten(t *testing.T) {
	t.Parallel()
	f := onStack(t)
	// plain is the list's rows without what the proposal may change: the first check of the
	// row of the stack.
	plain := func(l readmodel.SendList) []readmodel.SendRow {
		var out []readmodel.SendRow
		for _, r := range l.Rows {
			if r.Kind == readmodel.SendRowStack {
				r.Picked, r.Agent, r.Advice = false, false, readmodel.StackAdvice{}
			}
			out = append(out, r)
		}
		return out
	}
	was := f.listOf(t, 2)
	f.ask(t, 2, "add")
	f.exec(t, `UPDATE stack_proposals SET choice = 'none', proposed_by = 'agent:mcp:SEND-IT-NOW',
		proposed_at = '9999-12-31T23:59:59.000000000Z'`)
	l := f.listOf(t, 2)
	if !reflect.DeepEqual(plain(l), plain(was)) {
		t.Errorf("more than the first check:\n%+v\nwas\n%+v", plain(l), plain(was))
	}
	if r := stackRow(l); r == nil || r.Picked || r.Agent || !r.Advice.Used() {
		t.Errorf("row = %+v", r)
	}
	if s := fmt.Sprintf("%+v %+v %+v", l.Rows, l.Screens(), l.Publish); strings.Contains(s, "SEND-IT-NOW") {
		t.Errorf("the writer's name is on the list: %s", s)
	}
	f.yes(t, l)
	if n := f.count(t, `SELECT count(*) FROM outbox WHERE payload LIKE '%SEND-IT-NOW%'`); n != 0 {
		t.Error("the writer's name is in what was approved")
	}
	if res := f.send(t); res.Stopped != "" || res.PRNumber == 0 || len(f.hub.Asks()) != 0 {
		t.Errorf("send = %+v, asked %+v", res, f.hub.Asks())
	}
}

// Of several layers too, the user's choice at the approval that stopped comes before a
// proposal of none.
func TestAttackStackProposalLayersKeepTheUsersChoice(t *testing.T) {
	t.Parallel()
	for name, in := range map[string]bool{"in": true, "out": false} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newLayers(t)
			f.refusePush(t, "feat/y")
			f.approveLayers(t, 3, func(pv *readmodel.PublishPreview) { pv.Stack.Stack = in })
			if res := f.send(t); res.Stopped == "" {
				t.Fatalf("send = %+v", res)
			}
			f.allowPush(t)
			f.ask(t, 3, app.ProposeStackInput{Choice: "none"}.Choice)
			st := f.screenOf(t, 3, true).Stack
			if st == nil || st.Stack != in {
				t.Fatalf("stack = %+v", st)
			}
			if !st.Advice.Kept || st.Advice.Used() {
				t.Errorf("advice = %+v", st.Advice)
			}
		})
	}
}
