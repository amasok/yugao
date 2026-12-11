package wire

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"slices"
	"sort"
	"strings"
	"sync"
	"testing"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/spf13/cobra"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/cli"
	"github.com/amasok/yugao/internal/domain/review"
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

// 2. What the screen did not show, or showed as not to be asked, is not queued.
func TestAttackApprovePublishNotShown(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	f.pulls.AddUser("octocat")
	f.pulls.AddUser("hubot")
	f.pulls.AddTeam("core")
	f.pulls.SetUser("liar", fakegithub.Person{ID: "U_liar", Name: "someoneelse"})
	f.s.Publish.WithReviewers([]string{"ghost", "liar", "hubot"})
	if _, err := f.s.Review.ProposeReviewers(ctx, agent, f.change, []string{"octocat", "octo/core"}); err != nil {
		t.Fatal(err)
	}
	p := f.prepare(t)
	by := map[string]readmodel.PublishReviewer{}
	for _, r := range p.Reviewers {
		by[strings.ToLower(r.Name)] = r
	}
	if g := by["ghost"]; g.CanPick() || g.Why == "" {
		t.Errorf("ghost = %+v", g)
	}
	if l := by["liar"]; l.CanPick() || l.ID != "" {
		t.Errorf("liar = %+v", l)
	}
	if by["octocat"].ID != "U_octocat" || by["octo/core"].ID != "T_core" {
		t.Fatalf("rows = %+v", p.Reviewers)
	}
	try := func(name string, edit func(rs []readmodel.PublishReviewer) []readmodel.PublishReviewer) {
		t.Helper()
		rs := edit(append([]readmodel.PublishReviewer(nil), p.Reviewers...))
		in := approveInput(p)
		in.Reviewers = rs
		if _, err := f.s.Publish.Approve(ctx, user, in); !errors.Is(err, app.ErrPickedUnknown) {
			t.Errorf("%s: approve = %v", name, err)
		}
		if n := len(f.ops(t)); n != 0 {
			t.Errorf("%s: %d ops queued", name, n)
		}
	}
	idx := func(rs []readmodel.PublishReviewer, name string) int {
		for i, r := range rs {
			if strings.EqualFold(r.Name, name) {
				return i
			}
		}
		t.Fatalf("no row %s", name)
		return -1
	}
	try("not shown", func(rs []readmodel.PublishReviewer) []readmodel.PublishReviewer {
		return append(rs, readmodel.PublishReviewer{ID: "U_evil", Name: "evil", Selected: true, Source: readmodel.SourceAgent})
	})
	try("id swapped", func(rs []readmodel.PublishReviewer) []readmodel.PublishReviewer {
		rs[idx(rs, "octocat")].ID = "U_evil"
		return rs
	})
	try("id of another row", func(rs []readmodel.PublishReviewer) []readmodel.PublishReviewer {
		rs[idx(rs, "octocat")].ID = "U_hubot"
		return rs
	})
	try("name swapped", func(rs []readmodel.PublishReviewer) []readmodel.PublishReviewer {
		rs[idx(rs, "octocat")].Name = "evil"
		return rs
	})
	try("user made a team", func(rs []readmodel.PublishReviewer) []readmodel.PublishReviewer {
		rs[idx(rs, "octocat")].Team = true
		return rs
	})
	try("team made a user", func(rs []readmodel.PublishReviewer) []readmodel.PublishReviewer {
		rs[idx(rs, "octo/core")].Team = false
		return rs
	})
	try("team of another org", func(rs []readmodel.PublishReviewer) []readmodel.PublishReviewer {
		return append(rs, readmodel.PublishReviewer{ID: "T_core", Name: "other/core", Team: true, Selected: true})
	})
	try("empty id", func(rs []readmodel.PublishReviewer) []readmodel.PublishReviewer {
		rs[idx(rs, "octocat")].ID = ""
		return rs
	})
	try("id not of its form", func(rs []readmodel.PublishReviewer) []readmodel.PublishReviewer {
		rs[idx(rs, "octocat")].ID = "U_octocat\n"
		return rs
	})
	try("gray row ghost picked", func(rs []readmodel.PublishReviewer) []readmodel.PublishReviewer {
		rs[idx(rs, "ghost")].Selected = true
		return rs
	})
	try("gray row ghost given an id", func(rs []readmodel.PublishReviewer) []readmodel.PublishReviewer {
		i := idx(rs, "ghost")
		rs[i].Selected, rs[i].ID, rs[i].Why = true, "U_ghost", ""
		return rs
	})
	try("liar picked", func(rs []readmodel.PublishReviewer) []readmodel.PublishReviewer {
		i := idx(rs, "liar")
		rs[i].Selected, rs[i].ID, rs[i].Why = true, "U_liar", ""
		return rs
	})
	// Another change's screen does not vouch for this one's names.
	try("unselected rows are ignored but the picked one is not", func(rs []readmodel.PublishReviewer) []readmodel.PublishReviewer {
		return append(rs, readmodel.PublishReviewer{ID: "U_octocat", Name: "octocat2", Selected: true})
	})
	// The same screen's rows work; and a screen opened again forgets the old keys.
	in := approveInput(p)
	in.Reviewers = p.Reviewers
	if _, err := f.s.Publish.Approve(ctx, user, in); err != nil {
		t.Fatalf("the screen's own rows: %v", err)
	}
}

