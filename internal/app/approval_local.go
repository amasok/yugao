package app

import (
	"context"
	"slices"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// The confirmation screens in two stages (openspec/changes/archive/2026-12-07-approval-show design.md 3.1):
// the local stage builds a screen's data from the store, git and the settings only, read,
// with GitHub's fields left empty; the GitHub stage (Prepare, PrepareRespond, PrepareMerge
// and PrepareReview) reads the head again and syncs first, asks GitHub, runs the local
// stage, and fills in what only GitHub says, checking what only GitHub knows.

// approvalLocal is what the local stage of a confirmation screen has: the store to read
// (it has no function that writes), git to read and the settings. No GitHub, no key.
type approvalLocal struct {
	store ReadStore
	git   PublishGit
	home  string // the user's home folder, shown as ~
	// settings are the settings' names offered on the screens ([review] reviewers).
	settings []string
	// sendMode is how the screens to respond and to review send at first ([review] send).
	sendMode string
	// approveProposal is the user's setting [review] approve_proposal (Publish's field).
	approveProposal func() (on bool, refused string)
	// plan is the head read again and not written (approval show, design.md 3.1): the
	// screen reads the change and its fix links as the plan would leave them. nil when
	// the plan was written first (the TUI).
	plan *headPlan
	// fix reads the accepted fix the screen to respond pushes (nil: none is read).
	fix FixGit
	// below is the layer under the change that the same approval publishes first (nil: the
	// base is a branch GitHub has): the base is its head, not the remote-tracking branch
	// (openspec/changes/archive/2026-12-25-stacked-prs design-github.md 4.1).
	below *layerBelow
}

// layerBelow is a layer's branch and the head approved of it.
type layerBelow struct{ branch, oid string }

// on is p for the layer right on b.
func (p approvalLocal) on(b *layerBelow) approvalLocal {
	p.below = b
	return p
}

// local is p's local stage.
func (p *Publish) local() approvalLocal {
	return approvalLocal{store: p.store, git: p.git, home: p.home, settings: p.settings, sendMode: p.sendMode,
		approveProposal: p.approveProposal, fix: p.fix}
}

// publishLocal is the local stage of the confirmation screen to publish: the screen but
// the viewer, the repository's id and GitHub's branch, and what the GitHub stage needs.
type publishLocal struct {
	out readmodel.PublishPreview
	c   review.Change
	m   review.RepoMeta
	s   opsState
	cur outbox.Fingerprint // what is there now, the viewer not set
	// earlier is the approval approved again (reapprove), whose draft the screen keeps.
	earlier   outbox.Fingerprint
	reapprove bool
	cands     []candidate // the reviewers offered, the viewer not left out yet
}

// localPublish is the local stage of the screen to publish change c (Prepare): the checks
// the store and git tell, what the push would send, the task's link, the commits, the
// unresolved threads and the reviewers offered. hp is the head read again and not written
// (nil when it was written).
func (p approvalLocal) localPublish(ctx context.Context, by actor.Actor, c review.Change, m review.RepoMeta, s opsState,
	again bool, hp *headPlan) (publishLocal, error) {
	p.plan, c = hp, hp.on(c)
	l := publishLocal{c: c, m: m, s: s}
	if err := canApprove(c, s, again); err != nil {
		return l, err
	}
	cur, runs, err := p.current(ctx, c, m)
	if err != nil {
		return l, err
	}
	out := readmodel.PublishPreview{
		ChangeID: string(c.ID), Repo: termsafe.TextOf(m.Repo()),
		Remote: termsafe.TextOf(m.Remote), PushURL: termsafe.TextOf(cur.PushURL),
		Base: termsafe.TextOf(c.BaseBranch), BaseOID: cur.BaseOID, BaseRef: termsafe.TextOf(m.Remote + "/" + c.BaseBranch),
		Head: termsafe.TextOf(c.HeadBranch), HeadOID: cur.HeadOID, Title: termsafe.TextOf(c.Title), Body: termsafe.TextOf(c.Body),
		Commits: []readmodel.PublishCommit{}, Warnings: []termsafe.Text{}, Reapprove: again, PushRunsOf: cur.PushRuns,
	}
	if p.below != nil {
		out.BaseRef = out.Base // the branch here: GitHub gets it by the same approval
	}
	link, note, where := p.taskLink(ctx, c)
	// where went through Visible in taskLink: again changes nothing, and makes it a Text.
	out.TaskLink, out.TaskNote, out.TaskFrom = link, note, termsafe.VisibleText(where)
	if link != "" {
		out.BodyWithTask = termsafe.TextOf(outbox.WithTaskLink(i18n.Default(), c.Body, link))
	}
	cur.TaskLink = link
	out.PushRuns, out.MorePushRuns = readmodel.FromPushRuns(runs, p.home, m.Remote, cur.PushURL)
	if out.MorePushRuns > 0 {
		out.Warnings = append(out.Warnings, termsafe.ErrorText(ErrTooManyPushRuns))
	}
	l.reapprove = again && len(s.stuck) > 0
	if l.reapprove {
		l.earlier = outbox.ApprovedOf(s.byApprov[s.stuck[0].ApprovalID], string(c.ID))
		out.Draft = l.earlier.Draft
		cur.Draft = l.earlier.Draft
		// The link left out of the earlier approval stays out (design.md 5 章).
		if l.earlier.TaskLink == "" && link != "" {
			out.TaskOff, cur.TaskLink = true, ""
		}
	}
	if ahead, behind, ok, err := p.git.Ahead(ctx, c.BaseBranch, cur.BaseOID); err != nil {
		// Without git's words: the browser compares the screen with the one made before.
		out.Warnings = append(out.Warnings, termsafe.TextOf(tLocalNotCompared.F(i18n.Default(), c.BaseBranch, out.BaseRef)))
	} else if ok {
		if ahead > 0 {
			out.Warnings = append(out.Warnings, termsafe.TextOf(tLocalAhead.N(i18n.Default(), ahead, c.BaseBranch, out.BaseRef, ahead)))
		}
		if behind > 0 {
			out.Warnings = append(out.Warnings, termsafe.TextOf(tLocalBehind.N(i18n.Default(), behind, c.BaseBranch, out.BaseRef, behind)))
		}
	}
	// The commits the push sends, and those after the head last asked to review.
	cs, err := p.git.Commits(ctx, c.BaseOID, cur.HeadOID)
	if err != nil {
		return l, err
	}
	since := c.StartOID
	if err := p.store.View(ctx, func(tx ReadTx) error {
		r, ok, err := tx.LastRequestedRound(c.ID)
		if ok {
			since = r.RequestedOID
		}
		return err
	}); err != nil {
		return l, err
	}
	out.UnreviewedOf = since
	unreviewed := map[string]bool{}
	if since != cur.HeadOID {
		later, err := p.git.Commits(ctx, since, cur.HeadOID)
		if err != nil {
			return l, err
		}
		for _, x := range later {
			unreviewed[x.OID] = true
		}
	}
	for _, x := range cs {
		u := unreviewed[x.OID]
		if u {
			out.Unreviewed++
		}
		out.Commits = append(out.Commits, readmodel.PublishCommit{OID: x.OID, Subject: termsafe.TextOf(x.Subject), Unreviewed: u})
	}
	if err := p.store.View(ctx, func(tx ReadTx) error {
		v, err := loadView(tx, c)
		if err != nil {
			return err
		}
		n := v.counts(by)
		out.Unresolved = n.Open + n.Addressed
		out.Local = n.Open + n.Addressed + n.Resolved
		out.BodyThreads = unresolvedBody(v.threads)
		plans := p.commitPlans(v)
		for i := range out.Commits {
			out.Commits[i].Plans = plans[out.Commits[i].OID]
		}
		return nil
	}); err != nil {
		return l, err
	}
	// Who to ask once the pull request is made (design.md 2.2・3 章): approving again, the
	// earlier approval's request is picked again (9.1).
	var earlier []string
	if l.reapprove {
		earlier = earlierNames(s.byApprov[s.stuck[0].ApprovalID], c.ID)
	}
	cands, ws, err := p.candidates(ctx, c, m, l.reapprove, earlier)
	if err != nil {
		return l, err
	}
	out.Warnings = append(out.Warnings, termsafe.TextsOf(ws)...)
	l.out, l.cur, l.cands = out, cur, cands
	return l, nil
}

// commitPlans are the accepted plans of v each commit was linked as a fix after, by the
// commit's oid, in the order of the threads (openspec/changes/local-canvas
// design-publish.md 1.1): the fixes a thread's flow shows under its plan
// (readmodel.Plan.Fixes), without those lost. A rewrite of the title or body (#253) has no
// commit to fix it: accepting it wrote them.
func (p approvalLocal) commitPlans(v *changeView) map[string][]readmodel.CommitPlan {
	out := map[string][]readmodel.CommitPlan{}
	for _, th := range v.threads {
		pl, ok := v.plans[th.ID]
		if !ok || pl.State != review.PlanAccepted || pl.AcceptedAt.IsZero() || pl.Rewrite != nil {
			continue
		}
		// Not written yet, the links the head read would make (approval show) have no time:
		// they would be made now, after the plan was accepted.
		links := slices.Clone(p.plan.linksOf(th.ID, v.links[th.ID]))
		for i := range links {
			if links[i].LinkedAt.IsZero() {
				links[i].LinkedAt = pl.AcceptedAt.Add(1)
			}
		}
		for _, l := range review.FixesSince(links, pl.AcceptedAt) {
			if !l.Lost {
				out[l.OID] = append(out[l.OID], readmodel.CommitPlan{Thread: string(th.ID), Version: pl.Version})
			}
		}
	}
	return out
}

// remoteHead is where the head branch is on the remote at pushURL (GitHub's, for the
// GitHub stage): found false when it is not there.
type remoteHead func(ctx context.Context, pushURL, branch string) (oid string, found bool, err error)

// respondLocal is the local stage of the confirmation screen to respond: the screen but
// the viewer and the reviewers looked up, and what the GitHub stage needs.
type respondLocal struct {
	out   readmodel.RespondPreview
	cands []candidate // the reviewers offered, the viewers not left out yet
}

// localRespond is the local stage of the screen to respond for change c (PrepareRespond),
// from the pull request as read (read) and its head branch where gh says: the push and
// its commits, the replies and the resolves, the reviewers offered. hp is the head read
// again and not written (nil when it was written): the replies link the fix commits it
// would link.
func (p approvalLocal) localRespond(ctx context.Context, c review.Change, m review.RepoMeta, s opsState, again bool,
	read review.PRRead, gh remoteHead, hp *headPlan) (respondLocal, error) {
	p.plan, c = hp, hp.on(c)
	s = s.forRespond()
	var l respondLocal
	if err := canRespond(c, s, again); err != nil {
		return l, err
	}
	link := review.LinkOf(c, m)
	pushURL, err := p.git.PushURL(ctx, m.Remote, m.Owner, m.Name)
	if err != nil {
		return l, &detailedError{i18n.Errorf(tWithDetail, ErrRemoteChanged, termsafe.ErrorText(err)), err}
	}
	local, err := p.git.BranchOID(ctx, c.HeadBranch)
	if err != nil {
		return l, err
	}
	ghOID, found, err := gh(ctx, pushURL, c.HeadBranch)
	if err != nil {
		return l, err
	}
	if !found {
		return l, ErrNoRemoteBranch
	}
	// An accepted fix (@f) is what is pushed, over the head it was asked on: GitHub's head
	// must still be that one (design-agent.md 5.3).
	fx, err := fixToPush(ctx, p.fix, p.store, c, m)
	if err != nil {
		return l, err
	}
	if fx != nil && ghOID != fx.req.HeadOID {
		pushed, err := fixPushed(ctx, p.git, fx.info.OID, ghOID)
		if err != nil {
			return l, err
		}
		if !pushed {
			return l, review.ErrFixPRMoved
		}
		fx = nil // pushed already: it is not shown nor pushed again
	}
	if fx != nil {
		local = fx.info.OID
	}
	push := ghOID != local
	if push {
		ok, err := p.git.HasCommit(ctx, ghOID)
		if err != nil {
			return l, err
		}
		if ok {
			ok, err = p.git.IsAncestor(ctx, ghOID, local)
			if err != nil {
				return l, err
			}
		}
		if !ok {
			// F refuses while held or failed operations are there: x first (#24).
			g := s.stuckGuide()
			if g == nil {
				g = whyStackLeft(s.left, nil) // (F waits for that too)
			}
			if g != nil {
				return l, &keyedError{ErrGitHubAhead, i18n.Errorf(tGitHubAheadStuck, g)}
			}
			return l, ErrGitHubAhead
		}
	}
	out := readmodel.RespondPreview{ChangeID: string(c.ID), Repo: termsafe.TextOf(m.Repo()), Owner: m.Owner, Name: m.Name,
		Number: link.Number, PRNodeID: link.NodeID,
		Remote: termsafe.TextOf(m.Remote), PushURL: termsafe.TextOf(pushURL), Head: termsafe.TextOf(c.HeadBranch),
		LocalOID: local, GitHubOID: ghOID, Push: push,
		Commits: []readmodel.PublishCommit{}, Replies: []readmodel.RespondItem{}, Resolves: []readmodel.RespondItem{},
		Reviewers: []readmodel.RespondReviewer{}, Warnings: []termsafe.Text{}, Reapprove: again, SendMode: sendModeOf(p.sendMode)}
	if pr := read.Pending; pr != nil {
		out.PendingReview = &readmodel.RespondPending{NodeID: pr.NodeID, CommitOID: pr.CommitOID, Comments: pr.Comments,
			HasBody: pr.HasBody}
	}
	if fx != nil {
		out.Fix = readmodel.FixOf(fx.req, fx.info, fx.path, fx.dirty, fx.dirtyErr)
		out.Fix.Branch = termsafe.TextOf(review.FixBranch(c.PRNumber))
		// The marks first, where approval show and the web print them too.
		out.Warnings = append(termsafe.TextsOf(fixWarnings(fx)), out.Warnings...)
	}
	if push {
		runs, err := p.git.PushRuns(ctx, m.Remote)
		if err != nil {
			return l, err
		}
		out.PushRunsOf = outbox.PushRunsDigest(runs)
		out.PushRuns, out.MorePushRuns = readmodel.FromPushRuns(runs, p.home, m.Remote, pushURL)
		if out.MorePushRuns > 0 {
			out.Warnings = append(out.Warnings, termsafe.ErrorText(ErrTooManyPushRuns))
		}
		if err := p.pushedCommits(ctx, c, ghOID, local, &out); err != nil {
			return l, err
		}
	}
	// Who else may be asked (request-reviewers design.md 2.2・3 章): approving again, the
	// requests held or failed are picked again (5.3).
	var earlier []string
	if again {
		earlier = earlierNames(s.stuck, c.ID)
	}
	cands, ws, err := p.candidates(ctx, c, m, again, earlier)
	if err != nil {
		return l, err
	}
	out.Warnings = append(out.Warnings, termsafe.TextsOf(ws)...)
	if err := p.respondItems(ctx, c, link, read, local, &out); err != nil {
		return l, err
	}
	l.out, l.cands = out, cands
	return l, nil
}

// ciWarning is the warning of the pull request's failed checks ("" when they did not fail).
func ciWarning(snap review.PRSnapshot) string {
	if snap.Checks.State != "FAILURE" && snap.Checks.State != "ERROR" {
		return ""
	}
	names := snap.Checks.Failed() // not those still running
	w := tCIFailed.In(i18n.Default())
	if len(names) > 0 {
		w = tCIFailedOf.F(i18n.Default(), joined(names))
	}
	return termsafe.String(w)
}
