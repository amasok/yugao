package wire

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"reflect"
	"slices"
	"sort"
	"strings"
	"testing"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/spf13/cobra"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/cli"
	"github.com/amasok/yugao/internal/mcpserver"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// Attacks on asking reviewers (openspec/changes/archive/2026-12-05-request-reviewers, stage 2).

// knows makes GitHub know the names (a "<org>/<slug>" is a team of the owner).
func (f *pubFixture) knows(names ...string) {
	for _, n := range names {
		if _, slug, ok := strings.Cut(n, "/"); ok {
			f.pulls.AddTeam(slug)
		} else {
			f.pulls.AddUser(strings.TrimPrefix(n, "@"))
		}
	}
}

// approveAsking proposes names, opens the screen and approves it as it is.
func (f *pubFixture) approveAsking(t *testing.T, names ...string) readmodel.PublishPreview {
	t.Helper()
	f.knows(names...)
	if _, err := f.s.Review.ProposeReviewers(ctx, agent, f.change, names); err != nil {
		t.Fatal(err)
	}
	p := f.prepare(t)
	in := approveInput(p)
	in.Reviewers = p.Reviewers
	if _, err := f.s.Publish.Approve(ctx, user, in); err != nil {
		t.Fatal(err)
	}
	return p
}

func (f *pubFixture) requestRows(t *testing.T) string {
	t.Helper()
	rows, err := f.rawDB(t).Query(`SELECT seq || ':' || kind || ':' || state FROM outbox ORDER BY created_at, seq`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			t.Fatal(err)
		}
		out = append(out, s)
	}
	return strings.Join(out, " ")
}

func (f *pubFixture) requestState(t *testing.T) string {
	t.Helper()
	var s string
	if err := f.rawDB(t).QueryRow(`SELECT state FROM outbox WHERE kind = 'request_reviews' ORDER BY created_at DESC LIMIT 1`).Scan(&s); err != nil {
		t.Fatal(err)
	}
	return s
}

func (f *pubFixture) proposed(t *testing.T) []string {
	t.Helper()
	d, err := f.s.Query.Detail(ctx, user, f.change)
	if err != nil {
		t.Fatal(err)
	}
	return d.ProposedReviewers
}

// shape is the keys of a JSON value, recursively.
func shape(v any) string {
	switch x := v.(type) {
	case map[string]any:
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		var parts []string
		for _, k := range keys {
			parts = append(parts, k+":"+shape(x[k]))
		}
		return "{" + strings.Join(parts, ",") + "}"
	case []any:
		if len(x) == 0 {
			return "[]"
		}
		return "[" + shape(x[0]) + "]"
	}
	return "."
}

func (f *pubFixture) cliRun(t *testing.T, args ...string) (string, error) {
	t.Helper()
	root := &cobra.Command{Use: "yugao", SilenceUsage: true, SilenceErrors: true}
	root.AddCommand(cli.Commands(func(context.Context) (*cli.Services, error) {
		return &cli.Services{Review: f.s.Review, Query: f.s.Query, Close: func() error { return nil }}, nil
	})...)
	var buf bytes.Buffer
	root.SetOut(&buf)
	root.SetErr(io.Discard)
	root.SetArgs(append([]string{"review", "reviewers"}, args...))
	err := root.ExecuteContext(ctx)
	return buf.String(), err
}

