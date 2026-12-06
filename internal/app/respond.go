package app

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// Responding to a published change's review (openspec/changes/archive/2026-12-04-review-response design.md
// 5.4, 6 章, spec pr-publish): the confirmation screen (PrepareRespond) made from what the
// sync it runs read on GitHub, kept in memory; the user's approval of what it shows
// (ApproveRespond), checked against the store and git in one transaction; and the sending
// of its operations (sendRespond, from Send), each looked at on GitHub and fingerprinted
// again before it goes.

var (
	// ErrPRNotOpen is a pull request that is closed or merged.
	ErrPRNotOpen = errors.New("PR が開いていません")
	// ErrGitHubAhead is GitHub's branch with commits the local one does not have.
	ErrGitHubAhead = errors.New("GitHub のブランチに手元にないコミットがあります。F で取り込んでから開いてください")
	// ErrNoRemoteBranch is a pull request whose branch is not on GitHub.
	ErrNoRemoteBranch = errors.New("GitHub に PR のブランチがありません")
	// ErrAgentTurnRespond is the screen refused while it is the agent's turn.
	ErrAgentTurnRespond = errors.New("エージェントの番です。取り戻してから送ってください")
)

// RespondRemote is what responding asks of GitHub besides Remote (ghsync.Sender).
type RespondRemote interface {
	Look(ctx context.Context, o outbox.Op) outbox.Seen
	Reply(ctx context.Context, o outbox.Op) outbox.Report
	Resolve(ctx context.Context, o outbox.Op) outbox.Report
	RequestReviews(ctx context.Context, o outbox.Op) outbox.Report
	// EnsurePending finds or makes the viewer's pending review (openspec/changes/archive/2026-12-06-review-others
	// design-pending.md 2 章), with body (the approval's review body, nil none) when it makes
	// one: GitHub lets a body be put on a pending review only as it is made. ReviewBody
	// writes nothing: it finds the body by its marker, or holds it. Both read the pending
	// review on GitHub first.
	EnsurePending(ctx context.Context, o outbox.Op, body *outbox.Op) outbox.Report
	ReviewBody(ctx context.Context, o outbox.Op) outbox.Report
}

// ErrPendingHasBody is the conversation's reply stacked on a pending review whose body is
// not empty (design-pending.md 4 章).
var ErrPendingHasBody = errors.New("GitHub の下書きのレビューに本文があります。会話への返事を外すか、すぐ送るに切り替えてください")

// ErrPendingNoBody is a body stacked on a pending review there already whose body is empty:
// GitHub refuses to put one on it ("Could not edit a review with a missing body.").
var ErrPendingNoBody = errors.New(outbox.ErrPendingNoBody)

// bodyBlockedErr is why a body cannot be stacked on pending review pr (there already).
func bodyBlockedErr(pr *readmodel.RespondPending) error {
	if pr != nil && pr.HasBody {
		return ErrPendingHasBody
	}
	return ErrPendingNoBody
}

// WithSendMode sets how the screen to respond sends the replies at first (the settings'
// [review] send, design-pending.md 1 章): readmodel.SendPending stacks them on the pending
// review; anything else sends them at once.
func (p *Publish) WithSendMode(mode string) *Publish {
	p.sendMode = sendModeOf(mode)
	return p
}

func sendModeOf(mode string) string {
	if mode == readmodel.SendPending {
		return readmodel.SendPending
	}
	return readmodel.SendSubmit
}

// WithResponding lets the publishing use cases respond to reviews: sync reads the pull
// request for the confirmation screen.
func (p *Publish) WithResponding(sync *Sync) *Publish {
	p.sync = sync
	return p
}

// canRespond is nil when the change may get an approval to respond: published, the user's
// turn, and no operation unfinished (or, approving again, none being sent).
func canRespond(c review.Change, s opsState, again bool) error {
	if err := c.CheckOp(actor.OpApproveRespond); err != nil {
		return err
	}
	switch c.State {
	case review.StateOpen:
		return ErrNotPublished
	case review.StateClosed:
		return review.ErrChangeClosed
	}
	if c.Turn != review.TurnUser {
		return ErrAgentTurnRespond
	}
	if s.blocking || (!again && s.unfinished()) {
		return ErrUnfinished
	}
	return nil
}

