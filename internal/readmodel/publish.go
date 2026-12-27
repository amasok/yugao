package readmodel

import (
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/termsafe"
)

// PublishCommit is a commit the push sends. Unreviewed: it came after the head the agent
// last asked the user to review.
type PublishCommit struct {
	OID        string        `json:"oid"`
	Subject    termsafe.Text `json:"subject"`
	Unreviewed bool          `json:"unreviewed"`
	// Plans are the accepted plans the commit was linked as a fix after (the screen to
	// publish only). Only shown: they are in no approval's fingerprint.
	Plans []CommitPlan `json:"plans,omitempty"`
}

// CommitPlan is an accepted plan a commit was linked as a fix after: its thread and its
// version, which counts within the thread (openspec/changes/local-canvas design-publish.md
// 1.1).
type CommitPlan struct {
	Thread  string `json:"thread"`
	Version int    `json:"version"`
}

// PublishPreview is what the confirmation screen shows (design.md 3.7): the values the
// user approves, and what to know before.
type PublishPreview struct {
	ChangeID   string          `json:"change_id"`
	Repo       termsafe.Text   `json:"repo"` // owner/name
	RepoID     string          `json:"repo_id"`
	Viewer     termsafe.Text   `json:"viewer"` // login
	ViewerID   string          `json:"viewer_id"`
	Remote     termsafe.Text   `json:"remote"`
	PushURL    termsafe.Text   `json:"push_url"`
	RemoteHas  bool            `json:"remote_has_branch"` // the head branch is on the remote (the push moves it on)
	RemoteOID  string          `json:"remote_oid,omitempty"`
	Base       termsafe.Text   `json:"base"`
	BaseOID    string          `json:"base_oid"` // refs/remotes/<remote>/<base>
	BaseRef    termsafe.Text   `json:"base_ref"` // <remote>/<base>
	Head       termsafe.Text   `json:"head"`
	HeadOID    string          `json:"head_oid"`
	Title      termsafe.Text   `json:"title"`
	Body       termsafe.Text   `json:"body"`
	Draft      bool            `json:"draft"`
	Commits    []PublishCommit `json:"commits"`
	Unresolved int             `json:"unresolved"`
	// Local is how many local threads (and their talks with the agent) stay off the pull
	// request, resolved or not (openspec/changes/archive/2026-12-22-review-layout design-local.md 7 章). The
	// screens' only.
	Local int `json:"-"`
	// BodyThreads is how many threads about the title or the body are not resolved (#253,
	// openspec/changes/archive/2026-12-23-body-threads design-screens.md 4 章): only told on the screens, never
	// in what is approved.
	BodyThreads  int             `json:"-"`
	Unreviewed   int             `json:"unreviewed"`
	UnreviewedOf string          `json:"unreviewed_of"` // the head last asked to review (or the start)
	Warnings     []termsafe.Text `json:"warnings"`      // the base's, and what else to know
	Reapprove    bool            `json:"reapprove"`
	Changed      []termsafe.Text `json:"changed,omitempty"` // what changed since the approval approved again
	PushRuns     []PushRun       `json:"push_runs"`         // what runs on push (design.md 7.5)
	MorePushRuns int             `json:"more_push_runs,omitempty"`
	PushRunsOf   string          `json:"push_runs_digest"` // the digest of all of them (raw), for the approval

	// The Asana task's link (openspec/changes/archive/2026-12-05-asana-task-linkdesign.md 4〜6 章): the link
	// that may be put at the body's end (yugao made it of a gid), where it was read, the
	// body with it, and TaskOff when it is left out to begin with (approving again an
	// approval that had none). TaskNote says why there is no link ("" with no TaskLink: no
	// line is shown).
	TaskLink     string        `json:"task_link,omitempty"` // outbox.TaskURL of a gid's digits: what the approval compares
	TaskFrom     termsafe.Text `json:"task_from,omitempty"`
	TaskNote     string        `json:"task_note,omitempty"` // yugao's own words only
	TaskOff      bool          `json:"task_off,omitempty"`
	BodyWithTask termsafe.Text `json:"body_with_task,omitempty"`

	// Reviewers are who may be asked to review once the pull request is made
	// (openspec/changes/archive/2026-12-05-request-reviewers design.md 2.2・9.1): the agent's proposals, the
	// settings' names and those typed on the screen, looked up on GitHub.
	Reviewers []PublishReviewer `json:"reviewers"`

	// Stack is set when layers under this one have no pull request yet and are published
	// with it (openspec/changes/archive/2026-12-25-stacked-prs design-github.md 4 章): what is approved is then
	// Stack's, and this screen's own values are those its top layer was opened with.
	Stack *PublishStack `json:"-"`
}

