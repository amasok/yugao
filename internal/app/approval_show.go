package app

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// ApprovalShow reads what the TUI's confirmation screens would show on a change, only to
// read (`yugao approval show`, MCP get_approval; openspec/changes/archive/2026-12-07-approval-show design.md):
// the local stage of the screens, on the head read again but not written, and the approval
// last recorded. It has no writer, no GitHub and no key: every entry point gets the same.
type ApprovalShow struct {
	open  ApprovalStore
	git   PublishGit
	clock Clock
	home  string
	// settings are read again on every reading ([review] reviewers and send): the same
	// for the CLI and a long-running MCP server.
	settings func() (reviewers []string, sendMode string)
	// registered gives the owner/name the user registered for the repository: the only
	// owner/name the record's URLs are made with (openspec/changes/archive/2026-12-18-hub-feed design.md 1.2;
	// nil: none are).
	registered RepoRegistry
	// approveProposal is the user's setting [review] approve_proposal (nil: off). Why it is
	// not used is not known here, so that it cannot be in what an agent reads.
	approveProposal func() bool
	// noArtifacts: the settings turn the artifacts off (WithoutArtifacts).
	noArtifacts bool
}

// WithoutArtifacts leaves the screen artifact_pr out, its proposals and their bodies with
// it ([github] artifacts = false). An approval of one already recorded is still told (its
// kind, name and state; its body never is): it is what the user approved.
func (a *ApprovalShow) WithoutArtifacts() *ApprovalShow {
	a.noArtifacts = true
	return a
}

// WithApproveProposal lets an agent's proposal of APPROVE be the kind shown, as on the
// TUI's screen, while on says so (openspec/changes/archive/2026-12-23-approve-proposal design.md 5 章). on is
// called only when there is such a proposal in use.
func (a *ApprovalShow) WithApproveProposal(on func() bool) *ApprovalShow {
	a.approveProposal = on
	return a
}

// WithRegisteredRepo lets the record's operations show their places on GitHub
// (recorded.ops[].url), made with the owner/name reg gives (not the store's).
func (a *ApprovalShow) WithRegisteredRepo(reg RepoRegistry) *ApprovalShow {
	a.registered = reg
	return a
}

// registeredOwnerName is the owner and the name of the registration ("" for both when
// there is no reader, no registration or it cannot be read).
func (a *ApprovalShow) registeredOwnerName(ctx context.Context) (string, string) {
	if a.registered == nil {
		return "", ""
	}
	repo, err := a.registered.RegisteredRepo(ctx)
	if err != nil || repo == "" {
		return "", ""
	}
	owner, name, ok := strings.Cut(repo, "/")
	if !ok {
		return "", ""
	}
	return owner, name
}

// recordedPlace is what places change c's recorded operations (design.md 1.3): the
// comments loadView read (node id → URL) and the replies sent (posted node id → where
// on the pending review; gone wins when two say otherwise).
func recordedPlace(tx ReadTx, c review.Change, v *changeView, owner, name string) (readmodel.RecordedPlace, error) {
	p := readmodel.RecordedPlace{Owner: owner, Name: name, Comments: map[string]string{},
		OnPending: map[string]review.PendingState{}}
	if c.PRNumber <= 0 {
		return p, nil
	}
	for _, cms := range v.comments {
		for _, cm := range cms {
			if cm.GH.NodeID != "" {
				p.Comments[cm.GH.NodeID] = cm.GH.URL
			}
		}
	}
	rps, err := tx.RepliesOfChange(c.ID)
	if err != nil {
		return p, err
	}
	for _, r := range rps {
		if r.PostedNodeID == "" || p.OnPending[r.PostedNodeID] == review.GonePending {
			continue
		}
		p.OnPending[r.PostedNodeID] = r.OnPending
	}
	return p, nil
}

// ApprovalStore opens the store only to read, for one reading: close is called after it.
// A store that cannot be read as it is (none, of another version, a value too long) is a
// *StoreStateError, from opening or from a reading.
type ApprovalStore interface {
	OpenRead(ctx context.Context) (st ReadStore, close func(), err error)
}

