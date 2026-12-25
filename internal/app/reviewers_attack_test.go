package app

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// Attacks on asking reviewers (openspec/changes/archive/2026-12-05-request-reviewers,
// stage 2) on the ports' fakes. The agents' tools (MCP, CLI) and a login GitHub answers
// with another person (ghsync's check) are wire's.

// requestUsers are the users asked, in order of the writes.
func (f *sendFix) requestUsers() []string {
	var out []string
	for _, w := range f.hub.writesOf() {
		if w.op == "RequestReviews" {
			out = append(out, w.users...)
		}
	}
	return out
}

// The agent's proposals: what is not of the form, as a whole, is refused and changes
// nothing; a closed change takes none; nothing asks GitHub.
func TestAttackProposeReviewersRefused(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newSendFix(t)
	if _, err := f.review.ProposeReviewers(ctx, pubAgent, f.change, []string{"octocat", "octo/core"}); err != nil {
		t.Fatal(err)
	}
	sixteen := make([]string, 16)
	for i := range sixteen {
		sixteen[i] = fmt.Sprintf("user%02d", i)
	}
	many := make([]string, 61)
	for i := range many {
		many[i] = fmt.Sprintf("u%02d", i)
	}
	for name, names := range map[string][]string{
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
	} {
		if _, err := f.review.ProposeReviewers(ctx, pubAgent, f.change, names); err == nil {
			t.Errorf("%s: not refused", name)
		}
		if got := f.proposed(t); !slices.Equal(got, []string{"octocat", "octo/core"}) {
			t.Fatalf("%s changed the proposals: %v", name, got)
		}
	}
	if err := f.review.Close(ctx, pubUser, f.change); err != nil {
		t.Fatal(err)
	}
	if _, err := f.review.ProposeReviewers(ctx, pubAgent, f.change, []string{"hubot"}); err == nil {
		t.Error("a closed change took a proposal")
	}
	if got := f.proposed(t); !slices.Equal(got, []string{"octocat", "octo/core"}) {
		t.Fatalf("the closed change's proposals = %v", got)
	}
	if n := f.remote.called("LookupReviewers"); n != 0 {
		t.Errorf("GitHub was asked %d times", n)
	}
	if ws := f.hub.writesOf(); len(ws) != 0 || f.creates() != 0 {
		t.Errorf("something was sent: %+v", ws)
	}
}

