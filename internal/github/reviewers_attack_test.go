package github

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

func fakeClient(t *testing.T) (*Client, *fakegithub.Server, *fakegithub.Pulls) {
	t.Helper()
	f := fakegithub.New(t)
	p := f.ServePulls("octo", "hello")
	c, err := New("gho_test", WithEndpoint(f.URL+"/graphql"), WithHTTPClient(f.Client()))
	if err != nil {
		t.Fatal(err)
	}
	return c, f, p
}

func TestAttackLookupUsers(t *testing.T) {
	c, f, p := fakeClient(t)
	p.AddUser("alice")
	got, err := c.LookupUsers(context.Background(), []string{"alice", "ghost"})
	if err != nil {
		t.Fatal(err)
	}
	if got[0].ID != "U_alice" || got[0].Name != "alice" || got[0].ErrType != "" {
		t.Errorf("alice = %+v", got[0])
	}
	if got[1].ID != "" || got[1].ErrType != "NOT_FOUND" {
		t.Errorf("ghost = %+v", got[1])
	}
	// The names are variables, not in the text of the query.
	qs := f.Queries()
	if len(qs) != 1 {
		t.Fatalf("%d queries", len(qs))
	}
	if strings.Contains(qs[0].Query, "alice") || strings.Contains(qs[0].Query, "ghost") {
		t.Errorf("a name is in the query: %s", qs[0].Query)
	}
	if qs[0].Variables["u0"] != "alice" || qs[0].Variables["u1"] != "ghost" {
		t.Errorf("variables = %v", qs[0].Variables)
	}
	// Nothing to look up: no request.
	if got, err := c.LookupUsers(context.Background(), nil); err != nil || got != nil || len(f.Queries()) != 1 {
		t.Errorf("empty: %v %v", got, err)
	}
}

func TestAttackLookupUsersRefusesBadNames(t *testing.T) {
	c, f, _ := fakeClient(t)
	for _, bad := range []string{"", "a b", "a\"){x}", "a\nb", "-a", strings.Repeat("a", 40), "dependabot[bot]", "org/team", "@a"} {
		if _, err := c.LookupUsers(context.Background(), []string{"ok", bad}); !errors.Is(err, ErrInvalid) {
			t.Errorf("%q: %v", bad, err)
		}
	}
	many := make([]string, MaxLookup+1)
	for i := range many {
		many[i] = "u"
	}
	if _, err := c.LookupUsers(context.Background(), many); !errors.Is(err, ErrInvalid) {
		t.Errorf("101: %v", err)
	}
	if n := len(f.Queries()); n != 0 {
		t.Errorf("%d queries went out", n)
	}
}

func TestAttackLookupTeams(t *testing.T) {
	c, f, p := fakeClient(t)
	p.AddTeam("core")
	typ, got, err := c.LookupTeams(context.Background(), "octo", []string{"core", "none"})
	if err != nil || typ != "Organization" {
		t.Fatalf("%q %v", typ, err)
	}
	if got[0].ID != "T_core" || got[0].Name != "core" || got[1].ID != "" || got[1].ErrType != "" {
		t.Errorf("got = %+v", got)
	}
	qs := f.Queries()
	if strings.Contains(qs[0].Query, "octo") || strings.Contains(qs[0].Query, "core") || qs[0].Variables["o"] != "octo" {
		t.Errorf("query = %s %v", qs[0].Query, qs[0].Variables)
	}
	// A token without read:org.
	p.TeamsError("INSUFFICIENT_SCOPES")
	_, got, err = c.LookupTeams(context.Background(), "octo", []string{"core"})
	if err != nil || got[0].ID != "" || got[0].ErrType != "INSUFFICIENT_SCOPES" {
		t.Errorf("scopes: %+v %v", got, err)
	}
	p.TeamsError("")
	// A user owner.
	p.OwnerIsUser(true)
	typ, got, err = c.LookupTeams(context.Background(), "octo", []string{"core"})
	if err != nil || typ != "User" || got[0].ID != "" {
		t.Errorf("user owner: %q %+v %v", typ, got, err)
	}
	// Bad input.
	for _, bad := range []string{"", "-x", "a b", "a/b", strings.Repeat("a", 101)} {
		if _, _, err := c.LookupTeams(context.Background(), "octo", []string{bad}); !errors.Is(err, ErrInvalid) {
			t.Errorf("slug %q: %v", bad, err)
		}
	}
	for _, org := range []string{"", "a b", "x[bot]", strings.Repeat("o", 40)} {
		if _, _, err := c.LookupTeams(context.Background(), org, []string{"core"}); !errors.Is(err, ErrInvalid) {
			t.Errorf("org %q: %v", org, err)
		}
	}
	// An unknown owner: no team is given, and the rows say why (or the call fails).
	if _, got, err := c.LookupTeams(context.Background(), "nobody", []string{"core"}); err == nil && (got[0].ID != "" || got[0].ErrType == "") {
		t.Errorf("an unknown owner: %+v", got)
	}
}