// StoreStateError is a store not read as it is: the output's status
// (readmodel.ApprovalNoData, ...) and why.
type StoreStateError struct {
	Status string
	Reason termsafe.Text
}

func (e *StoreStateError) Error() string { return e.Reason.String() }

// NewApprovalShow reads approvals of the store open opens, with git to read; home is shown
// as ~, settings gives the settings when read.
func NewApprovalShow(open ApprovalStore, git PublishGit, clock Clock, home string,
	settings func() ([]string, string)) *ApprovalShow {
	if settings == nil {
		settings = func() ([]string, string) { return nil, "" }
	}
	return &ApprovalShow{open: open, git: git, clock: clock, home: home, settings: settings}
}

// Show is the screens of the change changeRef names (its id, its branch, pr:<number>; the
// current branch's when ""), and its latest approval. A store not read as it is gives the
// output with its status; a change not found, or git failing, is the error.
func (a *ApprovalShow) Show(ctx context.Context, changeRef string) (readmodel.Approval, error) {
	return a.ShowAt(ctx, changeRef, readmodel.ApprovalSchemaVersion)
}

// ShowAt is Show of schema version (1 to readmodel.ApprovalSchemaVersion:
// readmodel.CheckSchemaVersion; anything else is refused before the store is opened).
func (a *ApprovalShow) ShowAt(ctx context.Context, changeRef string, version int) (readmodel.Approval, error) {
	if err := readmodel.CheckSchemaVersion(version); err != nil {
		return readmodel.Approval{}, &InputError{Field: "schema_version", Err: err}
	}
	st, closeStore, err := a.open.OpenRead(ctx)
	if err != nil {
		return a.notRead(err, version)
	}
	defer closeStore()
	out, err := a.show(ctx, st, changeRef, version)
	if err != nil {
		return a.notRead(err, version)
	}
	return out, nil
}

func (a *ApprovalShow) notRead(err error, version int) (readmodel.Approval, error) {
	var se *StoreStateError
	if errors.As(err, &se) {
		return readmodel.ApprovalNotRead(a.clock.Now(), se.Status, se.Reason.String(), version), nil
	}
	return readmodel.Approval{}, err
}

// oneTx is a ReadStore on one read transaction: the screens and the record are read in
// it (design.md 2 章), and a store opened only to read has one connection, which a
// second transaction would wait for.
type oneTx struct{ tx ReadTx }

func (o oneTx) View(_ context.Context, fn func(ReadTx) error) error { return fn(o.tx) }

func (a *ApprovalShow) show(ctx context.Context, st ReadStore, changeRef string, version int) (readmodel.Approval, error) {
	var out readmodel.Approval
	id, err := changeIDOf(ctx, st, a.git, changeRef)
	if err != nil {
		return out, err
	}
	remote, err := remoteOf(ctx, st, a.git)
	if err != nil {
		return out, err
	}
	reviewers, sendMode := a.settings()
	// The registration is read outside the transaction (a file of the host's settings).
	owner, name := a.registeredOwnerName(ctx)
	err = st.View(ctx, func(tx ReadTx) error {
		one := oneTx{tx}
		// The head read again, not written: the screens are of what the TUI would read
		// as it opens (design.md 3.1).
		hp, err := refreshPlan(ctx, one, a.git, remote, id, nil)
		if err != nil {
			return err
		}
		l := approvalLocal{store: one, git: a.git, home: a.home, settings: reviewers, sendMode: sendMode}
		if a.approveProposal != nil {
			l.approveProposal = func() (bool, string) { return a.approveProposal(), "" }
		}
		c, m, s, err := l.load(ctx, id)
		if err != nil {
			return err
		}
		v, err := loadView(tx, c)
		if err != nil {
			return err
		}
		screens, err := a.screens(ctx, tx, l, hp, c, m, s)
		if err != nil {
			return err
		}
		if err := screenGroups(ctx, tx, a.git, hp.on(c), m.Repo(), screens); err != nil {
			return err
		}
		// The link proposal's approval is recorded on its row (design.md 5.5).
		var link *review.LinkProposal
		if p, ok, err := tx.LinkProposal(c.ID); err != nil {
			return err
		} else if ok && p.Approved() {
			link = &p
		}
		place, err := recordedPlace(tx, c, v, owner, name)
		if err != nil {
			return err
		}
		// The approval last recorded, one that puts an artifact too (s.newest: a version
		// before 3 counts its operations only).
		out = readmodel.ApprovalOfLinked(a.clock.Now(), hp.on(c), screens, v.visibleToAnyAgent(), s.newest, link, place, version)
		return nil
	})
	return out, err
}