// What the screen did not show, or showed as not to be asked, is not queued.
func TestAttackApprovePublishNotShown(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newSendFix(t)
	f.hub.knows("octocat", "hubot", "octo/core")
	f.withReviewers("ghost", "liar", "hubot")
	if _, err := f.review.ProposeReviewers(ctx, pubAgent, f.change, []string{"octocat", "octo/core"}); err != nil {
		t.Fatal(err)
	}
	p := f.prepare(t)
	by := map[string]readmodel.PublishReviewer{}
	for _, r := range p.Reviewers {
		by[strings.ToLower(string(r.Name))] = r
	}
	for _, gray := range []string{"ghost", "liar"} {
		if g := by[gray]; g.CanPick() || g.Why == "" || g.ID != "" {
			t.Errorf("%s = %+v", gray, g)
		}
	}
	if by["octocat"].ID != "U_octocat" || by["octo/core"].ID != "T_core" {
		t.Fatalf("rows = %+v", p.Reviewers)
	}
	try := func(name string, edit func(rs []readmodel.PublishReviewer) []readmodel.PublishReviewer) {
		t.Helper()
		in := pubApproveInput(p)
		in.Reviewers = edit(append([]readmodel.PublishReviewer(nil), p.Reviewers...))
		if _, err := f.publish.Approve(ctx, pubUser, in); !errors.Is(err, ErrPickedUnknown) {
			t.Errorf("%s: approve = %v", name, err)
		}
		if n := len(f.ops(t)); n != 0 {
			t.Errorf("%s: %d ops queued", name, n)
		}
	}
	idx := func(rs []readmodel.PublishReviewer, name string) int {
		for i, r := range rs {
			if strings.EqualFold(string(r.Name), name) {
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
	try("gray row liar given an id", func(rs []readmodel.PublishReviewer) []readmodel.PublishReviewer {
		i := idx(rs, "liar")
		rs[i].Selected, rs[i].ID, rs[i].Why = true, "U_liar", ""
		return rs
	})
	try("a shown id under another name", func(rs []readmodel.PublishReviewer) []readmodel.PublishReviewer {
		return append(rs, readmodel.PublishReviewer{ID: "U_octocat", Name: "octocat2", Selected: true})
	})
	in := pubApproveInput(p)
	in.Reviewers = p.Reviewers
	if _, err := f.publish.Approve(ctx, pubUser, in); err != nil {
		t.Fatalf("the screen's own rows: %v", err)
	}
}

// A process that never opened the screen has no rows to vouch for anything.
func TestAttackApprovePublishWithoutScreenInThisProcess(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newSendFix(t)
	f.hub.knows("octocat")
	if _, err := f.review.ProposeReviewers(ctx, pubAgent, f.change, []string{"octocat"}); err != nil {
		t.Fatal(err)
	}
	p := f.prepare(t)
	other, _ := f.on(f.st)
	in := pubApproveInput(p)
	in.Reviewers = p.Reviewers
	if _, err := other.publish.Approve(ctx, pubUser, in); !errors.Is(err, ErrPickedUnknown) {
		t.Fatalf("approve = %v", err)
	}
}

// More than the screen can show.
func TestAttackApprovePublishTooMany(t *testing.T) {
	t.Parallel()
	f := newSendFix(t)
	in := pubApproveInput(f.prepare(t))
	for i := 0; i < 51; i++ {
		in.Reviewers = append(in.Reviewers, readmodel.PublishReviewer{ID: fmt.Sprintf("U_x%d", i), Name: termsafe.Text(fmt.Sprintf("x%d", i)), Selected: true})
	}
	if _, err := f.publish.Approve(context.Background(), pubUser, in); err == nil {
		t.Fatal("51 reviewers")
	}
	if len(f.ops(t)) != 0 {
		t.Error("ops queued")
	}
}

// What changed after the approval is not sent: held, or never reached.
func TestAttackRequestChangedAfterApproval(t *testing.T) {
	t.Parallel()
	for name, q := range map[string]string{
		"payload id rewritten":   `UPDATE outbox SET payload = replace(payload, 'U_octocat', 'U_evil') WHERE kind = 'request_reviews'`,
		"payload name rewritten": `UPDATE outbox SET payload = replace(payload, 'octocat', 'evil') WHERE kind = 'request_reviews'`,
		"digest rewritten":       `UPDATE outbox SET digest = '` + strings.Repeat("0", 64) + `' WHERE kind = 'request_reviews'`,
		"signature broken":       `UPDATE outbox SET signature = '` + strings.Repeat("0", 64) + `' WHERE kind = 'request_reviews'`,
		"signature empty":        `UPDATE outbox SET signature = '' WHERE kind = 'request_reviews'`,
		"seq moved":              `UPDATE outbox SET seq = 9 WHERE kind = 'request_reviews'`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newSendFix(t)
			f.approveAsking(t, "octocat")
			f.exec(t, q)
			f.send(t)
			if n := f.hub.wrote("RequestReviews"); n != 0 {
				t.Errorf("the request reached GitHub (%s)", f.rows(t))
			}
			if s := f.requestState(t); s == "done" {
				t.Errorf("the request is %s", s)
			}
		})
	}
}

// failedRequest is a publish asking octocat whose request GitHub refused, then accepts.
func failedRequest(t *testing.T) *sendFix {
	t.Helper()
	f := newSendFix(t)
	f.hub.refuseRequests("nope")
	f.approveAsking(t, "octocat")
	f.send(t)
	if s := f.requestState(t); s != "failed" {
		t.Fatalf("request = %s (%s)", s, f.rows(t))
	}
	f.hub.refuseRequests("")
	return f
}

// The create's number written after the approval (it is not signed) must agree with the
// signed link.
func TestAttackRequestCreateNumberRewritten(t *testing.T) {
	t.Parallel()
	f := failedRequest(t)
	f.exec(t, `UPDATE outbox SET result = json_set(result, '$.number', 2) WHERE kind = 'create_pr'`)
	if err := f.publish.Retry(context.Background(), pubUser, f.change); err != nil {
		t.Fatal(err)
	}
	f.send(t)
	if n := f.hub.wrote("RequestReviews"); n != 1 { // the refused one only
		t.Errorf("RequestReviews = %d", n)
	}
	if s := f.requestState(t); s != "held" {
		t.Errorf("request = %s (%s)", s, f.rows(t))
	}
}

// The signed link of the change is another pull request's than the create made.
func TestAttackRequestOtherPullRequest(t *testing.T) {
	t.Parallel()
	f := failedRequest(t)
	f.exec(t, `UPDATE changes SET pr_number = 7`)
	if err := f.publish.Retry(context.Background(), pubUser, f.change); err != nil {
		t.Fatal(err)
	}
	f.send(t)
	if n := f.hub.wrote("RequestReviews"); n != 1 {
		t.Errorf("RequestReviews = %d", n)
	}
	if s := f.requestState(t); s == "done" {
		t.Errorf("request = %s", s)
	}
}

// After the create is done the request still goes; once all is done nothing goes twice.
func TestAttackRequestGoesAfterCreateDone(t *testing.T) {
	t.Parallel()
	f := failedRequest(t)
	if got := f.rows(t); !strings.Contains(got, "2:create_pr:done") || !strings.Contains(got, "3:request_reviews:failed") {
		t.Fatalf("rows = %s", got)
	}
	if err := f.publish.Retry(context.Background(), pubUser, f.change); err != nil {
		t.Fatal(err)
	}
	f.send(t)
	if s := f.requestState(t); s != "done" {
		t.Fatalf("request = %s", s)
	}
	if n := f.hub.wrote("RequestReviews"); n != 2 || f.creates() != 1 {
		t.Errorf("requests %d creates %d", n, f.creates())
	}
}

// replayed is the store's rows of a done approval put back to pending after GitHub's
// branch was deleted and the pull request closed.
func (f *sendFix) replayed(t *testing.T, where string) {
	t.Helper()
	f.remote.setBranch("feat/x", "")
	f.hub.edit(1, func(p *hubPR) { p.state = review.PRClosed })
	f.exec(t, `UPDATE outbox SET state = 'pending', verify = 0, attempts = 0, result = NULL`+where)
	f.send(t)
}

func TestAttackReplayOfDoneApprovalWithRequest(t *testing.T) {
	t.Parallel()
	for name, where := range map[string]string{
		"all three":          ``,
		"only the request":   ` WHERE kind = 'request_reviews'`,
		"push and create":    ` WHERE kind <> 'request_reviews'`,
		"push and request":   ` WHERE kind <> 'create_pr'`,
		"create and request": ` WHERE kind <> 'push_branch'`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newSendFix(t)
			f.approveAsking(t, "octocat")
			if r := f.send(t); r.Sent != 3 {
				t.Fatalf("send = %+v", r)
			}
			f.replayed(t, where)
			if f.remotePushed("feat/x") {
				t.Error("the branch was pushed again")
			}
			if f.creates() != 1 {
				t.Errorf("creates = %d", f.creates())
			}
			if n := f.hub.wrote("RequestReviews"); n != 1 {
				t.Errorf("requests = %d", n)
			}
		})
	}
}