// oidRE is a whole commit id.
var oidRE = regexp.MustCompile(`^[0-9a-f]{40}$`)

// fixesOf are the fix commits of thread threadID a reply links to (design.md 6.3): not
// lost, whole oids, in head's history; at most outbox.MaxFixLinks.
func (p *Publish) fixesOf(ctx context.Context, tx Tx, threadID, head string) ([]string, error) {
	links, err := tx.FixLinks(threadID)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, l := range links {
		if l.Lost || !oidRE.MatchString(l.OID) || len(out) >= outbox.MaxFixLinks {
			continue
		}
		ok, err := p.git.IsAncestor(ctx, l.OID, head)
		if err != nil {
			return nil, err
		}
		if ok {
			out = append(out, l.OID)
		}
	}
	return out, nil
}

// replyBody is what reply r of thread th sends (but the marker), linking the fix commits in
// head's history.
func (p *Publish) replyBody(ctx context.Context, tx Tx, link review.PRLink, th review.Thread, r review.GHReply, head string) (string, error) {
	var fixes []string
	if th.GH.Subject != review.SubjectConversation {
		var err error
		if fixes, err = p.fixesOf(ctx, tx, th.ID, head); err != nil {
			return "", err
		}
	}
	return outbox.ReplyBody(r.Body, link.Owner, link.Name, link.Number, fixes), nil
}

// threadLabel names a GitHub thread on the screen: its place and who began it.
func threadLabel(th review.Thread, first string) string {
	place := "会話"
	switch {
	case th.GH.Subject == review.SubjectConversation:
	case th.Anchor != nil && th.Anchor.Line > 0:
		place = fmt.Sprintf("%s:%d", termsafe.Path(th.Anchor.Path), th.Anchor.Line)
	case th.Anchor != nil:
		place = termsafe.Path(th.Anchor.Path)
	case th.GH.Path != "":
		place = termsafe.Path(th.GH.Path)
	default:
		place = "スレッド"
	}
	if first != "" {
		place += " (" + termsafe.String(first) + ")"
	}
	return place
}