// screens are the screens the TUI may open on change c (design.md 3.3), each from the
// local stage of its Prepare.
func (a *ApprovalShow) screens(ctx context.Context, tx ReadTx, l approvalLocal, hp *headPlan, c review.Change,
	m review.RepoMeta, s opsState) ([]readmodel.ApprovalScreenIn, error) {
	// The TUI opens a screen to approve again when the latest approval has a held or a
	// failed operation (of an approval other than a rewrite: againOf).
	again := againOf(s, outbox.ApprovalRespond)
	var out []readmodel.ApprovalScreenIn
	add := func(in readmodel.ApprovalScreenIn, err error) error {
		if err != nil {
			why, err := whyNot(err)
			if err != nil {
				return err
			}
			in = readmodel.ApprovalScreenIn{Kind: in.Kind, WhyNot: why}
		}
		out = append(out, in)
		return nil
	}
	var err error
	switch {
	case c.State == review.StateClosed:
	case c.IsTheirs():
		err = add(a.review(ctx, tx, l, c, m, s, again))
	case c.State == review.StateOpen:
		var shown bool
		var in readmodel.ApprovalScreenIn
		if in, shown, err = a.link(tx, c, m, s); err == nil && shown {
			err = add(in, nil)
		}
		if err == nil {
			err = add(a.publish(ctx, l, hp, c, m, s, again))
		}
	default:
		if err = add(a.respond(ctx, tx, l, hp, c, m, s, again)); err == nil {
			err = add(a.merge(ctx, tx, l, c, m, s))
		}
		if err == nil {
			var in readmodel.ApprovalScreenIn
			var shown bool
			if in, shown, err = a.edit(tx, c, m, s); err != nil || shown {
				err = add(in, err)
			}
		}
		if err == nil {
			var in readmodel.ApprovalScreenIn
			var shown bool
			if in, shown, err = a.artifacts(tx, c, m, s); err != nil || shown {
				err = add(in, err)
			}
		}
	}
	if err != nil {
		return nil, err
	}
	return out, nil
}

// artifacts is the screen artifact_pr of change c (openspec/changes/archive/2026-12-25-pr-artifacts
// design-write.md 8 章), one a change: its proposals of artifacts as the store has them,
// each with the number of the viewer's artifact of its name among the copies. Shown only
// with a proposal, or with an operation of artifact_pr held or failed. GitHub is not read:
// what is replaced there and the commit an artifact is tied to are the TUI's.
func (a *ApprovalShow) artifacts(tx ReadTx, c review.Change, m review.RepoMeta, s opsState) (readmodel.ApprovalScreenIn, bool, error) {
	in := readmodel.ApprovalScreenIn{Kind: readmodel.ScreenArtifact}
	if a.noArtifacts || c.IsTheirs() || c.State != review.StatePublished {
		return in, false, nil
	}
	drafts, err := tx.ArtifactDrafts(c.ID)
	if err != nil {
		return in, false, err
	}
	_, pr, err := storedPR(tx, c)
	if err != nil {
		return in, false, err
	}
	g, shown := artifactGate(c, s, pr, artifactSeen{drafts: len(drafts), stuck: len(s.artifactStuck()) > 0})
	if !shown || g.err != nil {
		return in, shown, g.err
	}
	copies, viewer, err := artifactCopies(tx, c.ID)
	if err != nil {
		return in, true, err
	}
	in.AsOf, in.Repo, in.PRNumber, in.Artifacts = g.asOf, m.Repo(), c.PRNumber, []readmodel.ArtifactPreview{}
	for _, d := range drafts {
		in.Artifacts = append(in.Artifacts, readmodel.ArtifactPreview{
			ChangeID: string(c.ID), Repo: termsafe.TextOf(m.Repo()), Number: c.PRNumber,
			Name: termsafe.TextOf(d.Name), Type: review.ArtifactMarkdown, Body: termsafe.TextOf(d.Body),
			Replaces:   replacedBy(d, copies, viewer),
			ProposedBy: termsafe.TextOf(string(d.ProposedBy)), ProposerKind: string(d.ProposedBy.Kind()), ProposedAt: d.UpdatedAt,
		})
	}
	return in, true, nil
}

