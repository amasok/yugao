package cli

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/readmodel"
)

// listQuery records thread list's reading.
type listQuery struct {
	app.AgentQuery
	change string
	f      *app.ThreadFilter
}

func (q *listQuery) Threads(_ context.Context, _ actor.Actor, change string, f app.ThreadFilter) ([]readmodel.Thread, error) {
	q.change, q.f = change, &f
	return []readmodel.Thread{}, nil
}

// thread list --thread (#259) reads the thread whatever its state, as list_threads' thread
// does, unless --state is given; an empty one is refused, not taken as every thread.
func TestThreadListOne(t *testing.T) {
	run := func(args ...string) (*listQuery, error) {
		q := &listQuery{}
		root := &cobra.Command{Use: "yugao"}
		root.AddCommand(Commands(func(context.Context) (*Services, error) {
			return &Services{Query: q, Close: func() error { return nil }}, nil
		})...)
		root.SetArgs(append([]string{"thread", "list", "--json"}, args...))
		root.SetOut(new(strings.Builder))
		root.SetErr(new(strings.Builder))
		err := root.Execute()
		return q, err
	}
	for _, c := range []struct {
		args          []string
		change        string
		thread, state string
	}{
		{nil, "", "", "open"},
		{[]string{"--thread", "K7W2QX"}, "", "K7W2QX", ""},
		{[]string{"feat/x", "--thread", "K7W2QX", "--state", "open"}, "feat/x", "K7W2QX", "open"},
	} {
		q, err := run(c.args...)
		if err != nil || q.f == nil || q.change != c.change || q.f.Thread != c.thread || q.f.State != c.state {
			t.Errorf("%v: %q %+v, %v", c.args, q.change, q.f, err)
		}
	}
	if q, err := run("--thread", ""); !errors.Is(err, app.ErrThreadNotFound) || q.f != nil {
		t.Errorf("an empty thread: %+v, %v", q.f, err)
	}
}
