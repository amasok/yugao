package ghsync

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/github"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// ghAccounts is gh with two logged-in accounts, each a fake GitHub of its own: what
// `gh auth token` gives is the active one's token, and `gh auth switch` changes it (#229).
type ghAccounts struct {
	mu       sync.Mutex
	active   int  // 0 or 1
	loggedIn bool // false: `gh auth token` fails
	calls    int  // how many times the token was read

	servers [2]*fakegithub.Server
	pulls   [2]*fakegithub.Pulls
}

var ghTokens = [2]string{"gho_accountAAAAAAAAAAAA", "gho_accountBBBBBBBBBBBB"}

func newGHAccounts(t *testing.T) *ghAccounts {
	t.Helper()
	g := &ghAccounts{loggedIn: true}
	for n, who := range [2][2]string{{"U_me", "me"}, {"U_other", "other"}} {
		g.servers[n] = fakegithub.New(t)
		g.pulls[n] = g.servers[n].ServePulls("octo", "hello")
		g.pulls[n].SetViewer(who[0], who[1])
	}
	return g
}

func (g *ghAccounts) switchTo(n int) {
	g.mu.Lock()
	g.active = n
	g.mu.Unlock()
}

func (g *ghAccounts) logout() {
	g.mu.Lock()
	g.loggedIn = false
	g.mu.Unlock()
}

// source is the wiring's newClient: gh's token now, a new client each time.
func (g *ghAccounts) source(context.Context) (*github.Client, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.calls++
	if !g.loggedIn {
		return nil, &github.GHError{Message: "no oauth token found"}
	}
	f := g.servers[g.active]
	return github.New(ghTokens[g.active], github.WithEndpoint(f.URL+"/graphql"), github.WithHTTPClient(f.Client()))
}

func (g *ghAccounts) count(n int, op string) int {
	k := 0
	for _, q := range g.servers[n].Queries() {
		if q.Operation == op {
			k++
		}
	}
	return k
}

func requestOp(viewer outbox.Viewer, prID string) outbox.Op {
	return outbox.Op{Kind: outbox.KindRequest, ApprovalKind: outbox.ApprovalRespond, Viewer: viewer,
		Respond: &outbox.RespondPayload{PRNodeID: prID, Teams: []outbox.TeamReviewer{{ID: "T_core", Slug: "octo/core"}}}}
}

var (
	me    = outbox.Viewer{ID: "U_me", Login: "me"}
	other = outbox.Viewer{ID: "U_other", Login: "other"}
)

// After `gh auth switch`, the viewer is the new account's at once, and an operation approved
// as the new account is sent as it, to its GitHub, without starting yugao again (#229).
func TestSenderFollowsGHSwitch(t *testing.T) {
	g := newGHAccounts(t)
	s := New(nil, WithClient(g.source))
	if v, err := s.Viewer(ctx); err != nil || v != me {
		t.Fatalf("before the switch: %+v, %v", v, err)
	}
	g.switchTo(1)
	v, err := s.Viewer(ctx)
	if err != nil || v != other {
		t.Fatalf("after the switch: %+v, %v (want the new account)", v, err)
	}
	pr := g.pulls[1].Add(fakegithub.PR{Head: "feat/x", Base: "main"})
	if r := s.RequestReviews(ctx, vf(t, requestOp(other, pr.ID))); r.Outcome != outbox.Sent {
		t.Fatalf("approved as the new account: %+v", r)
	}
	if a, b := g.count(0, "RequestReviews"), g.count(1, "RequestReviews"); a != 0 || b != 1 {
		t.Errorf("sent to the old account %d times, to the new %d times", a, b)
	}
}

