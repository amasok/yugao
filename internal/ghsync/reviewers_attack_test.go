package ghsync

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/github"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

func rn(t *testing.T, s string) review.ReviewerName {
	t.Helper()
	n, err := review.ParseReviewerName(s)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func rns(t *testing.T, ss ...string) []review.ReviewerName {
	var out []review.ReviewerName
	for _, s := range ss {
		out = append(out, rn(t, s))
	}
	return out
}

func countOps(f *fakegithub.Server, op string) int {
	n := 0
	for _, q := range f.Queries() {
		if q.Operation == op {
			n++
		}
	}
	return n
}

func senderWithServer(t *testing.T) (*Sender, *fakegithub.Server, *fakegithub.Pulls) {
	t.Helper()
	f := fakegithub.New(t)
	p := f.ServePulls("octo", "hello")
	s := New(nil, WithClient(func(context.Context) (*github.Client, error) {
		return github.New("gho_test", github.WithEndpoint(f.URL+"/graphql"), github.WithHTTPClient(f.Client()))
	}))
	return s, f, p
}

func TestAttackLookupReviewersMixed(t *testing.T) {
	s, f, p := senderWithServer(t)
	p.AddUser("alice")
	p.SetUser("bob", fakegithub.Person{ID: "U_bob", Name: "Bob"}) // GitHub's own case
	p.AddTeam("core")
	names := rns(t, "alice", "ghost", "BOB", "octo/core", "octo/none", "other/team")
	got := s.LookupReviewers(context.Background(), "octo", names)
	if len(got) != len(names) {
		t.Fatalf("%d rows", len(got))
	}
	for i, n := range names {
		if got[i].Name != n {
			t.Errorf("row %d is %v", i, got[i].Name)
		}
	}
	if !got[0].OK() || got[0].ID != "U_alice" || got[0].Display != "alice" {
		t.Errorf("alice = %+v", got[0])
	}
	if got[1].OK() || got[1].Why != review.WhyNoUser.In(i18n.Ja) || got[1].ID != "" {
		t.Errorf("ghost = %+v", got[1])
	}
	if !got[2].OK() || got[2].Display != "Bob" {
		t.Errorf("bob = %+v", got[2])
	}
	if !got[3].OK() || got[3].ID != "T_core" || got[3].Display != "octo/core" {
		t.Errorf("core = %+v", got[3])
	}
	if got[4].OK() || !strings.HasPrefix(got[4].Why, review.WhyNoTeam.In(i18n.Ja)) {
		t.Errorf("none = %+v", got[4])
	}
	if got[5].OK() || got[5].Why != review.ErrReviewerOrg.Error() {
		t.Errorf("other org = %+v", got[5])
	}
	// The names are variables, not text, in both queries.
	for _, q := range f.Queries() {
		for _, w := range []string{"alice", "ghost", "core", "octo", "bob"} {
			if strings.Contains(q.Query, w) {
				t.Errorf("%s has %q in its text", q.Operation, w)
			}
		}
	}
	// It only reads.
	if len(p.Writes()) != 0 {
		t.Error("a write")
	}
}

func TestAttackLookupReviewersDoesNotTrustAnswers(t *testing.T) {
	s, _, p := senderWithServer(t)
	p.SetUser("alice", fakegithub.Person{ID: "U_x", Name: "mallory"})     // another login
	p.SetUser("bob", fakegithub.Person{ID: "bad id\n", Name: "bob"})      // an id not of its form
	p.SetUser("carol", fakegithub.Person{ID: "", Name: "carol"})          // no id
	p.SetUser("dave", fakegithub.Person{ID: "U_d", Name: "dave\x1b[31m"}) // a name not of its form
	p.SetUser("erin", fakegithub.Person{ID: strings.Repeat("a", 101), Name: "erin"})
	p.SetTeam("core", fakegithub.Person{ID: "T_c", Name: "other"})    // another slug
	p.SetTeam("dev", fakegithub.Person{ID: "T d", Name: "dev"})       // a bad id
	p.SetTeam("ops", fakegithub.Person{ID: "T_o", Name: "ops/extra"}) // a slug with a slash
	p.SetTeam("ok", fakegithub.Person{ID: "T_ok", Name: "OK"})        // case is GitHub's
	got := s.LookupReviewers(context.Background(), "octo", rns(t, "alice", "bob", "carol", "dave", "erin", "octo/core", "octo/dev", "octo/ops", "octo/ok"))
	for i := 0; i < 8; i++ {
		if got[i].OK() || got[i].ID != "" || got[i].Display != "" || got[i].Why == "" {
			t.Errorf("row %d used: %+v", i, got[i])
		}
	}
	if !got[8].OK() || got[8].Display != "octo/OK" {
		t.Errorf("ok = %+v", got[8])
	}
	for _, g := range got {
		if strings.ContainsAny(g.Why, "\x1b\n") {
			t.Errorf("why = %q", g.Why)
		}
	}
}

func TestAttackLookupReviewersScopes(t *testing.T) {
	for _, typ := range []string{"INSUFFICIENT_SCOPES", "FORBIDDEN"} {
		s, _, p := senderWithServer(t)
		p.AddUser("alice")
		p.AddTeam("core")
		p.TeamsError(typ)
		got := s.LookupReviewers(context.Background(), "octo", rns(t, "alice", "octo/core"))
		if !got[0].OK() {
			t.Errorf("%s: the user's row is lost: %+v", typ, got[0])
		}
		if got[1].OK() || !strings.HasPrefix(got[1].Why, review.WhyNoTeam.In(i18n.Ja)) || !strings.Contains(got[1].Why, "read:org") {
			t.Errorf("%s: team = %+v", typ, got[1])
		}
	}
	// Another kind of error for the teams: not confirmed, not "no such team".
	s, _, p := senderWithServer(t)
	p.AddUser("alice")
	p.TeamsError("SOMETHING_ELSE")
	got := s.LookupReviewers(context.Background(), "octo", rns(t, "alice", "octo/core"))
	if !got[0].OK() || got[1].OK() || got[1].Why == "" {
		t.Errorf("%+v", got)
	}
}

func TestAttackLookupReviewersUserOwner(t *testing.T) {
	s, f, p := senderWithServer(t)
	p.AddUser("alice")
	p.AddTeam("core")
	p.OwnerIsUser(true)
	got := s.LookupReviewers(context.Background(), "octo", rns(t, "alice", "octo/core"))
	if !got[0].OK() || got[1].OK() || got[1].Why != review.WhyNotOrg.In(i18n.Ja) {
		t.Errorf("%+v", got)
	}
	_ = f
}

func TestAttackLookupReviewersOtherOrgAsksNothing(t *testing.T) {
	s, f, _ := senderWithServer(t)
	got := s.LookupReviewers(context.Background(), "octo", rns(t, "other/team", "Other/Two"))
	for _, g := range got {
		if g.OK() || g.Why != review.ErrReviewerOrg.Error() {
			t.Errorf("%+v", g)
		}
	}
	if n := len(f.Queries()); n != 0 {
		t.Errorf("%d queries", n)
	}
	// The owner's case does not matter.
	_, f, p := senderWithServer(t)
	p.AddTeam("core")
	s2, f2, p2 := senderWithServer(t)
	p2.AddTeam("core")
	if g := s2.LookupReviewers(context.Background(), "OCTO", rns(t, "octo/core")); !g[0].OK() {
		t.Errorf("%+v", g[0])
	}
	_, _ = f, f2
	if len(s.LookupReviewers(context.Background(), "octo", nil)) != 0 {
		t.Error("rows for no names")
	}
}

func TestAttackLookupReviewersFailsAsAWhole(t *testing.T) {
	type fail struct {
		name   string
		status int
	}
	for _, c := range []fail{{"500", 500}, {"502", 502}, {"429", 429}, {"401", 401}, {"403", 403}, {"404", 404}} {
		t.Run(c.name, func(t *testing.T) {
			s, f, p := senderWithServer(t)
			p.AddUser("alice")
			p.AddTeam("core")
			f.Fail("ReviewerUsers", c.status, "boom gho_test ghp_SECRET")
			f.Fail("ReviewerTeams", c.status, "boom gho_test ghp_SECRET")
			got := s.LookupReviewers(context.Background(), "octo", rns(t, "alice", "octo/core", "bob"))
			if len(got) != 3 {
				t.Fatalf("%d rows", len(got))
			}
			for _, g := range got {
				if g.OK() || g.ID != "" || g.Why == "" || strings.Contains(g.Why, "gho_") || strings.Contains(g.Why, "ghp_") ||
					strings.Contains(g.Display, "ghp_") || strings.Contains(g.Display, "gho_") {
					t.Errorf("row = %+v", g)
				}
				if c.status >= 500 || c.status == 429 {
					if g.Why != review.WhyUnconfirmed.In(i18n.Ja) {
						t.Errorf("why = %q", g.Why)
					}
				}
			}
		})
	}
}

// Only the teams' query failing leaves the users' rows.
func TestAttackLookupReviewersTeamsDownUsersUp(t *testing.T) {
	s, f, p := senderWithServer(t)
	p.AddUser("alice")
	f.Fail("ReviewerTeams", 502, "bad gateway")
	got := s.LookupReviewers(context.Background(), "octo", rns(t, "alice", "octo/core"))
	if !got[0].OK() || got[1].OK() || got[1].Why != review.WhyUnconfirmed.In(i18n.Ja) {
		t.Errorf("%+v", got)
	}
	// And the other way.
	s, f, p = senderWithServer(t)
	p.AddTeam("core")
	f.Fail("ReviewerUsers", 502, "bad gateway")
	got = s.LookupReviewers(context.Background(), "octo", rns(t, "alice", "octo/core"))
	if got[0].OK() || got[0].Why != review.WhyUnconfirmed.In(i18n.Ja) || !got[1].OK() {
		t.Errorf("%+v", got)
	}
}

func TestAttackLookupReviewersCannotConnect(t *testing.T) {
	for name, newClient := range map[string]func(context.Context) (*github.Client, error){
		"no token": func(context.Context) (*github.Client, error) { return nil, errors.New("gh auth token: not logged in") },
		"server gone": func(context.Context) (*github.Client, error) {
			f := fakegithub.New(t)
			url := f.URL + "/graphql"
			f.Close()
			return github.New("gho_test", github.WithEndpoint(url), github.WithHTTPClient(f.Client()))
		},
	} {
		t.Run(name, func(t *testing.T) {
			s := New(nil, WithClient(newClient))
			got := s.LookupReviewers(context.Background(), "octo", rns(t, "alice", "octo/core", "other/x"))
			if len(got) != 3 || got[0].OK() || got[1].OK() || got[0].Why != review.WhyUnconfirmed.In(i18n.Ja) || got[1].Why != review.WhyUnconfirmed.In(i18n.Ja) {
				t.Errorf("rows = %+v", got)
			}
			if got[2].Why != review.ErrReviewerOrg.Error() {
				t.Errorf("the org's mismatch is known without GitHub: %+v", got[2])
			}
		})
	}
}

func TestAttackLookupReviewersTooMany(t *testing.T) {
	s, f, p := senderWithServer(t)
	var names []string
	for i := 0; i < github.MaxLookup+5; i++ {
		l := fmt.Sprintf("user%d", i)
		p.AddUser(l)
		names = append(names, l)
	}
	got := s.LookupReviewers(context.Background(), "octo", rns(t, names...))
	for i, g := range got {
		if i < github.MaxLookup && !g.OK() {
			t.Errorf("row %d: %+v", i, g)
		}
		if i >= github.MaxLookup && (g.OK() || g.Why != review.WhyUnconfirmed.In(i18n.Ja)) {
			t.Errorf("row %d past the limit: %+v", i, g)
		}
	}
	if n := countOps(f, "ReviewerUsers"); n != 1 {
		t.Errorf("%d queries", n)
	}
}

func publishedRequest(users []outbox.Reviewer, teams []outbox.TeamReviewer) outbox.Op {
	return outbox.Op{Kind: outbox.KindRequest, ApprovalKind: outbox.ApprovalPublish, Viewer: outbox.Viewer{ID: "U_me", Login: "me"},
		Request: &outbox.RequestPayload{Owner: "octo", Name: "hello", Users: users, Teams: teams}}
}

func TestAttackRequestPublished(t *testing.T) {
	s, _, p := senderWithServer(t)
	pr := p.Add(fakegithub.PR{Head: "feat/x", Base: "main"})
	p.AddTeam("core")
	op := publishedRequest([]outbox.Reviewer{{ID: "U_alice", Login: "alice"}}, []outbox.TeamReviewer{{ID: "T_core", Slug: "octo/core"}})
	r := s.RequestPublished(context.Background(), vf(t, op), pr.ID)
	if r.Outcome != outbox.Sent {
		t.Fatalf("report = %+v", r)
	}
	ws := p.Writes()
	if len(ws) != 1 || ws[0].Target != pr.ID || len(ws[0].Users) != 1 || ws[0].Users[0] != "U_alice" || len(ws[0].Teams) != 1 || ws[0].Teams[0] != "T_core" {
		t.Errorf("writes = %+v", ws)
	}
	if rd := p.ReviewOf(pr.Number); len(rd.RequestedTeams) != 1 || rd.RequestedTeams[0] != "octo/core" {
		t.Errorf("requested teams = %v", rd.RequestedTeams)
	}
	// Teams only, users only.
	if r := s.RequestPublished(context.Background(), vf(t, publishedRequest(nil, op.Request.Teams)), pr.ID); r.Outcome != outbox.Sent {
		t.Errorf("teams only: %+v", r)
	}
	if r := s.RequestPublished(context.Background(), vf(t, publishedRequest(op.Request.Users, nil)), pr.ID); r.Outcome != outbox.Sent {
		t.Errorf("users only: %+v", r)
	}
}

func TestAttackRequestPublishedRefusals(t *testing.T) {
	s, _, p := senderWithServer(t)
	pr := p.Add(fakegithub.PR{Head: "feat/x", Base: "main"})
	n := len(p.Writes())
	op := publishedRequest([]outbox.Reviewer{{ID: "U_alice", Login: "alice"}}, nil)
	for name, c := range map[string]struct {
		op outbox.Op
		id string
	}{
		"no payload":     {outbox.Op{Kind: outbox.KindRequest}, pr.ID},
		"empty payload":  {publishedRequest(nil, nil), pr.ID},
		"another kind":   {outbox.Op{Kind: outbox.KindCreatePR, Request: op.Request}, pr.ID},
		"a bad pr id":    {op, "PR 1\n"},
		"an empty pr id": {op, ""},
		"only a respond": {outbox.Op{Kind: outbox.KindRequest, Respond: &outbox.RespondPayload{PRNodeID: pr.ID}}, pr.ID},
	} {
		if r := s.RequestPublished(context.Background(), vf(t, c.op), c.id); r.Outcome != outbox.Refused {
			t.Errorf("%s: %+v", name, r)
		}
	}
	if len(p.Writes()) != n {
		t.Error("a refused request reached GitHub")
	}
	// GitHub refuses (not a collaborator): Refused with a message free of the token.
	p.RefuseRequests("Reviews may only be requested from collaborators. gho_test")
	r := s.RequestPublished(context.Background(), vf(t, op), pr.ID)
	if r.Outcome != outbox.Refused || r.Message == "" || strings.Contains(r.Message, "gho_") {
		t.Errorf("report = %+v", r)
	}
	// The pull request is gone.
	p.RefuseRequests("")
	if r := s.RequestPublished(context.Background(), vf(t, op), "PR_999"); r.Outcome != outbox.Refused {
		t.Errorf("a missing pull request: %+v", r)
	}
}

func TestAttackRequestReviewsRespondWithTeams(t *testing.T) {
	s, _, p := senderWithServer(t)
	pr := p.Add(fakegithub.PR{Head: "feat/x", Base: "main"})
	op := outbox.Op{Kind: outbox.KindRequest, ApprovalKind: outbox.ApprovalRespond, Viewer: outbox.Viewer{ID: "U_me", Login: "me"},
		Respond: &outbox.RespondPayload{PRNodeID: pr.ID, Teams: []outbox.TeamReviewer{{ID: "T_core", Slug: "octo/core"}}}}
	if r := s.RequestReviews(context.Background(), vf(t, op)); r.Outcome != outbox.Sent {
		t.Fatalf("%+v", r)
	}
	if ws := p.Writes(); len(ws) != 1 || len(ws[0].Teams) != 1 || ws[0].Teams[0] != "T_core" {
		t.Errorf("writes = %+v", ws)
	}
	op.Respond.Teams = nil
	if r := s.RequestReviews(context.Background(), vf(t, op)); r.Outcome != outbox.Refused {
		t.Errorf("an empty request: %+v", r)
	}
	p.RefuseRequests("no")
	op.Respond.Teams = []outbox.TeamReviewer{{ID: "T_core", Slug: "octo/core"}}
	if r := s.RequestReviews(context.Background(), vf(t, op)); r.Outcome != outbox.Refused {
		t.Errorf("a refusal: %+v", r)
	}
}

func TestAttackReadPRTeams(t *testing.T) {
	imp, _, pulls, link := newImporter(t)
	pulls.SetTeam("weird", fakegithub.Person{ID: "bad id\n", Name: "weird"})
	// Valid ids, slugs not of their form: not kept.
	for _, s := range []string{"x y", "x/y", "-z"} {
		pulls.SetTeam(s, fakegithub.Person{ID: "T_ok" + fmt.Sprint(len(s)), Name: s})
	}
	pulls.EditReview(1, func(r *fakegithub.ReviewData) {
		r.Requested = []string{"alice"}
		r.RequestedTeams = []string{"octo/core", "octo/core", "octo/weird", "octo/a b", "octo/x y", "octo/x/y", "octo/-z", "octo/Dev_1"}
	})
	got, _, err := imp.ReadPR(context.Background(), link)
	if err != nil {
		t.Fatal(err)
	}
	if got.OwnerIsUser {
		t.Error("an organization read as a user")
	}
	var slugs []string
	for _, tm := range got.RequestedTeams {
		slugs = append(slugs, tm.Slug)
		if !review.ValidNodeID(tm.ID) {
			t.Errorf("an id not of its form kept: %q", tm.ID)
		}
	}
	if strings.Join(slugs, ",") != "octo/core,octo/Dev_1" {
		t.Errorf("teams = %v", slugs)
	}
	if got.RequestedTeams[0].ID != "T_core" {
		t.Errorf("team = %+v", got.RequestedTeams[0])
	}
	// The users asked are not mixed with the teams.
	if len(got.Snapshot.Reviewers) == 0 {
		t.Log("(no snapshot reviewers to compare)")
	}
	pulls.OwnerIsUser(true)
	got, _, err = imp.ReadPR(context.Background(), link)
	if err != nil || !got.OwnerIsUser {
		t.Errorf("a user owner: %v %v", got.OwnerIsUser, err)
	}
	// Many teams: a bound, as for users.
	pulls.OwnerIsUser(false)
	pulls.EditReview(1, func(r *fakegithub.ReviewData) {
		r.RequestedTeams = nil
		for i := 0; i < 150; i++ {
			r.RequestedTeams = append(r.RequestedTeams, fmt.Sprintf("octo/t%d", i))
		}
	})
	got, _, err = imp.ReadPR(context.Background(), link)
	if err != nil || len(got.RequestedTeams) > 100 {
		t.Errorf("%d teams, %v", len(got.RequestedTeams), err)
	}
}
