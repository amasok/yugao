package outbox

import (
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
)

var (
	stackHead1 = strings.Repeat("1a", 20)
	stackHead2 = strings.Repeat("2b", 20)
	stackHead3 = strings.Repeat("3c", 20)
	stackAt    = time.Date(2026, 12, 25, 9, 0, 0, 0, time.UTC)
)

func stackPayload() MergePayload {
	return MergePayload{Owner: "octo", Name: "hello", Number: 2, PRNodeID: "PR_2", Branch: "feat/b", HeadOID: stackHead2,
		BaseBranch: "main", BaseRepo: "octo/hello", Method: MethodSquash, Stack: 40,
		Layers: []MergeLayer{{Number: 1, PRNodeID: "PR_1", Branch: "feat/a", HeadOID: stackHead1, ChangeID: "chg_1"},
			{Number: 2, PRNodeID: "PR_2", Branch: "feat/b", HeadOID: stackHead2, ChangeID: "chg_2"}}}
}

// stackOn is GitHub's stack as it was approved: three pull requests, the two at the bottom
// asked for.
func stackOn() StackState {
	pr := func(n string, num int, branch, head, base string) StackPull {
		return StackPull{NodeID: n, Number: num, State: "OPEN", Mine: true, Branch: branch, HeadOID: head, BaseBranch: base, BaseRepo: "Octo/hello"}
	}
	s := StackState{Number: 40, Base: "main", Whole: true, At: stackAt, Pulls: []StackPull{
		pr("PR_1", 1, "feat/a", stackHead1, "main"), pr("PR_2", 2, "feat/b", stackHead2, "feat/a"), pr("PR_3", 3, "feat/c", stackHead3, "feat/b")}}
	s.Asked = slices.Clone(s.Pulls[:2])
	return s
}

// both changes pull request i of the stack, as asked and as listed.
func both(s *StackState, i int, f func(x *StackPull)) {
	f(&s.Pulls[i])
	if i < len(s.Asked) {
		f(&s.Asked[i])
	}
}

func merge(n int) func(s *StackState) {
	return func(s *StackState) {
		for i := range n {
			both(s, i, func(x *StackPull) { x.State = "MERGED" })
		}
	}
}