// A write goes only with a client whose account is the approval's: gh's token switched after
// the viewer check, it is not sent as the other account, and is Moved as the use case's
// check is (#229).
func TestSenderWriteNotSentAsAnotherAccount(t *testing.T) {
	g := newGHAccounts(t)
	s := New(nil, WithClient(g.source))
	s.acct.recheck = 0 // gh's token is read again on each call
	if v, err := s.Viewer(ctx); err != nil || v != me {
		t.Fatalf("viewer: %+v, %v", v, err)
	}
	pr := g.pulls[0].Add(fakegithub.PR{Head: "feat/x", Base: "main"})
	g.pulls[1].Add(fakegithub.PR{Head: "feat/x", Base: "main"})
	g.switchTo(1) // between the check and the write
	r := s.RequestReviews(ctx, vf(t, requestOp(me, pr.ID)))
	if r.Outcome != outbox.Moved || !strings.Contains(r.Message, "@me → @other") {
		t.Fatalf("report = %+v, want Moved with both accounts", r)
	}
	if a, b := g.count(0, "RequestReviews"), g.count(1, "RequestReviews"); a+b != 0 {
		t.Errorf("sent %d+%d times", a, b)
	}
	for _, tok := range ghTokens {
		if strings.Contains(r.Message, tok) {
			t.Errorf("the message has a token: %q", r.Message)
		}
	}
}

// gh switched within recheckAfter of the viewer check: the write reads gh's token again
// right before it, and is not sent as the account gh no longer has (#237 の 5).
func TestSenderWriteSeesASwitchWithinRecheck(t *testing.T) {
	g := newGHAccounts(t)
	s := New(nil, WithClient(g.source))
	if v, err := s.Viewer(ctx); err != nil || v != me {
		t.Fatalf("viewer: %+v, %v", v, err)
	}
	pr := g.pulls[0].Add(fakegithub.PR{Head: "feat/x", Base: "main"})
	g.switchTo(1)
	if r := s.RequestReviews(ctx, vf(t, requestOp(me, pr.ID))); r.Outcome != outbox.Moved {
		t.Fatalf("report = %+v, want Moved", r)
	}
	if a, b := g.count(0, "RequestReviews"), g.count(1, "RequestReviews"); a+b != 0 {
		t.Errorf("sent %d+%d times", a, b)
	}
}

// gh logged out within recheckAfter of the viewer check: nothing is written (#237 の 5).
func TestSenderWriteSeesALogoutWithinRecheck(t *testing.T) {
	g := newGHAccounts(t)
	s := New(nil, WithClient(g.source))
	if _, err := s.Viewer(ctx); err != nil {
		t.Fatal(err)
	}
	pr := g.pulls[0].Add(fakegithub.PR{Head: "feat/x", Base: "main"})
	g.logout()
	if r := s.RequestReviews(ctx, vf(t, requestOp(me, pr.ID))); r.Outcome == outbox.Sent {
		t.Fatalf("sent after the logout: %+v", r)
	}
	if n := g.count(0, "RequestReviews"); n != 0 {
		t.Errorf("sent %d times", n)
	}
}

// The token the same: a write reads gh's token once more and keeps the pair, with no new
// viewer query (the cost of #237 の 5 is one `gh auth token`).
func TestSenderWriteSameTokenAsksNoViewer(t *testing.T) {
	g := newGHAccounts(t)
	s := New(nil, WithClient(g.source))
	if _, err := s.Viewer(ctx); err != nil {
		t.Fatal(err)
	}
	calls := g.calls
	pr := g.pulls[0].Add(fakegithub.PR{Head: "feat/x", Base: "main"})
	if r := s.RequestReviews(ctx, vf(t, requestOp(me, pr.ID))); r.Outcome != outbox.Sent {
		t.Fatalf("report = %+v", r)
	}
	if g.calls != calls+1 || g.count(0, "Viewer") != 1 {
		t.Errorf("gh read %d more times, viewer asked %d times", g.calls-calls, g.count(0, "Viewer"))
	}
}