// A process that never opened the screen has no rows to vouch for anything.
func TestAttackApprovePublishWithoutScreenInThisProcess(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	f.pulls.AddUser("octocat")
	if _, err := f.s.Review.ProposeReviewers(ctx, agent, f.change, []string{"octocat"}); err != nil {
		t.Fatal(err)
	}
	p := f.prepare(t)
	other := f.open(t)
	in := approveInput(p)
	in.Reviewers = p.Reviewers
	if _, err := other.Publish.Approve(ctx, user, in); !errors.Is(err, app.ErrPickedUnknown) {
		t.Fatalf("approve = %v", err)
	}
}

// More than the screen can show.
func TestAttackApprovePublishTooMany(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	p := f.prepare(t)
	in := approveInput(p)
	for i := 0; i < 51; i++ {
		in.Reviewers = append(in.Reviewers, readmodel.PublishReviewer{ID: fmt.Sprintf("U_x%d", i), Name: fmt.Sprintf("x%d", i), Selected: true})
	}
	if _, err := f.s.Publish.Approve(ctx, user, in); err == nil {
		t.Fatal("51 reviewers")
	}
	if len(f.ops(t)) != 0 {
		t.Error("ops queued")
	}
}

// 3. What changed after the approval is not sent: held, or never reached.
func TestAttackRequestChangedAfterApproval(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		do   func(f *pubFixture, t *testing.T)
	}{
		{"payload id rewritten", func(f *pubFixture, t *testing.T) {
			f.exec(t, `UPDATE outbox SET payload = replace(payload, 'U_octocat', 'U_evil') WHERE kind = 'request_reviews'`)
		}},
		{"payload name rewritten", func(f *pubFixture, t *testing.T) {
			f.exec(t, `UPDATE outbox SET payload = replace(payload, 'octocat', 'evil') WHERE kind = 'request_reviews'`)
		}},
		{"digest rewritten", func(f *pubFixture, t *testing.T) {
			f.exec(t, `UPDATE outbox SET digest = '`+strings.Repeat("0", 64)+`' WHERE kind = 'request_reviews'`)
		}},
		{"signature broken", func(f *pubFixture, t *testing.T) {
			f.exec(t, `UPDATE outbox SET signature = '`+strings.Repeat("0", 64)+`' WHERE kind = 'request_reviews'`)
		}},
		{"signature empty", func(f *pubFixture, t *testing.T) {
			f.exec(t, `UPDATE outbox SET signature = '' WHERE kind = 'request_reviews'`)
		}},
		{"seq moved", func(f *pubFixture, t *testing.T) {
			f.exec(t, `UPDATE outbox SET seq = 9 WHERE kind = 'request_reviews'`)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newPubFixture(t)
			f.approveAsking(t, "octocat")
			tc.do(f, t)
			f.send(t)
			if n := countWrites(f, "RequestReviews"); n != 0 {
				t.Errorf("the request reached GitHub (%s)", f.requestRows(t))
			}
			if s := f.requestState(t); s == "done" {
				t.Errorf("the request is %s", s)
			}
		})
	}
}

