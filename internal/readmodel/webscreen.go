package readmodel

import "github.com/amasok/yugao/internal/termsafe"

// WebScreen is one confirmation screen as `yugao web` shows it (openspec/changes/archive/2026-12-07-web-approval
// design.md 6.1, design-web.md 1.1): the element of approval show's screens[] (what the
// agents may read as well: the same threads hidden), with the values of the GitHub stage
// the approval is judged by (GitHub), which approval show leaves to the TUI. The fields
// of the screens' data that go in GitHub are those of kind fieldWeb in approval_test.go's
// table.
type WebScreen struct {
	ApprovalScreen
	GitHub *WebGitHub `json:"github,omitempty"`
}

// WebGitHub are a screen's values read on GitHub when it was made.
type WebGitHub struct {
	// Head, Base and HeadOID are the merge's branches and the head it merges.
	Head    termsafe.Text `json:"head,omitempty"`
	Base    termsafe.Text `json:"base,omitempty"`
	HeadOID string        `json:"head_oid,omitempty"`
	// GitHubOID is the head branch on GitHub (respond_pr).
	GitHubOID string `json:"github_oid,omitempty"`
	// The merge's conditions (merge_pr).
	Approvers      []termsafe.Text `json:"approvers,omitempty"`
	ReviewDecision string          `json:"review_decision,omitempty"`
	ChecksState    string          `json:"checks_state,omitempty"`
	FailedChecks   []termsafe.Text `json:"failed_checks,omitempty"`
	MergeState     string          `json:"merge_state,omitempty"`
	Mergeable      string          `json:"mergeable,omitempty"`
	// Unshown counts the drafts and resolves left out for a thread GitHub does not have.
	Unshown int `json:"unshown,omitempty"`
	// PendingReview is the viewer's pending review on GitHub.
	PendingReview *WebPending `json:"pending_review,omitempty"`
}

// WebPending is the viewer's pending review on GitHub, as a screen read it.
type WebPending struct {
	CommitOID string `json:"commit_oid,omitempty"`
	Comments  int    `json:"comments"`
	HasBody   bool   `json:"has_body"`
}

// WebScreenOf writes one screen for the browser: as ApprovalOf writes it, showing only the
// threads visible lists, and with its GitHub values. A screen that does not open has
// none.
func WebScreenOf(in ApprovalScreenIn, visible map[string]bool) WebScreen {
	w := WebScreen{ApprovalScreen: screenOf(in, visible)}
	if !w.Opens {
		return w
	}
	g := &WebGitHub{}
	switch {
	case in.Respond != nil:
		pv := in.Respond
		g.GitHubOID, g.Unshown, g.PendingReview = code(pv.GitHubOID), max(pv.Unshown, 0), webPending(pv.PendingReview)
	case in.Merge != nil:
		pv := in.Merge
		g.Head, g.Base, g.HeadOID = vis(pv.Head), vis(pv.Base), code(pv.HeadOID)
		for _, a := range pv.Approvers {
			if len(g.Approvers) == maxApprovalNotes {
				break
			}
			g.Approvers = append(g.Approvers, vis(a))
		}
		g.ReviewDecision, g.ChecksState, g.MergeState, g.Mergeable = code(pv.ReviewDecision), code(pv.ChecksState),
			code(pv.MergeState), code(pv.Mergeable)
		g.FailedChecks = notes(pv.FailedChecks)
	case in.Review != nil:
		pv := in.Review
		g.HeadOID, g.PendingReview = code(pv.HeadOID), webPending(pv.PendingReview)
	default:
		return w
	}
	w.GitHub = g
	return w
}

func webPending(p *RespondPending) *WebPending {
	if p == nil {
		return nil
	}
	return &WebPending{CommitOID: code(p.CommitOID), Comments: max(p.Comments, 0), HasBody: p.HasBody}
}