// PublishStack is what several layers are published with, by one approval. The screen changes
// the choices of Layers (each its own), and Stack.
type PublishStack struct {
	// Layers are the pull requests to make, from the bottom, the last the screen's change.
	// Of those above the bottom, BaseRef is the branch of the one below.
	Layers []PublishPreview
	// Under are the layers with a pull request already, from the one right under the bottom
	// down, and Trunk the branch under them all.
	Under []PublishUnder
	Trunk termsafe.Text
	// Stack: they are put in a stack of GitHub's. CanStack is whether they may be, and Why
	// why not. AddTo is the number of the stack they go on top of (0: a new one), With the
	// pull requests there already they go with, from the bottom (AddTo: its top one), and
	// Size how many the stack has then.
	Stack, CanStack bool
	Why             termsafe.Text
	AddTo           int
	With            []PublishWith
	Size            int
	// Advice is what came of an agent's proposal of the stack: words beside the choice, no
	// part of what is approved.
	Advice StackAdvice
	// Unread is, of the browser's screen, what kept GitHub's stack from being read, for the
	// server's log only: with nothing in it GitHub or the system wrote ("": it was read).
	Unread termsafe.Text
}

// StackLeft is a publishing of layers that stopped (SendResult.StackLeft): the changes it is
// of, why, and whether reviewers are not asked yet. Pending: the next send goes on with it by
// itself; else it waits for the user. Making: it stopped before its pull requests were all
// made; else only its stack is left.
type StackLeft struct {
	Changes []string
	Why     string
	Unasked bool
	Pending bool
	Making  bool
}

// StackAdvice is an agent's proposal of the stack on a screen
// (openspec/changes/archive/2026-12-26-stack-add-one design-agent.md 3 章).
type StackAdvice struct {
	Choice string // review.StackAdd | StackNew | StackNone ("": there is none)
	// Why it does not fit what is there now ("": it does). Kept: it fits, but the choice the
	// user made at the approval before stays.
	Why  termsafe.Text
	Kept bool
}

// Used reports whether the choice at first is the proposal's.
func (a StackAdvice) Used() bool { return a.Choice != "" && a.Why == "" && !a.Kept }

// ProposedStack is an agent's proposal of the stack as get_review and review show have it
// (design-agent.md 2.1): nothing is sent, and the user approves.
type ProposedStack struct {
	Choice string        `json:"choice"`
	Base   termsafe.Text `json:"base"` // the change's base when it was put
	By     termsafe.Text `json:"by"`
	At     time.Time     `json:"at"`
}

// FromStackProposal shows p.
func FromStackProposal(p review.StackProposal) *ProposedStack {
	return &ProposedStack{Choice: oneOf(p.Choice, false, review.StackAdd, review.StackNew, review.StackNone),
		Base: termsafe.TextOf(p.BaseBranch), By: vis(string(p.ProposedBy)), At: p.ProposedAt.UTC()}
}

// PublishUnder is a layer with a pull request under those to publish.
type PublishUnder struct {
	Number int
	Head   termsafe.Text
	Mine   bool
}

// PublishWith is a pull request there already that a stack is made with.
type PublishWith struct {
	Number int
	NodeID string
	Head   termsafe.Text
}

// Clone is s with its own copies of what a screen changes (nil for nil).
func (s *PublishStack) Clone() *PublishStack {
	if s == nil {
		return nil
	}
	out := *s
	out.Layers = slices.Clone(s.Layers)
	for i := range out.Layers {
		out.Layers[i].Reviewers = slices.Clone(out.Layers[i].Reviewers)
	}
	return &out
}

// Where a reviewer on a confirmation screen comes from (openspec/changes/archive/2026-12-05-request-reviewers
// design.md 2.2).
const (
	SourceAgent    = "agent"    // the agent's proposals (picked to begin with)
	SourceSettings = "settings" // [review] reviewers (not picked to begin with)
	SourceTyped    = "typed"    // typed on the screen (+)
	SourceEarlier  = "earlier"  // the request of the approval being approved again
)

