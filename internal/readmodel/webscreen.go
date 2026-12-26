package readmodel

import (
	"time"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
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
	// Align is align_base as GitHub was read again when the screen was made (#367,
	// openspec/changes/archive/2026-12-25-stacked-prs design-tui.md 8 章): the browser's only.
	Align *WebAlign `json:"align,omitempty"`
	// Choices is what the user may pick on the screen (#168, openspec/changes/archive/2026-12-15-review-proposal-web-picks
	// design-web.md 4 章): of a screen that opens only, never approval show's. The values
	// picked now are sends[]' own fields.
	Choices *WebChoices `json:"choices,omitempty"`
}

// WebChoices is what may be picked on a screen: the keys the browser's picks name.
type WebChoices struct {
	Items     []WebChoiceItem     `json:"items,omitempty"`      // the sends' rows that may be picked
	Reviewers []WebChoiceReviewer `json:"reviewers,omitempty"`  // in the screen's order
	Events    []string            `json:"events,omitempty"`     // review_pr
	SendModes []string            `json:"send_modes,omitempty"` // respond_pr・review_pr
	Methods   []string            `json:"methods,omitempty"`    // merge_pr: the allowed only
	Draft     *bool               `json:"draft,omitempty"`      // publish_pr
	Task      *bool               `json:"task,omitempty"`       // publish_pr, nil without a link
	// Cleanup is what is cleaned up after the merge (merge_pr; #258,
	// openspec/changes/archive/2026-12-23-pr-followup design-merge.md 2 章), in the screen's order, and
	// CleanupUnread why it was not read (nothing is removed then).
	Cleanup       []WebChoiceCleanup `json:"cleanup,omitempty"`
	CleanupUnread termsafe.Text      `json:"cleanup_unread,omitempty"`
	// Stack is the merge of a GitHub stack's layers (merge_pr; openspec/changes/archive/2026-12-25-stacked-prs
	// design.md 12 章の C): the cleanup's rows are then those of the layers that go in.
	Stack *WebStack `json:"stack,omitempty"`
	// Publish are the several layers published by one approval (publish_pr;
	// openspec/changes/archive/2026-12-25-stacked-prs design-tui.md 6 章): the picks but the stack's are then
	// each layer's own.
	Publish *WebPublishStack `json:"publish_stack,omitempty"`
}

// WebPublishStack are the layers of a PublishStack for the browser: several published at once,
// or one alone over a pull request of the user's own, to put in a stack with it or not.
type WebPublishStack struct {
	Layers []WebPublishLayer `json:"layers"` // from the bottom
	Under  []WebPublishUnder `json:"under"`
	Trunk  termsafe.Text     `json:"trunk"`
	// Stack: they are put in a GitHub stack, of Size pull requests, With those there already
	// (from the bottom), on top of the stack AddTo (0: a new one).
	Stack    bool          `json:"stack"`
	CanStack bool          `json:"can_stack"`
	Why      termsafe.Text `json:"why,omitempty"`
	AddTo    int           `json:"add_to,omitempty"`
	With     []int         `json:"with,omitempty"`
	Size     int           `json:"size,omitempty"`
	// Advice is what came of an agent's proposal of the stack (nil: there is none).
	Advice *WebStackAdvice `json:"advice,omitempty"`
}

// WebStackAdvice is a StackAdvice for the browser: words beside the choice, none of them the
// agent's.
type WebStackAdvice struct {
	Choice string `json:"choice"` // review.StackAdd | StackNew | StackNone
	// Why it is not used ("": it fits). Kept: it fits, but the user's choice at the approval
	// before stays.
	Why  termsafe.Text `json:"why,omitempty"`
	Kept bool          `json:"kept,omitempty"`
}

// WebPublishLayer is one layer: the screen to publish it, as it would be alone.
type WebPublishLayer struct {
	Change string        `json:"change"` // what a pick names it by
	Head   termsafe.Text `json:"head"`
	Screen WebScreen     `json:"screen"`
}

// WebPublishUnder is a layer with a pull request already.
type WebPublishUnder struct {
	Number int           `json:"number"`
	Head   termsafe.Text `json:"head"`
	Mine   bool          `json:"mine"`
}

