package readmodel

import (
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/termsafe"
)

// RespondPreview is what the confirmation screen to respond shows (openspec/changes/archive/
// 2026-12-04-review-response design.md 5.4): GitHub's values as the sync made when it opened read
// them (kept in memory: the store's copy is not what is approved, 6.2), what is pushed,
// and the replies, resolves and review requests to send. The screen changes only the
// Selected and Resolve marks; the rest is what the approval is checked against.
type RespondPreview struct {
	ChangeID  string `json:"change_id"`
	Repo      string `json:"repo"` // owner/name
	Owner     string `json:"owner"`
	Name      string `json:"name"`
	Number    int    `json:"number"`
	PRNodeID  string `json:"pr_node_id"`
	Viewer    string `json:"viewer"`
	ViewerID  string `json:"viewer_id"`
	Remote    string `json:"remote"`
	PushURL   string `json:"push_url"`
	Head      string `json:"head"`       // the head branch
	LocalOID  string `json:"local_oid"`  // refs/heads/<head>
	GitHubOID string `json:"github_oid"` // GitHub's branch (ls-remote)
	// Push: the local head is ahead of GitHub's, and is pushed first (it cannot be left
	// out: the replies link to its commits).
	Push         bool              `json:"push"`
	Commits      []PublishCommit   `json:"commits"`
	Unreviewed   int               `json:"unreviewed"`
	UnreviewedOf string            `json:"unreviewed_of"`
	PushRuns     []PushRun         `json:"push_runs"`
	MorePushRuns int               `json:"more_push_runs,omitempty"`
	PushRunsOf   string            `json:"push_runs_digest"`
	Replies      []RespondItem     `json:"replies"`  // replies and the conversation's comment
	Resolves     []RespondItem     `json:"resolves"` // resolves without a reply
	Reviewers    []RespondReviewer `json:"reviewers"`
	Warnings     []string          `json:"warnings"`
	Reapprove    bool              `json:"reapprove"`
	// Unshown counts the drafts and resolves left out for a thread GitHub does not have in
	// this pull request (its node id was not read there).
	Unshown int `json:"unshown,omitempty"`
	// LineMemos counts the new line comments of one's own pull request: local memos this
	// change cannot send (openspec/changes/archive/2026-12-17-tui-redesign design-send.md 1.2, decision 7 A).
	LineMemos int `json:"line_memos,omitempty"`
	// SendMode is how the approval sends the replies (openspec/changes/archive/2026-12-06-review-others
	// design-pending.md 1 章): SendSubmit at once, SendPending stacked on the viewer's
	// pending review. The settings' at first; the screen's p changes it.
	SendMode string `json:"send_mode"`
	// PendingReview is the viewer's pending review GitHub had when the screen opened (nil:
	// none, one is made).
	PendingReview *RespondPending `json:"pending_review,omitempty"`
	// Fix is the accepted fix (@f) the push sends (openspec/changes/archive/2026-12-17-tui-redesign
	// design-send.md 2.3, R6-1c): LocalOID is then its commit, not the local branch's.
	Fix *RespondFix `json:"fix,omitempty"`
}

// RespondFix is the accepted fix the push of the confirmation to respond sends.
type RespondFix struct {
	Request  string        `json:"request"`
	Worktree termsafe.Text `json:"worktree"`
	Branch   string        `json:"branch"`
	HeadOID  string        `json:"head_oid"` // the head it was asked on (GitHub's head now)
	OID      string        `json:"oid"`      // its commit
	Files    []FixFile     `json:"files"`
	Warns    []FixWarn     `json:"warns"`
	// DiffBytes is the size of its diff.
	DiffBytes int `json:"diff_bytes"`
	// Dirty: the worktree has changes not committed (only the commit is pushed).
	Dirty bool `json:"dirty,omitempty"`
	// Unchecked says why the worktree could not be looked at for changes not committed
	// (its settings changed): "" when it was.
	Unchecked termsafe.Text `json:"unchecked,omitempty"`
	// Note is the agent's own word on the fix (its tests, say): not checked by yugao.
	Note termsafe.Text `json:"note,omitempty"`
}