// link is the screen to approve change c's live link proposal (link_pr: the store's stage
// only, openspec/changes/archive/2026-12-15-link-own-pr design-ui.md 3 章), shown false when it has none.
// Its values are the proposal's row; the TUI reads GitHub again when it opens.
func (a *ApprovalShow) link(tx ReadTx, c review.Change, m review.RepoMeta, s opsState) (readmodel.ApprovalScreenIn, bool, error) {
	in := readmodel.ApprovalScreenIn{Kind: readmodel.ScreenLink}
	p, ok, err := tx.LinkProposal(c.ID)
	if err != nil {
		return in, false, err
	}
	ls := linkSeenOf(c, p, ok, m.Repo())
	if !ls.live {
		return in, false, nil
	}
	if err := linkGate(c, s, ls); err != nil {
		why, err := whyNot(err)
		if err != nil {
			return in, false, err
		}
		return readmodel.ApprovalScreenIn{Kind: readmodel.ScreenLink, WhyNot: why}, true, nil
	}
	in.AsOf, in.Link = p.ProposedAt, &p
	return in, true, nil
}

// whyNot is why a screen does not open, in the TUI's words: err from its local stage. An
// error of the reading itself (the store, the context) is returned instead.
func whyNot(err error) ([]string, error) {
	var se *StoreStateError
	var mb *MergeBlockedError
	var eb *EditBlockedError
	var lb *LinkBlockedError
	switch {
	case errors.As(err, &se), errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return nil, err
	case errors.As(err, &lb):
		return lb.Reasons, nil
	case errors.As(err, &mb):
		return mb.Reasons, nil
	case errors.As(err, &eb):
		return eb.Reasons, nil
	}
	return []string{err.Error()}, nil
}

// publish is the screen to publish (Prepare's local stage), with the reviewers offered
// and, approving again, what changed since (the viewer not compared: design.md 3.3).
func (a *ApprovalShow) publish(ctx context.Context, l approvalLocal, hp *headPlan, c review.Change, m review.RepoMeta,
	s opsState, again bool) (readmodel.ApprovalScreenIn, error) {
	in := readmodel.ApprovalScreenIn{Kind: readmodel.ScreenPublish}
	// Layers under it without a pull request are published first, by the same approval
	// (publish_stack.go): what they send is on their own screens, and this one says so.
	under, err := l.layersUnder(ctx, c.ID, a.clock.Now())
	if err != nil {
		return in, err
	}
	if n := len(under.ids); n > 0 {
		if under.stale != nil {
			return in, under.stale
		}
		oid, err := l.git.BranchOID(ctx, under.heads[n-1])
		if err != nil {
			return in, err
		}
		l = l.on(&layerBelow{branch: under.heads[n-1], oid: oid})
	}
	// The notes count the threads as the user sees them, as the TUI's screen does.
	pl, err := l.localPublish(ctx, actor.UserTUI, c, m, s, again, hp)
	if err != nil {
		return in, err
	}
	pv := pl.out
	if n := len(under.ids); n > 0 {
		pv.Warnings = append(pv.Warnings, termsafe.TextOf(tAlsoLayers.N(i18n.Default(), n, n, joined(under.heads))))
	}
	note, err := l.stackNote(ctx, c.ID, under, a.clock.Now())
	if err != nil {
		return in, err
	}
	if note != "" {
		pv.Warnings = append(pv.Warnings, note)
	}
	if pl.reapprove {
		cur := pl.cur
		cur.ViewerID = pl.earlier.ViewerID
		pv.Changed = append(pv.Changed, termsafe.TextsOf(outbox.Changes(pl.earlier, cur))...)
	}
	pv.Reviewers = []readmodel.PublishReviewer{}
	for _, cd := range pl.cands {
		pv.Reviewers = append(pv.Reviewers, readmodel.PublishReviewer{Name: termsafe.TextOf(cd.name.Name), Team: cd.name.Team, Source: cd.source,
			Selected: cd.selected})
	}
	in.Publish = &pv
	return in, nil
}