// PublishReviewer is one user or team who may be asked to review: GitHub's node id and
// name (a login, or "<org>/<slug>"), or why it cannot be asked.
type PublishReviewer struct {
	ID       string        `json:"id,omitempty"`
	Name     termsafe.Text `json:"name"`
	Team     bool          `json:"team,omitempty"`
	Source   string        `json:"source"`
	Selected bool          `json:"selected"`
	// Why it cannot be picked ("" when it can).
	Why termsafe.Text `json:"why,omitempty"`
}

// CanPick reports whether r may be picked.
func (r PublishReviewer) CanPick() bool { return r.ID != "" && r.Why == "" }

// PushRun is a hook or a git setting that runs, or changes where git sends, on push.
type PushRun struct {
	Kind   string        `json:"kind"` // hook, config
	Name   termsafe.Text `json:"name"`
	Value  termsafe.Text `json:"value"` // hidden for a setting that may hold a secret
	Hidden bool          `json:"hidden,omitempty"`
	Scope  string        `json:"scope,omitempty"`
	Origin termsafe.Text `json:"origin,omitempty"`
	InRepo bool          `json:"in_repo"` // set in the repository (a sandboxed agent can change it)
	// Usual is a value every clone has (the push remote's url as the push URL, its default
	// fetch refspec) or an include set outside the repository: shown, not marked. Only how
	// it is shown: it stays in the list and its digest (design.md 3.7).
	Usual bool `json:"usual,omitempty"`
	// Command is a hook, or a setting that names a command git may run on push.
	Command bool `json:"command,omitempty"`
}

// MaxPushRuns and MaxPushRunText bound what the confirmation screen shows of them.
const (
	MaxPushRuns    = 200
	MaxPushRunText = 200
)

// FromPushRuns are runs as the screen shows them: terminal-safe, cut, the home folder as
// ~, the values of settings that may hold a secret hidden; and how many more there are.
// remote and pushURL are the push's remote and URL (for Usual). Those set in the
// repository (which a sandboxed agent can write) and not usual come first, so that the
// others cannot push them off the screen, and the usual ones last. (More than MaxPushRuns
// cannot be approved.)
func FromPushRuns(runs []outbox.PushRun, home, remote, pushURL string) ([]PushRun, int) {
	runs = slices.Clone(runs)
	rank := func(r outbox.PushRun) int {
		switch {
		case usualRun(r, remote, pushURL):
			return 2
		case r.InRepo:
			return 0
		}
		return 1
	}
	slices.SortStableFunc(runs, func(a, b outbox.PushRun) int { return rank(a) - rank(b) })
	out := []PushRun{}
	for i, r := range runs {
		if i == MaxPushRuns {
			return out, len(runs) - MaxPushRuns
		}
		p := fromPushRun(r, home)
		p.Usual = usualRun(r, remote, pushURL)
		p.Command = r.Kind == outbox.RunHook || (r.Kind == outbox.RunConfig && commandKeyRE.MatchString(r.Name))
		out = append(out, p)
	}
	return out, 0
}

// OnlyUsualRuns reports whether every one of runs is usual (PushRun.Usual): what a push to
// remote at pushURL runs need not be looked at.
func OnlyUsualRuns(runs []outbox.PushRun, remote, pushURL string) bool {
	return !slices.ContainsFunc(runs, func(r outbox.PushRun) bool { return !usualRun(r, remote, pushURL) })
}

// fromPushRun is r as a screen shows it: terminal-safe, cut, the home folder as ~, the
// value of a setting that may hold a secret hidden.
func fromPushRun(r outbox.PushRun, home string) PushRun {
	// The user and password are hidden in what is shown (after termsafe), so that a control
	// character in the middle of them cannot end the match and leave the rest shown (#62).
	value := noUserinfo(termsafe.Visible(r.Value))
	if r.Kind == outbox.RunConfig && proxyKeyRE.MatchString(r.Name) {
		value = noProxyUserinfo(termsafe.Visible(r.Value))
	}
	// Visible again after hiding: it changes nothing (only "***" was put in), and makes it a Text.
	p := PushRun{Kind: r.Kind, Name: termsafe.VisibleText(noUserinfo(termsafe.Visible(tilde(r.Name, home)))).Clip(MaxPushRunText),
		Value: termsafe.VisibleText(value).Clip(MaxPushRunText), Scope: termsafe.Visible(r.Scope),
		Origin: termsafe.VisibleText(noUserinfo(termsafe.Visible(tilde(r.Origin, home)))).Clip(MaxPushRunText), InRepo: r.InRepo}
	if r.Kind == outbox.RunConfig && secretKey(r.Name) {
		p.Value, p.Hidden = "", true
	}
	return p
}

