package app

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/anchor"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// Sending the review of another person's pull request (openspec/changes/archive/2026-12-06-review-others
// design.md 3 章, design-review.md 2・3 章): the confirmation screen (PrepareReview) made from
// what the sync it runs read on GitHub, kept in memory; the user's approval of what it
// shows, with the kind of review only the user picks (ApproveReview); and the sending of its
// operations (sendReview, from Send), each looked for on GitHub and fingerprinted again
// before it goes. Nothing here is reachable from an agent's entry (archtest).

// ReviewRemote is what sending a review asks of GitHub besides Remote (ghsync.Sender).
type ReviewRemote interface {
	LookReview(ctx context.Context, o outbox.Op) outbox.Seen
	SubmitReview(ctx context.Context, o outbox.Op) outbox.Report
	AddReviewThread(ctx context.Context, o outbox.Op) outbox.Report
}

var (
	// ErrTheirsPushed is the screen refused when GitHub's head is not the one fetched.
	ErrTheirsPushed = errors.New("GitHub の PR に新しい push があります。F で取ってきてから S で開いてください")
	// ErrPendingExists is a review to make and submit while the viewer has a pending one.
	ErrPendingExists = errors.New("GitHub に下書きのレビューがあります。p で積むに切り替えるか、GitHub で Submit か削除をしてから")
	// ErrLinesBlocked is a line comment stacked on a pending review of another commit.
	ErrLinesBlocked = errors.New("GitHub の下書きのレビューは古いコミットのものです。行のコメントを外すか、GitHub で Submit か削除をしてから")
)

// Why an operation to review is held.
const msgAuthorPushed = "作者が push しました。もう一度 S で開いてください"

