package readmodel

import (
	"net/url"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/termsafe"
	"github.com/amasok/yugao/internal/textfit"
)

// ApprovalListSchemaVersion is the version of the form of `yugao approval list --json`
// and MCP list_approvals (openspec/changes/archive/2026-12-14-approval-list design-output.md 1 章)
// written when none is asked for. Version 2 (openspec/changes/archive/2026-12-15-pr-edit design-ui.md 4 章)
// adds the kind edit_pr; version 1 leaves those items out, counted in Hidden. Version 3
// (#387, openspec/changes/archive/2026-12-25-pr-artifacts design-write.md 8 章) adds the kind artifact_pr, one
// item a change; versions 1 and 2 leave it out, counted in Hidden.
const ApprovalListSchemaVersion = ApprovalSchemaVersion

// The states of an item and the statuses of a repository the list adds to the cross-repo
// view's (CrossOK...).
const (
	ApprovalAwaiting = "awaiting_approval" // its screen opens as far as the store tells
	ApprovalBlocked  = "blocked"           // its screen does not open: WhyNot says why
	CrossDuplicate   = "duplicate"         // two or more registrations of the scope: none is read
	CrossMismatch    = "mismatch"          // the store sends elsewhere than the scope: not listed
)

// The statuses of a section only the cross-repo `yugao web` has (openspec/changes/
// web-anywhere design.md 2.1).
const (
	WebNoMeta = "no_meta" // the store has no owner/name yet
	WebBare   = "bare"    // a bare form: not opened in the web yet
	WebHeld   = "held"    // another yugao web holds the repository's web.lock
	WebLimit  = "limit"   // as many repositories as may be are open
)

// The bounds of the list (design.md 4.4).
const (
	MaxApprovalListItems = 500
	maxListSummary       = 60
	maxListCreatedBy     = 64
	maxListWhyNot        = 5
	maxListWhyNotChars   = 256
	maxListChangeIDChars = 64
)

// ApprovalList is the list of the approvals waiting (design-output.md 1 章).
type ApprovalList struct {
	SchemaVersion int                `json:"schema_version"`
	Mode          string             `json:"mode"` // folder or repo
	ReadAt        time.Time          `json:"read_at"`
	Note          termsafe.Text      `json:"note"`
	Approvals     []ApprovalItem     `json:"approvals"`
	More          int                `json:"more"` // items beyond the bounds
	Repos         []ApprovalListRepo `json:"repos"`
	Unscoped      int                `json:"unscoped"`
	// Hidden counts the items left out for being of a kind the version asked for does not
	// have (version 1: edit_pr).
	Hidden int `json:"hidden,omitempty"`
	// Groups are the agents' groups of approvals listed (#213, openspec/changes/
	// approval-groups design-ui.md 4.1): counts only, no rationale; GroupsMore how many
	// more there are.
	Groups     []ApprovalGroupSummary `json:"groups,omitempty"`
	GroupsMore int                    `json:"groups_more,omitempty"`
}

// ApprovalItem is one confirmation screen of a change (design.md 4.3).
type ApprovalItem struct {
	Tool       string          `json:"tool"`
	Scope      string          `json:"scope"`
	ID         string          `json:"id"`
	Kind       string          `json:"kind"`
	Summary    termsafe.Text   `json:"summary"`
	CreatedBy  termsafe.Text   `json:"created_by"`
	CreatedAt  time.Time       `json:"created_at"`
	State      string          `json:"state"`
	WebPath    string          `json:"web_path,omitempty"`
	ChangeID   string          `json:"change_id"`
	Opens      bool            `json:"opens"`
	WhyNot     []termsafe.Text `json:"why_not,omitempty"`
	AsOf       *time.Time      `json:"as_of,omitempty"`
	CheckedGit bool            `json:"checked_git"`
	// GroupID is the group the screen waits in, Group its label and HasRationale whether
	// the group has a rationale (only when it is in one, as the store tells: #213).
	GroupID      string `json:"group_id,omitempty"`
	Group        string `json:"group,omitempty"`
	HasRationale bool   `json:"has_rationale,omitempty"`
	// Lane is the lane the item shows (#221, design.md 5.1: the group's when it waits in
	// one, else the change's; "" for none). A mark the agent named, never checked.
	Lane string `json:"lane"`
	// PRNumber is the pull request's number (left out when there is none), and Review the
	// marks of a review_pr item, always there on one and never on another
	// (openspec/changes/archive/2026-12-23-approval-marks design.md 5.1).
	PRNumber int          `json:"pr_number,omitempty"`
	Review   *ReviewMarks `json:"review,omitempty"`
}

