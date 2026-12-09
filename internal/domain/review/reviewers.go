package review

import (
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/amasok/yugao/internal/i18n"
)

// The names of the reviewers to ask (openspec/changes/archive/2026-12-05-request-reviewers design.md 2.1): a
// user's login, or a team as <org>/<slug>. They come from the agent's proposals, the
// settings and the confirmation screen; GitHub turns them into node ids before they are
// approved (ghsync).

// Limits of the names (design.md 2.1).
const (
	// MaxReviewers is how many names an agent proposes (users and teams together).
	MaxReviewers = 15
	// MaxReviewerSettings is how many names the settings list ([review] reviewers).
	MaxReviewerSettings = 50
	// MaxProposedBytes is the most of the stored proposals' JSON that is read (design.md 6 章).
	MaxProposedBytes = 4096
	// maxShownName is how many bytes of a name an error shows.
	maxShownName = 64
)

// ReviewerName is one reviewer's name, of its form, in lower case: a user's login, or a
// team's "<org>/<slug>".
type ReviewerName struct {
	Team bool
	Name string
}

// String is the name as it is written ("octocat", "org/core").
func (n ReviewerName) String() string { return n.Name }

// Org is a team's organization ("" for a user).
func (n ReviewerName) Org() string {
	if !n.Team {
		return ""
	}
	org, _, _ := strings.Cut(n.Name, "/")
	return org
}

// Slug is a team's slug without its organization ("" for a user).
func (n ReviewerName) Slug() string {
	if !n.Team {
		return ""
	}
	_, slug, _ := strings.Cut(n.Name, "/")
	return slug
}

var (
	// ErrReviewerForm is a name that is neither a login nor <org>/<slug>.
	ErrReviewerForm = i18n.Errorf(tReviewerForm)
	// ErrReviewerOrg is a team of an organization that is not the repository's owner.
	ErrReviewerOrg = i18n.Errorf(tReviewerOrg)
	// ErrTooManyReviewers is more names than may be given.
	ErrTooManyReviewers = i18n.Errorf(tTooManyReviewers)
)

// ReviewerError is a name that was refused, with which one and why.
type ReviewerError struct {
	Index int    // 0-based place among the names given
	Name  string // the name as given, quoted and cut to 64 bytes (no control characters)
	Err   error  // ErrReviewerForm or ErrReviewerOrg
}

func (e *ReviewerError) Error() string { return e.Localize(i18n.Default()) }

// Localize writes the error in l.
func (e *ReviewerError) Localize(l i18n.Lang) string {
	return tReviewerAt.F(l, e.Index+1, e.Name, i18n.Message(l, e.Err))
}

func (e *ReviewerError) Unwrap() error { return e.Err }

// ShowName is s cut to 64 bytes (on a character's boundary) and quoted, so that no control
// character or invisible text reaches a terminal from an error.
func ShowName(s string) string {
	if len(s) > maxShownName {
		cut := maxShownName
		for cut > 0 && !utf8.RuneStart(s[cut]) {
			cut--
		}
		s = s[:cut] + "…"
	}
	return strconv.QuoteToASCII(s)
}

// ParseReviewerName reads one name: spaces around it and one leading '@' are dropped; a
// login (ValidLogin, without "[bot]") or <org>/<slug> (org a login, slug
// ^[A-Za-z0-9][A-Za-z0-9_-]{0,99}$) is kept, in lower case.
func ParseReviewerName(s string) (ReviewerName, error) {
	s = strings.TrimSpace(s)
	s = strings.TrimPrefix(s, "@")
	org, slug, team := strings.Cut(s, "/")
	if !team {
		if !ValidLogin(s) {
			return ReviewerName{}, ErrReviewerForm
		}
		return ReviewerName{Name: strings.ToLower(s)}, nil
	}
	if !ValidLogin(org) || !ValidTeamSlug(slug) {
		return ReviewerName{}, ErrReviewerForm
	}
	return ReviewerName{Team: true, Name: strings.ToLower(org + "/" + slug)}, nil
}