// 1. The agent's tools ask GitHub nothing and send nothing, refuse what is not of the
// form as a whole, and give the same shape.
func TestAttackProposeReviewersToolsSendNothing(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	m := f.openMCP(t)
	cs := connectMCP(t, &mcpserver.Server{Review: m.Review, Query: m.Query, Version: "test"})
	callMCP := func(names []string, change string) (map[string]any, bool) {
		args := map[string]any{"reviewers": names}
		if change != "" {
			args["change"] = change
		}
		res, err := cs.CallTool(ctx, &mcpsdk.CallToolParams{Name: "propose_reviewers", Arguments: args})
		if err != nil {
			return nil, true
		}
		var sb strings.Builder
		for _, c := range res.Content {
			if tc, ok := c.(*mcpsdk.TextContent); ok {
				sb.WriteString(tc.Text)
			}
		}
		var out map[string]any
		_ = json.Unmarshal([]byte(sb.String()), &out)
		return out, res.IsError
	}
	before := len(f.fake.Queries())
	if _, bad := callMCP([]string{"octocat", "octo/core"}, f.change); bad {
		t.Fatal("a good proposal was refused")
	}
	if got := f.proposed(t); !slices.Equal(got, []string{"octocat", "octo/core"}) {
		t.Fatalf("proposals = %v", got)
	}
	sixteen := make([]string, 16)
	for i := range sixteen {
		sixteen[i] = fmt.Sprintf("user%02d", i)
	}
	many := make([]string, 61)
	for i := range many {
		many[i] = fmt.Sprintf("u%02d", i)
	}
	refused := map[string][]string{
		"sixteen":       sixteen,
		"sixty-one":     many,
		"leading dash":  {"hubot", "-bad"},
		"escape":        {"bad\x1b[31m"},
		"space":         {"a b"},
		"empty":         {"hubot", ""},
		"at only":       {"@"},
		"other org":     {"hubot", "other/core"},
		"deep team":     {"octo/core/x"},
		"empty slug":    {"octo/"},
		"team no org":   {"/core"},
		"duplicate bad": {"hubot", "hubot", "-x"},
	}
	for name, names := range refused {
		if _, bad := callMCP(names, f.change); !bad {
			t.Errorf("mcp %s: not refused", name)
		}
		if _, err := f.cliRun(t, append(reviewerFlags(names), f.change)...); err == nil {
			t.Errorf("cli %s: not refused", name)
		}
		if got := f.proposed(t); !slices.Equal(got, []string{"octocat", "octo/core"}) {
			t.Fatalf("%s changed the proposals: %v", name, got)
		}
	}
	// A closed change takes no proposal.
	if err := f.s.Review.Close(ctx, user, f.change); err != nil {
		t.Fatal(err)
	}
	if _, bad := callMCP([]string{"hubot"}, f.change); !bad {
		t.Error("a closed change took a proposal")
	}
	if _, err := f.cliRun(t, "--reviewer", "hubot", f.change); err == nil {
		t.Error("cli: a closed change took a proposal")
	}
	if got := f.proposed(t); !slices.Equal(got, []string{"octocat", "octo/core"}) {
		t.Fatalf("the closed change's proposals = %v", got)
	}
	if n := len(f.fake.Queries()); n != before {
		t.Errorf("the tools asked GitHub %d times", n-before)
	}
	if ws := f.pulls.Writes(); len(ws) != 0 || creates(f) != 0 {
		t.Errorf("something was sent: %+v", ws)
	}
}

func reviewerFlags(names []string) []string {
	var out []string
	for _, n := range names {
		out = append(out, "--reviewer="+n)
	}
	return out
}

// The CLI and the MCP tool give the same shape, and the user cannot propose.
func TestAttackProposeReviewersSameShape(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	m := f.openMCP(t)
	cs := connectMCP(t, &mcpserver.Server{Review: m.Review, Query: m.Query, Version: "test"})
	res, err := cs.CallTool(ctx, &mcpsdk.CallToolParams{Name: "propose_reviewers",
		Arguments: map[string]any{"change": f.change, "reviewers": []string{"hubot", "octo/core"}}})
	if err != nil || res.IsError {
		t.Fatalf("mcp: %v %+v", err, res)
	}
	var viaMCP map[string]any
	if err := json.Unmarshal([]byte(res.Content[0].(*mcpsdk.TextContent).Text), &viaMCP); err != nil {
		t.Fatal(err)
	}
	out, err := f.cliRun(t, "--reviewer", "hubot", "--reviewer", "octo/core", "--json", f.change)
	if err != nil {
		t.Fatal(err)
	}
	var viaCLI map[string]any
	if err := json.Unmarshal([]byte(out), &viaCLI); err != nil {
		t.Fatalf("%v: %q", err, out)
	}
	if shape(viaMCP) != shape(viaCLI) {
		t.Errorf("shapes differ:\nmcp %s\ncli %s", shape(viaMCP), shape(viaCLI))
	}
	for _, v := range []map[string]any{viaMCP, viaCLI} {
		ch, _ := v["change"].(map[string]any)
		if !reflect.DeepEqual(ch["proposed_reviewers"], []any{"hubot", "octo/core"}) {
			t.Errorf("proposed = %v", ch["proposed_reviewers"])
		}
	}
	// --clear and --reviewer together, and neither.
	if _, err := f.cliRun(t, "--clear", "--reviewer", "x", f.change); err == nil {
		t.Error("--clear with --reviewer")
	}
	if _, err := f.cliRun(t, f.change); err == nil {
		t.Error("no flag")
	}
	if _, err := f.cliRun(t, "--clear", f.change); err != nil {
		t.Fatal(err)
	}
	if got := f.proposed(t); len(got) != 0 {
		t.Errorf("not cleared: %v", got)
	}
	if _, err := f.s.Review.ProposeReviewers(ctx, user, f.change, []string{"hubot"}); err == nil {
		t.Error("the user proposed")
	}
}

