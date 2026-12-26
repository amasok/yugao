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

func layersPayload() PublishStackPayload {
	return PublishStackPayload{Owner: "octo", Name: "hello", RepoID: "R_1", Remote: "origin", PushURL: "https://github.com/octo/hello.git", PushRuns: "runs",
		Stack: true, With: []StackPR{{Number: 1, NodeID: "PR_1", Branch: "feat/w"}},
		Layers: []PublishLayer{
			{ChangeID: "chg_1", Base: "feat/w", BaseOID: "w", Head: "feat/a", HeadOID: stackHead1, Title: "A", Body: "a", Draft: true,
				Users: []Reviewer{{ID: "U_b", Login: "Bob"}, {ID: "U_a", Login: "alice"}}},
			{ChangeID: "chg_2", Base: "feat/a", BaseOID: stackHead1, Head: "feat/b", HeadOID: stackHead2, Title: "B"}}}
}

func approveLayers(p PublishStackPayload, by actor.Actor) ([]Op, error) {
	return NewPublishStackApproval(PublishStackApproval{ApprovalID: "apv_1", ID: "op_1", Token: strings.Repeat("t", TokenLen), By: by, At: stackAt,
		Viewer: Viewer{ID: "U_me", Login: "me"}, Stack: p})
}

// The reviewers of the layers not through yet, each once; when the user asked for it again
// stays with what came of it, however it ended.
func TestUnaskedAndAgain(t *testing.T) {
	t.Parallel()
	p := layersPayload()
	p.Layers[1].Users, p.Layers[1].Teams = []Reviewer{{ID: "U_a", Login: "alice"}}, []TeamReviewer{{ID: "T_c", Slug: "octo/core"}}
	ops, err := approveLayers(p, actor.UserTUI)
	if err != nil {
		t.Fatal(err)
	}
	o := ops[0]
	if got := o.Unasked(); !slices.Equal(got, []string{"alice", "Bob", "octo/core"}) {
		t.Errorf("at first: %q", got)
	}
	o.LayerThrough(1, stackAt)
	if got := o.Unasked(); !slices.Equal(got, []string{"alice", "octo/core"}) {
		t.Errorf("one through: %q", got)
	}
	o.LayerThrough(2, stackAt)
	if got := (Op{}).Unasked(); len(got)+len(o.Unasked()) != 0 {
		t.Errorf("all through: %q", o.Unasked())
	}

	again := stackAt.Add(time.Hour)
	for name, end := range map[string]func(o *Op) error{
		"sent":  func(o *Op) error { return o.Succeed(Result{Number: 3}, again) },
		"found": func(o *Op) error { o.FoundSent(Result{Number: 3}, again); return nil },
	} {
		x := o
		x.State = Failed
		if err := x.Retry(again); err != nil {
			t.Fatal(err)
		}
		x.Result.Again = again
		if err := end(&x); err != nil || x.State != Done || x.Result.Number != 3 || !x.Result.Again.Equal(again) || !x.ApprovedAt.Equal(o.ApprovedAt) {
			t.Errorf("%s: %+v, %v", name, x.Result, err)
		}
	}
}

