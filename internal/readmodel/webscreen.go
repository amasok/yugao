package readmodel

import (
	"time"

	"github.com/amasok/yugao/internal/termsafe"
)

// WebScreen is one confirmation screen as `yugao web` shows it (openspec/changes/archive/2026-12-07-web-approval
// design.md 6.1, design-web.md 1.1): the element of approval show's screens[] (what the
// agents may read as well: the same threads hidden), with the values of the GitHub stage
// the approval is judged by (GitHub), which approval show leaves to the TUI. The fields
// of the screens' data that go in GitHub are those of kind fieldWeb in approval_test.go's
// table.
type WebScreen struct {
	ApprovalScreen
	GitHub *WebGitHub `json:"github,omitempty"`
	// Link is link_pr as GitHub was read again (openspec/changes/archive/2026-12-15-link-own-pr design-ui.md 2
	// 章), in place of approval show's link (the proposal's row). It holds nothing that
	// changes at every read (no time read): begin compares the screen's JSON.
	Link *WebLink `json:"link,omitempty"`
}

// WebLink is the browser's screen link_pr: the pull request to link the change to, as
// GitHub has it now.
type WebLink struct {
	Title termsafe.Text `json:"title"`
	Head  termsafe.Text `json:"head"`
	Base  termsafe.Text `json:"base"`
	// HeadOID is the head GitHub has now; ProposedOID the proposal's; Pushed when they
	// differ (the head was pushed since it was proposed).
	HeadOID     string        `json:"head_oid"`
	ProposedOID string        `json:"proposed_oid"`
	Pushed      bool          `json:"pushed,omitempty"`
	PRNodeID    string        `json:"pr_node_id"`
	Author      termsafe.Text `json:"author"`
	Viewer      termsafe.Text `json:"viewer"`
	ProposedBy  string        `json:"proposed_by"`
	ProposedAt  time.Time     `json:"proposed_at"`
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
	// PRNodeID and ReadAt are the pull request a rewrite is sent to and when its title and
	// body were read on GitHub (edit_pr).
	PRNodeID string     `json:"pr_node_id,omitempty"`
	ReadAt   *time.Time `json:"read_at,omitempty"`
	// BodyDiff is the rewrite's body from before to after (edit_pr), drawn as lines.
	BodyDiff []EditLine `json:"body_diff,omitempty"`
	// BodyDiffCut: the diff was cut (lines left out, or a line cut): not all of it shown.
	BodyDiffCut bool `json:"body_diff_cut,omitempty"`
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
	if pv := in.LinkRead; pv != nil {
		w.Link = &WebLink{Title: clipText(pv.Title, maxApprovalText), Head: vis(pv.Head), Base: vis(pv.Base),
			HeadOID: code(pv.HeadOID), ProposedOID: code(pv.ProposedOID), Pushed: pv.Pushed,
			PRNodeID: code(pv.PRNodeID), Author: vis(pv.Author), Viewer: vis(pv.Viewer), ProposedBy: code(pv.ProposedBy),
			ProposedAt: pv.ProposedAt.UTC()}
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
	case in.Edit != nil:
		pv := in.Edit
		g.PRNodeID = code(pv.PRNodeID)
		if !pv.ReadAt.IsZero() {
			t := pv.ReadAt.UTC()
			g.ReadAt = &t
		}
		g.BodyDiff, g.BodyDiffCut = editLines(pv.BodyDiff)
	default:
		return w
	}
	w.GitHub = g
	return w
}

// maxWebEditLines bounds a rewrite's diff the browser is sent.
const maxWebEditLines = 4000

// editLines are a body's diff lines, of known ops, each cut at MaxApprovalBody; cut tells
// whether lines were left out or a line was cut (the browser does not approve it then).
func editLines(ls []EditLine) (out []EditLine, cut bool) {
	for _, l := range ls {
		if len(out) == maxWebEditLines {
			return out, true
		}
		t, c := l.Text.CutBytes(MaxApprovalBody)
		if c {
			t, cut = t+ellipsis, true
		}
		out = append(out, EditLine{Op: oneOf(l.Op, false, " ", "+", "-"), Text: t})
	}
	return out, cut
}

func webPending(p *RespondPending) *WebPending {
	if p == nil {
		return nil
	}
	return &WebPending{CommitOID: code(p.CommitOID), Comments: max(p.Comments, 0), HasBody: p.HasBody}
}