// ReviewMarks are what waits in the review of another person's pull request: the kind an
// agent proposed ("" for none; it is not the kind the user picked), whether that proposal
// is of an older head, and the drafts counted. ProposedAt is when the proposal was last put
// (of one with no kind too; left out with none), and DraftsUpdatedAt when one of the drafts
// counted as waiting or accepted was last put, edited, picked or taken (left out with
// none): never of a draft on a thread not handed to the agent, and a draft discarded leaves
// no time, so it can go back (openspec/changes/archive/2026-12-25-approval-times design.md 2 章).
type ReviewMarks struct {
	ProposedEvent   string       `json:"proposed_event"`
	ProposalOld     bool         `json:"proposal_old"`
	ProposedAt      time.Time    `json:"proposed_at,omitzero"`
	Drafts          ReviewDrafts `json:"drafts"`
	DraftsUpdatedAt time.Time    `json:"drafts_updated_at,omitzero"`
}

// ReviewDrafts counts the drafts an agent reaches, those waiting for the user to take them
// and the others (taken, or the user's own); and, not told apart, those on threads not
// handed to it (Hidden: only that they are there; design.md 7.2).
type ReviewDrafts struct {
	Waiting  int `json:"waiting"`
	Accepted int `json:"accepted"`
	Hidden   int `json:"hidden,omitempty"`
}

// ReviewMarksIn are the marks as the app judged them, their values not checked yet.
type ReviewMarksIn struct {
	Event  string
	Old    bool
	Drafts review.ReviewDrafts
	// ProposedAt is when the proposal still used was put (zero for none).
	ProposedAt time.Time
}

// reviewMarksOf is in, its values checked: the kind of the review's kinds ("" else, and
// then never old), the counts within bounds, the times in UTC; the drafts' time only with a
// draft counted, and only of those an agent reaches.
func reviewMarksOf(in ReviewMarksIn) *ReviewMarks {
	d := in.Drafts
	m := &ReviewMarks{Drafts: ReviewDrafts{Waiting: count(d.WaitingSeen), Accepted: count(d.AcceptedSeen),
		Hidden: count(d.Waiting - d.WaitingSeen + d.Accepted - d.AcceptedSeen)}}
	if review.ValidReviewEvent(in.Event) {
		m.ProposedEvent, m.ProposalOld = in.Event, in.Old
	}
	// (A proposal with no kind has its time; a kind that is none is no proposal.)
	if in.Event == "" || m.ProposedEvent != "" {
		m.ProposedAt = markTime(in.ProposedAt)
	}
	if m.Drafts.Waiting+m.Drafts.Accepted > 0 {
		m.DraftsUpdatedAt = markTime(d.UpdatedAtSeen)
	}
	return m
}

// markTime is a time of the store as a review's marks tell it: in UTC, and zero (left out)
// for one whose year in UTC is not of 1 to 9999, which JSON cannot hold: a time written with
// a zone can read and still be one (9999-12-31T23:00:00-05:00), and the whole list would not
// be told for it.
func markTime(t time.Time) time.Time {
	t = t.UTC()
	if t.IsZero() || t.Year() < 1 || t.Year() > 9999 {
		return time.Time{}
	}
	return t
}

// ApprovalListRepo is one repository of the list.
type ApprovalListRepo struct {
	Scope     string        `json:"scope"`
	Status    string        `json:"status"`
	Reason    termsafe.Text `json:"reason,omitempty"`
	Bare      bool          `json:"bare"`
	Approvals int           `json:"approvals"` // its items, those beyond the bounds too
	More      int           `json:"more"`      // its changes beyond those read
}

// WebPath is the path a change's screen will be opened at (spec repo-scope): "" when
// scope is.
func WebPath(scope, changeID string) string {
	if scope == "" || changeID == "" {
		return ""
	}
	return "/c/" + url.PathEscape(scope) + "/" + url.PathEscape(changeID)
}

// ErrBadWebPath is a path that is not a screen's web_path.
var ErrBadWebPath = i18n.Errorf(tBadWebPath)