// The create's number written after the approval (it is not signed) must agree with the
// signed link.
func TestAttackRequestCreateNumberRewritten(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	f.pulls.RefuseRequests("nope")
	f.approveAsking(t, "octocat")
	f.send(t)
	if s := f.requestState(t); s != "failed" {
		t.Fatalf("request = %s (%s)", s, f.requestRows(t))
	}
	f.pulls.RefuseRequests("")
	f.exec(t, `UPDATE outbox SET result = json_set(result, '$.number', 2) WHERE kind = 'create_pr'`)
	if err := f.s.Publish.Retry(ctx, user, f.change); err != nil {
		t.Fatal(err)
	}
	f.send(t)
	if n := countWrites(f, "RequestReviews"); n != 1 { // the refused one only
		t.Errorf("RequestReviews = %d", n)
	}
	if s := f.requestState(t); s != "held" {
		t.Errorf("request = %s (%s)", s, f.requestRows(t))
	}
}

func (f *pubFixture) exec(t *testing.T, q string) {
	t.Helper()
	if _, err := f.rawDB(t).ExecContext(ctx, q); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
}

// The signed link of the change is another pull request's than the create made.
func TestAttackRequestOtherPullRequest(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	f.pulls.RefuseRequests("nope")
	f.approveAsking(t, "octocat")
	f.send(t)
	f.pulls.RefuseRequests("")
	f.exec(t, `UPDATE changes SET pr_number = 7`)
	if err := f.s.Publish.Retry(ctx, user, f.change); err != nil {
		t.Fatal(err)
	}
	f.send(t)
	if n := countWrites(f, "RequestReviews"); n != 1 {
		t.Errorf("RequestReviews = %d", n)
	}
	if s := f.requestState(t); s == "done" {
		t.Errorf("request = %s", s)
	}
}

// 4. After the create is done the request still goes; once all is done nothing goes twice.
func TestAttackRequestGoesAfterCreateDone(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	f.pulls.RefuseRequests("nope")
	f.approveAsking(t, "octocat")
	f.send(t)
	if got := f.requestRows(t); !strings.Contains(got, "2:create_pr:done") || !strings.Contains(got, "3:request_reviews:failed") {
		t.Fatalf("rows = %s", got)
	}
	f.pulls.RefuseRequests("")
	if err := f.s.Publish.Retry(ctx, user, f.change); err != nil {
		t.Fatal(err)
	}
	f.send(t)
	if s := f.requestState(t); s != "done" {
		t.Fatalf("request = %s", s)
	}
	if n := countWrites(f, "RequestReviews"); n != 2 || creates(f) != 1 {
		t.Errorf("requests %d creates %d", n, creates(f))
	}
}

