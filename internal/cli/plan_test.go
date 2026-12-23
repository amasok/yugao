package cli

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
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

func (r *planReview) DraftRewrite(_ context.Context, by actor.Actor, in app.RewriteInput) error {
	s := func(p *string) string {
		if p == nil {
			return "-"
		}
		return *p
	}
	r.calls = append(r.calls, strings.Join([]string{string(by), in.Thread, in.Plan, s(in.NewTitle), s(in.NewBody), in.Base, in.Request}, "|"))
	return nil
}

type planQuery struct{ app.AgentQuery }

func (planQuery) Thread(_ context.Context, _ actor.Actor, id string) (readmodel.Thread, error) {
	return readmodel.Thread{ID: id}, nil
}

// The text of a thread puts the fixes linked after its plan was accepted under the plan, and
// only the others with the thread's.
func TestWriteThreadPlanFixes(t *testing.T) {
	before := readmodel.FixCommit{OID: strings.Repeat("a", 40), Subject: "Before", Source: "trailer"}
	after := readmodel.FixCommit{OID: strings.Repeat("b", 40), Subject: "After", Source: "explicit", Lost: true}
	th := readmodel.Thread{ID: "th_1", State: "open", FixCommits: []readmodel.FixCommit{before, after},
		Plan: &readmodel.Plan{Body: "Plan", WrittenBy: "agent:cli", State: "accepted", Version: 1, Fixes: []readmodel.FixCommit{after}}}
	en := bothLangs(t, "writeThread", func(l i18n.Lang) string {
		var b strings.Builder
		writeThread(&b, l, th)
		return b.String()
	})
	plan := strings.Index(en, "plan v1")
	if i := strings.Index(en, "fix commit aaaaaaa Before"); i < 0 || i > plan {
		t.Errorf("the fix before:\n%s", en)
	}
	if i := strings.Index(en, "fix linked after this plan: bbbbbbb After (explicit) [lost]"); i < plan || strings.Count(en, "bbbbbbb") != 1 {
		t.Errorf("the fix after:\n%s", en)
	}
}

// The text of a thread shows a rewrite as one, what it changes, and the texts when they are
// there; one made on older texts and one accepted are told so.
func TestWriteThreadRewrite(t *testing.T) {
	for want, p := range map[string]readmodel.Plan{
		"rewrite v2 (agent:cli) [waiting":  {State: "waiting", Rewrite: &readmodel.PlanRewrite{Body: true, NewBody: "new\nbody"}},
		"[the title or body changed since": {State: "waiting", Rewrite: &readmodel.PlanRewrite{Body: true, Stale: true}},
		"[accepted: in the title":          {State: "accepted", Rewrite: &readmodel.PlanRewrite{Body: true}},
	} {
		p.Body, p.WrittenBy, p.Version = "Note", "agent:cli", 2
		en := bothLangs(t, "writeThread", func(l i18n.Lang) string {
			var b strings.Builder
			writeThread(&b, l, readmodel.Thread{ID: "th_1", State: "open", About: &readmodel.ThreadAbout{Part: "body", Line: 1, StartLine: 1}, Plan: &p})
			return b.String()
		})
		if !strings.Contains(en, want) || !strings.Contains(en, "changes the body") || strings.Contains(en, "changes the title") ||
			(p.Rewrite.NewBody != "") != strings.Contains(en, "│ new\n     │ body\n") {
			t.Errorf("%s:\n%s", want, en)
		}
	}
}

// thread draft-reply --plan-file (openspec/changes/archive/2026-12-22-review-layout design-thread.md 4 章): the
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
	// A rewrite of the PR's title and body (#253) goes to DraftRewrite, a text not given told
	// from an empty one.
	note := filepath.Join(t.TempDir(), "note.md")
	if err := os.WriteFile(note, []byte("短くした"), 0o600); err != nil {
		t.Fatal(err)
	}
	r, _, err = run("全文\n", "th_1", "--plan-file", note, "--new-body-file", "-", "--base", "b0", "--request", "req_1")
	if err != nil || len(r.calls) != 1 || r.calls[0] != "agent:cli|th_1|短くした|-|全文\n|b0|req_1" {
		t.Errorf("a new body: %v %q", err, r.calls)
	}
	r, _, err = run("", "th_1", "--plan-file", note, "--new-title", "題", "--base", "b0")
	if err != nil || len(r.calls) != 1 || r.calls[0] != "agent:cli|th_1|短くした|題|-|b0|" {
		t.Errorf("a new title: %v %q", err, r.calls)
	}
	for name, args := range map[string][]string{
		"rewrite with a body":      {"th_1", "--plan-file", note, "--new-title", "題", "--base", "b0", "--body", "x"},
		"rewrite with a place":     {"th_1", "--path", "a.go", "--line", "3", "--plan-file", note, "--new-title", "題", "--base", "b0"},
		"rewrite without a note":   {"th_1", "--new-title", "題", "--base", "b0"},
		"rewrite without a base":   {"th_1", "--plan-file", note, "--new-title", "題"},
		"rewrite without a text":   {"th_1", "--plan-file", note, "--base", "b0"},
		"rewrite of no thread":     {"--plan-file", note, "--new-title", "題", "--base", "b0"},
		"both from stdin":          {"th_1", "--plan-file", "-", "--new-body-file", "-", "--base", "b0"},
		"rewrite from a lost file": {"th_1", "--plan-file", note, "--new-body-file", note + "x", "--base", "b0"},
		"place":                    {"--path", "a.go", "--line", "3", "--body", "x", "--plan-file", "-"},
		"neither":                  {"th_1"},
		"empty":                    {"th_1", "--plan-file", "-"},
	} {
		stdin := ""
		if name == "both from stdin" {
			stdin = "x"
		}
		r, opened, err := run(stdin, args...)
		if err == nil || opened || len(r.calls) != 0 {
			t.Errorf("%s: err %v, opened %v, calls %q", name, err, opened, r.calls)
		}
	}
}