// canReview is nil when change c may get an approval to review: another person's, open, the
// user's turn, and no operation unfinished (or, approving again, none being sent).
func canReview(c review.Change, s opsState, again bool) error {
	if err := c.CheckOp(actor.OpApproveReview); err != nil {
		return err
	}
	if c.State != review.StateOpen {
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

// linePlace is a line comment's place on the screen.
func linePlace(path string, side string, start, line int) string {
	p := fmt.Sprintf("%s:%d", path, line)
	if start > 0 && start != line {
		p = fmt.Sprintf("%s:%d-%d", path, start, line)
	}
	return termsafe.Path(p) + " (" + side + ")"
}

// reviewLineOf is where the line draft of thread th goes on the diff of head (files): its
// place now, checked to be in the diff (ADR 0105); ok false, with why, when it cannot go.
func reviewLineOf(th review.Thread, head string, files []anchor.File) (outbox.ReviewLine, string, bool) {
	if th.Anchor == nil || th.Current == nil || th.Outdated {
		return outbox.ReviewLine{}, "位置が差分の外になりました", false
	}
	cur := th.Current
	a := anchor.Anchor{Path: cur.Path, Side: th.Anchor.Side, StartLine: cur.StartLine, Line: cur.Line, CommitOID: head}
	if a.StartLine == 0 {
		a.StartLine = a.Line
	}
	if err := anchor.Validate(a, files); err != nil {
		return outbox.ReviewLine{}, "位置が差分の外になりました", false
	}
	l := outbox.ReviewLine{ThreadID: th.ID, Path: cur.Path, Side: string(a.Side), StartLine: a.StartLine, Line: a.Line}
	if l.StartLine == l.Line {
		l.StartLine = 0
	}
	return l, "", true
}

// draftBody is what draft r sends but the marker: its body without what reads as a marker.
func draftBody(r review.GHReply) string { return outbox.ReplyBody(r.Body, "", "", 0, nil) }

// PrepareReview is the confirmation screen to send the review of another person's pull
// request (design-review.md 2 章): it syncs the pull request (which fetches a new head),
// asks GitHub who the token is of, and keeps what GitHub gave in the screen. again: approving
// again after a held or failed operation. It refuses, saying why, when the screen may not
// open.
func (p *Publish) PrepareReview(ctx context.Context, by actor.Actor, changeRef string, again bool) (readmodel.ReviewPreview, error) {
	var out readmodel.ReviewPreview
	if err := actor.Check(by, actor.OpApproveReview); err != nil {
		return out, err
	}
	if p.sync == nil {
		return out, errors.New("レビューを送る仕組みがありません")
	}
	id, err := p.changeID(ctx, changeRef)
	if err != nil {
		return out, err
	}
	c, m, s, err := p.local().load(ctx, id)
	if err != nil {
		return out, err
	}
	if err := canReview(c, s, again); err != nil {
		return out, err
	}
	if !linkVerified(p.linker, c, m) {
		return out, review.ErrLinkUnverified
	}
	_, read, err := p.sync.ReadForSend(ctx, by, id)
	if err != nil {
		return out, err
	}
	if c, m, s, err = p.local().load(ctx, id); err != nil {
		return out, err
	}
	if err := canReview(c, s, again); err != nil {
		return out, err
	}
	link := review.LinkOf(c, m)
	if !linkVerified(p.linker, c, m) || read.Snapshot.NodeID != link.NodeID || read.Snapshot.Number != link.Number {
		return out, review.ErrLinkUnverified
	}
	if read.Snapshot.State != review.PROpen {
		return out, ErrPRNotOpen
	}
	if read.Snapshot.HeadOID != c.HeadOID {
		return out, ErrTheirsPushed
	}
	viewer, err := p.remote.Viewer(ctx)
	if err != nil {
		return out, err
	}
	if out, err = p.local().localReview(ctx, c, m, s, again, read, viewer.Login); err != nil {
		return out, err
	}
	out.Viewer, out.ViewerID = termsafe.String(viewer.Login), viewer.ID
	return out, nil
}

// localReview is the local stage of the screen to send the review of change c, another
// person's pull request (PrepareReview), from the pull request as read (read) with viewer
// the account it was read as: the line drafts on the diff, the body, the replies and the
// resolves. The screen but the viewer.
func (p approvalLocal) localReview(ctx context.Context, c review.Change, m review.RepoMeta, s opsState, again bool,
	read review.PRRead, viewer string) (readmodel.ReviewPreview, error) {
	var out readmodel.ReviewPreview
	if err := canReview(c, s, again); err != nil {
		return out, err
	}
	link := review.LinkOf(c, m)
	files, err := p.git.Diff(ctx, c.BaseOID, c.HeadOID)
	if err != nil {
		return out, err
	}
	out = readmodel.ReviewPreview{ChangeID: c.ID, Repo: termsafe.String(m.Repo()), Owner: m.Owner, Name: m.Name, Number: link.Number,
		PRNodeID: link.NodeID, Title: termsafe.String(c.Title),
		HeadOID: c.HeadOID, SendMode: sendModeOf(p.sendMode), Event: readmodel.ReviewComment, Lines: []readmodel.ReviewItem{},
		Replies: []readmodel.RespondItem{}, Resolves: []readmodel.RespondItem{}, Warnings: []string{}, Reapprove: again}
	if read.Theirs != nil {
		out.Author = termsafe.String(read.Theirs.Author.Login)
	}
	if pr := read.Pending; pr != nil {
		out.PendingReview = &readmodel.RespondPending{NodeID: pr.NodeID, CommitOID: pr.CommitOID, Comments: pr.Comments,
			HasBody: pr.HasBody}
	}
	err = p.store.View(ctx, func(tx ReadTx) error {
		ths, err := tx.Threads(c.ID)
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
		picked := 0
		for _, th := range ths {
			r, ok := live[th.ID]
			if !ok {
				continue
			}
			body := draftBody(r)
			item := readmodel.ReviewItem{ThreadID: th.ID, ReplyID: r.ID, WrittenBy: termsafe.String(string(r.WrittenBy)),
				AuthorKind: string(r.WrittenBy.Kind()), Body: body, Hidden: review.HiddenParts(body), CanSend: true}
			if outbox.CheckSent(body) != nil {
				item.CanSend, item.Why = false, outbox.ErrBodyTooLong.Error()
			}
			switch {
			case th.IsGitHub() && th.GH.Subject == review.SubjectConversation && !th.GH.Gone:
				item.Label = "本文"
				item.Selected = item.CanSend && r.Picked
				b := item
				out.Body = &b
			case th.IsLineDraftThread(c) && th.State != review.ThreadResolved:
				l, why, ok := reviewLineOf(th, c.HeadOID, files)
				if th.Anchor != nil {
					item.Label = linePlace(th.Anchor.Path, string(th.Anchor.Side), th.Anchor.StartLine, th.Anchor.Line)
				}
				if ok {
					item.Path, item.Side, item.StartLine, item.Line = l.Path, l.Side, l.StartLine, l.Line
					item.Label = linePlace(l.Path, l.Side, l.StartLine, l.Line)
				} else if item.CanSend {
					item.CanSend, item.Why = false, why
				}
				item.Selected = item.CanSend && r.Picked && picked < outbox.MaxReviewLines
				if item.Selected {
					picked++
				}
				out.Lines = append(out.Lines, item)
			}
		}
		return nil
	})
	if err != nil {
		return out, err
	}
	if err := p.reviewThreadItems(ctx, c, read, viewer, &out); err != nil {
		return out, err
	}
	if n := len(out.Lines); n > outbox.MaxReviewLines {
		out.Warnings = append(out.Warnings, fmt.Sprintf("行のコメントは一度に %d までです (下書きは %d)", outbox.MaxReviewLines, n))
	}
	if out.PendingReview != nil {
		out.Warnings = append(out.Warnings, fmt.Sprintf("GitHub に下書きのレビューがあります (コメント %d 件)", out.PendingReview.Comments))
	}
	return out, nil
}

// reviewThreadItems are the screen's replies to GitHub review threads and its resolves
// (design-review.md 4.3): a thread with a draft picked or the user's choice to resolve it,
// found in what the sync read on GitHub now. Whether it is the viewer's (and so may be
// resolved) is what GitHub said of its first comment, never the store's (another process
// may have written the choice into it).
func (p approvalLocal) reviewThreadItems(ctx context.Context, c review.Change, read review.PRRead, viewer string,
	out *readmodel.ReviewPreview) error {
	byNode := map[string]review.GHThreadRead{}
	for _, t := range read.Threads {
		byNode[t.NodeID] = t
	}
	return p.store.View(ctx, func(tx ReadTx) error {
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
		unshown := 0
		for _, th := range v.threads {
			if !th.IsGitHub() || th.GH.Gone || th.GH.Subject == review.SubjectConversation {
				continue
			}
			r, hasReply := live[th.ID]
			picked := hasReply && r.Picked
			if !picked && !th.ResolveOnSend {
				continue
			}
			gt, ok := byNode[th.GH.NodeID]
			if !ok || th.GH.NodeID == "" {
				unshown++
				continue
			}
			// The label is GitHub's thread as read now (its place and who started it): what
			// is sent goes to that node, whatever the store says of it.
			shown := th
			shown.Anchor, shown.GH.Path, shown.GH.Subject = gt.Anchor, gt.Path, gt.Subject
			// The viewer's: GitHub's first comment is the viewer's, and it is the one the store
			// recorded as the thread's start (else it may be a reply heading the thread now
			// that its first comment was deleted).
			started := gt.StartedBy(viewer)
			recorded := review.StarterRecorded(th, gt.FirstCommentID, v.threads, replies)
			mine := started && recorded
			item := readmodel.RespondItem{ThreadID: th.ID, NodeID: gt.NodeID, Label: threadLabel(shown, review.LoginOf(gt.Starter)),
				CanResolve: gt.CanResolve && !gt.Resolved && mine, Mine: mine}
			if picked {
				body := draftBody(r)
				item.Kind, item.ReplyID = string(outbox.KindReply), r.ID
				item.WrittenBy, item.AuthorKind = termsafe.String(string(r.WrittenBy)), string(r.WrittenBy.Kind())
				item.Body, item.Hidden = body, review.HiddenParts(body)
				item.CanSend = gt.CanReply
				switch {
				case !item.CanSend:
					item.Why = "GitHub でこのスレッドに返信できません"
				case strings.TrimSpace(body) == "":
					item.CanSend, item.Why = false, "返信が空です"
				case outbox.CheckSent(body) != nil:
					item.CanSend, item.Why = false, outbox.ErrBodyTooLong.Error()
				}
				item.Selected = item.CanSend
				if item.CanSend {
					item.Resolve = th.ResolveOnSend && item.CanResolve
					out.Replies = append(out.Replies, item)
					continue
				}
				// A reply that cannot go is shown as it is, and its thread's resolve, when
				// chosen, as a resolve of its own row (shown, and put out with space).
				out.Replies = append(out.Replies, item)
				if !th.ResolveOnSend {
					continue
				}
				item = readmodel.RespondItem{ThreadID: item.ThreadID, NodeID: item.NodeID, Label: item.Label,
					CanResolve: item.CanResolve, Mine: item.Mine}
			}
			item.Kind = string(outbox.KindResolve)
			item.CanSend = item.CanResolve
			switch {
			case item.CanSend:
			case !started:
				item.Why = review.ErrNotStarter.Error()
			case !recorded:
				item.Why = review.ErrStarterUnknown.Error()
			case gt.Resolved:
				item.Why = "GitHub で解決済みです"
			default:
				item.Why = "GitHub でこのスレッドを解決できません"
			}
			item.Selected = item.CanSend
			out.Resolves = append(out.Resolves, item)
		}
		if unshown > 0 {
			out.Warnings = append(out.Warnings, fmt.Sprintf("GitHub のこの PR に見つからないスレッドの返信・解決 %d 件は出していません", unshown))
		}
		return nil
	})
}

// ApproveReview queues the review the confirmation screen showed, with the kind and the
// drafts the user kept selected (design-review.md 2 章): in one transaction, the screen's
// values are compared with the store and git as they are now — the link's signature, the
// head, each draft's thread, place and body — and ErrChanged is returned when one differs.
// Only the TUI's user approves (archtest), and only the user picks the kind.
func (p *Publish) ApproveReview(ctx context.Context, by actor.Actor, pv readmodel.ReviewPreview) ([]outbox.Op, error) {
	if err := actor.Check(by, actor.OpApproveReview); err != nil {
		return nil, err
	}
	if err := refuseWebApprove(by); err != nil {
		return nil, err
	}
	pl, err := p.planReview(ctx, pv)
	if err != nil {
		return nil, err
	}
	return p.queue(ctx, by, pl, nil)
}

// reviewPlan is an approval to review, checked before its transaction.
type reviewPlan struct {
	p                        *Publish
	pv                       readmodel.ReviewPreview
	id                       string
	pending                  bool
	event                    string
	lines                    []readmodel.ReviewItem
	body                     *readmodel.ReviewItem
	replies, resolves        []readmodel.RespondItem
	c0                       review.Change
	files                    []anchor.File
	opIDs, tokens, threadIDs []string
	replyTokens              []string
	approvalID               string
	now                      time.Time
}

func (pl *reviewPlan) at() time.Time { return pl.now }

// planReview checks pv before the transaction, reads the diff its lines are placed on and
// makes the new operations' ids.
func (p *Publish) planReview(ctx context.Context, pv readmodel.ReviewPreview) (*reviewPlan, error) {
	id, err := p.changeID(ctx, pv.ChangeID)
	if err != nil {
		return nil, err
	}
	if pv.ViewerID == "" || pv.PRNodeID == "" || !review.ValidOID(pv.HeadOID) {
		return nil, ErrChanged
	}
	pending := pv.IsPending()
	switch {
	case pv.SendMode != readmodel.SendSubmit && pv.SendMode != readmodel.SendPending:
		return nil, ErrChanged
	case !pending && !outbox.ValidEvent(pv.Event):
		return nil, outbox.ErrBadEvent
	case pv.SubmitBlocked():
		return nil, ErrPendingExists
	}
	event := pv.Event
	if pending {
		event = ""
	}
	var lines []readmodel.ReviewItem
	seenThread := map[string]bool{}
	for _, l := range pv.Lines {
		if l.Selected {
			// A thread (and its draft) goes once: the screen's values are not trusted to
			// hold each once.
			if !l.CanSend || seenThread[l.ThreadID] || (pv.Body != nil && l.ThreadID == pv.Body.ThreadID) {
				return nil, ErrChanged
			}
			seenThread[l.ThreadID] = true
			lines = append(lines, l)
		}
	}
	var body *readmodel.ReviewItem
	if pv.Body != nil && pv.Body.Selected {
		if !pv.Body.CanSend {
			return nil, ErrChanged
		}
		body = pv.Body
	}
	// The replies and the resolves (design-review.md 4.3): a thread once each, and resolved
	// only when GitHub said, as the screen opened, that the viewer started it.
	var replies, resolves []readmodel.RespondItem
	seenReply, seenResolve := map[string]bool{}, map[string]bool{}
	resolve := func(it readmodel.RespondItem) error {
		if !it.CanResolve || !it.Mine || it.NodeID == "" || seenResolve[it.ThreadID] {
			return ErrChanged
		}
		seenResolve[it.ThreadID] = true
		resolves = append(resolves, it)
		return nil
	}
	for _, it := range pv.Replies {
		if it.Selected {
			if !it.CanSend || it.NodeID == "" || it.ReplyID == "" || seenReply[it.ThreadID] || seenThread[it.ThreadID] {
				return nil, ErrChanged
			}
			seenReply[it.ThreadID] = true
			replies = append(replies, it)
		}
		if it.Resolve {
			if err := resolve(it); err != nil {
				return nil, err
			}
		}
	}
	for _, it := range pv.Resolves {
		if it.Selected {
			if err := resolve(it); err != nil {
				return nil, err
			}
		}
	}
	review0 := event == outbox.EventApprove || body != nil || len(lines) > 0
	threads := len(replies) + len(resolves)
	switch {
	case len(lines) > outbox.MaxReviewLines:
		return nil, outbox.ErrTooManyLines
	case len(lines) > 0 && pv.LinesBlocked():
		return nil, ErrLinesBlocked
	case body != nil && pv.BodyBlocked():
		return nil, bodyBlockedErr(pv.PendingReview)
	case !pending && !review0 && (event != outbox.EventComment || threads == 0):
		return nil, outbox.ErrReviewEmpty
	case pending && body == nil && len(lines) == 0 && threads == 0:
		return nil, outbox.ErrNothingToSend
	case len(lines)+threads+2 > outbox.MaxReviewOps:
		return nil, outbox.ErrTooManyReviewOps
	}
	var c0 review.Change
	if err := p.store.View(ctx, func(tx ReadTx) error {
		var err error
		c0, err = tx.Change(id)
		return err
	}); err != nil {
		return nil, err
	}
	if c0.HeadOID != pv.HeadOID {
		return nil, ErrChanged
	}
	files, err := p.git.Diff(ctx, c0.BaseOID, c0.HeadOID)
	if err != nil {
		return nil, err
	}
	opIDs := make([]string, len(lines)+2)
	for i := range opIDs {
		if opIDs[i], err = p.newID(outbox.PrefixOp); err != nil {
			return nil, err
		}
	}
	tokens := make([]string, len(lines)+1)
	for i := range tokens {
		if tokens[i], err = p.token(); err != nil {
			return nil, err
		}
	}
	threadIDs := make([]string, threads)
	for i := range threadIDs {
		if threadIDs[i], err = p.newID(outbox.PrefixOp); err != nil {
			return nil, err
		}
	}
	replyTokens := make([]string, len(replies))
	for i := range replyTokens {
		if replyTokens[i], err = p.token(); err != nil {
			return nil, err
		}
	}
	approvalID, err := p.newID(outbox.PrefixApproval)
	if err != nil {
		return nil, err
	}
	return &reviewPlan{p: p, pv: pv, id: id, pending: pending, event: event, lines: lines, body: body, replies: replies,
		resolves: resolves, c0: c0, files: files, opIDs: opIDs, tokens: tokens, threadIDs: threadIDs, replyTokens: replyTokens,
		approvalID: approvalID, now: p.now()}, nil
}

// build compares the screen's values with the change, its threads and drafts as they are
// now (ErrChanged when one differs) and makes the operations, writing nothing.
func (pl *reviewPlan) build(ctx context.Context, tx ReadTx, by actor.Actor) ([]outbox.Op, opsState, error) {
	pv, id, pending, event, lines, body, replies, resolves := pl.pv, pl.id, pl.pending, pl.event, pl.lines, pl.body, pl.replies, pl.resolves
	p, c0, files, opIDs, tokens, threadIDs, replyTokens, approvalID, now := pl.p, pl.c0, pl.files, pl.opIDs, pl.tokens, pl.threadIDs,
		pl.replyTokens, pl.approvalID, pl.now
	var ops []outbox.Op
	var s opsState
	err := func() error {
		c, err := tx.Change(id)
		if err != nil {
			return err
		}
		m, _, err := tx.RepoMeta()
		if err != nil {
			return err
		}
		s, err = readOps(tx, id)
		if err != nil {
			return err
		}
		if err := canReview(c, s, pv.Reapprove); err != nil {
			return err
		}
		link := review.LinkOf(c, m)
		if !linkVerified(p.linker, c, m) || !strings.EqualFold(link.Owner, pv.Owner) || !strings.EqualFold(link.Name, pv.Name) ||
			link.Number != pv.Number || link.NodeID != pv.PRNodeID || c.HeadOID != pv.HeadOID || c.BaseOID != c0.BaseOID {
			return ErrChanged
		}
		var rls []outbox.ReviewLine
		for _, item := range lines {
			th, err := tx.Thread(item.ThreadID)
			if err != nil || !th.IsLineDraftThread(c) || th.State == review.ThreadResolved {
				return ErrChanged
			}
			l, _, ok := reviewLineOf(th, c.HeadOID, files)
			if !ok || l.Path != item.Path || l.Side != item.Side || l.StartLine != item.StartLine || l.Line != item.Line {
				return ErrChanged
			}
			r, ok, err := tx.Reply(item.ReplyID)
			if err != nil {
				return err
			}
			if !ok || r.State != review.ReplyDraft || r.ThreadID != th.ID || r.ChangeID != c.ID || draftBody(r) != item.Body {
				return ErrChanged
			}
			l.ReplyID, l.Body = r.ID, item.Body
			rls = append(rls, l)
		}
		var rb *outbox.ReviewBody
		if body != nil {
			th, err := tx.Thread(body.ThreadID)
			if err != nil || th.ChangeID != c.ID || !th.IsGitHub() || th.GH.Subject != review.SubjectConversation || th.GH.Gone {
				return ErrChanged
			}
			r, ok, err := tx.Reply(body.ReplyID)
			if err != nil {
				return err
			}
			if !ok || r.State != review.ReplyDraft || r.ThreadID != th.ID || r.ChangeID != c.ID || draftBody(r) != body.Body {
				return ErrChanged
			}
			rb = &outbox.ReviewBody{ThreadID: th.ID, ReplyID: r.ID, Body: body.Body}
		}
		// A reply's and a resolve's thread: the change's review thread on GitHub, still the
		// node the screen read (its id is GitHub's, not the store's).
		ghThreadOf := func(it readmodel.RespondItem) (review.Thread, error) {
			th, err := tx.Thread(it.ThreadID)
			if err != nil || th.ChangeID != c.ID || !th.IsGitHub() || th.GH.Subject == review.SubjectConversation ||
				th.GH.Gone || th.GH.NodeID != it.NodeID {
				return th, ErrChanged
			}
			return th, nil
		}
		var rrs []outbox.ReviewReply
		for i, it := range replies {
			th, err := ghThreadOf(it)
			if err != nil {
				return err
			}
			r, ok, err := tx.Reply(it.ReplyID)
			if err != nil {
				return err
			}
			if !ok || r.State != review.ReplyDraft || r.ThreadID != th.ID || r.ChangeID != c.ID || draftBody(r) != it.Body {
				return ErrChanged
			}
			rrs = append(rrs, outbox.ReviewReply{ThreadID: th.ID, ThreadNodeID: it.NodeID, ReplyID: r.ID, Body: it.Body,
				ID: threadIDs[i], Token: replyTokens[i]})
		}
		var rss []outbox.ReviewResolve
		for i, it := range resolves {
			th, err := ghThreadOf(it)
			if err != nil {
				return err
			}
			rss = append(rss, outbox.ReviewResolve{ThreadID: th.ID, ThreadNodeID: it.NodeID, ID: threadIDs[len(replies)+i]})
		}
		whole := outbox.ReviewPayload{Owner: m.Owner, Name: m.Name, Number: link.Number, PRNodeID: link.NodeID, HeadOID: c.HeadOID,
			Mode: outbox.ModeSubmit}
		if pending {
			whole.Mode = outbox.ModePending
			if pv.PendingReview != nil {
				whole.PendingCommit = pv.PendingReview.CommitOID
			}
		}
		ops, err = outbox.NewReviewApproval(outbox.ReviewApproval{ChangeID: c.ID, ApprovalID: approvalID, By: by, At: now,
			Viewer: outbox.Viewer{ID: pv.ViewerID, Login: pv.Viewer}, Whole: whole, Event: event, Body: rb, Lines: rls,
			Replies: rrs, Resolves: rss, OpIDs: opIDs, Tokens: tokens})
		return err
	}()
	return ops, s, err
}

// sendReview sends o, the next operation of an approval to review.
func (p *Publish) sendReview(ctx context.Context, o outbox.Op, s opsState, c review.Change, m review.RepoMeta,
	res *readmodel.SendResult) (bool, string, error) {
	ap := o.Review
	if ap == nil {
		return p.finish(ctx, o, outbox.Report{Outcome: outbox.Refused, Message: "レビューの中身がありません"}, res)
	}
	switch o.Kind {
	case outbox.KindSubmitReview, outbox.KindPendingReview, outbox.KindReviewThread, outbox.KindReviewBody:
	case outbox.KindReply, outbox.KindResolve:
		return p.sendReviewThread(ctx, o, s, c, m, res)
	default:
		return p.finish(ctx, o, outbox.Report{Outcome: outbox.Refused, Message: "知らない種類の操作です"}, res)
	}
	// The look first (design.md 3.3): before the fingerprint, so that what GitHub has is
	// never sent again, whatever changed since.
	seen := p.remote.LookReview(ctx, o)
	if seen.Failed != nil {
		return p.finish(ctx, o, *seen.Failed, res)
	}
	marked := o.Kind != outbox.KindPendingReview
	if marked {
		others, err := p.verifiedOthers(s.all, o)
		if err != nil {
			return false, "", err
		}
		var col outbox.Collation
		switch o.Kind {
		case outbox.KindSubmitReview:
			col = outbox.CollateSubmit(o, others, seen.Comments, seen.Pending, p.remote.Now())
		case outbox.KindReviewBody:
			col = outbox.CollateBody(o, others, seen.Pending, seen.Comments, p.remote.Now())
		default:
			col = outbox.Collate(o, others, seen.Comments, p.remote.Now())
		}
		// A submit_review found in the pending review was not submitted: not recorded.
		if found := col.Recordable(); len(found) > 0 {
			if err := p.recordFound(ctx, found); err != nil {
				return false, "", err
			}
		}
		// A pending review of the viewer's appeared after the approval (made in the browser):
		// GitHub allows one, so the review is held, not failed (design-review.md 3.3).
		if o.Kind == outbox.KindSubmitReview && col.Verdict == outbox.SendNow && seen.Pending != nil {
			return p.finish(ctx, o, outbox.Report{Outcome: outbox.Moved, Message: ErrPendingExists.Error()}, res)
		}
		switch col.Verdict {
		case outbox.FoundIt:
			return p.finish(ctx, o, outbox.Report{Outcome: outbox.Sent, Result: col.Result, Found: true}, res)
		case outbox.HoldIt:
			msg := outbox.ErrSentBefore.In(i18n.Default())
			if col.Why != "" {
				msg = col.Why
			}
			msg, err := p.heldBodyWhy(ctx, o, s.byApprov[o.ApprovalID], c, m, msg)
			if err != nil {
				return false, "", err
			}
			return p.finish(ctx, o, outbox.Report{Outcome: outbox.Moved, Message: msg}, res)
		case outbox.WaitMore:
			return false, msgLooking, nil
		}
	}
	switch {
	case !seen.Found || seen.PullRequestID != ap.PRNodeID:
		return p.finish(ctx, o, outbox.Report{Outcome: outbox.Moved, Message: msgNotThisPR}, res)
	case !seen.Open:
		return p.finish(ctx, o, outbox.Report{Outcome: outbox.Refused, Message: msgPRNotOpen}, res)
	case seen.HeadOID != ap.HeadOID:
		return p.finish(ctx, o, outbox.Report{Outcome: outbox.Moved, Message: msgAuthorPushed}, res)
	}
	cur, msg, err := p.reviewNow(ctx, o, c, m)
	if err != nil {
		return false, "", err
	}
	if msg != "" {
		return p.finish(ctx, o, outbox.Report{Outcome: outbox.Moved, Message: msg}, res)
	}
	if outbox.ReviewDigest(o.Kind, cur, o.Viewer.ID) != o.Digest || outbox.ReviewDigest(o.Kind, *ap, o.Viewer.ID) != o.Digest {
		return p.finish(ctx, o, outbox.Report{Outcome: outbox.Moved,
			Message: msgChangedAfter + strings.Join(outbox.ReviewChanges(o.Kind, *ap, cur), "、")}, res)
	}
	viewer, err := p.remote.Viewer(ctx)
	switch {
	case err != nil:
		return p.finish(ctx, o, outbox.Report{Outcome: outbox.NotSent, Message: termsafe.String(err.Error())}, res)
	case viewer.ID != o.Viewer.ID:
		return p.finish(ctx, o, outbox.Report{Outcome: outbox.Moved,
			Message: termsafe.String("GitHub のアカウントが承認したときと違います (@" + o.Viewer.Login + " → @" + viewer.Login + ")")}, res)
	}
	if handled, done, msg, err := p.begin(ctx, &o, marked, res); handled {
		return done, msg, err
	}
	var r outbox.Report
	switch o.Kind {
	case outbox.KindSubmitReview:
		r = p.remote.SubmitReview(ctx, o)
	case outbox.KindPendingReview:
		body, err := p.bodyToMake(ctx, o, s.byApprov[o.ApprovalID], c, m)
		if err != nil {
			return false, "", err
		}
		r = p.remote.EnsurePending(ctx, o, body)
	case outbox.KindReviewThread:
		r = p.remote.AddReviewThread(ctx, o)
	case outbox.KindReviewBody:
		r = p.remote.ReviewBody(ctx, o)
	}
	return p.finish(ctx, o, r, res)
}

// sendReviewThread sends o, a reply to a GitHub review thread or a resolve of one, of an
// approval to review (design-review.md 4.3). A reply is looked for on GitHub first (design.md
// 3.3), so that one GitHub has is never sent again; either goes only to a thread of the
// approved pull request, and a resolve only of a thread GitHub says now the viewer started
// (design.md 0 章の 5). The fingerprint is made again from what is there now.
func (p *Publish) sendReviewThread(ctx context.Context, o outbox.Op, s opsState, c review.Change, m review.RepoMeta,
	res *readmodel.SendResult) (bool, string, error) {
	ap := o.Review
	seen := p.remote.Look(ctx, o)
	if seen.Failed != nil {
		return p.finish(ctx, o, *seen.Failed, res)
	}
	reply := o.Kind == outbox.KindReply
	if reply {
		others, err := p.verifiedOthers(s.all, o)
		if err != nil {
			return false, "", err
		}
		col := outbox.Collate(o, others, seen.Comments, p.remote.Now())
		if found := col.Recordable(); len(found) > 0 {
			if err := p.recordFound(ctx, found); err != nil {
				return false, "", err
			}
		}
		switch col.Verdict {
		case outbox.FoundIt:
			return p.finish(ctx, o, outbox.Report{Outcome: outbox.Sent, Result: col.Result, Found: true}, res)
		case outbox.HoldIt:
			msg := outbox.ErrSentBefore.In(i18n.Default())
			if col.Why != "" {
				msg = col.Why
			}
			return p.finish(ctx, o, outbox.Report{Outcome: outbox.Moved, Message: msg}, res)
		case outbox.WaitMore:
			return false, msgLooking, nil
		}
	}
	switch {
	case !seen.Found:
		return p.finish(ctx, o, outbox.Report{Outcome: outbox.Refused, Message: msgThreadGone}, res)
	case seen.PullRequestID != ap.PRNodeID:
		return p.finish(ctx, o, outbox.Report{Outcome: outbox.Moved, Message: msgNotThisPR}, res)
	case reply && (!seen.CanReply || !seen.Open):
		return p.finish(ctx, o, outbox.Report{Outcome: outbox.Refused, Message: msgCannotReply}, res)
	case !reply && (seen.StarterID == "" || seen.StarterID != o.Viewer.ID):
		return p.finish(ctx, o, outbox.Report{Outcome: outbox.Refused, Message: review.ErrNotStarter.Error()}, res)
	}
	if !reply {
		// The first comment GitHub has now must be the one recorded as the thread's start:
		// one deleted leaves a reply (the viewer's, say) heading another's thread.
		ok, err := p.starterRecorded(ctx, c, o.Target, seen.StarterCommentID)
		if err != nil {
			return false, "", err
		}
		if !ok {
			return p.finish(ctx, o, outbox.Report{Outcome: outbox.Refused, Message: review.ErrStarterUnknown.Error()}, res)
		}
	}
	cur, msg, err := p.reviewNow(ctx, o, c, m)
	if err != nil {
		return false, "", err
	}
	if msg != "" {
		return p.finish(ctx, o, outbox.Report{Outcome: outbox.Moved, Message: msg}, res)
	}
	if outbox.ReviewDigest(o.Kind, cur, o.Viewer.ID) != o.Digest || outbox.ReviewDigest(o.Kind, *ap, o.Viewer.ID) != o.Digest {
		return p.finish(ctx, o, outbox.Report{Outcome: outbox.Moved,
			Message: msgChangedAfter + strings.Join(outbox.ReviewChanges(o.Kind, *ap, cur), "、")}, res)
	}
	viewer, err := p.remote.Viewer(ctx)
	switch {
	case err != nil:
		return p.finish(ctx, o, outbox.Report{Outcome: outbox.NotSent, Message: termsafe.String(err.Error())}, res)
	case viewer.ID != o.Viewer.ID:
		return p.finish(ctx, o, outbox.Report{Outcome: outbox.Moved,
			Message: termsafe.String("GitHub のアカウントが承認したときと違います (@" + o.Viewer.Login + " → @" + viewer.Login + ")")}, res)
	}
	if !reply && seen.Resolved {
		// Resolved on GitHub already: nothing to send.
		return p.finish(ctx, o, outbox.Report{Outcome: outbox.Sent, Result: outbox.Result{At: seen.At}}, res)
	}
	if handled, done, msg, err := p.begin(ctx, &o, reply, res); handled {
		return done, msg, err
	}
	var r outbox.Report
	if reply {
		r = p.remote.Reply(ctx, o)
	} else {
		r = p.remote.Resolve(ctx, o)
	}
	return p.finish(ctx, o, r, res)
}

// starterRecorded reports whether firstID, the first comment GitHub has now of the store's
// thread threadID of change c, is the one the store knows as its start
// (review.StarterRecorded).
func (p *Publish) starterRecorded(ctx context.Context, c review.Change, threadID, firstID string) (bool, error) {
	ok := false
	err := p.store.View(ctx, func(tx ReadTx) error {
		th, err := tx.Thread(threadID)
		if err != nil || th.ChangeID != c.ID {
			return ignoreNotFound(err)
		}
		threads, err := tx.Threads(c.ID)
		if err != nil {
			return err
		}
		replies, err := tx.RepliesOfChange(c.ID)
		if err != nil {
			return err
		}
		ok = review.StarterRecorded(th, firstID, threads, replies)
		return nil
	})
	return ok, err
}

// reviewNow is o's payload with what is there now in place of what may change: the link,
// the change's head, and o's own drafts — each line's place on the head's diff and each
// draft's body as the store has them. msg says why o is held outright.
func (p *Publish) reviewNow(ctx context.Context, o outbox.Op, c review.Change, m review.RepoMeta) (outbox.ReviewPayload, string, error) {
	ap := *o.Review
	cur := ap
	cur.Lines = append([]outbox.ReviewLine(nil), ap.Lines...)
	if !linkVerified(p.linker, c, m) {
		return cur, msgLinkChanged, nil
	}
	link := review.LinkOf(c, m)
	cur.Owner, cur.Name, cur.Number, cur.PRNodeID, cur.HeadOID = link.Owner, link.Name, link.Number, link.NodeID, c.HeadOID
	var files []anchor.File
	if ap.Line != nil || len(ap.Lines) > 0 {
		var err error
		if files, err = p.git.Diff(ctx, c.BaseOID, c.HeadOID); err != nil {
			return cur, termsafe.String(msgChangedAfter + err.Error()), nil
		}
	}
	err := p.store.View(ctx, func(tx ReadTx) error {
		if o.Kind == outbox.KindReply || o.Kind == outbox.KindResolve {
			// The thread o goes to and, for a reply, its draft, as the store has them now.
			th, err := tx.Thread(o.Target)
			if err != nil || th.ChangeID != c.ID || !th.IsGitHub() || th.GH.Subject == review.SubjectConversation || th.GH.Gone {
				cur.ThreadNodeID, cur.Body = "\x00gone", ""
				return nil
			}
			cur.ThreadNodeID = th.GH.NodeID
			if o.Kind == outbox.KindResolve {
				return nil
			}
			cur.Body = ""
			r, ok, err := tx.Reply(ap.ReplyID)
			if err != nil {
				return err
			}
			if ok && r.State == review.ReplyDraft && r.ThreadID == th.ID && r.ChangeID == c.ID {
				cur.Body = draftBody(r)
			}
			return nil
		}
		lineNow := func(l outbox.ReviewLine) (outbox.ReviewLine, error) {
			gone := outbox.ReviewLine{ThreadID: l.ThreadID, ReplyID: l.ReplyID}
			th, err := tx.Thread(l.ThreadID)
			if err != nil || !th.IsLineDraftThread(c) || th.State == review.ThreadResolved {
				return gone, nil
			}
			now, _, ok := reviewLineOf(th, c.HeadOID, files)
			if !ok {
				return gone, nil
			}
			r, ok, err := tx.Reply(l.ReplyID)
			if err != nil {
				return gone, err
			}
			if !ok || r.State != review.ReplyDraft || r.ThreadID != th.ID {
				return gone, nil
			}
			now.ReplyID, now.Body = r.ID, draftBody(r)
			return now, nil
		}
		if ap.ReplyID != "" {
			cur.Body = ""
			r, ok, err := tx.Reply(ap.ReplyID)
			if err != nil {
				return err
			}
			if ok && r.State == review.ReplyDraft && r.ChangeID == c.ID {
				if th, err := tx.Thread(r.ThreadID); err == nil && th.IsGitHub() && th.GH.Subject == review.SubjectConversation &&
					(o.Kind != outbox.KindReviewBody || th.ID == o.Target) {
					cur.Body = draftBody(r)
				}
			}
		}
		if ap.Line != nil {
			l, err := lineNow(*ap.Line)
			if err != nil {
				return err
			}
			cur.Line = &l
		}
		for i, l := range ap.Lines {
			var err error
			if cur.Lines[i], err = lineNow(l); err != nil {
				return err
			}
		}
		return nil
	})
	return cur, "", err
}

// recordReview records what a done operation to review made (design-review.md 3.4), in the
// transaction that records it done: its drafts posted (stacked on the pending review, but
// for a submitted review) and the local line threads resolved. own: o was sent now; else o
// was found sent by a look for another, and a draft becomes posted only when it is still
// what o sent. A reply to a GitHub thread and a resolve are recorded as those of an approval
// to respond are (the reply's draft posted, the thread answered or resolved).
func (p *Publish) recordReview(ctx context.Context, tx Tx, o outbox.Op, own bool, now time.Time) error {
	ap := o.Review
	if ap == nil {
		return nil
	}
	if o.Kind == outbox.KindReply || o.Kind == outbox.KindResolve {
		x := o
		rp := ap.AsRespond()
		x.Respond = &rp
		return p.recordRespond(ctx, tx, x, own, now)
	}
	stacked := o.Kind != outbox.KindSubmitReview
	post := func(replyID, sent string, line bool) error {
		r, ok, err := tx.Reply(replyID)
		if err != nil || !ok || r.State != review.ReplyDraft || r.ChangeID != o.ChangeID {
			return err
		}
		if !own && draftBody(r) != sent {
			return nil
		}
		if _, err := tx.PostReply(r.ID, r.ThreadID, sent, o.Result.NodeID, o.Result.URL, stacked, now); err != nil {
			return err
		}
		if !line {
			return nil
		}
		th, err := tx.Thread(r.ThreadID)
		if err != nil {
			return ignoreNotFound(err)
		}
		if th.IsGitHub() || th.State == review.ThreadResolved {
			return nil
		}
		th.State, th.UpdatedAt = review.ThreadResolved, now
		return ignoreNotFound(tx.UpdateThread(th))
	}
	switch o.Kind {
	case outbox.KindSubmitReview:
		if ap.ReplyID != "" {
			if err := post(ap.ReplyID, ap.Body, false); err != nil {
				return err
			}
		}
		for _, l := range ap.Lines {
			if err := post(l.ReplyID, l.Body, true); err != nil {
				return err
			}
		}
	case outbox.KindReviewThread:
		if ap.Line != nil {
			return post(ap.Line.ReplyID, ap.Line.Body, true)
		}
	case outbox.KindReviewBody:
		return post(ap.ReplyID, ap.Body, false)
	}
	return nil
}

// recordReviewed is the end of an approval to review sent through: the change's reviewed
// head is the one the review was of. An approval of only replies and resolves is no review
// of the head (design-review.md 3.4: submit_review, or a line comment or the body stacked
// on the pending review; a pending review made only to stack replies is not).
func recordReviewed(tx Tx, o outbox.Op, now time.Time) error {
	if o.Review == nil {
		return nil
	}
	ops, err := tx.OpsOfApproval(o.ApprovalID)
	if err != nil {
		return err
	}
	reviewed := false
	for _, x := range ops {
		reviewed = reviewed || x.Kind == outbox.KindSubmitReview || x.Kind == outbox.KindReviewThread || x.Kind == outbox.KindReviewBody
	}
	if !reviewed {
		return nil
	}
	c, err := tx.Change(o.ChangeID)
	if err != nil {
		return ignoreNotFound(err)
	}
	c.ReviewedOID, c.UpdatedAt = o.Review.HeadOID, now
	return tx.UpdateChange(c)
}