// Parts are the screens whose content an approval of w signs: each layer's of the several
// published at once, or w alone.
func (w WebScreen) Parts() []WebScreen {
	if w.Choices == nil || w.Choices.Publish == nil {
		return []WebScreen{w}
	}
	var out []WebScreen
	for _, l := range w.Choices.Publish.Layers {
		out = append(out, l.Screen)
	}
	return out
}

// WebStack are the layers of a stack on the browser's screen to merge: all of them, so that
// one that changed changes the screen.
type WebStack struct {
	Number int `json:"number"`
	// Merging is how many go in, from the bottom, and Max how many may.
	Merging int             `json:"merging"`
	Max     int             `json:"max"`
	Layers  []WebStackLayer `json:"layers"` // from the bottom
}

// WebStackLayer is one layer (MergeStackLayer).
type WebStackLayer struct {
	Number         int             `json:"number"`
	Title          termsafe.Text   `json:"title"`
	Author         termsafe.Text   `json:"author"`
	Head           termsafe.Text   `json:"head"`
	HeadOID        string          `json:"head_oid"`
	In             bool            `json:"in"` // it goes in
	Approvers      []termsafe.Text `json:"approvers,omitempty"`
	ReviewDecision string          `json:"review_decision,omitempty"`
	ChecksState    string          `json:"checks_state,omitempty"`
	FailedChecks   []termsafe.Text `json:"failed_checks,omitempty"`
	Warnings       []termsafe.Text `json:"warnings,omitempty"`
	Reapprove      bool            `json:"reapprove,omitempty"`
	Threads        int             `json:"threads,omitempty"` // the local ones, and those open
	Open           int             `json:"open,omitempty"`
	Why            termsafe.Text   `json:"why,omitempty"` // why it cannot go in
}

// WebChoiceCleanup is one step of the cleanup after a merge. It has a local path (Place):
// the page of yugao web is the user's own, on this computer.
type WebChoiceCleanup struct {
	Key string `json:"key"` // review.CleanupStep
	// Number is the pull request of the stack's layer it is of (0: of no layer). A step is
	// picked of all the layers that go in at once, by its key.
	Number int           `json:"number,omitempty"`
	Branch termsafe.Text `json:"branch"`
	Place  termsafe.Text `json:"place,omitempty"` // the worktree's (the base's: where it is open)
	// None: there is none to clean up.
	None     bool          `json:"none,omitempty"`
	Selected bool          `json:"selected"`
	CanPick  bool          `json:"can_pick"`
	Why      termsafe.Text `json:"why,omitempty"`
	// Ignored are how many ignored files go with a worktree, and the first of them.
	Ignored      int             `json:"ignored,omitempty"`
	IgnoredNames []termsafe.Text `json:"ignored_names,omitempty"`
	// URL is where the base is fetched from, and Runs the git settings of that way.
	URL      termsafe.Text `json:"url,omitempty"`
	Runs     []FFRun       `json:"runs,omitempty"`
	MoreRuns int           `json:"more_runs,omitempty"`
}

// WebChoiceItem is one row of sends[] that may be picked.
type WebChoiceItem struct {
	Send int    `json:"send"` // its place in sends[]
	Key  string `json:"key"`
	// CanPick: it may be sent (picking it off always may be).
	CanPick bool `json:"can_pick"`
	// CanResolve: a reply that may resolve its thread too.
	CanResolve bool `json:"can_resolve,omitempty"`
}

// WebChoiceReviewer is one reviewer who may be asked (or not).
type WebChoiceReviewer struct {
	Key      string        `json:"key"`
	Name     termsafe.Text `json:"name"`
	Team     bool          `json:"team,omitempty"`
	Source   string        `json:"source"`
	Selected bool          `json:"selected"`
	CanPick  bool          `json:"can_pick"`
	Why      termsafe.Text `json:"why,omitempty"`
}

// The keys' prefixes of the picks (app.WebPicks).
const (
	ChoiceLine     = "line:"
	ChoiceBody     = "body:"
	ChoiceReply    = "reply:"
	ChoiceResolve  = "resolve:"
	ChoiceReviewer = "rv:"
)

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