func TestAttackReplayOfDoneApprovalWithoutRequest(t *testing.T) {
	t.Parallel()
	f := newSendFix(t)
	f.approve(t)
	if got := f.rows(t); strings.Contains(got, "request_reviews") {
		t.Fatalf("rows = %s", got)
	}
	f.send(t)
	f.replayed(t, ` WHERE kind = 'create_pr'`)
	f.exec(t, `UPDATE outbox SET state = 'pending' WHERE kind = 'push_branch'`)
	f.send(t)
	if f.remotePushed("feat/x") || f.creates() != 1 {
		t.Errorf("sent again: creates %d", f.creates())
	}
}

// A replay of the approval after the request is through and discarded is stopped.
func TestAttackReplayAfterRequestThroughWithDiscard(t *testing.T) {
	t.Parallel()
	f := newSendFix(t)
	f.approveAsking(t, "octocat")
	f.send(t)
	_ = f.publish.Discard(context.Background(), pubUser, f.change) // nothing to discard: fine
	f.exec(t, `UPDATE outbox SET state = 'pending'`)
	f.send(t)
	if n := f.hub.wrote("RequestReviews"); n != 1 {
		t.Errorf("requests = %d", n)
	}
}

// The create is done and the request is not through: the push and the create are revoked
// on their own, so they are not sent again when written back to pending.
func TestAttackReplayOfPushAndCreateWhileRequestFailed(t *testing.T) {
	t.Parallel()
	f := newSendFix(t)
	f.hub.refuseRequests("nope")
	f.approveAsking(t, "octocat")
	f.send(t)
	if s := f.requestState(t); s != "failed" {
		t.Fatalf("request = %s", s)
	}
	f.replayed(t, ` WHERE kind <> 'request_reviews'`)
	if f.remotePushed("feat/x") {
		t.Error("the branch was pushed again")
	}
	if f.creates() != 1 {
		t.Errorf("creates = %d", f.creates())
	}
}

