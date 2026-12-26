package app

import (
	"context"
	"slices"
	"strings"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// viewOf is a change's threads with their comments, as one viewer sees them: a thread
// whose comments the viewer may not read (only the user's drafts, for an agent) is left
// out, and so are those comments.
type changeView struct {
	change   review.Change
	repo     string
	threads  []review.Thread
	comments map[review.ThreadID][]review.Comment  // all of each thread's, oldest first
	links    map[review.ThreadID][]review.FixLink  // each thread's fix commits, in the order linked
	replies  map[review.ThreadID]*review.GHReply   // each GitHub thread's reply draft not sent
	stacked  map[review.ThreadID]*review.GHReply   // each GitHub thread's latest reply stacked on the pending review
	lost     map[review.ThreadID]*review.GHReply   // each GitHub thread's latest reply stacked and gone with the pending review
	posted   map[review.ThreadID]*review.GHReply   // each thread's latest reply sent (a local line thread's: its line comment)
	viewer   string                                // the pull request's viewer, as the last sync read it
	prState  string                                // the pull request's state, as the last sync read it
	prBase   string                                // the pull request's base on GitHub, as the last sync read it
	link     *review.LinkProposal                  // the live proposal of linking the change (nil: none)
	auto     *readmodel.AutoLinked                 // the link made without asking (nil: none)
	marks    map[review.ThreadID]review.ThreadMark // each thread's marks of the viewer
	prAuthor string                                // the pull request's author (the viewer, on one's own)
	talks    map[review.ThreadID]review.ThreadTalk // each thread's talk with the agent, Local set (every thread's)
	plans    map[review.ThreadID]review.ThreadPlan // each thread's plan (design-thread.md 4 章)
	resolved map[string]string                     // who resolved GitHub's threads, by node id (PRSnapshot.ResolvedBy)
	arrived  map[string]bool                       // the texts of the line drafts sent that GitHub gave back (arrivedLines)
	body     *bodyFollow                           // where the threads about the title and body are now (nil: none)
	// drafts are the marks on each thread's draft (loadDrafts; nil on one's own).
	drafts map[review.ThreadID]draftMarks
	// stack is the stack the change is a layer of, when the reader put it (viewStack,
	// Changes; nil: in none, or not read).
	stack *readmodel.Stack
}

// summary is the change as a list shows it to viewer, with its live link proposal.
func (v *changeView) summary(viewer actor.Actor) readmodel.ChangeSummary {
	out := readmodel.FromChange(v.change, v.repo, v.counts(viewer))
	out.ThreadStates = v.states(viewer)
	if v.link != nil {
		out.LinkProposal = readmodel.FromLinkProposal(*v.link)
	}
	out.AutoLinked = v.auto
	out.BaseMoved = v.baseMoved()
	out.Stack = v.stack
	return out
}

// baseMoved is the change's base GitHub changed (#367; nil when it did not).
func (v *changeView) baseMoved() *readmodel.BaseMoved {
	return readmodel.BaseMovedOf(string(v.change.State), v.prState, v.change.BaseBranch, v.prBase)
}

// side is what the rules of GitHub thread id read besides it (its reply draft, the viewer).
func (v *changeView) side(id review.ThreadID) review.GHSide {
	s := review.GHSide{Reply: v.replies[id], Viewer: v.viewer, Stacked: v.stacked[id], Lost: v.lost[id], Posted: v.posted[id],
		Mark: v.marks[id], PRAuthor: v.prAuthor, Talk: v.talks[id]}
	if p, ok := v.plans[id]; ok {
		s.Plan = &p
	}
	if v.change.IsTheirs() {
		s.Head = v.change.HeadOID
	}
	return s
}

// postedOf is, by thread, the latest reply sent.
func postedOf(rps []review.GHReply) map[review.ThreadID]*review.GHReply {
	out := map[review.ThreadID]*review.GHReply{}
	for i := range rps {
		if rps[i].State == review.ReplyPosted {
			out[rps[i].ThreadID] = &rps[i]
		}
	}
	return out
}

// stackedOf is, by thread, the latest reply sent when it is stacked on the viewer's pending
// review and not submitted, and lost: when it was stacked and the pending review is gone
// (openspec/changes/archive/2026-12-06-review-others design-pending.md 5 章).
func stackedOf(rps []review.GHReply) (stacked, lost map[review.ThreadID]*review.GHReply) {
	latest := map[review.ThreadID]*review.GHReply{}
	for i := range rps {
		if rps[i].State == review.ReplyPosted {
			latest[rps[i].ThreadID] = &rps[i] // in the order made: the latest stays
		}
	}
	stacked, lost = map[review.ThreadID]*review.GHReply{}, map[review.ThreadID]*review.GHReply{}
	for id, r := range latest {
		switch r.OnPending {
		case review.StackedPending:
			stacked[id] = r
		case review.GonePending:
			lost[id] = r
		}
	}
	return stacked, lost
}

// sideOf is what the rules of GitHub thread th of change c read besides it (zero for a
// local thread).
func sideOf(tx ReadTx, c review.Change, th review.Thread) (review.GHSide, error) {
	var side review.GHSide
	marks, err := tx.ThreadMarks(c.ID)
	if err != nil {
		return side, err
	}
	side.Mark = marks[th.ID]
	if side.Talk, err = threadTalk(tx, th, c); err != nil {
		return side, err
	}
	if th.Question {
		return side, nil // no draft and no plan: what an older yugao wrote on it is not read
	}
	if p, ok, err := tx.Plan(th.ID); err != nil {
		return side, err
	} else if ok {
		side.Plan = &p
	}
	if !th.IsGitHub() && !th.IsLineDraftThread(c) && !th.IsOwnLineThread(c) {
		return side, nil
	}
	r, ok, err := tx.LiveReply(th.ID)
	if err != nil {
		return side, err
	}
	if ok {
		side.Reply = &r
	}
	rps, err := tx.RepliesOfChange(c.ID)
	if err != nil {
		return side, err
	}
	stacked, lost := stackedOf(rps)
	side.Stacked, side.Lost, side.Posted = stacked[th.ID], lost[th.ID], postedOf(rps)[th.ID]
	snap, ok, err := tx.PRSnapshot(c.ID)
	if err != nil {
		return side, err
	}
	if ok {
		side.Viewer, side.PRAuthor = snap.ViewerLogin, prAuthorOf(c, snap)
	}
	return side, nil
}

// prAuthorOf is the login of the author of change c's pull request as snap read it: the
// viewer on one's own, the author kept on another person's ("" when not known).
func prAuthorOf(c review.Change, snap review.PRSnapshot) string {
	if !c.IsTheirs() {
		return snap.ViewerLogin
	}
	if snap.Author != nil {
		return snap.Author.Login
	}
	return ""
}

// thread shows th as viewer sees it.
func (v *changeView) thread(th review.Thread, viewer actor.Actor) readmodel.Thread {
	out := readmodel.FromThread(v.body.thread(th), v.comments[th.ID], viewer, v.side(th.ID))
	v.body.mark(out.About)
	out.Reached = draftReachable(th, v.change, v.comments[th.ID], v.talks[th.ID], anyAgent)
	if out.Plan != nil {
		out.Plan.Rewrite = planRewrite(v.plans[th.ID], v.body)
	}
	// The says on it, for the agent to read them with list_messages' thread (design-local.md
	// 4 章): an agent counts them only on a thread whose messages it is shown.
	if viewer.IsUser() || draftReachable(th, v.change, v.comments[th.ID], v.talks[th.ID], viewer) {
		out.Messages = v.talks[th.ID].Says()
	}
	if viewer.IsUser() && v.lineSent(th) {
		// Told as sent, not as resolved: no person resolved it.
		out.Sent = true
		out.Status = slices.DeleteFunc(out.Status, func(s string) bool { return s == string(review.StatusResolved) })
	}
	if out.GitHub != nil && out.GitHub.Resolved {
		out.GitHub.ResolvedBy = termsafe.TextOf(v.resolved[th.GH.NodeID])
	}
	v.drafts[th.ID].mark(&out, viewer)
	return out
}

// shows reports whether thread th is shown to viewer (review.Thread.VisibleTo).
func (v *changeView) shows(th review.Thread, viewer review.Viewer) bool {
	return th.VisibleTo(viewer, v.comments[th.ID], v.talks[th.ID])
}

// visible are the threads shown to viewer. The user's are without the line drafts' sent and
// copied back (sentLine); an agent, which does not see GitHub's copy until it is handed,
// keeps them.
func (v *changeView) visible(viewer actor.Actor) []review.Thread {
	var out []review.Thread
	for _, th := range v.threads {
		if viewer.IsUser() && v.sentLine(th) {
			continue
		}
		if v.shows(th, review.ViewerOf(viewer)) {
			out = append(out, th)
		}
	}
	return out
}

// visibleToAnyAgent are the ids of the threads every agent may read, whoever it is
// (openspec/changes/archive/2026-12-07-approval-show design.md 4.1): a thread with a comment sent, or an
// agent's draft (a GitHub comment only once the user handed its thread off), and the
// threads every viewer reads (a line draft's, the empty conversation). A user's draft not
// handed off makes none visible; a say of the user's on a local talk thread does. Who reads
// (approval show) has no writer, so it is not visible's (review.EveryAgent).
func (v *changeView) visibleToAnyAgent() map[string]bool {
	out := map[string]bool{}
	for _, th := range v.threads {
		if v.shows(th, review.EveryAgent()) {
			out[string(th.ID)] = true // by the id as text: the screens' targets are text
		}
	}
	return out
}

// counts are the local threads viewer may read, by state (the GitHub threads are counted
// apart, ghBoard).
func (v *changeView) counts(viewer actor.Actor) readmodel.ThreadCounts {
	var n readmodel.ThreadCounts
	for _, th := range v.visible(viewer) {
		if th.IsGitHub() {
			continue
		}
		switch th.State {
		case review.ThreadOpen:
			n.Open++
		case review.ThreadAddressed:
			n.Addressed++
		case review.ThreadResolved:
			n.Resolved++
		}
	}
	return n
}

// states are the threads viewer may read (local and GitHub's) counted by their state as
// the user sees it, worked out from the comments viewer may read.
func (v *changeView) states(viewer actor.Actor) readmodel.ThreadStateCounts {
	var n review.StatusCounts
	for _, th := range v.visible(viewer) {
		var readable []review.Comment
		for _, c := range v.comments[th.ID] {
			if c.VisibleTo(viewer) {
				readable = append(readable, c)
			}
		}
		n.Add(v.side(th.ID).StatusOf(th, readable))
	}
	return readmodel.FromStatusCounts(n)
}

func loadView(tx ReadTx, c review.Change) (*changeView, error) {
	m, _, err := tx.RepoMeta()
	if err != nil {
		return nil, err
	}
	ths, err := tx.Threads(c.ID)
	if err != nil {
		return nil, err
	}
	cms, err := tx.CommentsOfChange(c.ID)
	if err != nil {
		return nil, err
	}
	links, err := tx.FixLinksOfChange(c.ID)
	if err != nil {
		return nil, err
	}
	v := &changeView{change: c, repo: m.Repo(), threads: ths, comments: map[review.ThreadID][]review.Comment{},
		links: map[review.ThreadID][]review.FixLink{}, replies: map[review.ThreadID]*review.GHReply{}}
	if v.body, err = followBody(tx, c, ths...); err != nil {
		return nil, err
	}
	for _, cm := range cms {
		v.comments[cm.ThreadID] = append(v.comments[cm.ThreadID], cm)
	}
	for _, l := range links {
		v.links[l.ThreadID] = append(v.links[l.ThreadID], l)
	}
	if v.marks, err = tx.ThreadMarks(c.ID); err != nil {
		return nil, err
	}
	talks, err := tx.ThreadTalks(c.ID)
	if err != nil {
		return nil, err
	}
	v.talks = make(map[review.ThreadID]review.ThreadTalk, len(ths))
	for _, th := range ths {
		v.talks[th.ID] = talkOf(talks, th, c)
	}
	if v.plans, err = tx.PlansOfChange(c.ID); err != nil {
		return nil, err
	}
	// A question only thread takes no draft and no plan. An older yugao, which does not know
	// it, may have written one: not shown, not counted, never sent (IsLineDraftThread).
	for _, th := range ths {
		if th.Question {
			delete(v.plans, th.ID)
		}
	}
	if c.State == review.StateOpen && !c.IsTheirs() {
		p, ok, err := tx.LinkProposal(c.ID)
		if err != nil {
			return nil, err
		}
		if ok && p.Live(c) {
			v.link = &p
		}
	}
	if c.PRNumber == 0 {
		return v, nil
	}
	rps, err := tx.RepliesOfChange(c.ID)
	if err != nil {
		return nil, err
	}
	if v.replies, v.drafts, err = loadDrafts(tx, c, ths, rps); err != nil {
		return nil, err
	}
	v.stacked, v.lost = stackedOf(rps)
	v.posted = postedOf(rps)
	snap, ok, err := tx.PRSnapshot(c.ID)
	if err != nil {
		return nil, err
	}
	if ok {
		v.viewer, v.prState, v.prAuthor = snap.ViewerLogin, snap.State, prAuthorOf(c, snap)
		v.prBase = snap.BaseBranch
		v.resolved = snap.ResolvedBy
	}
	if v.auto, err = autoLinkedOf(tx, c, snap.Title); err != nil {
		return nil, err
	}
	if c.IsTheirs() && len(v.posted) > 0 {
		ops, err := tx.OpsOfChange(c.ID)
		if err != nil {
			return nil, err
		}
		v.arrived = arrivedLines(c, ths, v.comments, rps, ops, v.viewer)
	}
	return v, nil
}

// withFixes fills the fix commits of the threads out from links (by thread), with the
// commits' subjects read from git outside any transaction.
func (d *deps) withFixes(ctx context.Context, out []readmodel.Thread, links map[review.ThreadID][]review.FixLink) error {
	// out's ids are the threads' ids as text (readmodel): links by the same text.
	byID := make(map[string][]review.FixLink, len(links))
	for id, ls := range links {
		byID[string(id)] = ls
	}
	var oids []string
	seen := map[string]bool{}
	for _, th := range out {
		for _, l := range byID[th.ID] {
			if !seen[l.OID] {
				seen[l.OID] = true
				oids = append(oids, l.OID)
			}
		}
	}
	if len(oids) == 0 {
		return nil
	}
	subjects, err := d.git.Subjects(ctx, oids)
	if err != nil {
		return err
	}
	for i := range out {
		out[i].SetFixes(byID[out[i].ID], subjects)
	}
	return nil
}

func (q *Query) view(ctx context.Context, changeRef string) (*changeView, error) {
	id, err := q.changeID(ctx, changeRef)
	if err != nil {
		return nil, err
	}
	var v *changeView
	err = q.store.View(ctx, func(tx ReadTx) error {
		c, err := tx.Change(id)
		if err != nil {
			return err
		}
		v, err = loadView(tx, c)
		return err
	})
	return v, err
}

// viewStack is view with the stack the change is a layer of (stack.go; none for a closed
// change, or one in no stack).
func (q *Query) viewStack(ctx context.Context, changeRef string) (*changeView, error) {
	id, err := q.changeID(ctx, changeRef)
	if err != nil {
		return nil, err
	}
	var v *changeView
	err = q.store.View(ctx, func(tx ReadTx) error {
		c, err := tx.Change(id)
		if err != nil {
			return err
		}
		if v, err = loadView(tx, c); err != nil {
			return err
		}
		return q.putStack(tx, v)
	})
	if err != nil {
		return nil, err
	}
	return v, nil
}

// putStack puts in v the stack its change is a layer of (none for a closed change).
func (q *Query) putStack(tx ReadTx, v *changeView) error {
	if v.change.State == review.StateClosed {
		return nil
	}
	entries, err := stackEntries(tx, q.now(), map[review.ChangeID]int{v.change.ID: v.awaitingOf()})
	if err != nil {
		return err
	}
	v.stack = readmodel.StacksOf(entries)[string(v.change.ID)]
	return nil
}

// Changes are the repository's changes, the newest first.
func (q *Query) Changes(ctx context.Context, viewer actor.Actor) ([]readmodel.ChangeSummary, error) {
	out := []readmodel.ChangeSummary{}
	var views []*changeView
	var entries []readmodel.StackEntry
	err := q.store.View(ctx, func(tx ReadTx) error {
		cs, err := tx.Changes()
		if err != nil {
			return err
		}
		awaiting := map[review.ChangeID]int{}
		for _, c := range cs {
			v, err := loadView(tx, c)
			if err != nil {
				return err
			}
			views = append(views, v)
			awaiting[c.ID] = v.awaitingOf()
		}
		entries, err = stackEntries(tx, q.now(), awaiting)
		return err
	})
	if err != nil {
		return out, err
	}
	stacks := readmodel.StacksOf(entries)
	for _, v := range views {
		if v.change.State != review.StateClosed {
			v.stack = stacks[string(v.change.ID)]
		}
		out = append(out, v.summary(viewer))
	}
	return out, nil
}

// Summary is one change as a list shows it.
func (q *Query) Summary(ctx context.Context, viewer actor.Actor, changeRef string) (readmodel.ChangeSummary, error) {
	v, err := q.viewStack(ctx, changeRef)
	if err != nil {
		return readmodel.ChangeSummary{}, err
	}
	return v.summary(viewer), nil
}

// Detail is one change with its description, commits, files and the agent's last summary
// (get_review).
func (q *Query) Detail(ctx context.Context, viewer actor.Actor, changeRef string) (readmodel.ChangeDetail, error) {
	v, err := q.viewStack(ctx, changeRef)
	if err != nil {
		return readmodel.ChangeDetail{}, err
	}
	c := v.change
	d := readmodel.ChangeDetail{ChangeSummary: v.summary(viewer), Body: termsafe.TextOf(c.Body)}
	commits, err := q.git.Commits(ctx, c.BaseOID, c.HeadOID)
	if err != nil {
		return d, err
	}
	d.Commits = readmodel.FromCommits(commits)
	files, err := q.git.Diff(ctx, c.BaseOID, c.HeadOID)
	if err != nil {
		return d, err
	}
	d.Files = readmodel.FromFiles(files)
	if !c.IsTheirs() && c.PRNumber > 0 {
		if d.Rounds, err = q.Rounds(ctx, string(c.ID)); err != nil {
			return d, err
		}
	}
	err = q.store.View(ctx, func(tx ReadTx) error {
		r, ok, err := tx.LastClosedRound(c.ID)
		if ok && r.ClosedBy == review.ClosedByRequest && !r.Returned() {
			d.LastRoundMessage = termsafe.TextOf(r.Message)
		}
		if err != nil {
			return err
		}
		if d.ProposedReviewers, err = proposedNames(tx, c.ID); err != nil {
			return err
		}
		if d.ProposedStack, err = proposedStack(tx, c); err != nil {
			return err
		}
		if d.PR, err = prState(tx, v); err == nil && d.PR != nil {
			d.PR.SendMode = sendModeOf(q.sendMode)
			if c.IsTheirs() {
				d.PR.Drafts = len(v.replies)
			}
			d.PR.Artifacts, err = q.prArtifacts(tx, c.ID, viewer)
		}
		if err != nil || c.IsTheirs() {
			return err
		}
		// One's own: GitHub's title and body as copied, and the proposal of rewriting them
		// (openspec/changes/archive/2026-12-15-pr-edit design.md 3.3).
		snap, ok, err := tx.PRSnapshot(c.ID)
		if err != nil {
			return err
		}
		if ok && d.PR != nil {
			d.PR.WithMine(snap)
		}
		if ok {
			if d.Merge, err = mergedPR(tx, c, snap); err != nil {
				return err
			}
		}
		d.PREdit, err = editState(tx, c.ID, snap)
		return err
	})
	if err == nil && c.IsTheirs() {
		err = q.withTheirs(ctx, c, &d)
	}
	return d, err
}

// editState is change id's proposal of rewriting its pull request as shown on the copy snap
// (nil when there is none).
func editState(tx ReadTx, id review.ChangeID, snap review.PRSnapshot) (*readmodel.PREditState, error) {
	e, ok, err := tx.PREdit(id)
	if err != nil || !ok {
		return nil, err
	}
	return readmodel.FromPREdit(e, snap), nil
}

// Describe is the result of changing a change's title and description (update_description,
// review describe): the change as a list shows it and, for one's own published change, the
// proposal of rewriting its pull request now in the store with what is next
// (openspec/changes/archive/2026-12-15-pr-edit design-ui.md 5 章).
func (q *Query) Describe(ctx context.Context, viewer actor.Actor, changeRef string) (readmodel.DescribeResult, error) {
	v, err := q.view(ctx, changeRef)
	if err != nil {
		return readmodel.DescribeResult{}, err
	}
	c := v.change
	out := readmodel.DescribeResult{Change: v.summary(viewer)}
	if c.IsTheirs() || c.State != review.StatePublished {
		err = q.store.View(ctx, func(tx ReadTx) error {
			out.ProposedStack, err = proposedStack(tx, c)
			return err
		})
		return out, err
	}
	err = q.store.View(ctx, func(tx ReadTx) error {
		snap, _, err := tx.PRSnapshot(c.ID)
		if err != nil {
			return err
		}
		out.Edit, err = editState(tx, c.ID, snap)
		return err
	})
	if out.Edit != nil {
		out.NextAction = readmodel.EditNext()
	}
	return out, err
}

// withTheirs adds what another person's pull request shows to d (design-theirs.md 3.3):
// its author, title and body, and the commits since the last review.
func (q *Query) withTheirs(ctx context.Context, c review.Change, d *readmodel.ChangeDetail) error {
	var snap review.PRSnapshot
	var ok bool
	if err := q.store.View(ctx, func(tx ReadTx) error {
		var err error
		snap, ok, err = tx.PRSnapshot(c.ID)
		return err
	}); err != nil {
		return err
	}
	if !ok || d.PR == nil {
		return nil
	}
	newPush := 0
	if c.ReviewedOID != "" && c.ReviewedOID != c.HeadOID {
		if cs, err := q.git.Commits(ctx, c.ReviewedOID, c.HeadOID); err == nil {
			newPush = len(cs)
		}
	}
	d.PR.WithTheirs(c, snap, newPush)
	return nil
}

// proposedNames are change id's stored proposals that are of their form (never nil).
func proposedNames(tx ReadTx, id review.ChangeID) ([]string, error) {
	kept, _, err := proposals(tx, id)
	out := make([]string, 0, len(kept))
	for _, n := range kept {
		out = append(out, n.Name)
	}
	return out, err
}

// prState is the change's pull request as the last sync read it (nil before the first).
func prState(tx ReadTx, v *changeView) (*readmodel.PRState, error) {
	snap, ok, err := tx.PRSnapshot(v.change.ID)
	if err != nil || !ok {
		return nil, err
	}
	m, _, err := tx.RepoMeta()
	if err != nil {
		return nil, err
	}
	return readmodel.FromSnapshot(snap, review.PullURL(m.Owner, m.Name, v.change.PRNumber), v.notHanded()), nil
}

// ghBoard is the pull request's side of a change for the TUI's list (nil without a pull
// request).
func (q *Query) ghBoard(tx ReadTx, v *changeView) (*readmodel.GHBoard, error) {
	c := v.change
	if c.PRNumber == 0 {
		return nil, nil
	}
	// Not signed, or signed but not checking out (the key made again, or the link
	// rewritten from a sandbox): L links it again (design.md 2.5).
	m, _, err := tx.RepoMeta()
	if err != nil {
		return nil, err
	}
	out := &readmodel.GHBoard{LinkUnverified: !linkVerified(q.verify, c, m)}
	snap, ok, err := tx.PRSnapshot(c.ID)
	if err != nil {
		return nil, err
	}
	if ok {
		out.State, out.ReviewDecision, out.ChecksState = snap.State, snap.ReviewDecision, snap.Checks.State
		out.MergeState = termsafe.String(snap.MergeState)
		at := snap.SyncedAt
		out.SyncedAt = &at
		if c.IsTheirs() {
			if snap.Author != nil {
				out.Author = termsafe.TextOf(snap.Author.Login)
			}
			out.FetchNeeded = review.FetchNeeded(snap.State, snap.HeadOID, c.HeadOID)
		}
	}
	for _, th := range v.threads {
		if !th.IsGitHub() {
			continue
		}
		if th.GH.Subject != review.SubjectConversation || len(v.comments[th.ID]) > 0 {
			out.Threads++ // the conversation with nothing in it yet (#41) is not counted
		}
		if th.GH.Awaiting && th.Hold != review.HoldHold { // as the cross-repo screen counts (#230)
			out.Awaiting++
		}
		cms := v.comments[th.ID]
		switch {
		case review.NeedsAgent(th, cms, v.side(th.ID)):
			out.NeedsAgent++
		case th.State == review.ThreadOpen && !th.GH.Gone && review.Held(th, cms, v.viewer):
			out.Held++
		}
		if r := v.replies[th.ID]; r != nil && r.Picked {
			out.Picked++
		}
		unseen := 0
		for _, cm := range v.comments[th.ID] {
			if cm.IsGitHub() && !cm.Seen {
				unseen++
			}
		}
		if unseen > 0 {
			out.New++
			out.NewComments += unseen
		}
	}
	return out, nil
}

// ThreadFilter picks threads: State is "open" (open and addressed, the default),
// "addressed", "resolved" or "all"; NeedsAgent, when set, keeps only the threads that do
// (or do not) wait for the agent.
type ThreadFilter struct {
	State      string
	NeedsAgent *bool
	// Origin is "local", "github" or "all" ("" is all, design.md 7.1).
	Origin string
	// Thread, when set, reads that thread alone (its id or its last characters, #259): with
	// no State it is kept whatever its state; the filters given still narrow. The change may
	// then be left out: it is the thread's.
	Thread string
}

var (
	errBadState  = i18n.Errorf(tBadState)
	errBadOrigin = i18n.Errorf(tBadOrigin)
)

// maxStateList is the most bytes of a list of states (thread list --state).
const maxStateList = 128

// statesOf reads a comma-separated list of the states as the user sees them
// (review.StatusMarks, openspec/changes/archive/2026-12-17-tui-redesign design.md 6 章): nil for one of the
// threads' own states (open, addressed, resolved, all, ""), which keep the old meaning.
func statesOf(s string) ([]review.StatusMark, error) {
	switch s {
	case "", "open", "addressed", "resolved", "all":
		return nil, nil
	}
	if len(s) > maxStateList {
		return nil, inputErr("state", errBadState)
	}
	var out []review.StatusMark
	for _, p := range strings.Split(s, ",") {
		p = strings.TrimSpace(p)
		if !review.ValidStatusMark(p) {
			return nil, inputErr("state", errBadState)
		}
		out = append(out, review.StatusMark(p))
	}
	return out, nil
}

// keep reports whether f keeps th (of comments, all of the thread's) for viewer.
func (f ThreadFilter) keep(th review.Thread, comments []review.Comment, side review.GHSide, viewer actor.Actor) (bool, error) {
	marks, err := statesOf(f.State)
	if err != nil {
		return false, err
	}
	switch {
	case marks != nil:
		// The state as the user sees it, of the comments viewer may read (as its status).
		var readable []review.Comment
		for _, c := range comments {
			if c.VisibleTo(viewer) {
				readable = append(readable, c)
			}
		}
		st := side.StatusOf(th, readable)
		if !slices.ContainsFunc(marks, st.Has) {
			return false, nil
		}
	case f.State == "" || f.State == "open":
		if th.State == review.ThreadResolved {
			return false, nil
		}
	case f.State == "addressed" || f.State == "resolved":
		if string(th.State) != f.State {
			return false, nil
		}
	}
	if f.NeedsAgent != nil && review.NeedsAgent(th, comments, side) != *f.NeedsAgent {
		return false, nil
	}
	return true, nil
}

// Threads are a change's threads that viewer may read and f keeps, in the order they
// were made. An agent never sees the user's drafts. f.Thread, when it is not one of the
// threads viewer may read of the change, is ErrThreadNotFound, whether there is one or not.
// Read so, alone, a thread about the title or the body comes with them as they are now and
// their digest, of the same reading (openspec/changes/archive/2026-12-23-body-threads design.md 5 章); a list
// leaves them out.
func (q *Query) Threads(ctx context.Context, viewer actor.Actor, changeRef string, f ThreadFilter) ([]readmodel.Thread, error) {
	if _, err := f.keep(review.Thread{}, nil, review.GHSide{}, viewer); err != nil {
		return nil, err
	}
	switch f.Origin {
	case "", "all", string(review.OriginLocal), string(review.OriginGitHub):
	default:
		return nil, inputErr("origin", errBadOrigin)
	}
	var only review.ThreadID
	if f.Thread != "" {
		// The change given is looked up first: one that is not found answers the same whether
		// the thread is there or not.
		if changeRef != "" {
			id, err := q.changeID(ctx, changeRef)
			if err != nil {
				return nil, err
			}
			changeRef = string(id)
		}
		var th review.Thread
		if err := q.store.View(ctx, func(tx ReadTx) (err error) {
			th, err = loadThreadOnly(tx, f.Thread)
			return err
		}); err != nil {
			return nil, err
		}
		only = th.ID
		if changeRef == "" {
			changeRef = string(th.ChangeID)
		}
		if f.State == "" {
			f.State = "all"
		}
	}
	v, err := q.view(ctx, changeRef)
	if err != nil {
		return nil, err
	}
	ths := v.visible(viewer)
	if only != "" {
		ths = slices.DeleteFunc(ths, func(th review.Thread) bool { return th.ID != only })
		if len(ths) == 0 {
			return nil, inputErr("thread", ErrThreadNotFound)
		}
	}
	out := []readmodel.Thread{}
	for _, th := range ths {
		ok, err := f.keep(th, v.comments[th.ID], v.side(th.ID), viewer)
		if err != nil {
			return nil, err
		}
		if f.Origin == string(review.OriginGitHub) && !th.IsGitHub() || f.Origin == string(review.OriginLocal) && th.IsGitHub() {
			ok = false
		}
		if ok {
			t := v.thread(th, viewer)
			if only != "" && t.About != nil {
				t.About.WithTexts(v.body.now)
				if t.Plan != nil && t.Plan.Rewrite != nil {
					t.Plan.Rewrite.WithTexts()
				}
			}
			out = append(out, t)
		}
	}
	return out, q.withFixes(ctx, out, v.links)
}

// Thread is one thread as viewer sees it (not found when viewer may read none of it): what
// the commands and tools that write on it answer with. The title and body a thread is about
// are Threads' to give, not repeated after each write.
func (q *Query) Thread(ctx context.Context, viewer actor.Actor, threadRef string) (readmodel.Thread, error) {
	var out readmodel.Thread
	var links []review.FixLink
	var id review.ThreadID
	err := q.store.View(ctx, func(tx ReadTx) error {
		th, c, err := loadThread(tx, threadRef)
		if err != nil {
			return err
		}
		id = th.ID
		cms, err := tx.Comments(th.ID)
		if err != nil {
			return err
		}
		side, err := sideOf(tx, c, th)
		if err != nil {
			return err
		}
		if !th.VisibleTo(review.ViewerOf(viewer), cms, side.Talk) {
			return inputErr("thread", ErrThreadNotFound)
		}
		body, err := followBody(tx, c, th)
		if err != nil {
			return err
		}
		out = readmodel.FromThread(body.thread(th), cms, viewer, side)
		body.mark(out.About)
		if out.Plan != nil && side.Plan != nil {
			out.Plan.Rewrite = planRewrite(*side.Plan, body)
		}
		out.Reached = draftReachable(th, c, cms, side.Talk, anyAgent)
		if viewer.IsUser() || draftReachable(th, c, cms, side.Talk, viewer) {
			// (as changeView.thread: how many says there are to read with list_messages)
			out.Messages = side.Talk.Says()
		}
		var draft []review.GHReply
		if side.Reply != nil {
			draft = append(draft, *side.Reply)
		}
		_, marks, err := loadDrafts(tx, c, []review.Thread{th}, draft)
		if err != nil {
			return err
		}
		marks[th.ID].mark(&out, viewer)
		links, err = tx.FixLinks(th.ID)
		return err
	})
	if err != nil {
		return out, err
	}
	one := []readmodel.Thread{out}
	err = q.withFixes(ctx, one, map[review.ThreadID][]review.FixLink{id: links})
	return one[0], err
}

// Diff is the diff of a change (its merge-base to its head), of one file when path is
// given.
func (q *Query) Diff(ctx context.Context, changeRef, path string) (readmodel.Diff, error) {
	return q.DiffRange(ctx, actor.UserTUI, DiffInput{Change: changeRef, Path: path})
}

// ErrFileTooLarge is why File does not read a file over its limit.
var ErrFileTooLarge = i18n.Errorf(tFileTooBig)

// FileContent is a file of a change's head, as git keeps it: not terminal-safe (the
// Markdown preview cleans it as it splits it).
type FileContent struct {
	HeadOID string
	Data    []byte
}

// File is path in the head of a change (for the Markdown preview), when it is at most limit
// bytes: its size is read first (git cat-file -s), and a larger file is ErrFileTooLarge.
func (q *Query) File(ctx context.Context, changeRef, path string, limit int) (FileContent, error) {
	id, err := q.changeID(ctx, changeRef)
	if err != nil {
		return FileContent{}, err
	}
	var c review.Change
	if err := q.store.View(ctx, func(tx ReadTx) error {
		var err error
		c, err = tx.Change(id)
		return err
	}); err != nil {
		return FileContent{}, err
	}
	n, err := q.git.FileSize(ctx, c.HeadOID, path)
	if err != nil {
		return FileContent{}, err
	}
	if n > int64(limit) {
		return FileContent{}, ErrFileTooLarge
	}
	data, err := q.git.File(ctx, c.HeadOID, path, limit)
	if err != nil {
		return FileContent{}, err
	}
	if len(data) > limit {
		return FileContent{}, ErrFileTooLarge
	}
	return FileContent{HeadOID: c.HeadOID, Data: data}, nil
}