// errNotRead is why a screen of the pull request does not open before the first sync.
var errNotRead = i18n.Errorf(tNotReadYet)

// storedPR is the pull request as the last sync wrote it, and the gates' view of it.
func storedPR(tx ReadTx, c review.Change) (review.PRSnapshot, prSeen, error) {
	snap, ok, err := tx.PRSnapshot(c.ID)
	if err != nil {
		return snap, prSeen{}, err
	}
	return snap, prSeenOf(snap, ok), nil
}

// storedRead is the pull request as the last sync wrote it (snap, design-output.md 1.1):
// what the GitHub stage reads from GitHub, from the store's copy.
func storedRead(tx ReadTx, c review.Change, snap review.PRSnapshot) (review.PRRead, time.Time, error) {
	var read review.PRRead
	read.Snapshot, read.ReadAt = snap, snap.ReadAt
	if snap.Author != nil {
		read.Theirs = &review.TheirsRead{Author: *snap.Author}
	}
	ths, err := tx.Threads(c.ID)
	if err != nil {
		return read, time.Time{}, err
	}
	for _, th := range ths {
		if !th.IsGitHub() || th.GH.Gone || th.GH.NodeID == "" || th.GH.Subject == review.SubjectConversation {
			continue
		}
		cms, err := tx.Comments(th.ID)
		if err != nil {
			return read, time.Time{}, err
		}
		gt := review.GHThreadRead{NodeID: th.GH.NodeID, Subject: th.GH.Subject, Anchor: th.Anchor, Path: th.GH.Path,
			Resolved: th.State == review.ThreadResolved, Outdated: th.Outdated, CanReply: th.GH.CanReply,
			CanResolve: th.GH.CanResolve, FirstCommentID: th.GH.FirstComment}
		for _, cm := range cms {
			if cm.IsGitHub() {
				gt.Starter = cm.Author
				if gt.FirstCommentID == "" {
					gt.FirstCommentID = cm.GH.NodeID
				}
				break
			}
		}
		read.Threads = append(read.Threads, gt)
	}
	return read, snap.SyncedAt, nil
}

// respond is the screen to respond (PrepareRespond's local stage) on the store's copy of
// the pull request, the push estimated from the remote-tracking ref (design.md 3.1).
func (a *ApprovalShow) respond(ctx context.Context, tx ReadTx, l approvalLocal, hp *headPlan, c review.Change,
	m review.RepoMeta, s opsState, again bool) (readmodel.ApprovalScreenIn, error) {
	in := readmodel.ApprovalScreenIn{Kind: readmodel.ScreenRespond}
	snap, pr, err := storedPR(tx, c)
	if err != nil {
		return in, err
	}
	if err := respondGate(c, s, again, pr); err != nil {
		return in, err
	}
	read, asOf, err := storedRead(tx, c, snap)
	if err != nil {
		return in, err
	}
	tracking := func(ctx context.Context, _, branch string) (string, bool, error) {
		return a.git.TrackingOID(ctx, m.Remote, branch)
	}
	rl, err := l.localRespond(ctx, c, m, s, again, read, tracking, hp)
	if err != nil {
		return in, err
	}
	pv := rl.out
	// The reviewers offered, as the GitHub stage adds them but without their ids (the
	// TUI looks them up): a stand-in id lets the rows be chosen as they will be.
	cands := notViewer(rl.cands, read.Snapshot.ViewerLogin)
	found := make([]review.FoundReviewer, len(cands))
	for i, cd := range cands {
		found[i] = review.FoundReviewer{Name: cd.name, ID: "local"}
	}
	keys := respondCandidates(cands, found, read, &pv)
	if !pv.Push && len(pv.Replies) == 0 && len(pv.Resolves) == 0 && len(keys) == 0 {
		return in, outbox.ErrNothingToSend
	}
	if w := ciWarning(read.Snapshot); w != "" {
		pv.Warnings = append(pv.Warnings, termsafe.TextOf(w))
	}
	in.Respond, in.AsOf = &pv, asOf
	return in, nil
}