func TestAttackRequestReviewsInputs(t *testing.T) {
	c, f, p := fakeClient(t)
	pr := p.Add(fakegithub.PR{Head: "h", Base: "main"})
	ctx := context.Background()
	if _, err := c.RequestReviews(ctx, pr.ID, []string{"U_a"}, []string{"T_1"}); err != nil {
		t.Fatal(err)
	}
	ws := p.Writes()
	if len(ws) != 1 || ws[0].Users[0] != "U_a" || ws[0].Teams[0] != "T_1" {
		t.Fatalf("writes = %+v", ws)
	}
	if q := f.Queries(); !strings.Contains(q[len(q)-1].Query, "teamIds: $t") || !strings.Contains(q[len(q)-1].Query, "union: true") {
		t.Errorf("the mutation = %s", q[len(q)-1].Query)
	}
	// Teams only: users goes as an empty list, not null.
	if _, err := c.RequestReviews(ctx, pr.ID, nil, []string{"T_1"}); err != nil {
		t.Fatal(err)
	}
	qs := f.Queries()
	if u, ok := qs[len(qs)-1].Variables["u"].([]any); !ok || len(u) != 0 {
		t.Errorf("u = %#v", qs[len(qs)-1].Variables["u"])
	}
	// Users only.
	if _, err := c.RequestReviews(ctx, pr.ID, []string{"U_a"}, nil); err != nil {
		t.Fatal(err)
	}
	qs = f.Queries()
	if v, ok := qs[len(qs)-1].Variables["t"].([]any); !ok || len(v) != 0 {
		t.Errorf("t = %#v", qs[len(qs)-1].Variables["t"])
	}
	n := len(f.Queries())
	ids := func(k int) []string {
		var out []string
		for i := 0; i < k; i++ {
			out = append(out, "U_"+strings.Repeat("x", i%5)+string(rune('a'+i%26))+string(rune('a'+i/26)))
		}
		return out
	}
	bad := map[string]struct {
		pr string
		u  []string
		t  []string
	}{
		"none":          {pr.ID, nil, nil},
		"51 users":      {pr.ID, ids(51), nil},
		"26+25":         {pr.ID, ids(26), ids(25)},
		"bad pr":        {"PR 1", []string{"U_a"}, nil},
		"empty pr":      {"", []string{"U_a"}, nil},
		"bad user id":   {pr.ID, []string{"U a"}, nil},
		"bad team id":   {pr.ID, []string{"U_a"}, []string{"T\n1"}},
		"empty team id": {pr.ID, nil, []string{""}},
	}
	for name, b := range bad {
		if _, err := c.RequestReviews(ctx, b.pr, b.u, b.t); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if len(f.Queries()) != n {
		t.Error("a bad request reached GitHub")
	}
	// 50 together is the limit.
	if _, err := c.RequestReviews(ctx, pr.ID, ids(25), ids(25)); err != nil {
		t.Errorf("50: %v", err)
	}
	// GitHub's refusal is an error that says it was refused.
	p.RefuseRequests("Reviews may only be requested from collaborators.")
	_, err := c.RequestReviews(ctx, pr.ID, []string{"U_a"}, nil)
	var ae *APIError
	if !errors.As(err, &ae) || !ae.Refused || ae.Status >= http.StatusInternalServerError {
		t.Errorf("refusal = %v", err)
	}
}