// PrepareRespond is the confirmation screen to respond (design.md 5.4): it syncs the pull
// request, reads the head again, asks GitHub who the token is of and where its branch is,
// and keeps what GitHub gave in the screen. again: approving again after a held or failed
// operation. It refuses, saying why, when the screen may not open.
func (p *Publish) PrepareRespond(ctx context.Context, by actor.Actor, changeRef string, again bool) (readmodel.RespondPreview, error) {
	var out readmodel.RespondPreview
	if err := actor.Check(by, actor.OpApproveRespond); err != nil {
		return out, err
	}
	if p.sync == nil {
		return out, errors.New("返信を送る仕組みがありません")
	}
	id, err := p.changeID(ctx, changeRef)
	if err != nil {
		return out, err
	}
	c, m, s, err := p.load(ctx, id)
	if err != nil {
		return out, err
	}
	if err := canRespond(c, s, again); err != nil {
		return out, err
	}
	if !linkVerified(p.linker, c, m) {
		return out, review.ErrLinkUnverified
	}
	if _, err := p.refresh(ctx, by, id); err != nil {
		return out, err
	}
	_, read, err := p.sync.ReadForSend(ctx, by, id)
	if err != nil {
		return out, err
	}
	if err := p.keepMine(ctx, id, read); err != nil {
		return out, err
	}
	if c, m, s, err = p.load(ctx, id); err != nil {
		return out, err
	}
	if err := canRespond(c, s, again); err != nil {
		return out, err
	}
	link := review.LinkOf(c, m)
	if !linkVerified(p.linker, c, m) || read.Snapshot.NodeID != link.NodeID || read.Snapshot.Number != link.Number {
		return out, review.ErrLinkUnverified
	}
	if read.Snapshot.State != review.PROpen {
		return out, ErrPRNotOpen
	}
	viewer, err := p.remote.Viewer(ctx)
	if err != nil {
		return out, err
	}
	pushURL, err := p.git.PushURL(ctx, m.Remote, m.Owner, m.Name)
	if err != nil {
		return out, fmt.Errorf("%w (%s)", ErrRemoteChanged, termsafe.String(err.Error()))
	}
	local, err := p.git.BranchOID(ctx, c.HeadBranch)
	if err != nil {
		return out, err
	}
	ghOID, found, err := p.remote.RemoteBranch(ctx, pushURL, c.HeadBranch)
	if err != nil {
		return out, err
	}
	if !found {
		return out, ErrNoRemoteBranch
	}
	push := ghOID != local
	if push {
		ok, err := p.git.HasCommit(ctx, ghOID)
		if err != nil {
			return out, err
		}
		if ok {
			ok, err = p.git.IsAncestor(ctx, ghOID, local)
			if err != nil {
				return out, err
			}
		}
		if !ok {
			// F refuses while held or failed operations are there: x first (#24).
			if g := s.stuckGuide(" F で取り込んでください"); g != "" {
				return out, &keyedError{ErrGitHubAhead, whyGitHubAheadPrefix + g}
			}
			return out, ErrGitHubAhead
		}
	}
	out = readmodel.RespondPreview{ChangeID: c.ID, Repo: termsafe.String(m.Repo()), Owner: m.Owner, Name: m.Name,
		Number: link.Number, PRNodeID: link.NodeID, Viewer: termsafe.String(viewer.Login), ViewerID: viewer.ID,
		Remote: m.Remote, PushURL: termsafe.String(pushURL), Head: c.HeadBranch, LocalOID: local, GitHubOID: ghOID, Push: push,
		Commits: []readmodel.PublishCommit{}, Replies: []readmodel.RespondItem{}, Resolves: []readmodel.RespondItem{},
		Reviewers: []readmodel.RespondReviewer{}, Warnings: []string{}, Reapprove: again, SendMode: sendModeOf(p.sendMode)}
	if pr := read.Pending; pr != nil {
		out.PendingReview = &readmodel.RespondPending{NodeID: pr.NodeID, CommitOID: pr.CommitOID, Comments: pr.Comments,
			HasBody: pr.HasBody}
	}
	if push {
		runs, err := p.git.PushRuns(ctx, m.Remote)
		if err != nil {
			return out, err
		}
		out.PushRunsOf = outbox.PushRunsDigest(runs)
		out.PushRuns, out.MorePushRuns = readmodel.FromPushRuns(runs, p.home, m.Remote, pushURL)
		if out.MorePushRuns > 0 {
			out.Warnings = append(out.Warnings, ErrTooManyPushRuns.Error())
		}
		if err := p.pushedCommits(ctx, c, ghOID, local, &out); err != nil {
			return out, err
		}
	}
	// Who else may be asked (request-reviewers design.md 2.2・3 章): approving again, the
	// requests held or failed are picked again (5.3).
	var earlier []string
	if again {
		earlier = earlierNames(s.stuck)
	}
	cands, ws, err := p.candidates(ctx, c, m, again, earlier)
	if err != nil {
		return out, err
	}
	out.Warnings = append(out.Warnings, ws...)
	cands = notViewer(cands, viewer.Login)
	cands = notViewer(cands, read.Snapshot.ViewerLogin)
	looked := p.lookup(ctx, m.Owner, cands)
	if err := p.respondItems(ctx, c, link, read, local, &out); err != nil {
		return out, err
	}
	keys := respondCandidates(cands, looked, read, &out)
	p.keepCandidates(c.ID, viewer.Login, keys)
	if !out.Push && len(out.Replies) == 0 && len(out.Resolves) == 0 && len(keys) == 0 {
		return out, outbox.ErrNothingToSend
	}
	if read.Snapshot.Checks.State == "FAILURE" || read.Snapshot.Checks.State == "ERROR" {
		names := read.Snapshot.Checks.Failed() // not those still running
		w := "CI が失敗しています"
		if len(names) > 0 {
			w += " (" + strings.Join(names, "、") + ")"
		}
		out.Warnings = append(out.Warnings, termsafe.String(w))
	}
	return out, nil
}