// scopeRE is an owner/name as the registration takes it (workspace.ValidRepoGitHub,
// repeated here: readmodel does not import workspace).
var scopeRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]{0,38}/[A-Za-z0-9._-]{1,100}$`)

// ValidScope reports whether s is an owner/name as a registration's scope is: of scopeRE,
// its name not . or .. nor ending .git (any case). `yugao tui <scope>…` and ParseWebPath
// check a scope with it.
func ValidScope(s string) bool {
	if !scopeRE.MatchString(s) {
		return false
	}
	_, name, _ := strings.Cut(s, "/")
	return name != "." && name != ".." && !strings.HasSuffix(strings.ToLower(name), ".git")
}

// ParseWebPath is the scope and the change's id of a screen's path as WebPath makes it,
// given escaped (URL.EscapedPath, never the decoded URL.Path): exactly /c/<scope>/<change>
// (openspec/changes/archive/2026-12-15-web-anywhere design-open.md 1 章). The scope's element may hold one
// escape only, %2F upper case, between the owner and the name; the change's none. The
// decoded scope must be an owner/name (not ending .git, its name not . or ..) and the
// change an id of a change. Anything else (a query, a #, //, .., another escape, the scope
// unescaped as two elements) is ErrBadWebPath. The browser's page, the server's guard and
// the opener all cut a path with this one function.
func ParseWebPath(escaped string) (scope, change string, err error) {
	rest, ok := strings.CutPrefix(escaped, "/c/")
	if !ok {
		return "", "", ErrBadWebPath
	}
	seg, change, ok := strings.Cut(rest, "/")
	if !ok || strings.ContainsAny(change, "/%?#") || strings.Count(seg, "%") != 1 {
		return "", "", ErrBadWebPath
	}
	owner, name, ok := strings.Cut(seg, "%2F")
	if !ok || strings.Contains(owner+name, "%") {
		return "", "", ErrBadWebPath
	}
	scope = owner + "/" + name
	if !ValidScope(scope) {
		return "", "", ErrBadWebPath
	}
	if _, err := review.ParseChangeID(change); err != nil {
		return "", "", ErrBadWebPath
	}
	return scope, change, nil
}

// LanePath is the web list's path narrowed to lane (/l/<lane>, #221
// openspec/changes/archive/2026-12-19-approval-lane design-ui.md 3 章), "" when lane is not a lane.
func LanePath(lane string) string {
	if !review.ValidLane(lane) {
		return ""
	}
	return "/l/" + lane
}

// ParseLanePath is the lane of the web list's path /l/<lane>, the path given escaped or
// not (a lane holds no character that is escaped, so the two are the same): exactly /l/
// and one review.ValidLane. Anything else (a %, a /, a query, ., ..) is ErrBadWebPath.
// The server's guard, its socket and the opener all cut a lane's path with this one
// function.
func ParseLanePath(p string) (review.Lane, error) {
	rest, ok := strings.CutPrefix(p, "/l/")
	if !ok || !review.ValidLane(rest) {
		return "", ErrBadWebPath
	}
	return review.Lane(rest), nil
}

// ApprovalItemIn is one screen as the app judged it, its values not checked yet.
type ApprovalItemIn struct {
	Scope     string // the registration's owner/name ("" when none)
	Bare      bool   // the registration is of a bare form: no web_path
	ChangeID  string
	Kind      string
	Summary   string // the title, else the first line of the body
	CreatedBy string
	CreatedAt time.Time
	WhyNot    []string // nil when it opens
	AsOf      time.Time
	// The group the screen waits in ("" for none), its label and whether it has a
	// rationale.
	GroupID      string
	GroupLabel   string
	HasRationale bool
	Lane         review.Lane   // review.ItemLane's
	PRNumber     int           // 0 for none
	Review       ReviewMarksIn // of a review_pr screen
}

// ApprovalItemOf is in, its values checked: texts made safe and cut, the kind of a known
// set ("?" else).
func ApprovalItemOf(in ApprovalItemIn) ApprovalItem {
	id := textfit.Clip(termsafe.Visible(in.ChangeID), maxListChangeIDChars)
	kind := oneOf(in.Kind, false, listedKinds...)
	scope := termsafe.Visible(in.Scope)
	it := ApprovalItem{
		Tool:      "yugao",
		Scope:     scope,
		ID:        id + "/" + kind,
		Kind:      kind,
		Summary:   termsafe.TextOf(termsafe.Clip(in.Summary, maxListSummary)),
		CreatedBy: termsafe.TextOf(termsafe.Clip(in.CreatedBy, maxListCreatedBy)),
		CreatedAt: in.CreatedAt.UTC(),
		ChangeID:  id,
		Opens:     len(in.WhyNot) == 0,
		Lane:      string(review.LaneOf(string(in.Lane))),
	}
	if review.ValidPRNumber(in.PRNumber) {
		it.PRNumber = in.PRNumber
	}
	if kind == ScreenReview {
		it.Review = reviewMarksOf(in.Review)
	}
	if !in.Bare {
		it.WebPath = WebPath(scope, id)
	}
	if it.GroupID = groupID(in.GroupID); it.GroupID != "" {
		it.HasRationale = in.HasRationale
		if review.ValidGroupLabel(in.GroupLabel) {
			it.Group = in.GroupLabel
		}
	}
	it.State = ApprovalAwaiting
	if !it.Opens {
		it.State = ApprovalBlocked
		for _, w := range in.WhyNot {
			if len(it.WhyNot) == maxListWhyNot {
				break
			}
			if t := termsafe.TextOf(textfit.OneLine(w)).Clip(maxListWhyNotChars); t != "" {
				it.WhyNot = append(it.WhyNot, t)
			}
		}
		if len(it.WhyNot) == 0 {
			it.WhyNot = []termsafe.Text{termsafe.TextOf(tCannotOpen.In(i18n.Default()))}
		}
	}
	if !in.AsOf.IsZero() {
		t := in.AsOf.UTC()
		it.AsOf = &t
	}
	return it
}

// ApprovalListInLane is the list: the items in their order (those awaiting approval first,
// then the longest waiting first, then by scope and id), at most MaxApprovalListItems of them
// and as many as fit MaxApprovalOutput as JSON (those cut are counted in More); the
// repositories by scope; the groups of approvals listed (of any version: they only add
// fields), the newest first, and how many more there are.
//
// It is of schema version (1, 2 or 3; anything else is the latest): an item of a kind the
// version does not have is left out before the bounds, counted in Hidden and not in its
// repository's approvals.
//
// It is narrowed to lane (#221, design.md 5.2; "" narrows nothing): the items whose lane is
// lane exactly and the groups of lane. The repositories' approvals stay the counts before
// it is narrowed; Hidden counts the items of lane only.
func ApprovalListInLane(version int, lane review.Lane, mode string, readAt time.Time, note termsafe.Text,
	items []ApprovalItem, repos []ApprovalListRepo, unscoped int, groups []ApprovalGroupSummary, groupsMore int) ApprovalList {
	version = versionOf(version)
	kinds := kindsAt(version)
	repos = append([]ApprovalListRepo(nil), repos...)
	hidden := 0
	var kept []ApprovalItem
	for _, it := range items {
		in := lane == "" || it.Lane == string(lane)
		if slices.Contains(listedKinds, it.Kind) && !slices.Contains(kinds, it.Kind) {
			if in {
				hidden++
			}
			for i := range repos {
				if repos[i].Scope == it.Scope && repos[i].Approvals > 0 {
					repos[i].Approvals--
					break
				}
			}
			continue
		}
		if in {
			kept = append(kept, it)
		}
	}
	items = kept
	if lane != "" {
		groups = slices.DeleteFunc(slices.Clone(groups), func(g ApprovalGroupSummary) bool { return g.Lane != string(lane) })
	}
	sort.SliceStable(items, func(i, j int) bool {
		a, b := items[i], items[j]
		if (a.State == ApprovalAwaiting) != (b.State == ApprovalAwaiting) {
			return a.State == ApprovalAwaiting
		}
		if !a.CreatedAt.Equal(b.CreatedAt) {
			return a.CreatedAt.Before(b.CreatedAt)
		}
		if a.Scope != b.Scope {
			return a.Scope < b.Scope
		}
		return a.ID < b.ID
	})
	sort.SliceStable(repos, func(i, j int) bool {
		return strings.ToLower(repos[i].Scope) < strings.ToLower(repos[j].Scope)
	})
	if items == nil {
		items = []ApprovalItem{}
	}
	if repos == nil {
		repos = []ApprovalListRepo{}
	}
	out := ApprovalList{SchemaVersion: version, Mode: oneOf(mode, false, StatusRepo, StatusFolder),
		ReadAt: readAt.UTC(), Note: note, Approvals: items, Repos: repos, Unscoped: max(unscoped, 0), Hidden: hidden,
		Groups: slices.Clone(groups), GroupsMore: max(groupsMore, 0)}
	sort.SliceStable(out.Groups, func(i, j int) bool { return out.Groups[i].CreatedAt.After(out.Groups[j].CreatedAt) })
	if len(out.Approvals) > MaxApprovalListItems {
		out.More = len(out.Approvals) - MaxApprovalListItems
		out.Approvals = out.Approvals[:MaxApprovalListItems]
	}
	// Past the MCP server's bound, the items at the back go, a sixteenth at a time (one by
	// one would measure the whole hundreds of times).
	for len(out.Approvals) > 0 && jsonSize(out) > MaxApprovalOutput {
		n := max(len(out.Approvals)/16, 1)
		out.Approvals = out.Approvals[:len(out.Approvals)-n]
		out.More += n
	}
	return out
}
