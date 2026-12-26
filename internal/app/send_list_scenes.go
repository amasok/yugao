package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/anchor"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// The list of what to send where one screen has all of it (openspec/changes/archive/2026-12-26-send-all
// design.md 2.2): before the pull request is made (the push, the pull request with its title
// and body, the requests to review), and of another person's (the review with its line
// comments, the replies, the resolves).

// ErrSeveralLayers is a change published together with layers under it: approved on the
// screen of the layers, never on the list (ApproveAll takes none).
var ErrSeveralLayers = i18n.Errorf(tSeveralLayers)

// notReached reports whether err is GitHub not read at all, for any change.
func notReached(err error) bool {
	return errors.Is(err, outbox.ErrOffline) || errors.Is(err, outbox.ErrNotLoggedIn) || errors.Is(err, outbox.ErrNoGH)
}

// listScene is the list out of change id, not published here: its screen's rows, or, when
// the screen does not open, why in place of them (SendList.Why). err: GitHub was not
// reached.
func (p *Publish) listScene(ctx context.Context, by actor.Actor, id review.ChangeID, s opsState, out readmodel.SendList, own review.GroupID) (readmodel.SendList, error) {
	theirs := out.Number > 0
	kind := outbox.ApprovalPublish
	var linked *readmodel.LinkPreview
	var linkErr error
	if theirs {
		kind = outbox.ApprovalReview
	} else if linked, linkErr = p.readLink(ctx, by, id); notReached(linkErr) {
		return out, linkErr
	}
	_, again, why := opening{together: true}.on(s, kind)
	switch {
	case why != nil:
	case theirs:
		var pv readmodel.ReviewPreview
		if pv, why = p.PrepareReview(ctx, by, string(id), again); why == nil {
			pv.Resolves = resolveWithReply(pv.Replies, pv.Resolves)
			out.Review, out.Viewer, out.Title = &pv, pv.Viewer, pv.Title
		}
	default:
		var pv readmodel.PublishPreview
		if pv, why = p.preparePublish(ctx, by, string(id), again, true); why == nil {
			if pv.Stack != nil && len(pv.Stack.Layers) > 1 {
				return out, ErrSeveralLayers // (a layer came under it meanwhile)
			}
			out.Publish, out.Viewer, out.Title, out.Draft = &pv, pv.Viewer, pv.Title, pv.Draft
		}
	}
	if ctx.Err() != nil {
		return out, ctx.Err()
	}
	if notReached(why) {
		return out, why
	}
	out.Why = why
	err := p.store.View(ctx, func(tx ReadTx) error {
		c, err := tx.Change(id)
		if err != nil {
			return err
		}
		m, _, err := tx.RepoMeta()
		if err != nil {
			return err
		}
		v, err := loadView(tx, c)
		if err != nil {
			return err
		}
		l := &listing{p: p, tx: tx, c: c, m: m, v: v, out: &out, own: own, linked: linked, linkErr: linkErr}
		switch {
		case out.Publish != nil:
			l.publish(ctx)
		case out.Review != nil:
			if err := l.review(); err != nil {
				return err
			}
		}
		if err := l.seen(); err != nil {
			return err
		}
		for i := range out.Rows {
			if r := &out.Rows[i]; r.Kind == readmodel.SendRowPublish && r.Seen {
				r.By, r.Agent = "", false // (the store does not say who wrote the texts last)
			}
		}
		if err := l.ops(); err != nil {
			return err
		}
		l.pickScene()
		if err := l.keptScene(); err != nil {
			return err
		}
		slices.SortStableFunc(out.Rows, func(a, b readmodel.SendRow) int { return sendRowOrder(a.Kind) - sendRowOrder(b.Kind) })
		return l.group(ctx)
	})
	return out, err
}

// publish are the rows of the screen that makes the pull request.
func (l *listing) publish(ctx context.Context) {
	pv := l.out.Publish
	l.out.PushFrom = l.c.BaseOID
	l.push(ctx, pv.Head, l.c.BaseOID, pv.HeadOID, pv.PushRunsOf, pv.PushURL)
	it := review.SeenPublishItem(l.m.Repo(), l.c.BaseBranch, l.c.HeadBranch, l.c.Title, l.c.Body)
	r := readmodel.SendRow{Kind: readmodel.SendRowPublish, Key: keyPublish, At: -1, Name: pv.Title, Threads: pv.BodyThreads,
		By: termsafe.TextOf(string(l.c.CreatedBy)), Agent: l.c.CreatedBy.Kind() == actor.KindAgent}
	if termsafe.TextOf(l.c.Title) != pv.Title || termsafe.TextOf(l.c.Body) != pv.Body {
		r.Why = ErrChanged // written since the screen was made
	}
	l.add(r, &it)
	for i, x := range pv.Reviewers {
		row := readmodel.SendRow{Kind: readmodel.SendRowRequest, Key: keyRequest + strings.ToLower(x.Name.String()), At: i, Name: x.Name,
			Agent: x.Source == readmodel.SourceAgent, Offer: x.Source == readmodel.SourceSettings}
		if !x.CanPick() {
			row.Why = whyText(x.Why)
		}
		l.add(row, nil)
	}
	if st := pv.Stack; st != nil {
		row := readmodel.SendRow{Kind: readmodel.SendRowStack, Key: keyStack, At: -1, Digest: stackDigest(*st),
			Advice: st.Advice, Agent: st.Advice.Used() && st.Advice.Choice != review.StackNone}
		if !st.CanStack {
			row.Why = whyText(st.Why)
		}
		l.add(row, nil)
	}
}

