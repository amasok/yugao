package cli

import (
	"context"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/readmodel"
)

type planDraftsQuery struct{ app.AgentQuery }

func (planDraftsQuery) Drafts(context.Context, actor.Actor, string) (readmodel.Drafts, error) {
	return readmodel.Drafts{SchemaVersion: 1, Drafts: []readmodel.DraftItem{{
		Thread: "th_1", Kind: "plan", Proposal: "accepted", WrittenBy: "agent:cli", Body: "PLANBODY",
		Fixes: []readmodel.FixCommit{{OID: strings.Repeat("b", 40), Subject: "After \x1b[31mred", Source: "explicit", Lost: true}},
	}}}, nil
}

// draft list's text puts a plan's fixes under its line, before its body.
func TestAttackDraftListPlanFixes(t *testing.T) {
	root := &cobra.Command{Use: "yugao"}
	root.AddCommand(Commands(func(context.Context) (*Services, error) {
		return &Services{Query: planDraftsQuery{}, Close: func() error { return nil }}, nil
	})...)
	out := new(strings.Builder)
	root.SetArgs([]string{"draft", "list"})
	root.SetOut(out)
	root.SetErr(new(strings.Builder))
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}
	s := out.String()
	head := strings.Index(s, "th_1 plan")
	fix := strings.Index(s, "bbbbbbb")
	body := strings.Index(s, "PLANBODY")
	if head < 0 || fix < head || body < fix {
		t.Errorf("order %d %d %d:\n%q", head, fix, body, s)
	}
	if !strings.Contains(s, "この案のあとの修正") || !strings.Contains(s, "(explicit)") || strings.Contains(s, "\x1b") {
		t.Errorf("the line:\n%q", s)
	}
}
