package github

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
)

// The reviewers' names turned into node ids (openspec/changes/archive/2026-12-05-request-reviewers design.md
// 3 章): users and teams in queries of their own (a team's failure, a token without
// read:org, does not lose the users), each name an alias (u0, t0, ...) whose value is a
// variable: no name is put in the query's text. It only reads.

// MaxLookup is how many names one lookup asks.
const MaxLookup = 100

// LookedUp is what GitHub gave for one name: the node's id and name ("" when it gave
// null), and the type of the error it gave for that name ("" none). Nothing is checked
// here: the caller compares the name with the one asked and checks the id's form.
type LookedUp struct {
	ID      string
	Name    string // a user's login, or a team's slug (without its organization)
	ErrType string
}

// LookupUsers reads the users of logins, in their order.
func (c *Client) LookupUsers(ctx context.Context, logins []string) ([]LookedUp, error) {
	if len(logins) == 0 {
		return nil, nil
	}
	if len(logins) > MaxLookup {
		return nil, fmt.Errorf("%w: too many names to look up", ErrInvalid)
	}
	var decl, fields []string
	vars := map[string]any{}
	for i, l := range logins {
		if !ValidLogin(l) || strings.HasSuffix(l, "[bot]") {
			return nil, fmt.Errorf("%w: a login", ErrInvalid)
		}
		a := "u" + strconv.Itoa(i)
		decl = append(decl, "$"+a+": String!")
		fields = append(fields, "  "+a+": user(login: $"+a+") { id login }")
		vars[a] = l
	}
	q := "query ReviewerUsers(" + strings.Join(decl, ", ") + ") {\n" + strings.Join(fields, "\n") + "\n}"
	r, err := c.Query(ctx, q, vars)
	if err != nil {
		return nil, err
	}
	var d map[string]*struct {
		ID    string `json:"id"`
		Login string `json:"login"`
	}
	if err := json.Unmarshal(r.Data, &d); err != nil {
		return nil, &APIError{Status: http.StatusOK, Message: "the answer is not of the expected form"}
	}
	out := make([]LookedUp, len(logins))
	for i := range logins {
		a := "u" + strconv.Itoa(i)
		if n := d[a]; n != nil {
			out[i].ID, out[i].Name = n.ID, n.Login
		}
		out[i].ErrType = errTypeAt(r.Errors, a)
	}
	return out, nil
}

// LookupTeams reads the teams of slugs (without the organization) of the repository owner
// org, in their order, and the owner's __typename: a user (who has no teams) gives no team.
// The owner is read with repositoryOwner, so that a repository of a user does not ask for
// an organization (design.md 3 章).
func (c *Client) LookupTeams(ctx context.Context, org string, slugs []string) (ownerType string, out []LookedUp, err error) {
	if len(slugs) == 0 {
		return "", nil, nil
	}
	if len(slugs) > MaxLookup || !ValidLogin(org) || strings.HasSuffix(org, "[bot]") {
		return "", nil, fmt.Errorf("%w: the teams to look up", ErrInvalid)
	}
	decl := []string{"$o: String!"}
	var fields []string
	vars := map[string]any{"o": org}
	for i, s := range slugs {
		if !validSlug(s) {
			return "", nil, fmt.Errorf("%w: a team's slug", ErrInvalid)
		}
		a := "t" + strconv.Itoa(i)
		decl = append(decl, "$"+a+": String!")
		fields = append(fields, "    "+a+": team(slug: $"+a+") { id slug }")
		vars[a] = s
	}
	q := "query ReviewerTeams(" + strings.Join(decl, ", ") + ") {\n  owner: repositoryOwner(login: $o) { __typename ... on Organization {\n" +
		strings.Join(fields, "\n") + "\n  } }\n}"
	r, err := c.Query(ctx, q, vars)
	if err != nil {
		return "", nil, err
	}
	var d struct {
		Owner map[string]json.RawMessage `json:"owner"`
	}
	if err := json.Unmarshal(r.Data, &d); err != nil {
		return "", nil, &APIError{Status: http.StatusOK, Message: "the answer is not of the expected form"}
	}
	if raw, ok := d.Owner["__typename"]; ok {
		_ = json.Unmarshal(raw, &ownerType)
		ownerType = clip(ownerType, 64)
	}
	whole := errTypeAt(r.Errors, "owner")
	out = make([]LookedUp, len(slugs))
	for i := range slugs {
		a := "t" + strconv.Itoa(i)
		var n *struct {
			ID   string `json:"id"`
			Slug string `json:"slug"`
		}
		if raw, ok := d.Owner[a]; ok {
			_ = json.Unmarshal(raw, &n)
		}
		if n != nil {
			out[i].ID, out[i].Name = n.ID, n.Slug
		}
		out[i].ErrType = errTypeAt(r.Errors, a)
		if out[i].ErrType == "" && n == nil {
			out[i].ErrType = whole
		}
	}
	return ownerType, out, nil
}

// errTypeAt is the type of the first error whose path ends at alias (or "ERROR" when it has
// none); "" when no error is of alias.
func errTypeAt(errs []GraphQLError, alias string) string {
	for _, e := range errs {
		if len(e.Path) > 0 && e.Path[len(e.Path)-1] == alias {
			if e.Type == "" {
				return "ERROR"
			}
			return e.Type
		}
	}
	return ""
}

// validSlug reports whether s is a team's slug: 1-100 ASCII letters, digits, '_' and '-',
// starting with a letter or a digit.
func validSlug(s string) bool {
	if s == "" || len(s) > 100 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		alnum := '0' <= c && c <= '9' || 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z'
		if !alnum && (i == 0 || (c != '-' && c != '_')) {
			return false
		}
	}
	return true
}