// usualRun reports whether r is a setting every clone has, or one the user set outside the
// repository only to read other files (include.*, includeIf.*: what those files set is
// listed on its own, with where): the push remote's url when it is the push URL shown at
// the top, and its default fetch refspec. Anything else in the repository is not usual.
func usualRun(r outbox.PushRun, remote, pushURL string) bool {
	if r.Kind != outbox.RunConfig {
		return false
	}
	lower := strings.ToLower(r.Name)
	if !r.InRepo && (strings.HasPrefix(lower, "include.") || strings.HasPrefix(lower, "includeif.")) {
		return true
	}
	if remote == "" {
		return false
	}
	switch r.Name {
	case "remote." + remote + ".url":
		return pushURL != "" && r.Value == pushURL
	case "remote." + remote + ".fetch":
		return r.Value == "+refs/heads/*:refs/remotes/"+remote+"/*"
	}
	return false
}

// commandKeyRE matches the settings that name a command git may run on push (a hook is
// always one).
var commandKeyRE = regexp.MustCompile(`(?i)^(core\.(sshcommand|askpass|gitproxy|hookspath)|credential\.(.*\.)?helper|gpg\.(.*\.)?program|gpg\.ssh\.defaultkeycommand|hook\..*|remote\..*\.(receivepack|uploadpack|vcs)|protocol\.(.*\.)?allow)$`)

// userinfoRE is the user (and password or token) of a URL: scheme://user:token@host. Up to
// the last @ before a space: a password with an @ or a / in it is hidden whole, at the cost
// of hiding a path with an @ in it too.
var userinfoRE = regexp.MustCompile(`(?i)([a-z][a-z0-9+.-]*://)[^\s]*@`)

// noUserinfo is s with the user and password of every URL in it hidden (a setting's name
// has a URL in it: url.<base>.insteadOf, credential.<url>.helper).
func noUserinfo(s string) string { return userinfoRE.ReplaceAllString(s, "${1}***@") }

// proxyKeyRE matches the settings whose value is a proxy (http.proxy, http.<url>.proxy,
// remote.<name>.proxy). git reads one without a scheme as http://, so
// user:password@proxy:8080 and token@proxy:8080 carry a user and a password (#62).
var proxyKeyRE = regexp.MustCompile(`(?i)^(https?\.(.*\.)?|remote\..*\.)proxy$`)

// noProxyUserinfo is a proxy's value with everything from after its scheme (or its start)
// to its last @ hidden: the whole value is one URL, spaces and tabs in it too, and hiding
// too much of a proxy costs nothing.
func noProxyUserinfo(v string) string {
	start := 0
	if i := strings.Index(v, "://"); i >= 0 {
		start = i + 3
	}
	at := strings.LastIndex(v[start:], "@")
	if at < 0 {
		return v
	}
	return v[:start] + "***" + v[start+at:]
}

func secretKey(k string) bool {
	k = strings.ToLower(k)
	for _, s := range []string{"extraheader", "password", "token", "secret", "cookie", "authorization"} {
		if strings.Contains(k, s) {
			return true
		}
	}
	return false
}

func tilde(p, home string) string {
	if home != "" && (p == home || strings.HasPrefix(p, home+string(filepath.Separator))) {
		return "~" + p[len(home):]
	}
	return p
}

