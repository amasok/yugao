package cli

import (
	"context"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// planReview records draft-reply's call (the rest of the face is nil: a call panics).
type planReview struct {
	app.AgentReview
	calls []string
}

func (r *planReview) DraftReplyFor(_ context.Context, by actor.Actor, thread, body, plan, request string) (review.GHReply, error) {
	r.calls = append(r.calls, string(by)+"|"+thread+"|"+body+"|"+plan+"|"+request)
	return review.GHReply{}, nil
}

type planQuery struct{ app.AgentQuery }

func (planQuery) Thread(_ context.Context, _ actor.Actor, id string) (readmodel.Thread, error) {
	return readmodel.Thread{ID: id}, nil
}

// thread draft-reply --plan-file (openspec/changes/review-layout design-thread.md 4 章): the
// plan alone or with the body goes to DraftReplyFor; with a place, with neither, or empty, it
// is refused before the store is opened.
func TestDraftReplyPlanFile(t *testing.T) {
	run := func(stdin string, args ...string) (*planReview, bool, error) {
		r := &planReview{}
		opened := false
		root := &cobra.Command{Use: "yugao"}
		root.AddCommand(Commands(func(context.Context) (*Services, error) {
			opened = true
			return &Services{Review: r, Query: planQuery{}, Close: func() error { return nil }}, nil
		})...)
		root.SetArgs(append([]string{"thread", "draft-reply"}, args...))
		root.SetIn(strings.NewReader(stdin))
		root.SetOut(new(strings.Builder))
		root.SetErr(new(strings.Builder))
		err := root.Execute()
		return r, opened, err
	}
	r, _, err := run("直し方\n", "th_1", "--plan-file", "-")
	if err != nil || len(r.calls) != 1 || r.calls[0] != "agent:cli|th_1||直し方\n|" {
		t.Errorf("plan alone: %v %q", err, r.calls)
	}
	r, _, err = run("直し方", "th_1", "--body", "返信", "--plan-file", "-", "--request", "req_1")
	if err != nil || len(r.calls) != 1 || r.calls[0] != "agent:cli|th_1|返信|直し方|req_1" {
		t.Errorf("body and plan: %v %q", err, r.calls)
	}
	for name, args := range map[string][]string{
		"place":   {"--path", "a.go", "--line", "3", "--body", "x", "--plan-file", "-"},
		"neither": {"th_1"},
		"empty":   {"th_1", "--plan-file", "-"},
	} {
		r, opened, err := run("", args...)
		if err == nil || opened || len(r.calls) != 0 {
			t.Errorf("%s: err %v, opened %v, calls %q", name, err, opened, r.calls)
		}
	}
}