func TestAttackReplayOfDoneApprovalWithRequest(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, where string }{
		{"all three", ``},
		{"only the request", ` WHERE kind = 'request_reviews'`},
		{"push and create", ` WHERE kind <> 'request_reviews'`},
		{"push and request", ` WHERE kind <> 'create_pr'`},
		{"create and request", ` WHERE kind <> 'push_branch'`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newPubFixture(t)
			f.approveAsking(t, "octocat")
			if r := f.send(t); r.Sent != 3 {
				t.Fatalf("send = %+v", r)
			}
			f.repo.Git("--git-dir", f.bare, "update-ref", "-d", "refs/heads/feat/x")
			f.pulls.SetState(1, "CLOSED")
			f.exec(t, `UPDATE outbox SET state = 'pending', verify = 0, attempts = 0, result = NULL`+tc.where)
			f.send(t)
			if _, ok := f.remoteOID("feat/x"); ok {
				t.Error("the branch was pushed again")
			}
			if creates(f) != 1 {
				t.Errorf("creates = %d", creates(f))
			}
			if n := countWrites(f, "RequestReviews"); n != 1 {
				t.Errorf("requests = %d", n)
			}
		})
	}
}

func TestAttackReplayOfDoneApprovalWithoutRequest(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	f.approve(t)
	if got := f.requestRows(t); strings.Contains(got, "request_reviews") {
		t.Fatalf("rows = %s", got)
	}
	f.send(t)
	f.repo.Git("--git-dir", f.bare, "update-ref", "-d", "refs/heads/feat/x")
	f.pulls.SetState(1, "CLOSED")
	f.exec(t, `UPDATE outbox SET state = 'pending', verify = 0, attempts = 0, result = NULL WHERE kind = 'create_pr'`)
	f.send(t)
	f.exec(t, `UPDATE outbox SET state = 'pending' WHERE kind = 'push_branch'`)
	f.send(t)
	if _, ok := f.remoteOID("feat/x"); ok || creates(f) != 1 {
		t.Errorf("sent again: creates %d", creates(f))
	}
}

// The revoke file takes the per-operation ids and nothing else; a replay of the approval
// after the request is through is stopped.
func TestAttackReplayAfterRequestThroughWithDiscard(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	f.approveAsking(t, "octocat")
	f.send(t)
	if err := f.s.Publish.Discard(ctx, user, f.change); err != nil {
		t.Logf("discard: %v", err)
	}
	f.exec(t, `UPDATE outbox SET state = 'pending'`)
	f.send(t)
	if n := countWrites(f, "RequestReviews"); n != 1 {
		t.Errorf("requests = %d", n)
	}
}

// 5. GitHub refuses the request: the pull request stands. The head moved: it still goes.
func TestAttackRequestRefusedAndHeadMoved(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	f.pulls.RefuseRequests("Reviewer is not a collaborator")
	f.approveAsking(t, "octocat")
	r := f.send(t)
	if r.PRNumber != 1 {
		t.Fatalf("send = %+v", r)
	}
	if got := f.requestRows(t); !strings.Contains(got, "1:push_branch:done") || !strings.Contains(got, "2:create_pr:done") ||
		!strings.Contains(got, "3:request_reviews:failed") {
		t.Fatalf("rows = %s", got)
	}
	if c := f.changeState(t); c.State != review.StatePublished || c.PRNumber != 1 {
		t.Errorf("change = %+v", c)
	}
	var msg string
	for _, o := range f.ops(t) {
		if o.Kind == "request_reviews" {
			msg = o.Message
		}
	}
	if !strings.Contains(msg, "PR は出しました") {
		t.Errorf("message = %q", msg)
	}
	// The head moves on (a new commit on the branch), then the user asks again.
	f.repo.Switch("feat/x")
	f.repo.Write("b.go", "b\n")
	f.repo.Commit("more")
	f.pulls.RefuseRequests("")
	if err := f.s.Publish.Retry(ctx, user, f.change); err != nil {
		t.Fatal(err)
	}
	f.send(t)
	if s := f.requestState(t); s != "done" {
		t.Errorf("request = %s (%s)", s, f.requestRows(t))
	}
	if creates(f) != 1 {
		t.Errorf("creates = %d", creates(f))
	}
	if oid, _ := f.remoteOID("feat/x"); oid == f.repo.OID("feat/x") {
		t.Error("the new head was pushed")
	}
}