// PublishOp is one operation of a change's latest approval, as the overview shows it.
type PublishOp struct {
	ID       string        `json:"id"`
	Approval string        `json:"approval_kind"` // publish_pr, respond_pr
	Kind     string        `json:"kind"`
	State    string        `json:"state"`
	Verify   bool          `json:"verify"`
	Attempts int           `json:"attempts"`
	Message  termsafe.Text `json:"message,omitempty"`
	Warning  termsafe.Text `json:"warning,omitempty"`
	PRNumber int           `json:"pr_number,omitempty"`
	PRURL    termsafe.Text `json:"pr_url,omitempty"`
	Draft    bool          `json:"draft,omitempty"`
	// Reviewers are who a review request asks (logins and "<org>/<slug>").
	Reviewers []termsafe.Text `json:"reviewers,omitempty"`
	// Event, Lines and HasBody are what a submit_review sends (openspec/changes/archive/2026-12-23-review-parity
	// design.md 3.4): its event ("" when not one of GitHub's), how many line comments, and
	// whether it has a comment on the whole review. The TUI's, not in JSON.
	Event   string `json:"-"`
	Lines   int    `json:"-"`
	HasBody bool   `json:"-"`
	// Layers is how many pull requests a publish_stack makes. The TUI's, not in JSON.
	Layers int `json:"-"`
	// Unasked are, once those are all made, the reviewers it has not asked yet: given up, it
	// asks them no more. The TUI's, not in JSON.
	Unasked []termsafe.Text `json:"-"`
}

// ReviewSent is what one approval to review another person's pull request sent
// (openspec/changes/archive/2026-12-23-review-parity design.md 3.4).
type ReviewSent struct {
	Event   string // the review's ("" when it was stacked, or not one of GitHub's)
	Body    bool   // a comment on the whole review
	Lines   int    // line comments
	Replies int
	// Resolves are the threads resolved, at once even when the rest was stacked.
	Resolves int
	Stacked  bool // on the viewer's pending review, not submitted
}

// ReviewSentOf counts ops, the operations of an approval to review.
func ReviewSentOf(ops []outbox.Op) ReviewSent {
	var out ReviewSent
	for _, o := range ops {
		switch o.Kind {
		case outbox.KindSubmitReview:
			event, lines, body := submitParts(o)
			out.Event, out.Lines, out.Body = event, out.Lines+lines, out.Body || body
		case outbox.KindPendingReview:
			out.Stacked = true
		case outbox.KindReviewBody:
			out.Body = true
		case outbox.KindReviewThread:
			out.Lines++
		case outbox.KindReply:
			out.Replies++
		case outbox.KindResolve:
			out.Resolves++
		}
	}
	return out
}

// submitParts are the event, the number of line comments and whether there is a body of o, a
// submit_review.
func submitParts(o outbox.Op) (event string, lines int, body bool) {
	if o.Review == nil {
		return "", 0, false
	}
	if outbox.ValidEvent(o.Review.Event) {
		event = o.Review.Event
	}
	return event, len(o.Review.Lines), o.Review.Body != ""
}

// FromOps shows the operations of an approval.
func FromOps(ops []outbox.Op) []PublishOp {
	out := make([]PublishOp, 0, len(ops))
	for _, o := range ops {
		p := PublishOp{ID: o.ID, Approval: string(o.ApprovalKind), Kind: string(o.Kind), State: string(o.State), Verify: o.Verify, Attempts: o.Attempts,
			Message: termsafe.TextOf(o.Result.Message), Warning: termsafe.TextOf(o.Result.Warning),
			PRNumber: o.Result.Number, PRURL: termsafe.TextOf(o.Result.URL)}
		if o.Create != nil {
			p.Draft = o.Create.Draft
		}
		if o.PublishStack != nil {
			p.Layers = len(o.PublishStack.Layers)
			if o.Result.Made >= p.Layers && !o.State.Finished() {
				p.Unasked = termsafe.TextsOf(o.Unasked())
			}
		}
		if o.Kind == outbox.KindSubmitReview {
			p.Event, p.Lines, p.HasBody = submitParts(o)
		}
		for _, n := range outbox.RequestNames(o) {
			p.Reviewers = append(p.Reviewers, termsafe.TextOf(n))
		}
		out = append(out, p)
	}
	return out
}

// PublishMade is a pull request made for a change. InStack: it was put in a stack of GitHub's.
type PublishMade struct {
	ChangeID string
	Number   int
	URL      termsafe.Text
	InStack  bool
}

// SendStop is why what was to be sent of Changes did not go on.
type SendStop struct {
	Changes []string
	Why     string
}

// StopOf is why the send stopped for changes ("": it did not): the first of their own, else
// what cannot be told whose it is.
func (r SendResult) StopOf(changes []string) string {
	for _, s := range r.Stops {
		if slices.ContainsFunc(s.Changes, func(c string) bool { return slices.Contains(changes, c) }) {
			return s.Why
		}
	}
	return r.StoppedElse
}