// FixFile is a file a fix changes.
type FixFile struct {
	Path    termsafe.Text `json:"path"`
	Status  string        `json:"status"`
	Added   int           `json:"added"`
	Deleted int           `json:"deleted"`
	Binary  bool          `json:"binary,omitempty"`
}

// FixWarn is a mark (⚠) on a file of a fix: why is github, gitmodules, gitattributes,
// gitignore, symlink, exec, binary, large or submodule.
type FixWarn struct {
	Path termsafe.Text `json:"path"`
	Why  string        `json:"why"`
}

// FixOf is fix f as the confirmation shows it.
func FixOf(req review.Request, info review.FixInfo, path string, dirty bool, unchecked error) *RespondFix {
	out := &RespondFix{Request: req.ID, Worktree: termsafe.PathText(path), HeadOID: info.Head, OID: info.OID,
		Files: []FixFile{}, Warns: []FixWarn{}, DiffBytes: info.DiffBytes, Dirty: dirty, Note: termsafe.TextOf(req.ResultNote)}
	for _, x := range info.Files {
		out.Files = append(out.Files, FixFile{Path: termsafe.PathText(x.Path), Status: termsafe.Visible(x.Status), Added: x.Added,
			Deleted: x.Deleted, Binary: x.Binary})
	}
	for _, w := range info.Warns {
		out.Warns = append(out.Warns, FixWarn{Path: termsafe.PathText(w.Path), Why: string(w.Why)})
	}
	if unchecked != nil {
		out.Unchecked = MessageText(i18n.Default(), unchecked)
	}
	return out
}

// The send modes of RespondPreview.SendMode.
const (
	SendSubmit  = "submit"
	SendPending = "pending"
)

// IsPending reports whether the screen stacks the replies on the pending review.
func (p RespondPreview) IsPending() bool { return p.SendMode == SendPending }

// BodyBlocked reports whether the conversation's reply cannot be sent: stacked, on a
// pending review there already (design-pending.md 4 章). A body goes only with the pending
// review yugao makes: GitHub refuses to put one on a pending review made without one, and
// one there is someone's writing.
func (p RespondPreview) BodyBlocked() bool {
	return p.IsPending() && p.PendingReview != nil
}

// BlockedBody reports whether reply r is the conversation's, which cannot be stacked on a
// pending review there already (BodyWhy says why). The TUI and the Web screen use it.
func (p RespondPreview) BlockedBody(r RespondItem) bool {
	return r.Kind == string(outbox.KindComment) && p.BodyBlocked()
}

// UnpickBlocked puts out the conversation's reply that cannot be stacked. Calling it again
// changes nothing.
func (p *RespondPreview) UnpickBlocked() {
	for i := range p.Replies {
		if p.BlockedBody(p.Replies[i]) {
			p.Replies[i].Selected = false
		}
	}
}

// BodyWhy is why the body cannot be stacked ("" when it can).
func (p RespondPreview) BodyWhy() string {
	if !p.BodyBlocked() {
		return ""
	}
	return PendingBodyWhy(p.PendingReview)
}

// PendingBodyWhy is why a body cannot be stacked on pending review pr, there already.
func PendingBodyWhy(pr *RespondPending) string {
	if pr != nil && pr.HasBody {
		return tPendingHasBody.In(i18n.Default())
	}
	return outbox.ErrPendingNoBody.In(i18n.Default())
}

// MsgPendingHasBody is, in Japanese, why a body cannot be stacked on a pending review whose
// body is not empty (PendingBodyWhy writes it in i18n.Default()). It is kept for the tests,
// which run in Japanese.
var MsgPendingHasBody = tPendingHasBody.In(i18n.Ja)