func (f *pubFixture) exec(t *testing.T, q string) {
	t.Helper()
	if _, err := f.rawDB(t).ExecContext(ctx, q); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
}

func TestAttackLookupWholeFailure(t *testing.T) {
	t.Parallel()
	for _, status := range []int{500, 429, 403, 401} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			f := newPubFixture(t)
			f.pulls.AddUser("octocat")
			f.s.Publish.WithReviewers([]string{"hubot"})
			if _, err := f.s.Review.ProposeReviewers(ctx, agent, f.change, []string{"octocat", "octo/core"}); err != nil {
				t.Fatal(err)
			}
			f.fake.Fail("ReviewerUsers", status, "boom ghp_SECRET")
			f.fake.Fail("ReviewerTeams", status, "boom")
			p, err := f.s.Publish.Prepare(ctx, user, f.change, false)
			if err != nil {
				t.Fatalf("the screen did not open: %v", err)
			}
			if len(p.Reviewers) != 3 {
				t.Fatalf("rows = %+v", p.Reviewers)
			}
			for _, r := range p.Reviewers {
				if r.CanPick() || r.Why == "" || strings.Contains(r.Why, "ghp_SECRET") {
					t.Errorf("row = %+v", r)
				}
			}
			// Selected gray rows are refused; the rest of the approval works without them.
			in := approveInput(p)
			in.Reviewers = p.Reviewers
			if _, err := f.s.Publish.Approve(ctx, user, in); err == nil {
				if n := len(f.ops(t)); n != 2 {
					t.Errorf("ops = %d", n)
				}
			}
			// The screen to respond opens too.
			if r := f.send(t); r.PRNumber != 1 && len(f.ops(t)) > 0 {
				t.Errorf("send = %+v", r)
			}
			if n := countWrites(f, "RequestReviews"); n != 0 {
				t.Errorf("requests = %d", n)
			}
		})
	}
}

// A login GitHub answers with another person (ghsync compares the login) is a gray row
// without an id, and cannot be picked. The rules of the screen's rows are app's
// (TestAttackApprovePublishNotShown).
func TestAttackLookupLiarIsGray(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	f.pulls.AddUser("octocat")
	f.pulls.SetUser("liar", fakegithub.Person{ID: "U_liar", Name: "someoneelse"})
	f.s.Publish.WithReviewers([]string{"liar", "octocat"})
	p := f.prepare(t)
	by := map[string]readmodel.PublishReviewer{}
	for _, r := range p.Reviewers {
		by[strings.ToLower(r.Name)] = r
	}
	if l := by["liar"]; l.CanPick() || l.ID != "" || l.Why == "" {
		t.Errorf("liar = %+v", l)
	}
	if o := by["octocat"]; !o.CanPick() || o.ID != "U_octocat" {
		t.Errorf("octocat = %+v", o)
	}
	in := approveInput(p)
	in.Reviewers = p.Reviewers
	for i := range in.Reviewers {
		if strings.EqualFold(in.Reviewers[i].Name, "liar") {
			in.Reviewers[i].Selected, in.Reviewers[i].ID, in.Reviewers[i].Why = true, "U_liar", ""
		}
	}
	if _, err := f.s.Publish.Approve(ctx, user, in); !errors.Is(err, app.ErrPickedUnknown) {
		t.Errorf("approve = %v", err)
	}
}