// SendResult is what one send of the outbox did.
type SendResult struct {
	Sent     int           `json:"sent"`      // operations done
	PRNumber int           `json:"pr_number"` // the pull request made (or found), 0 when none
	PRURL    termsafe.Text `json:"pr_url,omitempty"`
	PRFound  bool          `json:"pr_found,omitempty"` // the pull request was found and linked (an earlier send made it), not made now
	Stopped  string        `json:"stopped,omitempty"`  // why an operation did not go on (held, failed, waiting)
	Busy     bool          `json:"busy,omitempty"`     // another process was sending
	// Responded are the changes whose approval to respond was sent through, and those whose
	// approval to review had only replies and resolves (the TUI syncs them at once).
	Responded []string `json:"responded,omitempty"`
	// PushOnly are those of Responded whose approval only pushed: no reply, resolve nor
	// asking for a review (#329; the TUI's, not in JSON).
	PushOnly []string `json:"-"`
	// Stacked: an approval sent through stacked its replies on the pending review
	// (openspec/changes/archive/2026-12-06-review-others design-pending.md 4 章): they wait for the Submit.
	Stacked bool `json:"stacked,omitempty"`
	// Merged are the changes whose pull request a merge merged (or found merged).
	Merged []string `json:"merged,omitempty"`
	// Published are the pull requests an approval of several layers made, from the bottom, or
	// found and linked (openspec/changes/archive/2026-12-25-stacked-prs design-github.md 4.3; the TUI's and the
	// page's, not in JSON): those made before it stopped too. Stacked by GitHub: InStack.
	Published []PublishMade `json:"-"`
	// InStack is how many pull requests were put in a stack of GitHub's (0: none).
	InStack int `json:"-"`
	// Created are the pull requests an approval of one change alone made, or found and linked
	// (the page's, not in JSON).
	Created []PublishMade `json:"-"`
	// StackLeft are the publishings of layers that stopped, on the way or with only the
	// stack left; Stops are the other operations that did, and those not tried for GitHub or
	// the remote was not reached. StoppedElse is why an operation did not go on whose changes
	// cannot be told, as its rows are not as approved ("": none). The page's, not in JSON.
	StackLeft   []StackLeft `json:"-"`
	Stops       []SendStop  `json:"-"`
	StoppedElse string      `json:"-"`
	// Waiting are the changes of the merges GitHub was asked for and is at still
	// (openspec/changes/archive/2026-12-25-stacked-prs design-github.md 3.3): looked at again by the next send.
	Waiting []string `json:"waiting,omitempty"`
	// Made are the same merges with how they were made (the TUI's, not in JSON).
	Made []MergeMade `json:"-"`
	// Branches are how the deletion of GitHub's branch ended, of the merges that chose it
	// (#258; the TUI's and the page's, not in JSON).
	Branches []CleanupChange `json:"-"`
	// BranchWaits: the deletion of a stack's topmost merged branch waits for a sync to read
	// that GitHub put the pull request above on the stack's base (openspec/changes/archive/
	// 2026-12-25-stacked-prs design-github.md 3.5; the TUI's and the page's, not in JSON).
	BranchWaits bool `json:"-"`
	// Reviewed are the theirs changes whose approval to review, with a review, was sent through (the TUI
	// syncs them at once, openspec/changes/archive/2026-12-06-review-others design-review.md 3.4); Stacked
	// tells when it was stacked on the pending review.
	Reviewed []string `json:"reviewed,omitempty"`
	// Review is what the last of Reviewed sent (the TUI's, not in JSON).
	Review *ReviewSent `json:"-"`
	// Edited are the changes whose pull request's title and body a rewrite rewrote (or
	// found rewritten, openspec/changes/archive/2026-12-15-pr-edit design.md 6.2).
	Edited []string `json:"edited,omitempty"`
	// Artifacts are the artifacts put, or found there already (#387; the TUI's, not in JSON).
	Artifacts []ArtifactPut `json:"-"`
	// RevokeFailed counts the approvals (or operations) done whose revocation could not be
	// written (#231): each is revoked again at the start of a later send. A store in which
	// those owed could not be read counts as one (#239).
	RevokeFailed int `json:"revoke_failed,omitempty"`
	// RevokesNearFull is the list of the revoked near its limit, past which every
	// revocation fails (#239; the TUI's and the web's log, not in JSON).
	RevokesNearFull bool `json:"-"`
}
