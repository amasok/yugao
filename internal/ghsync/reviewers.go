package ghsync

import (
	"context"
	"errors"
	"strings"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/github"
	"github.com/amasok/yugao/internal/i18n"
)

// LookupReviewers turns names into GitHub's node ids for the confirmation screens
// (openspec/changes/archive/2026-12-05-request-reviewers design.md 3 章), reading only: one query for the
// users and one for the teams of owner's organization. Every name gets a row, in the order
// given: with GitHub's id and name when GitHub gave a node of its form whose name is the
// one asked (in lower case), else with why it cannot be asked. A failure (offline, a
// refusal) never fails the screen: its rows say they could not be confirmed.
func (s *Sender) LookupReviewers(ctx context.Context, owner string, names []review.ReviewerName) []review.FoundReviewer {
	out := make([]review.FoundReviewer, len(names))
	var users, teams []int
	for i, n := range names {
		out[i].Name = n
		switch {
		case !n.Team:
			users = append(users, i)
		case !strings.EqualFold(n.Org(), owner):
			out[i].Why, out[i].Kind = review.ErrReviewerOrg.Error(), review.FoundOtherOrg
		default:
			teams = append(teams, i)
		}
	}
	if len(users) > github.MaxLookup {
		for _, i := range users[github.MaxLookup:] {
			out[i].Why, out[i].Kind = review.WhyUnconfirmed.In(i18n.Default()), review.FoundUnconfirmed
		}
		users = users[:github.MaxLookup]
	}
	if len(teams) > github.MaxLookup {
		for _, i := range teams[github.MaxLookup:] {
			out[i].Why, out[i].Kind = review.WhyUnconfirmed.In(i18n.Default()), review.FoundUnconfirmed
		}
		teams = teams[:github.MaxLookup]
	}
	if len(users) == 0 && len(teams) == 0 {
		return out
	}
	gh, err := s.gh(ctx)
	if err != nil {
		for _, i := range append(users, teams...) {
			out[i].Why, out[i].Kind = review.WhyUnconfirmed.In(i18n.Default()), review.FoundUnconfirmed
		}
		return out
	}
	if len(users) > 0 {
		logins := make([]string, len(users))
		for k, i := range users {
			logins[k] = names[i].Name
		}
		got, err := gh.LookupUsers(ctx, logins)
		s.forget(err)
		for k, i := range users {
			if err != nil {
				out[i].Why, out[i].Kind = whyFailedKind(err, false)
				continue
			}
			g := got[k]
			if g.ErrType == "" && github.ValidNodeID(g.ID) && review.ValidLogin(g.Name) && strings.EqualFold(g.Name, logins[k]) {
				out[i].ID, out[i].Display = g.ID, g.Name
				continue
			}
			out[i].Why, out[i].Kind = whyMissingKind(g.ErrType, false)
		}
	}
	if len(teams) > 0 {
		slugs := make([]string, len(teams))
		for k, i := range teams {
			slugs[k] = names[i].Slug()
		}
		ownerType, got, err := gh.LookupTeams(ctx, owner, slugs)
		s.forget(err)
		for k, i := range teams {
			switch {
			case err != nil:
				out[i].Why, out[i].Kind = whyFailedKind(err, true)
				continue
			case ownerType == "User":
				out[i].Why, out[i].Kind = review.WhyNotOrg.In(i18n.Default()), review.FoundNotOrg
				continue
			}
			g := got[k]
			if g.ErrType == "" && github.ValidNodeID(g.ID) && review.ValidTeamSlug(g.Name) && strings.EqualFold(g.Name, slugs[k]) {
				out[i].ID, out[i].Display = g.ID, owner+"/"+g.Name
				continue
			}
			out[i].Why, out[i].Kind = whyMissingKind(g.ErrType, true)
		}
	}
	return out
}

// whyMissing is why a name GitHub gave nothing of its form for cannot be asked.
func whyMissing(errType string, team bool) string {
	why, _ := whyMissingKind(errType, team)
	return why
}

// whyMissingKind is whyMissing with its kind.
func whyMissingKind(errType string, team bool) (string, review.FoundKind) {
	l := i18n.Default()
	switch {
	case team && (errType == "FORBIDDEN" || errType == "INSUFFICIENT_SCOPES"):
		return tWithScopes.F(l, review.WhyNoTeam.In(l), tScopesNote.In(l)), review.FoundNoTeam
	case team:
		return review.WhyNoTeam.In(l), review.FoundNoTeam
	case errType == "" || errType == "NOT_FOUND":
		return review.WhyNoUser.In(l), review.FoundNoUser
	}
	return review.WhyUnconfirmed.In(l), review.FoundUnconfirmed
}

// whyFailedKind is why the names of a lookup that failed as a whole cannot be asked, and
// its kind.
func whyFailedKind(err error, team bool) (string, review.FoundKind) {
	var e *github.APIError
	if errors.As(err, &e) && e.Refused && e.Status < 500 {
		switch {
		case team && (e.Type == "FORBIDDEN" || e.Type == "INSUFFICIENT_SCOPES"):
			return whyMissingKind(e.Type, true)
		case e.Type == "NOT_FOUND":
			return whyMissingKind("NOT_FOUND", team)
		}
	}
	return review.WhyUnconfirmed.In(i18n.Default()), review.FoundUnconfirmed
}