// merge is the screen to merge (PrepareMerge's local stage) on the store's copy of the
// pull request: whether GitHub lets it merge is the TUI's to ask (design.md 3.3).
func (a *ApprovalShow) merge(ctx context.Context, tx ReadTx, l approvalLocal, c review.Change, m review.RepoMeta,
	s opsState) (readmodel.ApprovalScreenIn, error) {
	in := readmodel.ApprovalScreenIn{Kind: readmodel.ScreenMerge}
	snap, pr, err := storedPR(tx, c)
	if err != nil {
		return in, err
	}
	if err := mergeGate(c, pr); err != nil {
		return in, err
	}
	read, asOf, err := storedRead(tx, c, snap)
	if err != nil {
		return in, err
	}
	pv, err := l.localMerge(ctx, c, m, s, read.Snapshot)
	if err != nil {
		return in, err
	}
	in.Merge, in.AsOf = &pv, asOf
	return in, nil
}

// edit is the screen of rewriting the pull request's title and body (PrepareEdit's local
// stage, openspec/changes/archive/2026-12-15-pr-edit design-ui.md 3 章) on the store's copy of GitHub's title
// and body: shown only when there is a proposal or a rewrite is held or failed.
func (a *ApprovalShow) edit(tx ReadTx, c review.Change, m review.RepoMeta, s opsState) (readmodel.ApprovalScreenIn, bool, error) {
	in := readmodel.ApprovalScreenIn{Kind: readmodel.ScreenEdit}
	snap, pr, err := storedPR(tx, c)
	if err != nil {
		return in, false, err
	}
	var e *review.PREdit
	got, ok, err := tx.PREdit(c.ID)
	if err != nil {
		return in, false, err
	}
	if ok {
		e = &got
	}
	es := editSeenOf(e, snap, pr.synced)
	if !editShown(es, s) {
		return in, false, nil
	}
	if err := editStoreGate(c, s, pr, es); err != nil {
		return in, true, err
	}
	ths, err := tx.Threads(c.ID)
	if err != nil {
		return in, true, err
	}
	pv, err := editPreview(c, m, s, e, ths, snap.Title, snap.Body, snap.ReadAt)
	if err != nil {
		return in, true, err
	}
	in.Edit, in.AsOf = &pv, snap.SyncedAt
	return in, true, nil
}

// review is the screen to send the review of another person's pull request
// (PrepareReview's local stage) on the store's copy of it.
func (a *ApprovalShow) review(ctx context.Context, tx ReadTx, l approvalLocal, c review.Change, m review.RepoMeta,
	s opsState, again bool) (readmodel.ApprovalScreenIn, error) {
	in := readmodel.ApprovalScreenIn{Kind: readmodel.ScreenReview}
	snap, pr, err := storedPR(tx, c)
	if err != nil {
		return in, err
	}
	if err := reviewGate(c, s, again, pr); err != nil {
		return in, err
	}
	read, asOf, err := storedRead(tx, c, snap)
	if err != nil {
		return in, err
	}
	pv, err := l.localReview(ctx, c, m, s, again, read, read.Snapshot.ViewerLogin)
	if err != nil {
		return in, err
	}
	in.Review, in.AsOf = &pv, asOf
	return in, nil
}