// GitHub refuses the request: the pull request stands. The head moved: it still goes,
// and the new head is not pushed.
func TestAttackRequestRefusedAndHeadMoved(t *testing.T) {
	t.Parallel()
	f := newSendFix(t)
	f.hub.refuseRequests("Reviewer is not a collaborator")
	f.approveAsking(t, "octocat")
	if r := f.send(t); r.PRNumber != 1 {
		t.Fatalf("send = %+v", r)
	}
	if got := f.rows(t); !strings.Contains(got, "1:push_branch:done") || !strings.Contains(got, "2:create_pr:done") ||
		!strings.Contains(got, "3:request_reviews:failed") {
		t.Fatalf("rows = %s", got)
	}
	if c := f.changeState(t); c.State != review.StatePublished || c.PRNumber != 1 {
		t.Errorf("change = %+v", c)
	}
	if _, m := f.held(t); !strings.Contains(m, "PR は出しました") {
		t.Errorf("message = %q", m)
	}
	head := f.commitOnHead("more")
	f.hub.refuseRequests("")
	if err := f.publish.Retry(context.Background(), pubUser, f.change); err != nil {
		t.Fatal(err)
	}
	f.send(t)
	if s := f.requestState(t); s != "done" {
		t.Errorf("request = %s (%s)", s, f.rows(t))
	}
	if f.creates() != 1 {
		t.Errorf("creates = %d", f.creates())
	}
	if oid, _ := f.remote.remoteOID("feat/x"); oid == head {
		t.Error("the new head was pushed")
	}
}

// The head moves between the create and the request, in the same send: the request goes.
func TestAttackHeadMovesBetweenCreateAndRequest(t *testing.T) {
	t.Parallel()
	f := newSendFix(t)
	f.approveAsking(t, "octocat")
	moved := false
	f.hub.hmu.Lock()
	f.hub.onCreate = func() {
		if !moved {
			moved = true
			f.commitOnHead("more")
		}
	}
	f.hub.hmu.Unlock()
	r := f.send(t)
	if r.PRNumber != 1 || !moved {
		t.Fatalf("send = %+v", r)
	}
	if s := f.requestState(t); s != "done" {
		t.Errorf("request = %s (%s) %q", s, f.rows(t), r.Stopped)
	}
}

