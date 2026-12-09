package outbox

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
)

// The review requests (openspec/changes/archive/2026-12-05-request-reviewers design.md 4 章): users and teams,
// each with GitHub's node id and its name, both in the fingerprint and the signature. The
// approval to publish asks them after the pull request is made (its third operation); the
// approval to respond asks them last.

// TeamReviewer is one team asked to review: its node id and "<org>/<slug>".
type TeamReviewer struct {
	ID   string `json:"id"`
	Slug string `json:"slug"`
}

// RequestPayload is what the review request of an approval to publish sends (its third
// operation). The pull request it is sent to is not in it: it is the change's signed link
// (design.md 5.2 の 3), which the pull request's create made.
type RequestPayload struct {
	Owner string         `json:"owner"`
	Name  string         `json:"name"`
	Users []Reviewer     `json:"users,omitempty"`
	Teams []TeamReviewer `json:"teams,omitempty"`
}

// MaxRequestReviewers is how many users and teams one request asks (GitHub's 50).
const MaxRequestReviewers = 50

// ErrBadReviewers is a review request whose reviewers are not of their form, or too many.
var ErrBadReviewers = i18n.Errorf(tBadReviewers)

// CheckReviewers checks the reviewers of a request (design.md 4.1): 1 to 50 users and teams
// together, each a node id and a name of its form, no id or name twice. It returns them
// sorted by their names in lower case (the same choice is the same bytes).
func CheckReviewers(users []Reviewer, teams []TeamReviewer) ([]Reviewer, []TeamReviewer, error) {
	n := len(users) + len(teams)
	if n == 0 || n > MaxRequestReviewers {
		return nil, nil, i18n.Errorf(tBadReviewersCount, ErrBadReviewers, MaxRequestReviewers)
	}
	ids, names := map[string]bool{}, map[string]bool{}
	seen := func(id, name string) bool {
		name = strings.ToLower(name)
		dup := ids[id] || names[name]
		ids[id], names[name] = true, true
		return dup
	}
	for _, u := range users {
		if !review.ValidNodeID(u.ID) || !review.ValidLogin(u.Login) || seen(u.ID, u.Login) {
			return nil, nil, fmt.Errorf("%w: %s", ErrBadReviewers, review.ShowName(u.Login))
		}
	}
	for _, t := range teams {
		if !review.ValidNodeID(t.ID) || !review.ValidTeamName(t.Slug) || seen(t.ID, t.Slug) {
			return nil, nil, fmt.Errorf("%w: %s", ErrBadReviewers, review.ShowName(t.Slug))
		}
	}
	us, ts := slices.Clone(users), slices.Clone(teams)
	slices.SortFunc(us, func(a, b Reviewer) int {
		return cmp.Or(cmp.Compare(strings.ToLower(a.Login), strings.ToLower(b.Login)), cmp.Compare(a.ID, b.ID))
	})
	slices.SortFunc(ts, func(a, b TeamReviewer) int {
		return cmp.Or(cmp.Compare(strings.ToLower(a.Slug), strings.ToLower(b.Slug)), cmp.Compare(a.ID, b.ID))
	})
	return us, ts, nil
}

// RequestDigest is the fingerprint of the review request of an approval to publish
// (design.md 4.2): the repository, the viewer and the users' and teams' ids and names in
// lower case, in the order given (CheckReviewers sorted them). Not the pull request's
// title, body or head: the create's fingerprint keeps those, and a head moved after the
// pull request was made does not stop the request.
func RequestDigest(p RequestPayload, viewerID string) string {
	us := make([]any, 0, len(p.Users))
	for _, u := range p.Users {
		us = append(us, []any{u.ID, strings.ToLower(u.Login)})
	}
	ts := make([]any, 0, len(p.Teams))
	for _, t := range p.Teams {
		ts = append(ts, []any{t.ID, strings.ToLower(t.Slug)})
	}
	b, err := json.Marshal([]any{string(KindRequest), string(ApprovalPublish), strings.ToLower(p.Owner), strings.ToLower(p.Name),
		viewerID, us, ts})
	if err != nil {
		panic("outbox: " + err.Error())
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// Names are the lower-case names a request asks (the users' logins and the teams'
// "<org>/<slug>"): what the stored proposals are compared with when it is done.
func (p RequestPayload) Names() []string { return names(p.Users, p.Teams) }

// RequestNames are the lower-case names o, a review request of either approval, asks (nil
// for another operation).
func RequestNames(o Op) []string {
	switch {
	case o.Kind != KindRequest:
		return nil
	case o.Request != nil:
		return o.Request.Names()
	case o.Respond != nil:
		return names(o.Respond.Reviewers, o.Respond.Teams)
	}
	return nil
}

func names(users []Reviewer, teams []TeamReviewer) []string {
	var out []string
	for _, u := range users {
		out = append(out, strings.ToLower(u.Login))
	}
	for _, t := range teams {
		out = append(out, strings.ToLower(t.Slug))
	}
	return out
}