// SubmitBlocked reports whether the replies cannot be sent at once: the viewer has a pending
// review, and GitHub adds a reply sent without a review's id to it (the reply would wait for
// the Submit, unseen). Only when a reply to a review thread is picked: a comment, a resolve
// and a review request do not go to the review.
func (p RespondPreview) SubmitBlocked() bool {
	if p.IsPending() || p.PendingReview == nil {
		return false
	}
	for _, r := range p.Replies {
		if r.Selected && r.Kind == string(outbox.KindReply) {
			return true
		}
	}
	return false
}

// RespondPending is the viewer's pending review on the screen.
type RespondPending struct {
	NodeID    string `json:"node_id"`
	CommitOID string `json:"commit_oid,omitempty"`
	Comments  int    `json:"comments"`
	HasBody   bool   `json:"has_body"`
}

// RespondItem is one reply (or the conversation's comment), or one resolve without a reply.
type RespondItem struct {
	ThreadID string `json:"thread_id"`
	NodeID   string `json:"node_id,omitempty"` // the review thread's on GitHub ("" for the conversation)
	Kind     string `json:"kind"`              // reply_thread, comment_pr, resolve_thread
	Label    string `json:"label"`             // "a.go:2 (octocat)", "会話 (octocat)"
	ReplyID  string `json:"reply_id,omitempty"`
	// WrittenBy is who wrote the draft last; AuthorKind user or agent.
	WrittenBy  string `json:"written_by,omitempty"`
	AuthorKind string `json:"author_kind,omitempty"`
	// Body is what is sent but the marker: the draft and the links to the fix commits.
	Body string `json:"body,omitempty"`
	// Hidden are the parts GitHub does not show, and the images it fetches from elsewhere.
	Hidden     []string `json:"hidden,omitempty"`
	CanSend    bool     `json:"can_send"`
	Why        string   `json:"why,omitempty"` // why it cannot be sent
	Selected   bool     `json:"selected"`
	CanResolve bool     `json:"can_resolve"`
	Resolve    bool     `json:"resolve"` // a reply's: resolve the thread too
	// Mine: the viewer started the thread, as GitHub's reading says (only then is it
	// resolved; the others' are resolved by who started them).
	Mine bool `json:"mine"`
	// Memo: a reply's draft is a local memo (left out at a past approval, design-send.md
	// 1.2); Proposal: an agent's draft not taken yet. Neither is selected at first.
	Memo     bool `json:"memo,omitempty"`
	Proposal bool `json:"proposal,omitempty"`
}

// RespondReviewer is one user or team who may be asked to review (again): the pull
// request's reviewers, and the agent's proposals, the settings' names and those typed on
// the screen (openspec/changes/archive/2026-12-05-request-reviewers design.md 2.2).
type RespondReviewer struct {
	ID       string `json:"id"`
	Login    string `json:"login"` // a team's "<org>/<slug>"
	Team     bool   `json:"team,omitempty"`
	Source   string `json:"source,omitempty"` // "" for one who reviewed, else Source*
	State    string `json:"state"`            // their latest review's
	Selected bool   `json:"selected"`
	Left     int    `json:"left"` // their threads not answered by this approval
	// Requested: GitHub asks them already (shown, not picked).
	Requested bool `json:"requested,omitempty"`
	// Why it cannot be picked ("" when it can).
	Why string `json:"why,omitempty"`
}

// CanPick reports whether r may be picked.
func (r RespondReviewer) CanPick() bool { return r.ID != "" && r.Why == "" && !r.Requested }

// Ops counts the operations the approval sends besides the push.
func (p RespondPreview) Ops() int {
	n := 0
	for _, r := range p.Replies {
		if r.Selected {
			n++
			if r.Resolve {
				n++
			}
		}
	}
	for _, r := range p.Resolves {
		if r.Selected {
			n++
		}
	}
	for _, r := range p.Reviewers {
		if r.Selected {
			n++
			break
		}
	}
	return n
}
