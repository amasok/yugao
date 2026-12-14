package readmodel

import (
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/termsafe"
	"github.com/amasok/yugao/internal/textfit"
)

// ApprovalListSchemaVersion is the version of the form of `yugao approval list --json`
// and MCP list_approvals (openspec/changes/archive/2026-12-14-approval-list design-output.md 1 章).
const ApprovalListSchemaVersion = 1

// The states of an item and the statuses of a repository the list adds to the cross-repo
// view's (CrossOK...).
const (
	ApprovalAwaiting = "awaiting_approval" // its screen opens as far as the store tells
	ApprovalBlocked  = "blocked"           // its screen does not open: WhyNot says why
	CrossDuplicate   = "duplicate"         // two or more registrations of the scope: none is read
	CrossMismatch    = "mismatch"          // the store sends elsewhere than the scope: not listed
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
}

// ApprovalItemOf is in, its values checked: texts made safe and cut, the kind of a known
// set ("?" else).
func ApprovalItemOf(in ApprovalItemIn) ApprovalItem {
	id := textfit.Clip(termsafe.Visible(in.ChangeID), maxListChangeIDChars)
	kind := oneOf(in.Kind, false, approvalKinds...)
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
	}
	if !in.Bare {
		it.WebPath = WebPath(scope, id)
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

// ApprovalListOf is the list: the items in their order (those awaiting approval first,
// then the longest waiting first, then by scope and id), at most MaxApprovalListItems of them
// and as many as fit MaxApprovalOutput as JSON (those cut are counted in More); the
// repositories by scope.
func ApprovalListOf(mode string, readAt time.Time, note termsafe.Text, items []ApprovalItem, repos []ApprovalListRepo,
	unscoped int) ApprovalList {
	items = append([]ApprovalItem(nil), items...)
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
	repos = append([]ApprovalListRepo(nil), repos...)
	sort.SliceStable(repos, func(i, j int) bool {
		return strings.ToLower(repos[i].Scope) < strings.ToLower(repos[j].Scope)
	})
	if items == nil {
		items = []ApprovalItem{}
	}
	if repos == nil {
		repos = []ApprovalListRepo{}
	}
	out := ApprovalList{SchemaVersion: ApprovalListSchemaVersion, Mode: oneOf(mode, false, StatusRepo, StatusFolder),
		ReadAt: readAt.UTC(), Note: note, Approvals: items, Repos: repos, Unscoped: max(unscoped, 0)}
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