// ValidTeamSlug reports whether s is a team's slug: 1-100 ASCII letters, digits, '_' and
// '-', starting with a letter or a digit.
func ValidTeamSlug(s string) bool {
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

// ValidTeamName reports whether s is a team's "<org>/<slug>" as GitHub gives it
// (combinedSlug), with no spaces or '@'.
func ValidTeamName(s string) bool {
	org, slug, ok := strings.Cut(s, "/")
	return ok && ValidLogin(org) && ValidTeamSlug(slug)
}

// ParseReviewers reads names (design.md 2.1): each of its form, the teams of owner's
// organization (any organization when owner is ""), at most max after the names that are
// the same in lower case are made one. The first name refused makes it fail
// (*ReviewerError, or ErrTooManyReviewers); nothing is kept then.
func ParseReviewers(names []string, owner string, max int) ([]ReviewerName, error) {
	var out []ReviewerName
	seen := map[string]bool{}
	for i, s := range names {
		n, err := ParseReviewerName(s)
		if err == nil && n.Team && owner != "" && !strings.EqualFold(n.Org(), owner) {
			err = ErrReviewerOrg
		}
		if err != nil {
			return nil, &ReviewerError{Index: i, Name: ShowName(s), Err: err}
		}
		if seen[n.Name] {
			continue
		}
		seen[n.Name] = true
		out = append(out, n)
	}
	if len(out) > max {
		return nil, i18n.Errorf(tTooManyReviewersMax, ErrTooManyReviewers, max)
	}
	return out, nil
}

// FilterReviewers is ParseReviewers for names read back (the stored proposals, design.md
// 6 章): those not of their form or of another organization are left out, as are those
// past max; dropped counts what was left out.
func FilterReviewers(names []string, owner string, max int) (kept []ReviewerName, dropped int) {
	seen := map[string]bool{}
	for _, s := range names {
		n, err := ParseReviewerName(s)
		if err != nil || (n.Team && owner != "" && !strings.EqualFold(n.Org(), owner)) || len(kept) >= max {
			dropped++
			continue
		}
		if seen[n.Name] {
			continue
		}
		seen[n.Name] = true
		kept = append(kept, n)
	}
	return kept, dropped
}

// ValidNodeID reports whether id is a GraphQL node id yugao keeps: 1-100 ASCII letters,
// digits, '_', '=' and '-' (internal/github's rule, for the domain).
func ValidNodeID(id string) bool {
	if id == "" || len(id) > 100 {
		return false
	}
	for i := 0; i < len(id); i++ {
		c := id[i]
		if !('0' <= c && c <= '9' || 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' || c == '-' || c == '_' || c == '=') {
			return false
		}
	}
	return true
}

// FoundReviewer is a name looked up on GitHub (design.md 3 章): its node id and GitHub's
// name for it, or why it cannot be asked. The lookup's results are kept in memory only.
type FoundReviewer struct {
	Name ReviewerName
	// ID is GitHub's node id ("" when it cannot be asked).
	ID string
	// Display is GitHub's login, or "<owner>/<slug>" for a team ("" when ID is "").
	Display string
	// Why is why it cannot be asked (WhyNoUser...), with a note after it (the token's
	// scopes) at times, written in i18n.Default().
	Why string
	// Kind is the kind of Why, to compare instead of its words (Issue #46).
	Kind FoundKind
}

// FoundKind is the kind of a FoundReviewer's Why.
type FoundKind int

const (
	FoundOther       FoundKind = iota // may be asked, or another reason
	FoundUnconfirmed                  // WhyUnconfirmed: GitHub could not say
	FoundNoUser                       // WhyNoUser
	FoundNoTeam                       // WhyNoTeam
	FoundNotOrg                       // WhyNotOrg
	FoundOtherOrg                     // ErrReviewerOrg: a team of another organization
)

// OK reports whether the name may be asked.
func (f FoundReviewer) OK() bool { return f.ID != "" && f.Why == "" }

// RequestedTeam is a team a pull request asks to review, as a read gave it (memory only:
// not in pr_snapshots, design.md 2.2).
type RequestedTeam struct {
	ID   string
	Slug string // "<org>/<slug>"
}