// The read that matches an operation (here the merge's PullRequestState) goes as the
// approval's account only: after a switch, the new account's client is checked before it
// reads, and nothing is read as it (#237 の 4).
func TestSenderLookNotReadAsAnotherAccount(t *testing.T) {
	g := newGHAccounts(t)
	s := New(nil, WithClient(g.source))
	s.acct.recheck = 0
	if _, err := s.Viewer(ctx); err != nil {
		t.Fatal(err)
	}
	pr := g.pulls[0].Add(fakegithub.PR{Head: "feat/x", Base: "main"})
	g.pulls[1].Add(fakegithub.PR{Head: "feat/x", Base: "main"})
	g.switchTo(1)
	o := outbox.Op{Kind: outbox.KindMerge, ApprovalKind: outbox.ApprovalMerge, Viewer: me,
		Merge: &outbox.MergePayload{PRNodeID: pr.ID}}
	st := s.PullRequestState(ctx, vf(t, o))
	if st.Failed == nil || st.Failed.Outcome != outbox.Moved {
		t.Fatalf("state = %+v, want Moved", st)
	}
	if n := g.count(1, "PullRequestState"); n != 0 {
		t.Errorf("read as the other account %d times", n)
	}
	g.switchTo(0)
	if st := s.PullRequestState(ctx, vf(t, o)); st.Failed != nil {
		t.Errorf("as the approval's account: %+v", st.Failed)
	}
}

// A write without a viewer asked first asks it, and refuses another account than the
// approval's (#229).
func TestSenderWriteAsksTheAccountFirst(t *testing.T) {
	g := newGHAccounts(t)
	g.switchTo(1)
	s := New(nil, WithClient(g.source))
	pr := g.pulls[1].Add(fakegithub.PR{Head: "feat/x", Base: "main"})
	if r := s.RequestReviews(ctx, vf(t, requestOp(me, pr.ID))); r.Outcome != outbox.Moved {
		t.Fatalf("approved as another account: %+v", r)
	}
	if n := g.count(1, "RequestReviews"); n != 0 {
		t.Errorf("sent %d times", n)
	}
	if r := s.RequestReviews(ctx, vf(t, requestOp(other, pr.ID))); r.Outcome != outbox.Sent {
		t.Fatalf("approved as this account: %+v", r)
	}
	if n := g.count(1, "Viewer"); n != 1 {
		t.Errorf("the viewer asked %d times, want once (kept with its client)", n)
	}
}

// The same token made into a new client each time keeps the pair: the viewer is not asked
// again for the write after the check.
func TestSenderSameTokenKeepsThePair(t *testing.T) {
	g := newGHAccounts(t)
	s := New(nil, WithClient(g.source))
	s.acct.recheck = 0
	if _, err := s.Viewer(ctx); err != nil {
		t.Fatal(err)
	}
	pr := g.pulls[0].Add(fakegithub.PR{Head: "feat/x", Base: "main"})
	if r := s.RequestReviews(ctx, vf(t, requestOp(me, pr.ID))); r.Outcome != outbox.Sent {
		t.Fatalf("%+v", r)
	}
	if n := g.count(0, "Viewer"); n != 1 {
		t.Errorf("the viewer asked %d times, want once", n)
	}
}

// Logged out of gh: the viewer is not the kept client's old account but not logged in.
func TestSenderViewerAfterLogout(t *testing.T) {
	g := newGHAccounts(t)
	s := New(nil, WithClient(g.source))
	if _, err := s.Viewer(ctx); err != nil {
		t.Fatal(err)
	}
	g.logout()
	if _, err := s.Viewer(ctx); !errors.Is(err, outbox.ErrNotLoggedIn) {
		t.Fatalf("after logout: %v, want ErrNotLoggedIn", err)
	}
}

// The Importer reads with gh's token as the Sender does: after the switch (once its kept
// client is old enough), the new account's client, with the old account's login forgotten.
func TestImporterFollowsGHSwitch(t *testing.T) {
	g := newGHAccounts(t)
	i := NewImporter(ImportWith(g.source))
	c, err := i.gh(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if login, _, err := i.viewerLogin(ctx, c); err != nil || login != "me" {
		t.Fatalf("login = %q, %v", login, err)
	}
	g.switchTo(1)
	if c2, err := i.gh(ctx); err != nil || c2 != c {
		t.Fatalf("within recheck, the kept client: %v", err)
	}
	calls := g.calls
	i.acct.recheck = 0
	c2, err := i.gh(ctx)
	if err != nil || c2 == c || g.calls != calls+1 {
		t.Fatalf("after recheck: same client %v, %v", c2 == c, err)
	}
	if login, _, err := i.viewerLogin(ctx, c2); err != nil || login != "other" {
		t.Fatalf("login after the switch = %q, %v", login, err)
	}
}