// stackDigest tells what the row of stack st puts the pull request in from another: while it
// is the same, so is the user's choice of the row, whatever an agent proposes meanwhile.
func stackDigest(st readmodel.PublishStack) string {
	b, err := json.Marshal([]any{st.CanStack, st.AddTo, st.With, st.Size})
	if err != nil {
		panic("app: " + err.Error()) // (plain values)
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// review are the rows of the screen to review another person's pull request.
func (l *listing) review() error {
	pv := l.out.Review
	s, err := readOps(l.tx, l.c.ID)
	if err != nil {
		return err
	}
	if p := pv.Proposal; p.Used() {
		prop, ok, err := l.tx.ReviewProposal(l.c.ID)
		if err != nil {
			return err
		}
		if ok && proposalView(prop, l.c, s).Same(p) {
			it := review.SeenVerdictItem(pv.PRNodeID, prop)
			l.see(string(review.SendVerdict), it)
			l.out.Verdict = review.SeenDigest(it)
		}
	}
	row := readmodel.SendRow{Kind: readmodel.SendRowReview, Key: keyReview, At: -1}
	if b := pv.Body; b != nil {
		th, r, err := l.draft(b.ThreadID)
		if err != nil {
			return err
		}
		of := row
		if b.Memo {
			of.Key, of.Memo = keyThread+b.ThreadID, true
		}
		it := l.drafted(&of, b.SendItem, r, review.SeenReviewItem(pv.PRNodeID, r.Body))
		of.Name, of.Thread = "", string(th.ID)
		if b.Memo {
			l.add(row, nil)
		}
		l.add(of, it)
	} else {
		l.add(row, nil)
	}
	for i, x := range pv.Lines {
		th, r, err := l.draft(x.ThreadID)
		if err != nil {
			return err
		}
		row := readmodel.SendRow{Kind: readmodel.SendRowLine, Key: keyThread + x.ThreadID, At: i, Suggested: x.Suggested}
		it := l.drafted(&row, x.SendItem, r, review.SeenLineItem(th.ID, pv.PRNodeID, x.Path, x.Side, x.StartLine, x.Line, r.Body))
		if x.Path == "" {
			it, row.Name = nil, x.Label // (its line is not in the diff)
		} else {
			row.Name = termsafe.TextOf(lineLabel(x.Path, anchor.Side(x.Side), x.StartLine, x.Line))
		}
		l.add(row, it)
	}
	for i, x := range pv.Replies {
		th, r, err := l.draft(x.ThreadID)
		if err != nil {
			return err
		}
		row := readmodel.SendRow{Kind: readmodel.SendRowReply, Key: keyThread + x.ThreadID, At: i, Name: x.Label}
		it := l.drafted(&row, x.SendItem, r, review.SeenReplyItem(th.ID, x.NodeID, r.Body))
		l.add(row, it)
	}
	for i, x := range pv.Resolves {
		row := readmodel.SendRow{Kind: readmodel.SendRowResolve, Key: keyResolve + x.ThreadID, At: i, Name: x.Label, Thread: x.ThreadID}
		if !x.CanSend {
			row.Why = whyText(x.Why)
		}
		l.add(row, nil)
	}
	// With nothing to say yet, the review's row is only there to be made one.
	r := &l.out.Rows[slices.IndexFunc(l.out.Rows, func(r readmodel.SendRow) bool { return r.Key == keyReview })]
	r.Offer = r.Item == "" && l.out.Verdict == "" && !slices.ContainsFunc(l.out.Rows, func(x readmodel.SendRow) bool {
		return x.Kind == readmodel.SendRowLine && !x.Memo
	})
	return nil
}

// drafted fills row with draft r of the screen's item x, and gives it, the record it asks for
// (nil: the draft is not the one the screen was made of any more).
func (l *listing) drafted(row *readmodel.SendRow, x readmodel.SendItem, r review.GHReply, it review.SendItem) *review.SendItem {
	row.By, row.Agent = x.WrittenBy, x.AuthorKind == string(actor.KindAgent)
	row.Memo, row.Thread, row.Wrote = x.Memo, x.ThreadID, r.UpdatedAt.UTC()
	if !x.CanSend {
		row.Why = whyText(x.Why)
	}
	if r.ID != x.ReplyID || termsafe.TextOf(draftBody(r)) != x.Body {
		row.Why = ErrChanged
		return nil
	}
	return &it
}

// lineLabel names lines start to line of side of path as the lists do.
func lineLabel(path string, side anchor.Side, start, line int) string {
	at := fmt.Sprintf(":%d", line)
	if start > 0 && start != line {
		at = fmt.Sprintf(":%d-%d", start, line)
	}
	return termsafe.Path(path) + at + leftWord(side)
}

// pickScene sets what goes at first (design.md 3.3).
func (l *listing) pickScene() {
	aside := map[string]bool{}
	for _, r := range l.out.Rows {
		aside[r.Thread] = aside[r.Thread] || r.Memo
	}
	for i := range l.out.Rows {
		r := &l.out.Rows[i]
		if r.Why != nil || r.Memo || !r.AllSeen() || r.GivenUp {
			continue
		}
		switch r.Kind {
		case readmodel.SendRowPush:
			r.Picked = r.RunsDigest == ""
		case readmodel.SendRowPublish:
			r.Picked = r.Threads == 0
		case readmodel.SendRowReview:
			r.Picked = !l.out.Review.IsPending() || !l.out.Review.BodyBlocked()
		case readmodel.SendRowLine:
			r.Picked = r.Suggested == nil && !l.out.Review.LinesBlocked()
		case readmodel.SendRowReply:
			r.Picked = true
		case readmodel.SendRowResolve:
			r.Picked = !aside[r.Thread]
		case readmodel.SendRowStack:
			// (No Stack: a row left by an operation of a pull request the change had before.)
			r.Picked = l.out.Publish != nil && l.out.Publish.Stack != nil && l.out.Publish.Stack.Stack
		case readmodel.SendRowRequest:
			x := l.out.Publish.Reviewers[r.At]
			switch {
			case r.Op != nil, x.Source == readmodel.SourceEarlier:
				r.Picked = true
			case x.Source == readmodel.SourceAgent:
				r.Picked = !l.out.Publish.Draft
			}
		}
	}
	l.out.CapLines(nil)
	l.out.JoinPublish()
	l.out.JoinReview()
}

// countReview counts in out what the review of v's change, another person's pull request, has
// to send (sendCount): the review once it has something in it, its line comments, the replies
// and the resolves. add counts one thing with a record.
func countReview(tx ReadTx, v *changeView, s opsState, out *readmodel.SendCounts,
	add func(readmodel.SendKind) func(review.SendItem, bool, error) error) error {
	c := v.change
	of := false // the review's row is there
	lines := 0
	for _, th := range v.threads {
		if th.IsGitHub() && th.GH.Gone || !th.IsGitHub() && !th.IsLineDraftThread(c) {
			continue
		}
		r := v.replies[th.ID]
		has := r != nil && !r.Memo
		switch {
		case has && threadItem(c, th) == review.SendReview:
			if r.OfOldHead(c) && r.IsProposal() {
				continue // (left out: localReview)
			}
			of = true
		case has && !th.IsGitHub():
			lines++
		case !has:
			if th.ResolveOnSend && th.State != review.ThreadResolved {
				out.Add(readmodel.SendRowResolve, false)
			}
			continue
		}
		it, ok := seenDraftItem(c, th, *r)
		if err := add(countedKind(c, th))(it, ok, nil); err != nil {
			return err
		}
	}
	if of {
		return nil
	}
	p, ok, err := tx.ReviewProposal(c.ID)
	if err != nil {
		return err
	}
	switch used := ok && proposalView(p, c, s).Used(); {
	case used && p.Event != "" && p.Event != review.EventApprove:
		// (an APPROVE is only the first choice while the user's setting says so)
		return add(readmodel.SendRowReview)(review.SeenVerdictItem(c.PRNodeID, p), true, nil)
	case used || lines > 0:
		out.Add(readmodel.SendRowReview, false)
	}
	return nil
}

// keptScene counts what is not sent.
func (l *listing) keptScene() error {
	k := &l.out.Kept
	rows := map[string]bool{}
	for _, r := range l.out.Rows {
		rows[r.Thread] = true
		if r.Memo {
			k.Memos++
		}
	}
	for _, th := range l.v.visible(actor.UserTUI) {
		// (Of another person's only the talks stay here: a line's thread without a draft was
		// sent, or has nothing to send.)
		if !th.IsGitHub() && !rows[string(th.ID)] && (!l.c.IsTheirs() || th.Kind(l.c) == review.ThreadQuestion) {
			k.Talks++
		}
	}
	if l.c.IsTheirs() || l.p.noArtifacts {
		return nil
	}
	ds, err := l.tx.ArtifactDrafts(l.c.ID)
	k.Arts = len(ds)
	return err
}