// The head moves between the create and the request, in the same send.
func TestAttackHeadMovesBetweenCreateAndRequest(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	f.approveAsking(t, "octocat")
	var once sync.Once
	f.fake.Wrap(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			body, _ := io.ReadAll(r.Body)
			r.Body = io.NopCloser(bytes.NewReader(body))
			next.ServeHTTP(w, r)
			if bytes.Contains(body, []byte("mutation CreatePullRequest")) {
				once.Do(func() {
					f.repo.Switch("feat/x")
					f.repo.Write("b.go", "b\n")
					f.repo.Commit("more")
				})
			}
		})
	})
	r := f.send(t)
	if r.PRNumber != 1 {
		t.Fatalf("send = %+v", r)
	}
	if s := f.requestState(t); s != "done" {
		t.Errorf("request = %s (%s) %q", s, f.requestRows(t), r.Stopped)
	}
}

// 6. The screen to respond.
func TestAttackRespondTeamOnlyProposalOpens(t *testing.T) {
	t.Parallel()
	f := handedOffMine(t)
	f.pulls.AddTeam("core")
	f.pulls.EditReview(1, func(r *fakegithub.ReviewData) { r.Latest = nil })
	if _, err := f.s.Review.ProposeReviewers(ctx, agent, f.change, []string{"octo/core"}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.s.Review.RequestReview(ctx, mcp, f.change, "お願いします"); err != nil {
		t.Fatal(err)
	}
	pv, err := f.s.Publish.PrepareRespond(ctx, user, f.change, false)
	if err != nil {
		t.Fatalf("prepare respond: %v", err)
	}
	var row *readmodel.RespondReviewer
	for i := range pv.Reviewers {
		if pv.Reviewers[i].Team {
			row = &pv.Reviewers[i]
		}
	}
	if row == nil || row.ID != "T_core" || !row.Selected || row.Source != readmodel.SourceAgent {
		t.Fatalf("reviewers = %+v", pv.Reviewers)
	}
	for i := range pv.Reviewers {
		if !pv.Reviewers[i].Team {
			pv.Reviewers[i].Selected = false
		}
	}
	if _, err := f.s.Publish.ApproveRespond(ctx, user, pv); err != nil {
		t.Fatal(err)
	}
	f.send(t)
	var got []string
	for _, w := range f.pulls.Writes() {
		if w.Op == "RequestReviews" {
			got = append(got, strings.Join(w.Teams, ","), strings.Join(w.Users, ","))
		}
	}
	if !slices.Equal(got, []string{"T_core", ""}) {
		t.Fatalf("requests = %q (%s)", got, f.states(t))
	}
	if p := f.proposed(t); len(p) != 0 {
		t.Errorf("the proposals stay: %v", p)
	}
}

func TestAttackRespondNotShown(t *testing.T) {
	t.Parallel()
	f, _, _ := fixed(t)
	f.pulls.AddUser("hubot")
	f.pulls.AddUser("octocat")
	f.pulls.AddUser("rev")
	f.pulls.SetUser("ghost2", fakegithub.Person{ID: "U_g", Name: "other"})
	f.s.Publish.WithReviewers([]string{"ghost", "ghost2"})
	if _, err := f.s.Review.ProposeReviewers(ctx, agent, f.change, []string{"octocat"}); err != nil {
		t.Fatal(err)
	}
	pv := f.prepareRespond(t)
	idx := func(login string) int {
		for i, r := range pv.Reviewers {
			if strings.EqualFold(r.Login, login) {
				return i
			}
		}
		t.Fatalf("no row %s in %+v", login, pv.Reviewers)
		return -1
	}
	if r := pv.Reviewers[idx("ghost")]; r.CanPick() || r.Why == "" {
		t.Errorf("ghost = %+v", r)
	}
	try := func(name string, edit func(pv *readmodel.RespondPreview)) {
		t.Helper()
		c := pv
		c.Reviewers = append([]readmodel.RespondReviewer(nil), pv.Reviewers...)
		edit(&c)
		if _, err := f.s.Publish.ApproveRespond(ctx, user, c); !errors.Is(err, app.ErrPickedUnknown) {
			t.Errorf("%s: approve = %v", name, err)
		}
	}
	try("not shown", func(c *readmodel.RespondPreview) {
		c.Reviewers = append(c.Reviewers, readmodel.RespondReviewer{ID: "U_evil", Login: "evil", Selected: true, Source: readmodel.SourceAgent})
	})
	try("id swapped", func(c *readmodel.RespondPreview) { c.Reviewers[idx("octocat")].ID = "U_evil" })
	try("id swapped on the one who reviewed", func(c *readmodel.RespondPreview) { c.Reviewers[idx("rev")].ID = "U_evil" })
	try("gray picked", func(c *readmodel.RespondPreview) { c.Reviewers[idx("ghost")].Selected = true })
	try("gray given an id", func(c *readmodel.RespondPreview) {
		i := idx("ghost2")
		c.Reviewers[i].Selected, c.Reviewers[i].ID, c.Reviewers[i].Why = true, "U_g", ""
	})
	try("user made a team", func(c *readmodel.RespondPreview) { c.Reviewers[idx("octocat")].Team = true })
	if n := countWrites(f, "RequestReviews"); n != 0 {
		t.Errorf("requests = %d", n)
	}
	if got := f.requestRowsOfRespond(t); got != "" {
		t.Errorf("ops queued: %s", got)
	}
}

func (f *pubFixture) requestRowsOfRespond(t *testing.T) string {
	t.Helper()
	var n int
	if err := f.rawDB(t).QueryRow(`SELECT count(*) FROM outbox WHERE approval_kind = 'respond'`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n == 0 {
		return ""
	}
	return fmt.Sprintf("%d respond ops", n)
}

// A user GitHub asks already is shown, and may not be picked even if the row says so.
func TestAttackRespondRequestedRowPicked(t *testing.T) {
	t.Parallel()
	f, _, _ := fixed(t)
	f.pulls.AddUser("hubot")
	f.pulls.EditReview(1, func(r *fakegithub.ReviewData) { r.Requested = append(r.Requested, "hubot") })
	f.s.Publish.WithReviewers([]string{"hubot"})
	pv := f.prepareRespond(t)
	found := false
	for i := range pv.Reviewers {
		if strings.EqualFold(pv.Reviewers[i].Login, "hubot") {
			found = true
			if !pv.Reviewers[i].Requested || pv.Reviewers[i].CanPick() || pv.Reviewers[i].Selected {
				t.Fatalf("row = %+v", pv.Reviewers[i])
			}
			pv.Reviewers[i].Selected = true
		}
	}
	if !found {
		t.Fatalf("rows = %+v", pv.Reviewers)
	}
	if _, err := f.s.Publish.ApproveRespond(ctx, user, pv); !errors.Is(err, app.ErrPickedUnknown) {
		t.Fatalf("approve = %v", err)
	}
}

// The request of a publish approval failed: the screen to respond, opened again, picks
// them again; approving discards the old and the new one reaches GitHub.
func TestAttackRespondAgainAfterPublishRequestFailed(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	f.pulls.RefuseRequests("nope")
	f.approveAsking(t, "octocat")
	if r := f.send(t); r.PRNumber != 1 {
		t.Fatalf("send = %+v", r)
	}
	if s := f.requestState(t); s != "failed" {
		t.Fatalf("request = %s", s)
	}
	f.reviewed(t)
	f.viewerStarts()
	f.sync(t)
	if _, err := f.s.Review.HandOff(ctx, user, f.change); err != nil {
		t.Fatal(err)
	}
	// The proposals are taken away: only the earlier request remembers who.
	if _, err := f.s.Review.ProposeReviewers(ctx, agent, f.change, []string{}); err != nil {
		t.Fatal(err)
	}
	f.pulls.RefuseRequests("")
	f.pulls.AddUser("octocat")
	if _, _, err := f.s.Review.RequestReview(ctx, mcp, f.change, "お願いします"); err != nil {
		t.Fatal(err)
	}
	pv, err := f.s.Publish.PrepareRespond(ctx, user, f.change, true)
	if err != nil {
		t.Fatalf("prepare respond: %v", err)
	}
	var row *readmodel.RespondReviewer
	for i := range pv.Reviewers {
		if strings.EqualFold(pv.Reviewers[i].Login, "octocat") {
			row = &pv.Reviewers[i]
		}
	}
	if row == nil || !row.Selected || row.Source != readmodel.SourceEarlier {
		t.Fatalf("reviewers = %+v", pv.Reviewers)
	}
	if _, err := f.s.Publish.ApproveRespond(ctx, user, pv); err != nil {
		t.Fatal(err)
	}
	f.send(t)
	rows := f.requestRows(t)
	if !strings.Contains(rows, "request_reviews:discarded") {
		t.Errorf("the old request was not discarded: %s", rows)
	}
	var sent bool
	for _, w := range f.pulls.Writes() {
		if w.Op == "RequestReviews" && slices.Contains(w.Users, "U_octocat") {
			sent = true
		}
	}
	if !sent {
		t.Errorf("not asked (%s)", rows)
	}
	if creates(f) != 1 {
		t.Errorf("creates = %d", creates(f))
	}
}

// 7. The lookup of names.
func TestAttackLookupNotFoundMixed(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	f.pulls.AddUser("octocat")
	f.pulls.AddUser("hubot")
	f.s.Publish.WithReviewers([]string{"hubot"})
	if _, err := f.s.Review.ProposeReviewers(ctx, agent, f.change, []string{"ghost", "octocat"}); err != nil {
		t.Fatal(err)
	}
	p := f.prepare(t)
	by := map[string]readmodel.PublishReviewer{}
	for _, r := range p.Reviewers {
		by[r.Name] = r
	}
	if len(p.Reviewers) != 3 || !by["octocat"].CanPick() || !by["hubot"].CanPick() || by["ghost"].CanPick() || by["ghost"].Why == "" {
		t.Fatalf("rows = %+v", p.Reviewers)
	}
	in := approveInput(p)
	in.Reviewers = []readmodel.PublishReviewer{by["octocat"], by["hubot"]}
	in.Reviewers[0].Selected, in.Reviewers[1].Selected = true, true
	if _, err := f.s.Publish.Approve(ctx, user, in); err != nil {
		t.Fatalf("the others cannot be picked: %v", err)
	}
	f.send(t)
	var users []string
	for _, w := range f.pulls.Writes() {
		users = append(users, w.Users...)
	}
	slices.Sort(users)
	if !slices.Equal(users, []string{"U_hubot", "U_octocat"}) {
		t.Errorf("asked %v", users)
	}
}

func TestAttackLookupTeamScopesMissing(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	f.pulls.AddUser("octocat")
	f.pulls.AddTeam("core")
	f.pulls.TeamsError("INSUFFICIENT_SCOPES")
	if _, err := f.s.Review.ProposeReviewers(ctx, agent, f.change, []string{"octocat", "octo/core"}); err != nil {
		t.Fatal(err)
	}
	p := f.prepare(t)
	by := map[string]readmodel.PublishReviewer{}
	for _, r := range p.Reviewers {
		by[r.Name] = r
	}
	if !by["octocat"].CanPick() || by["octo/core"].CanPick() || by["octo/core"].Why == "" {
		t.Fatalf("rows = %+v", p.Reviewers)
	}
	in := approveInput(p)
	in.Reviewers = p.Reviewers
	if _, err := f.s.Publish.Approve(ctx, user, in); err != nil {
		// the team row is shown gray and Selected: that may be refused or ignored; the
		// user alone must work.
		in.Reviewers = []readmodel.PublishReviewer{by["octocat"]}
		if _, err := f.s.Publish.Approve(ctx, user, in); err != nil {
			t.Fatalf("the user cannot be picked: %v", err)
		}
	}
	f.send(t)
	for _, w := range f.pulls.Writes() {
		if len(w.Teams) > 0 {
			t.Errorf("a team was asked: %+v", w)
		}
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

func TestAttackLookupRespondWholeFailure(t *testing.T) {
	t.Parallel()
	f, _, _ := fixed(t)
	f.s.Publish.WithReviewers([]string{"hubot"})
	if _, err := f.s.Review.ProposeReviewers(ctx, agent, f.change, []string{"octocat", "octo/core"}); err != nil {
		t.Fatal(err)
	}
	f.fake.Fail("ReviewerUsers", 500, "boom")
	f.fake.Fail("ReviewerTeams", 500, "boom")
	pv, err := f.s.Publish.PrepareRespond(ctx, user, f.change, false)
	if err != nil {
		t.Fatalf("the screen did not open: %v", err)
	}
	for _, r := range pv.Reviewers {
		if r.Source != "" && r.CanPick() {
			t.Errorf("row = %+v", r)
		}
	}
	if _, err := f.s.Publish.ApproveRespond(ctx, user, pv); err != nil {
		t.Fatalf("approve = %v", err)
	}
}

// A name typed on the screen: once a second, one of the form, a team of the owner's only.
func TestAttackLookupReviewerTyped(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	f.pulls.AddUser("octocat")
	if _, err := f.s.Publish.LookupReviewer(ctx, agent, f.change, "octocat"); err == nil {
		t.Error("an agent looked up a name")
	}
	for _, bad := range []string{"", "-x", "a b", "other/core", "octo/core/x", "x\x1b[31m"} {
		if _, err := f.s.Publish.LookupReviewer(ctx, user, f.change, bad); err == nil {
			t.Errorf("%q: not refused", bad)
		}
	}
	in := approveInput(f.prepare(t))
	before := len(f.fake.Queries())
	row, err := f.s.Publish.LookupReviewer(ctx, user, f.change, "@OctoCat")
	if err != nil || row.ID != "U_octocat" || !row.Selected {
		t.Fatalf("row = %+v, %v", row, err)
	}
	if len(f.fake.Queries()) == before {
		t.Error("nothing was asked")
	}
	if _, err := f.s.Publish.LookupReviewer(ctx, user, f.change, "ghost"); !errors.Is(err, app.ErrLookupTooSoon) {
		t.Errorf("too soon: %v", err)
	}
	in.Reviewers = []readmodel.PublishReviewer{row}
	if _, err := f.s.Publish.Approve(ctx, user, in); err != nil {
		t.Fatalf("a typed name the screen looked up: %v", err)
	}
}

// The create is done and the request is not through: the push and the create are revoked
// on their own, so they are not sent again when written back to pending.
func TestAttackReplayOfPushAndCreateWhileRequestFailed(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	f.pulls.RefuseRequests("nope")
	f.approveAsking(t, "octocat")
	f.send(t)
	if s := f.requestState(t); s != "failed" {
		t.Fatalf("request = %s", s)
	}
	f.repo.Git("--git-dir", f.bare, "update-ref", "-d", "refs/heads/feat/x")
	f.pulls.SetState(1, "CLOSED")
	f.exec(t, `UPDATE outbox SET state = 'pending', verify = 0, attempts = 0, result = NULL WHERE kind <> 'request_reviews'`)
	f.send(t)
	if _, ok := f.remoteOID("feat/x"); ok {
		t.Error("the branch was pushed again")
	}
	if creates(f) != 1 {
		t.Errorf("creates = %d", creates(f))
	}
}
