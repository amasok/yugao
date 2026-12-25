package ghsync

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/github"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

func layersOp(stack bool, addTo int, with ...outbox.StackPR) outbox.Op {
	return outbox.Op{ID: "op_l", Kind: outbox.KindPublishStack, ApprovalKind: outbox.ApprovalPublishStack, Marker: tok,
		Viewer: outbox.Viewer{ID: "U_me", Login: "me"},
		PublishStack: &outbox.PublishStackPayload{Owner: "octo", Name: "hello", RepoID: "R_1", Stack: stack, AddTo: addTo, With: with,
			Layers: []outbox.PublishLayer{
				{ChangeID: "chg_1", Base: "main", Head: "feat/x", HeadOID: strings.Repeat("a", 40), Title: "x"},
				{ChangeID: "chg_2", Base: "feat/x", Head: "feat/y", HeadOID: strings.Repeat("b", 40), Title: "y"}}}}
}

func layersSender(t *testing.T) (*Sender, *fakegithub.Server, *fakegithub.Pulls, *fakegithub.StackMakes) {
	t.Helper()
	f := fakegithub.New(t)
	p := f.ServePulls("octo", "hello")
	s := New(nil, WithClient(func(context.Context) (*github.Client, error) {
		return github.New("gho_test", github.WithEndpoint(f.URL+"/graphql"), github.WithHTTPClient(f.Client()))
	}))
	return s, f, p, f.ServeStackMakes(p)
}

// Each layer's pull request is found by its own branches, though all have one marker (their
// making needs git: internal/wire's TestPublishLayers).
func TestLayersFoundByTheirOwn(t *testing.T) {
	t.Parallel()
	s, _, p, _ := layersSender(t)
	v := vf(t, layersOp(true, 0))
	p.Add(fakegithub.PR{Head: "feat/x", Base: "main", Body: outbox.WithMarker("a", tok)})
	if l := s.FindLayer(ctx, v, 1, []string{tok}, time.Time{}); l.Failed != nil || l.Found != nil {
		t.Errorf("the one not made is found: %+v", l)
	}
	p.Add(fakegithub.PR{Head: "feat/y", Base: "feat/x", Body: outbox.WithMarker("b", tok)})
	for i := range 2 {
		if l := s.FindLayer(ctx, v, i, []string{tok}, time.Time{}); l.Found == nil || l.Found.Number != i+1 {
			t.Errorf("find %d = %+v", i, l)
		}
	}
}

// What the operation does not have is not sent: a layer over its end, a stack not approved,
// an operation of another kind.
func TestLayersRefusedOutsideTheOperation(t *testing.T) {
	t.Parallel()
	s, f, _, m := layersSender(t)
	v, other := vf(t, layersOp(false, 0)), vf(t, createOp())
	for name, r := range map[string]outbox.Report{
		"a layer over":        s.CreateLayer(ctx, v, 2, nil),
		"a layer under":       s.CreateLayer(ctx, v, -1, nil),
		"push, another kind":  s.PushLayer(ctx, other, 0),
		"create, one's own":   s.CreateLayer(ctx, other, 0, nil),
		"no one to ask":       s.RequestLayer(ctx, v, 0, "PR_1"),
		"the look, none":      *s.LookLayer(ctx, v, 0, "PR_1").Failed,
		"the find":            *s.FindLayer(ctx, v, 5, nil, time.Time{}).Failed,
		"the stack's look":    *s.LookLayers(ctx, other, []string{"PR_1"}).Failed,
		"the look of nothing": *s.LookLayers(ctx, v, nil).Failed,
	} {
		if r.Outcome != outbox.Refused {
			t.Errorf("%s: %+v", name, r)
		}
	}
	for name, x := range map[string]outbox.Verified{"not a stack": v, "another kind": other} {
		if r, busy := s.MakeStack(ctx, x, []int{1, 2}); r.Outcome != outbox.Refused || busy {
			t.Errorf("%s: %+v, %v", name, r, busy)
		}
	}
	if r, _ := s.MakeStack(ctx, vf(t, layersOp(true, 0)), []int{1}); r.Outcome != outbox.Refused {
		t.Errorf("not all of them made: %+v", r)
	}
	if len(f.Queries()) != 0 || len(m.Asks()) != 0 {
		t.Errorf("GitHub was asked: %q, %+v", f.Queries(), m.Asks())
	}
}

// Added to a stack, the pull requests between its top and the layers go in too, its top not.
func TestMakeStackAddsThoseBetween(t *testing.T) {
	t.Parallel()
	s, _, _, m := layersSender(t)
	top, between := outbox.StackPR{Number: 7, NodeID: "PR_7", Branch: "low"}, outbox.StackPR{Number: 8, NodeID: "PR_8", Branch: "main"}
	_, _ = s.MakeStack(ctx, vf(t, layersOp(true, 9, top, between)), []int{10, 11})
	if asks := m.Asks(); len(asks) != 1 || asks[0].AddTo != 9 || !slices.Equal(asks[0].Pulls, []int{8, 10, 11}) {
		t.Errorf("asked %+v", asks)
	}
}

// The stack is asked for with those under the layers, or added to with the layers alone;
// GitHub at work on it (409) is told from a refusal, and an answer lost is not known.
func TestMakeStackAsks(t *testing.T) {
	t.Parallel()
	with := outbox.StackPR{Number: 7, NodeID: "PR_7", Branch: "main"}
	for name, c := range map[string]struct {
		addTo int
		fault fakegithub.StackFault
		want  outbox.Outcome
		busy  bool
		pulls []int
	}{
		"new, refused":    {0, fakegithub.StackFault{Status: http.StatusUnprocessableEntity, Message: "no"}, outbox.Refused, false, []int{7, 1, 2}},
		"added, no stack": {9, fakegithub.StackFault{Status: http.StatusNotFound, Message: "Not Found"}, outbox.Refused, false, []int{1, 2}},
		"busy":            {9, fakegithub.StackFault{Status: http.StatusConflict, Message: "busy"}, outbox.Refused, true, []int{1, 2}},
		"the answer lost": {9, fakegithub.StackFault{Cut: true}, outbox.Unsure, false, []int{1, 2}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s, _, _, m := layersSender(t)
			m.Next(c.fault)
			r, busy := s.MakeStack(ctx, vf(t, layersOp(true, c.addTo, with)), []int{1, 2})
			if busy != c.busy || !c.busy && r.Outcome != c.want {
				t.Errorf("%+v, busy %v", r, busy)
			}
			if asks := m.Asks(); len(asks) != 1 || asks[0].AddTo != c.addTo || !slices.Equal(asks[0].Pulls, c.pulls) {
				t.Errorf("asked %+v", asks)
			}
		})
	}
}