// The screen to respond: a proposal of a team only opens it, and the team is asked.
func TestAttackRespondTeamOnlyProposalOpens(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := handedOff(t, true)
	f.hub.knows("octo/core")
	f.hub.edit(1, func(p *hubPR) { p.latest = nil })
	if _, err := f.review.ProposeReviewers(ctx, pubAgent, f.change, []string{"octo/core"}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.review.RequestReview(ctx, respMCP, "", f.change, "お願いします"); err != nil {
		t.Fatal(err)
	}
	pv, err := f.publish.PrepareRespond(ctx, pubUser, f.change, false)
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
	if _, err := f.publish.ApproveRespond(ctx, pubUser, pv); err != nil {
		t.Fatal(err)
	}
	f.send(t)
	var got []string
	for _, w := range f.hub.writesOf() {
		if w.op == "RequestReviews" {
			got = append(got, strings.Join(w.teams, ","), strings.Join(w.users, ","))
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
	ctx := context.Background()
	f, _, _ := fixed(t)
	f.hub.knows("hubot", "octocat", "rev")
	f.withReviewers("ghost", "ghost2")
	if _, err := f.review.ProposeReviewers(ctx, pubAgent, f.change, []string{"octocat"}); err != nil {
		t.Fatal(err)
	}
	pv := f.prepareRespond(t)
	idx := func(login string) int {
		for i, r := range pv.Reviewers {
			if strings.EqualFold(r.Login.String(), login) {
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
		if _, err := f.publish.ApproveRespond(ctx, pubUser, c); !errors.Is(err, ErrPickedUnknown) {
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
	if n := f.hub.wrote("RequestReviews"); n != 0 {
		t.Errorf("requests = %d", n)
	}
	if n := f.query1(t, `SELECT count(*) FROM outbox WHERE approval_kind = 'respond'`); n != "0" {
		t.Errorf("%s respond ops queued", n)
	}
}

// A user GitHub asks already is shown, and may not be picked even if the row says so.
func TestAttackRespondRequestedRowPicked(t *testing.T) {
	t.Parallel()
	f, _, _ := fixed(t)
	f.hub.knows("hubot")
	f.hub.edit(1, func(p *hubPR) { p.requested = append(p.requested, "hubot") })
	f.withReviewers("hubot")
	pv := f.prepareRespond(t)
	found := false
	for i := range pv.Reviewers {
		if strings.EqualFold(pv.Reviewers[i].Login.String(), "hubot") {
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
	if _, err := f.publish.ApproveRespond(context.Background(), pubUser, pv); !errors.Is(err, ErrPickedUnknown) {
		t.Fatalf("approve = %v", err)
	}
}

// The request of a publish approval failed: the screen to respond, opened again, picks
// them again; approving discards the old and the new one reaches GitHub.
func TestAttackRespondAgainAfterPublishRequestFailed(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newSendFix(t)
	f.hub.refuseRequests("nope")
	f.approveAsking(t, "octocat")
	if r := f.send(t); r.PRNumber != 1 {
		t.Fatalf("send = %+v", r)
	}
	if s := f.requestState(t); s != "failed" {
		t.Fatalf("request = %s", s)
	}
	f.reviewed()
	f.viewerStarts()
	f.syncPR(t)
	if _, err := f.review.HandOff(ctx, pubUser, f.change); err != nil {
		t.Fatal(err)
	}
	// The proposals are taken away: only the earlier request remembers who.
	if _, err := f.review.ProposeReviewers(ctx, pubAgent, f.change, []string{}); err != nil {
		t.Fatal(err)
	}
	f.hub.refuseRequests("")
	if _, _, err := f.review.RequestReview(ctx, respMCP, "", f.change, "お願いします"); err != nil {
		t.Fatal(err)
	}
	pv, err := f.publish.PrepareRespond(ctx, pubUser, f.change, true)
	if err != nil {
		t.Fatalf("prepare respond: %v", err)
	}
	var row *readmodel.RespondReviewer
	for i := range pv.Reviewers {
		if strings.EqualFold(pv.Reviewers[i].Login.String(), "octocat") {
			row = &pv.Reviewers[i]
		}
	}
	if row == nil || !row.Selected || row.Source != readmodel.SourceEarlier {
		t.Fatalf("reviewers = %+v", pv.Reviewers)
	}
	if _, err := f.publish.ApproveRespond(ctx, pubUser, pv); err != nil {
		t.Fatal(err)
	}
	f.send(t)
	rows := f.rows(t)
	if !strings.Contains(rows, "request_reviews:discarded") {
		t.Errorf("the old request was not discarded: %s", rows)
	}
	if !slices.Contains(f.requestUsers(), "U_octocat") {
		t.Errorf("not asked (%s)", rows)
	}
	if f.creates() != 1 {
		t.Errorf("creates = %d", f.creates())
	}
}

// The lookup of names: one GitHub does not know is a gray row, the others are asked.
func TestAttackLookupNotFoundMixed(t *testing.T) {
	t.Parallel()
	f := newSendFix(t)
	f.hub.knows("octocat", "hubot")
	f.withReviewers("hubot")
	if _, err := f.review.ProposeReviewers(context.Background(), pubAgent, f.change, []string{"ghost", "octocat"}); err != nil {
		t.Fatal(err)
	}
	p := f.prepare(t)
	by := map[string]readmodel.PublishReviewer{}
	for _, r := range p.Reviewers {
		by[string(r.Name)] = r
	}
	if len(p.Reviewers) != 3 || !by["octocat"].CanPick() || !by["hubot"].CanPick() || by["ghost"].CanPick() || by["ghost"].Why == "" {
		t.Fatalf("rows = %+v", p.Reviewers)
	}
	in := pubApproveInput(p)
	in.Reviewers = []readmodel.PublishReviewer{by["octocat"], by["hubot"]}
	in.Reviewers[0].Selected, in.Reviewers[1].Selected = true, true
	if _, err := f.publish.Approve(context.Background(), pubUser, in); err != nil {
		t.Fatalf("the others cannot be picked: %v", err)
	}
	f.send(t)
	users := f.requestUsers()
	slices.Sort(users)
	if !slices.Equal(users, []string{"U_hubot", "U_octocat"}) {
		t.Errorf("asked %v", users)
	}
}

// The teams cannot be read (the token's scopes): the team is a gray row, the user is asked.
func TestAttackLookupTeamScopesMissing(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newSendFix(t)
	f.hub.knows("octocat", "octo/core")
	f.hub.hmu.Lock()
	f.hub.teamsErr = "INSUFFICIENT_SCOPES"
	f.hub.hmu.Unlock()
	if _, err := f.review.ProposeReviewers(ctx, pubAgent, f.change, []string{"octocat", "octo/core"}); err != nil {
		t.Fatal(err)
	}
	p := f.prepare(t)
	by := map[string]readmodel.PublishReviewer{}
	for _, r := range p.Reviewers {
		by[string(r.Name)] = r
	}
	if !by["octocat"].CanPick() || by["octo/core"].CanPick() || by["octo/core"].Why == "" {
		t.Fatalf("rows = %+v", p.Reviewers)
	}
	in := pubApproveInput(p)
	in.Reviewers = p.Reviewers
	if _, err := f.publish.Approve(ctx, pubUser, in); err != nil {
		// the team row is shown gray and Selected: that may be refused; the user alone
		// must work.
		in.Reviewers = []readmodel.PublishReviewer{by["octocat"]}
		if _, err := f.publish.Approve(ctx, pubUser, in); err != nil {
			t.Fatalf("the user cannot be picked: %v", err)
		}
	}
	f.send(t)
	for _, w := range f.hub.writesOf() {
		if len(w.teams) > 0 {
			t.Errorf("a team was asked: %+v", w)
		}
	}
	if !slices.Equal(f.requestUsers(), []string{"U_octocat"}) {
		t.Errorf("asked %v", f.requestUsers())
	}
}

// No name can be confirmed (GitHub fails): the screens open with gray rows, and nothing
// is asked. (The statuses 500, 429, 403, 401 as ghsync reads them, and the token not in the
// reason: ghsync's TestAttackLookupReviewersFailsAsAWhole.)
func TestAttackLookupWholeFailure(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newSendFix(t)
	f.hub.knows("octocat")
	f.withReviewers("hubot")
	if _, err := f.review.ProposeReviewers(ctx, pubAgent, f.change, []string{"octocat", "octo/core"}); err != nil {
		t.Fatal(err)
	}
	f.hub.hmu.Lock()
	f.hub.lookupFails = true
	f.hub.hmu.Unlock()
	p, err := f.publish.Prepare(ctx, pubUser, f.change, false)
	if err != nil {
		t.Fatalf("the screen did not open: %v", err)
	}
	if len(p.Reviewers) != 3 {
		t.Fatalf("rows = %+v", p.Reviewers)
	}
	for _, r := range p.Reviewers {
		if r.CanPick() || r.Why == "" {
			t.Errorf("row = %+v", r)
		}
	}
	// Selected gray rows are refused; the rest of the approval works without them.
	in := pubApproveInput(p)
	in.Reviewers = p.Reviewers
	if _, err := f.publish.Approve(ctx, pubUser, in); err == nil {
		if n := len(f.ops(t)); n != 2 {
			t.Errorf("ops = %d", n)
		}
	}
	f.send(t)
	if n := f.hub.wrote("RequestReviews"); n != 0 {
		t.Errorf("requests = %d", n)
	}
}

func TestAttackLookupRespondWholeFailure(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f, _, _ := fixed(t)
	f.withReviewers("hubot")
	if _, err := f.review.ProposeReviewers(ctx, pubAgent, f.change, []string{"octocat", "octo/core"}); err != nil {
		t.Fatal(err)
	}
	f.hub.hmu.Lock()
	f.hub.lookupFails = true
	f.hub.hmu.Unlock()
	pv, err := f.publish.PrepareRespond(ctx, pubUser, f.change, false)
	if err != nil {
		t.Fatalf("the screen did not open: %v", err)
	}
	for _, r := range pv.Reviewers {
		if r.Source != "" && r.CanPick() {
			t.Errorf("row = %+v", r)
		}
	}
	if _, err := f.publish.ApproveRespond(ctx, pubUser, pv); err != nil {
		t.Fatalf("approve = %v", err)
	}
}

// A name typed on the screen: once a second, one of the form, a team of the owner's only.
func TestAttackLookupReviewerTyped(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newSendFix(t)
	f.hub.knows("octocat")
	if _, err := f.publish.LookupReviewer(ctx, pubAgent, f.change, "octocat"); err == nil {
		t.Error("an agent looked up a name")
	}
	for _, bad := range []string{"", "-x", "a b", "other/core", "octo/core/x", "x\x1b[31m"} {
		if _, err := f.publish.LookupReviewer(ctx, pubUser, f.change, bad); err == nil {
			t.Errorf("%q: not refused", bad)
		}
	}
	in := pubApproveInput(f.prepare(t))
	before := f.remote.called("LookupReviewers")
	row, err := f.publish.LookupReviewer(ctx, pubUser, f.change, "@OctoCat")
	if err != nil || row.ID != "U_octocat" || !row.Selected {
		t.Fatalf("row = %+v, %v", row, err)
	}
	if f.remote.called("LookupReviewers") == before {
		t.Error("nothing was asked")
	}
	if _, err := f.publish.LookupReviewer(ctx, pubUser, f.change, "ghost"); !errors.Is(err, ErrLookupTooSoon) {
		t.Errorf("too soon: %v", err)
	}
	in.Reviewers = []readmodel.PublishReviewer{row}
	if _, err := f.publish.Approve(ctx, pubUser, in); err != nil {
		t.Fatalf("a typed name the screen looked up: %v", err)
	}
}