// pushedCommits are the commits the push sends (GitHub's head to the local one), marked
// when they came after the head last asked to review.
func (p *Publish) pushedCommits(ctx context.Context, c review.Change, from, to string, out *readmodel.RespondPreview) error {
	cs, err := p.git.Commits(ctx, from, to)
	if err != nil {
		return err
	}
	since := c.StartOID
	if err := p.store.View(ctx, func(tx Tx) error {
		r, ok, err := tx.LastRequestedRound(c.ID)
		if ok {
			since = r.RequestedOID
		}
		return err
	}); err != nil {
		return err
	}
	out.UnreviewedOf = since
	unreviewed := map[string]bool{}
	if since != to {
		later, err := p.git.Commits(ctx, since, to)
		if err != nil {
			return err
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
		out.Commits = append(out.Commits, readmodel.PublishCommit{OID: x.OID, Subject: termsafe.String(x.Subject), Unreviewed: u})
	}
	return nil
}

// respondItems fills the replies, the resolves and the reviewers of the screen from the
// store's drafts and choices, joined to what was read on GitHub: a thread whose node id the
// reading did not have (one the store says is of this pull request but GitHub does not) is
// left out (design.md 6.2).
func (p *Publish) respondItems(ctx context.Context, c review.Change, link review.PRLink, read review.PRRead, head string,
	out *readmodel.RespondPreview) error {
	byNode := map[string]review.GHThreadRead{}
	for _, t := range read.Threads {
		byNode[t.NodeID] = t
	}
	return p.store.View(ctx, func(tx Tx) error {
		v, err := loadView(tx, c)
		if err != nil {
			return err
		}
		replies, err := tx.RepliesOfChange(c.ID)
		if err != nil {
			return err
		}
		live := map[string]review.GHReply{}
		for _, r := range replies {
			if r.State == review.ReplyDraft && r.ChangeID == c.ID {
				live[r.ThreadID] = r
			}
		}
		answered := map[string]bool{} // the threads this approval answers
		for _, th := range v.threads {
			if !th.IsGitHub() || th.GH.Gone {
				continue
			}
			r, hasReply := live[th.ID]
			picked := hasReply && r.Picked
			if !picked && !th.ResolveOnSend {
				continue
			}
			conv := th.GH.Subject == review.SubjectConversation
			var gt review.GHThreadRead
			if !conv {
				var ok bool
				if gt, ok = byNode[th.GH.NodeID]; !ok || th.GH.NodeID == "" {
					out.Unshown++
					continue
				}
			}
			first := ""
			for _, cm := range v.comments[th.ID] {
				if cm.IsGitHub() {
					first = review.LoginOf(cm.Author)
					break
				}
			}
			// Resolved only when the viewer started the thread, as GitHub's reading says (the
			// store's choice may have been written by another process, design.md 5.3).
			// And only when that first comment is the one the store recorded as the thread's
			// start (review.StarterRecorded): else it is not the viewer's for the approval
			// either.
			started := !conv && gt.StartedBy(read.Snapshot.ViewerLogin)
			recorded := !conv && review.StarterRecorded(th, gt.FirstCommentID, v.threads, replies)
			mine := started && recorded
			item := readmodel.RespondItem{ThreadID: th.ID, NodeID: gt.NodeID, Label: threadLabel(th, first),
				CanResolve: !conv && gt.CanResolve && !gt.Resolved && mine, Mine: mine}
			if picked {
				item.Kind, item.ReplyID = string(outbox.KindReply), r.ID
				if conv {
					item.Kind = string(outbox.KindComment)
				}
				item.WrittenBy, item.AuthorKind = termsafe.String(string(r.WrittenBy)), string(r.WrittenBy.Kind())
				body, err := p.replyBody(ctx, tx, link, th, r, head)
				if err != nil {
					return err
				}
				item.Body, item.Hidden = body, review.HiddenParts(body)
				item.CanSend = conv || gt.CanReply
				switch {
				case !item.CanSend:
					item.Why = "GitHub でこのスレッドに返信できません"
				case outbox.CheckSent(body) != nil:
					item.CanSend, item.Why = false, outbox.ErrBodyTooLong.Error()
				}
				item.Selected = item.CanSend
				item.Resolve = th.ResolveOnSend && item.CanResolve
				out.Replies = append(out.Replies, item)
				if item.Selected {
					answered[th.ID] = true
				}
				continue
			}
			item.Kind = string(outbox.KindResolve)
			item.CanSend = item.CanResolve
			switch {
			case item.CanSend:
			case conv:
				item.Why = "会話は解決できません"
			case !started:
				item.Why = review.ErrNotStarter.Error()
			case !recorded:
				item.Why = review.ErrStarterUnknown.Error()
			default:
				item.Why = "GitHub でこのスレッドを解決できません"
			}
			item.Selected = item.CanSend
			out.Resolves = append(out.Resolves, item)
			if item.Selected {
				answered[th.ID] = true
			}
		}
		// Who may be asked again: the repository's people whose latest review asked for
		// changes or commented, not asked now; chosen at first only when none of their
		// threads is left unanswered (design.md 5.4).
		left := 0
		for _, r := range read.Snapshot.Reviewers {
			if !r.Insider || r.Requested || r.ID == "" || (r.State != "CHANGES_REQUESTED" && r.State != "COMMENTED") {
				continue
			}
			if strings.EqualFold(r.Login, read.Snapshot.ViewerLogin) {
				continue
			}
			n := 0
			for _, th := range v.threads {
				if !th.IsGitHub() || th.GH.Gone || th.State == review.ThreadResolved || answered[th.ID] ||
					th.GH.Subject == review.SubjectConversation {
					continue
				}
				for _, cm := range v.comments[th.ID] {
					if cm.IsGitHub() && strings.EqualFold(review.LoginOf(cm.Author), r.Login) {
						n++
						break
					}
				}
			}
			out.Reviewers = append(out.Reviewers, readmodel.RespondReviewer{ID: r.ID, Login: termsafe.String(r.Login),
				State: r.State, Selected: n == 0, Left: n})
		}
		for _, th := range v.threads {
			if th.IsGitHub() && !th.GH.Gone && th.State != review.ThreadResolved && !answered[th.ID] &&
				th.GH.Subject != review.SubjectConversation {
				left++
			}
		}
		if left > 0 {
			out.Warnings = append(out.Warnings, fmt.Sprintf("未対応の GitHub のスレッドが %d 件あります (送らずに残ります)", left))
		}
		if out.Unshown > 0 {
			out.Warnings = append(out.Warnings, fmt.Sprintf("GitHub のこの PR に見つからないスレッドの下書き・解決 %d 件は出していません", out.Unshown))
		}
		return nil
	})
}

// ApproveRespond queues what the confirmation screen to respond showed and the user kept
// selected (spec: 返信の承認は内容に結ぶ): in one transaction, the screen's values (GitHub's,
// as read when it opened) are compared with the store and git as they are now — the link's
// signature, the drafts' threads and bodies, the head, the push URL and what runs on push
// — and ErrChanged is returned when one differs. Only the TUI's user approves (archtest).
func (p *Publish) ApproveRespond(ctx context.Context, by actor.Actor, pv readmodel.RespondPreview) ([]outbox.Op, error) {
	if err := actor.Check(by, actor.OpApproveRespond); err != nil {
		return nil, err
	}
	if n := pv.Ops(); n > outbox.MaxRespondOps {
		return nil, outbox.ErrTooManyOps
	}
	id, err := p.changeID(ctx, pv.ChangeID)
	if err != nil {
		return nil, err
	}
	if pv.ViewerID == "" || pv.PRNodeID == "" {
		return nil, ErrChanged
	}
	if pv.SendMode != "" && pv.SendMode != readmodel.SendSubmit && pv.SendMode != readmodel.SendPending {
		return nil, ErrChanged
	}
	pending := pv.IsPending()
	if pv.SubmitBlocked() {
		// A reply sent at once would go to the viewer's pending review (GitHub adds a reply
		// without a review's id to it), as the review of another person's pull request.
		return nil, ErrPendingExists
	}
	type want struct {
		item readmodel.RespondItem
		kind outbox.Kind
	}
	var wants []want
	for _, r := range pv.Replies {
		if !r.Selected {
			continue
		}
		if !r.CanSend {
			return nil, ErrChanged
		}
		k := outbox.Kind(r.Kind)
		if k == outbox.KindComment && pending {
			// The conversation's reply is the pending review's body (design-pending.md 3 章).
			if pv.BodyBlocked() {
				return nil, bodyBlockedErr(pv.PendingReview)
			}
			k = outbox.KindReviewBody
		}
		wants = append(wants, want{r, k})
		if r.Resolve {
			if !r.CanResolve {
				return nil, ErrChanged
			}
			wants = append(wants, want{r, outbox.KindResolve})
		}
	}
	for _, r := range pv.Resolves {
		if r.Selected {
			if !r.CanSend {
				return nil, ErrChanged
			}
			wants = append(wants, want{r, outbox.KindResolve})
		}
	}
	var picked []readmodel.RespondReviewer
	for _, r := range pv.Reviewers {
		if r.Selected {
			picked = append(picked, r)
		}
	}
	if len(picked) > maxReviewers {
		return nil, fmt.Errorf("一度に頼めるのは %d 人までです", maxReviewers)
	}
	// Only a thread the screen read on GitHub as the viewer's is resolved, whatever the
	// values handed back say (決めたこと 7).
	for _, w := range wants {
		if w.kind == outbox.KindResolve && !p.isMine(id, w.item.NodeID) {
			return nil, ErrChanged
		}
	}
	ids := make([]string, len(wants)+2) // the approval, the request, then each of wants
	for i := range ids {
		prefix := outbox.PrefixOp
		if i == 0 {
			prefix = outbox.PrefixApproval
		}
		if ids[i], err = p.newID(prefix); err != nil {
			return nil, err
		}
	}
	tokens := make([]string, len(wants))
	for i := range tokens {
		if tokens[i], err = p.token(); err != nil {
			return nil, err
		}
	}
	now := p.now()
	var ops []outbox.Op
	err = p.store.Update(ctx, func(tx Tx) error {
		c, err := tx.Change(id)
		if err != nil {
			return err
		}
		m, _, err := tx.RepoMeta()
		if err != nil {
			return err
		}
		s, err := readOps(tx, id)
		if err != nil {
			return err
		}
		if err := canRespond(c, s, pv.Reapprove); err != nil {
			return err
		}
		link := review.LinkOf(c, m)
		if !linkVerified(p.linker, c, m) || !strings.EqualFold(link.Owner, pv.Owner) || !strings.EqualFold(link.Name, pv.Name) ||
			link.Number != pv.Number || link.NodeID != pv.PRNodeID || c.HeadBranch != pv.Head {
			return ErrChanged
		}
		// git is read inside the transaction: nothing else writes the store meanwhile, and
		// these reads are local and quick.
		pushURL, err := p.git.PushURL(ctx, m.Remote, m.Owner, m.Name)
		if err != nil || pushURL != pv.PushURL {
			return ErrChanged
		}
		local, err := p.git.BranchOID(ctx, c.HeadBranch)
		if err != nil || local != pv.LocalOID || pv.Push != (pv.GitHubOID != local) {
			return ErrChanged
		}
		whole := outbox.RespondPayload{Owner: m.Owner, Name: m.Name, Number: link.Number, PRNodeID: link.NodeID,
			PushURL: pushURL, Remote: m.Remote, Branch: c.HeadBranch, HeadOID: local, GitHubOID: pv.GitHubOID, Push: pv.Push}
		if pending {
			whole.Mode = outbox.ModePending
			if pv.PendingReview != nil {
				whole.PendingCommit = pv.PendingReview.CommitOID
			}
		}
		if pv.Push {
			runs, err := p.git.PushRuns(ctx, m.Remote)
			if err != nil {
				return err
			}
			if len(runs) > readmodel.MaxPushRuns {
				return ErrTooManyPushRuns
			}
			if whole.PushRuns = outbox.PushRunsDigest(runs); whole.PushRuns != pv.PushRunsOf {
				return ErrChanged
			}
		}
		var rops []outbox.RespondOp
		for i, w := range wants {
			th, err := tx.Thread(w.item.ThreadID)
			if err != nil || th.ChangeID != c.ID || !th.IsGitHub() || th.GH.Gone {
				return ErrChanged
			}
			conv := th.GH.Subject == review.SubjectConversation
			if conv != (w.item.NodeID == "") || (!conv && th.GH.NodeID != w.item.NodeID) {
				return ErrChanged
			}
			op := outbox.RespondOp{Kind: w.kind, Target: th.ID, ID: ids[i+2], ThreadNodeID: w.item.NodeID}
			switch w.kind {
			case outbox.KindReply, outbox.KindComment, outbox.KindReviewBody:
				if conv != (w.kind == outbox.KindComment || w.kind == outbox.KindReviewBody) {
					return ErrChanged
				}
				r, ok, err := tx.Reply(w.item.ReplyID)
				if err != nil {
					return err
				}
				if !ok || r.State != review.ReplyDraft || r.ThreadID != th.ID || r.ChangeID != c.ID {
					return ErrChanged
				}
				body, err := p.replyBody(ctx, tx, link, th, r, local)
				if err != nil {
					return err
				}
				if body != w.item.Body {
					return ErrChanged
				}
				op.ReplyID, op.Body, op.Token = r.ID, body, tokens[i]
			case outbox.KindResolve:
				if conv {
					return ErrChanged
				}
			default:
				return ErrChanged
			}
			rops = append(rops, op)
		}
		// Only who the screen showed as ones that may be asked, with the same id and name
		// (request-reviewers design.md 4.4).
		var users []outbox.Reviewer
		var teams []outbox.TeamReviewer
		for _, r := range picked {
			if r.Requested {
				return ErrPickedUnknown
			}
			if err := p.checkPicked(id, m.Owner, r.Team, r.ID, r.Login); err != nil {
				return err
			}
			if r.Team {
				teams = append(teams, outbox.TeamReviewer{ID: r.ID, Slug: r.Login})
			} else {
				users = append(users, outbox.Reviewer{ID: r.ID, Login: r.Login})
			}
		}
		if len(users)+len(teams) > 0 {
			rops = append(rops, outbox.RespondOp{Kind: outbox.KindRequest, ID: ids[1], Reviewers: users, Teams: teams})
		}
		for _, o := range s.all {
			if o.State == outbox.Held || o.State == outbox.Failed || o.State == outbox.Pending {
				// Revoked first: should the transaction fail, the approval is held, not sent.
				if err := p.signer.Revoke(o.ApprovalID); err != nil {
					return err
				}
				if err := o.Discard(now); err != nil {
					return err
				}
				if err := tx.UpdateOp(o); err != nil {
					return err
				}
			}
		}
		pushID, err := p.newID(outbox.PrefixOp)
		if err != nil {
			return err
		}
		pendingID, err := p.newID(outbox.PrefixOp)
		if err != nil {
			return err
		}
		ops, err = outbox.NewRespondApproval(outbox.RespondApproval{ChangeID: c.ID, ApprovalID: ids[0], By: by, At: now,
			Viewer: outbox.Viewer{ID: pv.ViewerID, Login: pv.Viewer}, Whole: whole, PushID: pushID, PendingID: pendingID, Ops: rops})
		if err != nil {
			return err
		}
		for i := range ops {
			if ops[i].Signature, err = p.signer.Sign(outbox.SignedMessage(ops[i])); err != nil {
				return err
			}
		}
		for _, o := range ops {
			if err := tx.InsertOp(o); err != nil {
				return err
			}
		}
		return nil
	})
	return ops, err
}

// maxReviewers is how many people one approval asks to review (GitHub's request takes
// that many).
const maxReviewers = 50

// replyInFlight reports whether an operation sending reply r is not finished (design.md
// 4.4: a reply being sent may not change): pending or sending, or to be looked for and not
// discarded.
func replyInFlight(tx Tx, r review.GHReply) (bool, error) {
	ops, err := tx.OpsOfChange(r.ChangeID)
	if err != nil {
		return false, err
	}
	for _, o := range ops {
		if !outbox.InFlight(o) {
			continue
		}
		for _, id := range o.Drafts() {
			if id == r.ID {
				return true, nil
			}
		}
	}
	return false, nil
}