// WebScreenOf writes one screen for the browser: as ApprovalOfLinked writes it, showing only the
// threads visible lists, and with its GitHub values. A screen that does not open has
// none.
func WebScreenOf(in ApprovalScreenIn, visible map[string]bool) WebScreen {
	w := WebScreen{ApprovalScreen: screenOf(in, visible)}
	if w.Push != nil {
		// The page does not draw the plans, and an approval is bound to all the screen has: one
		// changed must not drop it for what the user cannot see.
		for i := range w.Push.Commits {
			w.Push.Commits[i].Plans = nil
		}
	}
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
	if pv := in.Align; pv != nil {
		w.Align = webAlign(pv)
		return w
	}
	w.Choices = choicesOf(in, visible, len(w.Sends))
	g := &WebGitHub{}
	switch {
	case in.Respond != nil:
		pv := in.Respond
		g.GitHubOID, g.Unshown, g.PendingReview = code(pv.GitHubOID), max(pv.Unshown, 0), webPending(pv.PendingReview)
	case in.Merge != nil:
		pv := in.Merge
		g.Head, g.Base, g.HeadOID = vis(pv.Head), vis(pv.Base), code(pv.HeadOID)
		if pv.Stack != nil {
			break // the rest is each layer's (WebChoices.Stack)
		}
		for _, a := range pv.Approvers {
			if len(g.Approvers) == maxApprovalNotes {
				break
			}
			g.Approvers = append(g.Approvers, vis(a))
		}
		g.ReviewDecision, g.ChecksState, g.MergeState, g.Mergeable = code(pv.ReviewDecision), code(pv.ChecksState),
			code(pv.MergeState), code(pv.Mergeable)
		g.FailedChecks = notes(textStrings(pv.FailedChecks))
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

// choicesOf is what may be picked on screen in: the rows of sends[] as screenOf writes
// them (the same order, the threads not visible left out), of the first sent places only.
func choicesOf(in ApprovalScreenIn, visible map[string]bool, sent int) *WebChoices {
	c := &WebChoices{}
	at := 0 // the place in sends[]
	item := func(key, id string, canPick, canResolve bool) {
		if at < sent && id != "" {
			c.Items = append(c.Items, WebChoiceItem{Send: at, Key: key + code(id), CanPick: canPick, CanResolve: canResolve})
		}
		at++
	}
	threads := func(replies, resolves []RespondItem, blocked func(RespondItem) bool) {
		for _, r := range replies {
			if visible[r.ThreadID] {
				item(ChoiceReply, r.ThreadID, r.CanSend && !blocked(r),
					r.CanSend && r.CanResolve && r.Mine && r.Kind == string(outbox.KindReply))
			}
		}
		for _, r := range resolves {
			if visible[r.ThreadID] {
				item(ChoiceResolve, r.ThreadID, r.CanSend, false)
			}
		}
	}
	switch {
	case in.Publish != nil:
		pv := in.Publish
		if pv.Stack != nil {
			c.Publish = webPublishStack(pv.Stack, visible)
			break
		}
		c.Draft = new(pv.Draft)
		if pv.TaskLink != "" {
			c.Task = new(!pv.TaskOff)
		}
		for _, r := range pv.Reviewers {
			if r.ID != "" {
				c.Reviewers = append(c.Reviewers, WebChoiceReviewer{Key: ChoiceReviewer + code(r.ID), Name: vis(r.Name), Team: r.Team,
					Source: oneOf(r.Source, false, reviewerSource...), Selected: r.Selected, CanPick: r.CanPick(),
					Why: clipText(r.Why, maxApprovalNote)})
			}
		}
	case in.Respond != nil:
		pv := in.Respond
		c.SendModes = []string{SendSubmit, SendPending}
		if pv.Push {
			at++
		}
		threads(pv.Replies, pv.Resolves, pv.BlockedBody)
		for _, r := range pv.Reviewers {
			if r.ID == "" {
				continue
			}
			src := r.Source
			if src == "" {
				src = SourceReviewed
			}
			c.Reviewers = append(c.Reviewers, WebChoiceReviewer{Key: ChoiceReviewer + code(r.ID), Name: vis(r.Login), Team: r.Team,
				Source: oneOf(src, false, reviewerSource...), Selected: r.Selected, CanPick: r.CanPick(), Why: note(r.Why)})
		}
	case in.Merge != nil:
		for _, m := range []string{outbox.MethodMerge, outbox.MethodSquash, outbox.MethodRebase} {
			if in.Merge.Allows(m) {
				c.Methods = append(c.Methods, m)
			}
		}
		c.Cleanup, c.CleanupUnread = webCleanup(in.Merge.Cleanup)
		c.Stack = webStack(in.Merge.Stack)
	case in.Review != nil:
		pv := in.Review
		c.Events = []string{ReviewComment, ReviewRequestChanges, ReviewApprove}
		c.SendModes = []string{SendSubmit, SendPending}
		for _, l := range pv.Lines {
			if visible[l.ThreadID] {
				item(ChoiceLine, l.ThreadID, l.CanSend && !pv.LinesBlocked(), false)
			}
		}
		if b := pv.Body; b != nil && visible[b.ThreadID] {
			item(ChoiceBody, b.ThreadID, b.CanSend && !pv.BodyBlocked(), false)
		}
		threads(pv.Replies, pv.Resolves, func(RespondItem) bool { return false })
	default:
		return nil
	}
	return c
}

var tWithWorktree = i18n.New("worktree を残すので、ブランチも残します", "it stays with its worktree")

// webCleanup is the plan p for the browser: what is selected is what an approval of the
// screen signs (CleanupPlan.Chosen).
func webCleanup(p *CleanupPlan) (out []WebChoiceCleanup, unread termsafe.Text) {
	if p == nil {
		return nil, ""
	}
	for i, it := range p.Items {
		if it.Layer > p.In {
			continue // of a layer that stays
		}
		w := WebChoiceCleanup{Key: string(it.Step), Number: it.Number, Branch: vis(it.Branch), None: it.None}
		if !it.None {
			if it.Path != "" {
				w.Place = it.Shown
			}
			w.Selected, w.CanPick, w.Why = p.Chosen(i), p.Selectable(i), it.Why
			if w.Why == "" && it.Can && p.WithWorktree(i) {
				w.Why = termsafe.TextOf(tWithWorktree.In(i18n.Default()))
			}
			w.Ignored, w.IgnoredNames = it.Ignored.Count, it.Names
			w.URL, w.Runs, w.MoreRuns = it.URL, it.Runs, it.MoreRuns
		}
		out = append(out, w)
	}
	return out, p.Unread
}

// webStack is the stack s for the browser.
func webStack(s *MergeStack) *WebStack {
	if s == nil {
		return nil
	}
	out := &WebStack{Number: s.Number, Merging: s.Merging, Max: s.Max, Layers: []WebStackLayer{}}
	for i, x := range s.Layers {
		w := WebStackLayer{Number: x.Number, Title: clipText(x.Title, maxApprovalText), Author: vis(x.Author.String()),
			Head: vis(x.Head.String()), HeadOID: code(x.HeadOID), In: i < s.Merging, ReviewDecision: code(x.ReviewDecision),
			ChecksState: code(x.ChecksState), FailedChecks: notes(textStrings(x.FailedChecks)), Warnings: notes(textStrings(x.Warnings)),
			Reapprove: x.Reapprove, Threads: x.Threads, Open: x.Open, Why: clipText(x.Why, maxApprovalNote)}
		for _, a := range x.Approvers {
			if len(w.Approvers) == maxApprovalNotes {
				break
			}
			w.Approvers = append(w.Approvers, vis(a))
		}
		out.Layers = append(out.Layers, w)
	}
	return out
}

// webPublishStack is the stack s for the browser, each layer with its own screen.
func webPublishStack(s *PublishStack, visible map[string]bool) *WebPublishStack {
	out := &WebPublishStack{Layers: []WebPublishLayer{}, Under: []WebPublishUnder{}, Trunk: vis(s.Trunk), Stack: s.Stack && s.CanStack,
		CanStack: s.CanStack, Why: clipText(s.Why, maxApprovalNote), AddTo: s.AddTo, Size: s.Size}
	for _, x := range s.Layers {
		x.Stack = nil
		out.Layers = append(out.Layers, WebPublishLayer{Change: code(x.ChangeID), Head: vis(x.Head),
			Screen: WebScreenOf(ApprovalScreenIn{Kind: ScreenPublish, Publish: &x}, visible)})
	}
	for _, x := range s.Under {
		out.Under = append(out.Under, WebPublishUnder{Number: x.Number, Head: vis(x.Head), Mine: x.Mine})
	}
	for _, x := range s.With {
		out.With = append(out.With, x.Number)
	}
	if s.Advice.Choice != "" {
		out.Advice = &WebStackAdvice{Choice: oneOf(s.Advice.Choice, false, review.StackAdd, review.StackNew, review.StackNone),
			Why: clipText(s.Advice.Why, maxApprovalNote), Kept: s.Advice.Kept}
	}
	return out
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