func TestNewPublishStackApproval(t *testing.T) {
	t.Parallel()
	given := layersPayload()
	ops, err := approveLayers(given, actor.UserTUI)
	if err != nil || len(ops) != 1 {
		t.Fatalf("%+v, %v", ops, err)
	}
	o := ops[0]
	o.LayerChanges = []string{"chg_1", "chg_2"}
	if o.ChangeID != "chg_2" || !slices.Equal(ChangesOf(o), o.LayerChanges) || !LayersMatch(o) || !OfLayers(o) ||
		o.PublishStack.Layers[0].Users[0].Login != "alice" || given.Layers[0].Users[0].Login != "Bob" {
		t.Errorf("the operation: %+v", o)
	}
	for _, rows := range [][]string{nil, {"chg_2"}, {"chg_2", "chg_1"}, {"chg_1", "chg_2", "chg_3"}} {
		o.LayerChanges = rows
		if LayersMatch(o) {
			t.Errorf("rows %q match", rows)
		}
	}
	if _, err := approveLayers(layersPayload(), "agent:cli"); err == nil {
		t.Error("an agent approved")
	}
	// The last one of an approval that stopped halfway, with those made: into a new stack, or
	// on the top of one with one over it.
	for _, addTo := range []int{0, 40} {
		p := layersPayload()
		p.Layers, p.AddTo = p.Layers[1:], addTo
		p.With = append(p.With, StackPR{Number: 2, NodeID: "PR_2", Branch: "feat/a"})
		if _, err := approveLayers(p, actor.UserTUI); err != nil {
			t.Errorf("one left (%d): %v", addTo, err)
		}
	}
	for name, change := range map[string]func(p *PublishStackPayload){
		"no layers":                  func(p *PublishStackPayload) { p.Layers = nil },
		"one layer":                  func(p *PublishStackPayload) { p.Layers, p.With = p.Layers[1:], nil },
		"one layer, not stacked":     func(p *PublishStackPayload) { p.Layers, p.With, p.Stack = p.Layers[1:], nil, false },
		"another base":               func(p *PublishStackPayload) { p.Layers[1].Base = "main" },
		"another base's commit":      func(p *PublishStackPayload) { p.Layers[1].BaseOID = stackHead3 },
		"a change twice":             func(p *PublishStackPayload) { p.Layers[0].ChangeID = "chg_2" },
		"the base pushed to":         func(p *PublishStackPayload) { p.Layers[1].Head = "feat/w" },
		"a branch twice":             func(p *PublishStackPayload) { p.Layers[1].Head = "feat/a" },
		"no head":                    func(p *PublishStackPayload) { p.Layers[0].HeadOID = "" },
		"no push URL":                func(p *PublishStackPayload) { p.PushURL = "" },
		"added, not stacked":         func(p *PublishStackPayload) { p.Stack, p.AddTo = false, 40 },
		"with others, not stacked":   func(p *PublishStackPayload) { p.Stack = false },
		"added to nothing known":     func(p *PublishStackPayload) { p.AddTo, p.With = 40, nil },
		"on another pull request":    func(p *PublishStackPayload) { p.With[0].Branch = "feat/z" },
		"a pull request not of form": func(p *PublishStackPayload) { p.With[0].NodeID = "a b" },
		"a pull request twice":       func(p *PublishStackPayload) { p.With = append(p.With, p.With[0]) },
		"too many": func(p *PublishStackPayload) {
			for i := range MaxPublishLayers - 1 {
				below := p.Layers[len(p.Layers)-1]
				n := string(rune('c' + i))
				p.Layers = append(p.Layers, PublishLayer{ChangeID: "chg_" + n + "x", Base: below.Head, BaseOID: below.HeadOID, Head: "feat/" + n, HeadOID: n})
			}
		},
	} {
		p := layersPayload()
		change(&p)
		if _, err := approveLayers(p, actor.UserTUI); !errors.Is(err, ErrBadPublishLayers) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// What a layer sends is what an approval of it alone would: the fingerprint, the push, the
// pull request and the review request are the same.
func TestPublishLayerIsAsOneAlone(t *testing.T) {
	t.Parallel()
	ops, err := approveLayers(layersPayload(), actor.UserTUI)
	if err != nil {
		t.Fatal(err)
	}
	o := ops[0]
	p := *o.PublishStack
	l := p.Layers[0]
	alone, err := NewApproval(Approval{ChangeID: "chg_1", ApprovalID: "apv_1", PushID: "op_1", CreateID: "op_2", RequestID: "op_3", Token: o.Marker, By: actor.UserTUI,
		At: stackAt, Remote: "origin", RepoID: "R_1", Viewer: o.Viewer, Values: p.Fingerprint(0, "U_me"), Users: l.Users})
	if err != nil {
		t.Fatal(err)
	}
	for i, k := range []Kind{KindPush, KindCreatePR, KindRequest} {
		got, ok := o.PublishLayer(0, k)
		if want := alone[i]; !ok || got.Marker != want.Marker || !reflect.DeepEqual(got.Push, want.Push) || !reflect.DeepEqual(got.Create, want.Create) ||
			!reflect.DeepEqual(got.Request, want.Request) || got.Viewer != want.Viewer || got.ChangeID != "chg_1" {
			t.Errorf("%s: %+v, want %+v", k, got, want)
		}
	}
	if got := ApprovedOf(ops, "chg_1"); got != Approved(alone) {
		t.Errorf("ApprovedOf = %+v, want %+v", got, Approved(alone))
	}
	if _, ok := o.PublishLayer(1, KindRequest); ok {
		t.Error("a request of a layer that asks no one")
	}
	if _, ok := o.PublishLayer(2, KindPush); ok {
		t.Error("a layer that is not there")
	}
	if _, ok := alone[0].PublishLayer(0, KindPush); ok {
		t.Error("a layer of an approval of one")
	}
}

func TestLayerProgress(t *testing.T) {
	t.Parallel()
	o := Op{State: Sending, Verify: true, Attempts: 3, FirstSentAt: stackAt}
	o.LayerMade(2, stackAt)
	o.LayerMade(1, stackAt)
	o.LayerThrough(2, stackAt)
	o.LayerThrough(1, stackAt)
	if o.Verify || o.Attempts != 0 || !o.FirstSentAt.IsZero() || o.State != Sending || o.Result.Through != 2 || o.Result.Made != 2 {
		t.Errorf("%+v", o)
	}
	o.TryAgain("later", stackAt)
	if o.Result.Through != 2 || o.Result.Made != 2 {
		t.Error("a failure forgets how far it went")
	}
}

func TestStackingCheck(t *testing.T) {
	t.Parallel()
	ids := []string{"PR_2", "PR_3"}
	add := PublishStackPayload{Stack: true, AddTo: 40}
	for name, tt := range map[string]struct {
		p       PublishStackPayload
		change  func(s *StackState)
		ids     []string
		decided bool
		want    Outcome
	}{
		"there already":           {PublishStackPayload{Stack: true}, nil, ids, true, Sent},
		"on merged ones":          {PublishStackPayload{Stack: true}, merge(1), ids, true, Sent},
		"in no stack":             {PublishStackPayload{Stack: true}, func(s *StackState) { *s = StackState{} }, ids, false, 0},
		"in another stack":        {PublishStackPayload{Stack: true}, nil, []string{"PR_3", "PR_4"}, true, Refused},
		"on the top":              {add, nil, []string{"PR_3", "PR_4"}, false, 0},
		"on the top, one closed":  {add, func(s *StackState) { s.Pulls[2].State = "CLOSED" }, []string{"PR_2", "PR_4"}, false, 0},
		"not on the top":          {add, nil, []string{"PR_2", "PR_4"}, true, Refused},
		"on another stack":        {PublishStackPayload{Stack: true, AddTo: 41}, nil, []string{"PR_3", "PR_4"}, true, Refused},
		"the stack is gone":       {add, func(s *StackState) { *s = StackState{} }, []string{"PR_3", "PR_4"}, true, Refused},
		"not all of it was read":  {add, func(s *StackState) { s.Whole = false }, []string{"PR_3", "PR_4"}, true, Retryable},
		"another is between them": {PublishStackPayload{Stack: true}, nil, []string{"PR_1", "PR_3"}, true, Refused},
	} {
		s := stackOn()
		if tt.change != nil {
			tt.change(&s)
		}
		r, decided := StackingCheck(tt.p, s, tt.ids)
		if decided != tt.decided || decided && r.Outcome != tt.want {
			t.Errorf("%s: %+v, %v", name, r, decided)
		}
	}
}