func TestNewMergeApprovalOfAStack(t *testing.T) {
	t.Parallel()
	approve := func(p MergePayload) ([]Op, error) {
		return NewMergeApproval(MergeApproval{ChangeID: "chg_2", ApprovalID: "apv_1", ID: "op_1", DeleteID: "op_2", By: actor.UserTUI, At: stackAt,
			Viewer: Viewer{ID: "U_me", Login: "me"}, Merge: p})
	}
	ops, err := approve(stackPayload())
	if err != nil || len(ops) != 1 || !slices.Equal(ChangesOf(ops[0]), []string{"chg_1", "chg_2"}) {
		t.Fatalf("%+v, %v", ops, err)
	}
	for name, change := range map[string]func(p *MergePayload){
		"no number":       func(p *MergePayload) { p.Stack = 0 },
		"no layers":       func(p *MergePayload) { p.Layers = nil },
		"another top":     func(p *MergePayload) { p.Layers = p.Layers[:1] },
		"another head":    func(p *MergePayload) { p.HeadOID = stackHead3 },
		"the change":      func(p *MergePayload) { p.Layers[1].ChangeID = "chg_9" },
		"a change twice":  func(p *MergePayload) { p.Layers[0].ChangeID = "chg_2" },
		"a PR twice":      func(p *MergePayload) { p.Layers[0].PRNodeID = "PR_2" },
		"the base branch": func(p *MergePayload) { p.Layers[0].Branch = "main" },
		"no change":       func(p *MergePayload) { p.Layers[0].ChangeID = "" },
		"a cleanup":       func(p *MergePayload) { p.Cleanup = &MergeCleanup{GHBranch: true} },
		"too many": func(p *MergePayload) {
			top := p.Layers[1]
			p.Layers = p.Layers[:1]
			for i := range MaxMergeLayers - 1 {
				c := string(rune('c' + i))
				p.Layers = append(p.Layers, MergeLayer{Number: 10 + i, PRNodeID: "PR_x" + c, Branch: "b/" + c, HeadOID: stackHead3, ChangeID: "chg_x" + c})
			}
			p.Layers = append(p.Layers, top)
		},
	} {
		p := stackPayload()
		change(&p)
		if _, err := approve(p); !errors.Is(err, ErrBadLayers) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// The rows of an operation's changes count only when they are the signed payload's.
func TestLayersMatch(t *testing.T) {
	t.Parallel()
	p, one := stackPayload(), stackPayload()
	one.Stack, one.Layers = 0, nil
	for name, tt := range map[string]struct {
		merge *MergePayload
		rows  []string
		want  bool
	}{
		"the payload's":     {&p, []string{"chg_1", "chg_2"}, true},
		"one more":          {&p, []string{"chg_1", "chg_2", "chg_3"}, false},
		"one less":          {&p, []string{"chg_2"}, false},
		"another order":     {&p, []string{"chg_2", "chg_1"}, false},
		"none":              {&p, nil, false},
		"one PR":            {&one, nil, true},
		"one PR, with rows": {&one, []string{"chg_1", "chg_2"}, false},
		"not a merge":       {nil, []string{"chg_1"}, false},
		"not a merge, none": {nil, nil, true},
	} {
		if got := LayersMatch(Op{ChangeID: "chg_2", Merge: tt.merge, LayerChanges: tt.rows}); got != tt.want {
			t.Errorf("%s = %v", name, got)
		}
	}
}

func TestStackCheck(t *testing.T) {
	t.Parallel()
	const ok Outcome = -1
	for name, tt := range map[string]struct {
		change func(s *StackState)
		want   Outcome
		say    string
	}{
		"as approved":       {func(*StackState) {}, ok, ""},
		"more on top":       {func(s *StackState) { s.Pulls = append(s.Pulls, StackPull{NodeID: "PR_4", Number: 4, State: "OPEN"}) }, ok, ""},
		"the top moved":     {func(s *StackState) { s.Pulls[2].HeadOID = stackHead1 }, ok, ""},
		"merged under them": {func(s *StackState) { s.Pulls = slices.Insert(s.Pulls, 0, StackPull{NodeID: "PR_0", State: "MERGED"}) }, ok, ""},
		"a lower push":      {func(s *StackState) { both(s, 0, func(x *StackPull) { x.HeadOID = stackHead3 }) }, Moved, "#1"},
		"a push":            {func(s *StackState) { both(s, 1, func(x *StackPull) { x.HeadOID = stackHead3 }) }, Moved, "#2"},
		"no head":           {func(s *StackState) { both(s, 0, func(x *StackPull) { x.HeadOID = "" }) }, Moved, "#1"},
		"closed":            {func(s *StackState) { both(s, 0, func(x *StackPull) { x.State = "CLOSED" }) }, Moved, "#1"},
		"a draft":           {func(s *StackState) { both(s, 0, func(x *StackPull) { x.Draft = true }) }, Moved, "#1"},
		"another stack":     {func(s *StackState) { s.Number = 41 }, Moved, ""},
		"no stack":          {func(s *StackState) { s.Number, s.Base, s.Pulls, s.Whole = 0, "", nil, false }, Moved, ""},
		"another trunk":     {func(s *StackState) { s.Base = "develop" }, Moved, ""},
		"not all read":      {func(s *StackState) { s.Whole = false }, Moved, ""},
		"one put between":   {func(s *StackState) { s.Pulls = slices.Insert(s.Pulls, 1, StackPull{NodeID: "PR_9", State: "OPEN"}) }, Moved, ""},
		"one put under":     {func(s *StackState) { s.Pulls = slices.Insert(s.Pulls, 0, StackPull{NodeID: "PR_9", State: "OPEN"}) }, Moved, ""},
		"another order":     {func(s *StackState) { s.Pulls[0], s.Pulls[1] = s.Pulls[1], s.Pulls[0] }, Moved, ""},
		"the lower is in":   {merge(1), Moved, ""},
		"another branch":    {func(s *StackState) { both(s, 0, func(x *StackPull) { x.Branch = "feat/z" }) }, Moved, ""},
		"another repo":      {func(s *StackState) { both(s, 0, func(x *StackPull) { x.BaseRepo = "evil/hello" }) }, Moved, ""},
		"gone":              {func(s *StackState) { s.Asked = s.Asked[1:] }, Moved, ""},
		"another base":      {func(s *StackState) { both(s, 1, func(x *StackPull) { x.BaseBranch = "main" }) }, BaseMoved, "#2"},
	} {
		s := stackOn()
		tt.change(&s)
		r, decided := StackCheck(stackPayload(), s)
		if decided != (tt.want != ok) || (decided && r.Outcome != tt.want) || !strings.Contains(r.Message, tt.say) {
			t.Errorf("%s: %+v, %v", name, r, decided)
		}
		if decided && r.Stack != nil {
			t.Errorf("%s: something was recorded: %+v", name, r.Stack)
		}
	}
}

func TestStackEnd(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct {
		change func(s *StackState)
		want   Outcome
		merged []int // the changes closed
		say    string
	}{
		"all in":     {merge(2), Sent, []int{1, 2}, ""},
		"none in":    {func(*StackState) {}, Refused, nil, "too bad"},
		"one in":     {merge(1), Refused, []int{1}, "#2"},
		"one gone":   {func(s *StackState) { s.Asked = s.Asked[1:] }, Moved, nil, ""},
		"both gone":  {func(s *StackState) { s.Asked = nil }, Moved, nil, ""},
		"in and one": {func(s *StackState) { merge(1)(s); s.Asked = s.Asked[:1] }, Moved, []int{1}, ""},
	} {
		s := stackOn()
		tt.change(&s)
		r := StackEnd(stackPayload(), s, "too bad")
		var merged []int
		if r.Stack != nil {
			for _, m := range r.Stack.Merged {
				merged = append(merged, m.Number)
			}
		}
		if r.Outcome != tt.want || !slices.Equal(merged, tt.merged) || !strings.Contains(r.Message, tt.say) || r.OtherHead {
			t.Errorf("%s: %+v, merged %v", name, r, merged)
		}
		if _, decided := StackMerged(stackPayload(), s); decided != (tt.want == Sent) {
			t.Errorf("%s: StackMerged = %v", name, decided)
		}
	}
	// Another head than the approved one went in, under the top GitHub compares.
	s := stackOn()
	merge(2)(&s)
	s.Asked[0].HeadOID = stackHead3
	r, _ := StackMerged(stackPayload(), s)
	if r.Outcome != Sent || !r.OtherHead || !strings.Contains(r.Result.Warning, "1a1a1a1") || !strings.Contains(r.Result.Warning, "3c3c3c3") {
		t.Errorf("another head: %+v", r)
	}
}

// Each layer, and their order, is in the fingerprint; a merge of one pull request has the
// one it had.
func TestStackDigest(t *testing.T) {
	t.Parallel()
	p := stackPayload()
	one := p
	one.Stack, one.Layers = 0, nil
	seen := map[string]string{MergeDigest(p, "U_me"): "the approved", MergeDigest(one, "U_me"): "one"}
	for name, change := range map[string]func(p *MergePayload){
		"fewer layers":  func(p *MergePayload) { p.Layers = p.Layers[1:] },
		"a lower head":  func(p *MergePayload) { p.Layers[0].HeadOID = stackHead3 },
		"another stack": func(p *MergePayload) { p.Stack = 41 },
		"the order":     func(p *MergePayload) { slices.Reverse(p.Layers) },
	} {
		q := stackPayload()
		change(&q)
		d := MergeDigest(q, "U_me")
		if was, ok := seen[d]; ok {
			t.Errorf("%s: the same fingerprint as %s", name, was)
		}
		seen[d] = name
		if len(MergeChanges(p, q)) == 0 {
			t.Errorf("%s: no words for it", name)
		}
	}
}

// An operation GitHub is at is neither sent again nor thrown away, whatever a look says;
// only its end ends it.
func TestWaiting(t *testing.T) {
	t.Parallel()
	ap := stackPayload()
	o := Op{State: Sending, Kind: KindMerge, Merge: &ap}
	if err := o.Apply(Report{Outcome: Asked, RequestRef: "ref"}, stackAt); err != nil || o.State != Waiting || o.RequestRef != "ref" {
		t.Fatalf("%+v, %v", o, err)
	}
	if !o.State.Unfinished() || o.State.Finished() {
		t.Error("waiting is finished")
	}
	was := o
	o.Recover(stackAt)
	if !reflect.DeepEqual(o, was) {
		t.Errorf("put back: %+v", o)
	}
	if err := o.Discard(stackAt); !errors.Is(err, ErrWaiting) {
		t.Errorf("Discard = %v", err)
	}
	if err := o.Retry(stackAt); err == nil {
		t.Error("sent again")
	}
	if err := o.BeginSend(stackAt); err == nil {
		t.Error("begun again")
	}
	for range MaxAttempts + 1 {
		for _, out := range []Outcome{NotSent, Unsure, Retryable, Asked} {
			if err := o.Apply(Report{Outcome: out, Message: "m"}, stackAt); err != nil || o.State != Waiting || o.RequestRef != "ref" || o.Attempts != 0 {
				t.Fatalf("after %v: %+v, %v", out, o, err)
			}
		}
	}
	for out, want := range map[Outcome]State{Sent: Done, Refused: Failed, Moved: Held} {
		x := o
		if err := x.Apply(Report{Outcome: out}, stackAt); err != nil || x.State != want {
			t.Errorf("%v: %s, %v", out, x.State, err)
		}
	}
	for _, s := range []State{Done, Failed, Held, Discarded} {
		if x := (Op{State: s}); x.Wait("r", "", stackAt) == nil {
			t.Errorf("%s waits", s)
		}
	}
}
