package github

import (
	"context"
	"net/http"
	"reflect"
	"testing"

	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// A stack is asked for once, with the pull requests from the bottom; one that GitHub
// refuses, and one whose answer was lost, say so, so that the caller reads before it asks
// again.
func TestMakeStack(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := fakegithub.New(t)
	p := f.ServePulls("octo", "hello")
	base := "main"
	for _, head := range []string{"a", "b", "c", "d"} {
		p.Add(fakegithub.PR{Head: head, Base: base})
		base = head
	}
	m := f.ServeStackMakes(p)
	c := newClient(t, f.URL+"/graphql", f.Client())

	if _, err := c.MakeStack(ctx, "octo", "hello", []int{1, 3}); err == nil || DeliveryOf(err) != Refused {
		t.Errorf("not on one another: %v", err)
	}
	if _, err := c.MakeStack(ctx, "octo", "hello", []int{1, 2}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.AddToStack(ctx, "octo", "hello", 70, []int{3}); err != nil {
		t.Fatal(err)
	}
	m.Next(fakegithub.StackFault{Cut: true})
	if _, err := c.AddToStack(ctx, "octo", "hello", 70, []int{4}); err == nil || DeliveryOf(err) != Unknown {
		t.Errorf("the answer lost: %v", err)
	}
	if got := p.List()[3].Stack; got == nil || got.Number != 70 || got.Position != 4 {
		t.Errorf("the top is in %+v", got)
	}
	want := []fakegithub.StackMake{{Pulls: []int{1, 3}}, {Pulls: []int{1, 2}}, {AddTo: 70, Pulls: []int{3}}, {AddTo: 70, Pulls: []int{4}}}
	if got := m.Asks(); !reflect.DeepEqual(got, want) {
		t.Errorf("asked %+v, want %+v", got, want)
	}
	m.Next(fakegithub.StackFault{Redirect: f.URL + "/elsewhere"})
	if _, err := c.MakeStack(ctx, "octo", "hello", []int{1, 2}); err == nil {
		t.Error("a redirect was followed")
	}
	m.Next(fakegithub.StackFault{Status: http.StatusNotFound, Message: "Not Found"})
	if _, err := c.MakeStack(ctx, "octo", "hello", []int{1, 2}); err == nil || DeliveryOf(err) != Refused {
		t.Errorf("404: %v", err)
	}
	n := len(m.Asks())
	for _, numbers := range [][]int{nil, {1}, {1, 1}, {0, 1}, make([]int, MaxStackMade+1)} {
		if _, err := c.MakeStack(ctx, "octo", "hello", numbers); err == nil {
			t.Errorf("%v was asked for", numbers)
		}
	}
	if _, err := c.AddToStack(ctx, "octo", "hello", 0, []int{4}); err == nil {
		t.Error("stack 0 was asked for")
	}
	if _, err := c.MakeStack(ctx, "octo/x", "hello", []int{1, 2}); err == nil {
		t.Error("an owner not of its form was asked for")
	}
	if len(m.Asks()) != n {
		t.Error("what is not of its form reached GitHub")
	}
}
