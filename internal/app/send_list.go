package app

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// The list of everything one's own pull request has to send (#419, openspec/changes/archive/2026-12-26-send-all
// design.md 2・3 章): the screens to respond, to rewrite and to put the artifacts, made on
// one reading of GitHub, as rows in the order they go. What the list says is only shown:
// ApproveAll checks everything again.

var (
	// ErrAlreadyAsked is a reviewer GitHub asks already.
	ErrAlreadyAsked = i18n.Errorf(tAlreadyAsked)
	// ErrOnlyLeft is an operation left of what is not there to send any more.
	ErrOnlyLeft = i18n.Errorf(tOnlyLeft)
)

// whyText is a screen's own words of why a row cannot go.
type whyWords struct{ text termsafe.Text }

func (w whyWords) Error() string { return w.text.String() }

func whyText(t termsafe.Text) error { return whyWords{t} }

// SendList is the list of what change changeRef has to send: before its pull request is made
// what makes it, of another person's the review (send_list_scenes.go), else what changes it.
// While something of it is on its way GitHub is not read, and only how that stands is given
// (Sending.Active). When GitHub cannot be read and something approved is left, that is given
// with Offline; with nothing left, the error is. ErrSeveralLayers: it is published with
// layers under it, on their own screen.
func (p *Publish) SendList(ctx context.Context, by actor.Actor, changeRef string) (readmodel.SendList, error) {
	return p.sendList(ctx, by, changeRef, "")
}

// sendList is SendList in group own ("": the newest the change waits in).
func (p *Publish) sendList(ctx context.Context, by actor.Actor, changeRef string, own review.GroupID) (readmodel.SendList, error) {
	var out readmodel.SendList
	if err := actor.Check(by, actor.OpApproveAll); err != nil {
		return out, err
	}
	if p.seen == nil {
		return out, errNoSeenSigner
	}
	id, err := p.changeID(ctx, changeRef)
	if err != nil {
		return out, err
	}
	c, m, s, err := p.local().load(ctx, id)
	if err != nil {
		return out, err
	}
	making := !c.IsTheirs() && c.State == review.StateOpen
	switch {
	case c.State == review.StateClosed:
		return out, review.ErrChangeClosed
	case p.sync == nil && c.IsTheirs():
		return out, i18n.Errorf(tNoReviewSender)
	case p.sync == nil && !making:
		return out, i18n.Errorf(tNoRespondSender)
	case making:
		under, err := p.local().layersUnder(ctx, id, p.now())
		if err != nil {
			return out, err
		}
		if len(under.ids) > 0 {
			return out, ErrSeveralLayers
		}
	}
	out = readmodel.SendList{ChangeID: string(c.ID), Repo: termsafe.TextOf(m.Repo()), Number: c.PRNumber,
		Title: termsafe.TextOf(c.Title), Head: termsafe.TextOf(c.HeadLabel()), Base: termsafe.TextOf(c.BaseBranch)}
	if err := p.store.View(ctx, func(tx ReadTx) error {
		out.Sending, err = sendProgress(tx, c, s)
		return err
	}); err != nil {
		return out, err
	}
	if out.Sending.Active {
		return out, nil
	}
	if making || c.IsTheirs() {
		out, err := p.listScene(ctx, by, id, s, out, own)
		if err != nil {
			return p.listAway(ctx, c, s, out, err)
		}
		return out, nil
	}
	read, viewer, err := p.readForList(ctx, by, id)
	if err != nil {
		return p.listAway(ctx, c, s, out, err)
	}
	snap := read.Snapshot
	out.Viewer, out.Draft, out.Title = termsafe.TextOf(viewer.Login), snap.IsDraft, termsafe.TextOf(snap.Title)
	if snap.BaseBranch != "" {
		out.Base = termsafe.TextOf(snap.BaseBranch) // where it goes: GitHub's, whatever the one here is
	}
	return p.listOn(ctx, id, read, viewer, out, own)
}

// listAway is the list when GitHub was not read, for why: what an approval has left, or, with
// nothing left, the error.
func (p *Publish) listAway(ctx context.Context, c review.Change, s opsState, out readmodel.SendList, why error) (readmodel.SendList, error) {
	stuck := stuckOps(s, c.ID)
	if len(stuck) == 0 || ctx.Err() != nil {
		return out, why
	}
	out.Offline = why
	for _, o := range stuck {
		out.Rows = append(out.Rows, leftRow(rowOpOf(o, nil)))
	}
	return out, p.nameLeft(ctx, c, &out)
}

// resolveWithReply puts a resolve chosen on a thread with a draft that can go on the draft's
// reply, also of a draft not taken yet: in the list it is put in and out with the reply, and
// the thread is not resolved with the answer left behind. It gives the resolves left.
func resolveWithReply(replies, resolves []readmodel.RespondItem) []readmodel.RespondItem {
	return slices.DeleteFunc(resolves, func(x readmodel.RespondItem) bool {
		i := slices.IndexFunc(replies, func(r readmodel.RespondItem) bool { return r.ThreadID == x.ThreadID })
		if i < 0 || !x.CanSend || !replies[i].CanSend || replies[i].Memo {
			return false
		}
		replies[i].Resolve = true
		return true
	})
}

// readForList reads GitHub once for all of the list.
func (p *Publish) readForList(ctx context.Context, by actor.Actor, id review.ChangeID) (review.PRRead, outbox.Viewer, error) {
	if _, err := p.refresh(ctx, by, id); err != nil {
		return review.PRRead{}, outbox.Viewer{}, err
	}
	_, read, err := p.sync.ReadForSend(ctx, by, id)
	if err != nil {
		return read, outbox.Viewer{}, err
	}
	viewer, err := p.remote.Viewer(ctx)
	return read, viewer, err
}

// listOn is the list out of change id on read. A screen that does not open leaves its rows
// there, with why.
func (p *Publish) listOn(ctx context.Context, id review.ChangeID, read review.PRRead, viewer outbox.Viewer, out readmodel.SendList, own review.GroupID) (readmodel.SendList, error) {
	how := opening{together: true}
	ask := func(context.Context) (outbox.Viewer, error) { return viewer, nil }

	pv, respondErr := p.respondOn(ctx, id, how, read, ask)
	if errors.Is(respondErr, outbox.ErrNothingToSend) {
		respondErr = nil // (it may have rows that cannot be picked, with why)
	}
	if respondErr == nil {
		pv.Resolves = resolveWithReply(pv.Replies, pv.Resolves)
		pv.UnpickBlocked()
		out.Respond = &pv
	}
	if ctx.Err() != nil {
		return out, ctx.Err()
	}
	epv, editErr := p.editOn(ctx, id, how, read, ask)
	if editErr == nil && epv.HasProposal && !epv.Unchanged {
		out.Edit = &epv
	}

	var drafts []review.ArtifactDraft
	if !p.noArtifacts {
		if err := p.store.View(ctx, func(tx ReadTx) error {
			var err error
			drafts, err = tx.ArtifactDrafts(id)
			return err
		}); err != nil {
			return out, err
		}
	}
	var target review.ArtifactTarget
	var targetErr error
	if len(drafts) > 0 {
		c, m, _, err := p.local().load(ctx, id)
		if err != nil {
			return out, err
		}
		target, targetErr = p.remote.ArtifactTarget(ctx, review.LinkOf(c, m))
	}
	arts := make([]*readmodel.ArtifactPreview, len(drafts))
	artErrs := make([]error, len(drafts))
	for i, d := range drafts {
		apv, err := p.artifactOn(ctx, id, d.Name, func(context.Context, review.PRLink) (review.ArtifactTarget, error) { return target, targetErr })
		if err != nil {
			artErrs[i] = err
			continue
		}
		arts[i] = &apv
	}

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
		l := &listing{p: p, tx: tx, c: c, m: m, v: v, read: read, out: &out, own: own}
		if out.Respond != nil {
			if err := l.respond(ctx); err != nil {
				return err
			}
		} else if respondErr != nil {
			out.Why = respondErr
			if err := l.respondClosed(respondErr); err != nil {
				return err
			}
		}
		if err := l.edit(editErr); err != nil {
			return err
		}
		for i, d := range drafts {
			l.artifact(d, arts[i], artErrs[i])
		}
		if err := l.seen(); err != nil {
			return err
		}
		if err := l.ops(); err != nil {
			return err
		}
		l.pick()
		l.kept()
		slices.SortStableFunc(out.Rows, func(a, b readmodel.SendRow) int { return sendRowOrder(a.Kind) - sendRowOrder(b.Kind) })
		return l.group(ctx)
	})
	return out, err
}

// sendRowOrder is where the rows of kind k go (design-approve.md 4.1).
func sendRowOrder(k readmodel.SendKind) int {
	return slices.Index([]readmodel.SendKind{readmodel.SendRowLink, readmodel.SendRowPush, readmodel.SendRowPublish, readmodel.SendRowEdit, readmodel.SendRowReview,
		readmodel.SendRowLine, readmodel.SendRowReply, readmodel.SendRowComment, readmodel.SendRowResolve, readmodel.SendRowRequest,
		readmodel.SendRowStack, readmodel.SendRowArtifact, readmodel.SendRowOther}, k)
}

// listing makes the rows of out in one transaction, after the screens were read.
type listing struct {
	p    *Publish
	tx   ReadTx
	c    review.Change
	m    review.RepoMeta
	v    *changeView
	read review.PRRead
	out  *readmodel.SendList
	// items are the things to have seen of the rows, by key (push-runs by its own name).
	items map[string]review.SendItem
	// own is the group the list is of ("": the newest the change waits in), and linked the
	// screen of the link asked for in one, or linkErr why it does not open.
	own     review.GroupID
	linked  *readmodel.LinkPreview
	linkErr error
}

func (l *listing) add(r readmodel.SendRow, it *review.SendItem) {
	if it != nil {
		l.see(r.Key, *it)
		r.Item, r.Digest = it.Name(), review.SeenDigest(*it)
	}
	l.out.Rows = append(l.out.Rows, r)
}

func (l *listing) see(key string, it review.SendItem) {
	if l.items == nil {
		l.items = map[string]review.SendItem{}
	}
	l.items[key] = it
}

// The keys of the rows.
const (
	keyPush     = "push"
	keyPublish  = "publish"
	keyEdit     = "edit"
	keyReview   = "review"
	keyThread   = "thread:"
	keyResolve  = "resolve:"
	keyRequest  = "request:"
	keyStack    = "stack"
	keyArtifact = "artifact:"
	keyLink     = "link"
	keyOther    = "op:"
)

// push is the row of the push of branch head over github ("": before the pull request) to
// oid, on which what is digested as runsOf runs.
func (l *listing) push(ctx context.Context, head termsafe.Text, github, oid, runsOf string, url termsafe.Text) {
	it := review.SeenPushItem(l.m.Repo(), l.c.HeadBranch, github, oid)
	r := readmodel.SendRow{Kind: readmodel.SendRowPush, Key: keyPush, At: -1, Name: head}
	runs, err := l.p.git.PushRuns(ctx, l.m.Remote)
	switch {
	case err != nil:
		r.Why = err
	case outbox.PushRunsDigest(runs) != runsOf:
		r.Why = ErrChanged
	case len(runs) > readmodel.MaxPushRuns:
		r.Why = ErrTooManyPushRuns
	case !readmodel.OnlyUsualRuns(runs, l.m.Remote, url.String()):
		run := review.SeenPushRunsItem(runsOf)
		l.see(string(review.SendPushRuns), run)
		r.RunsDigest = review.SeenDigest(run)
	}
	l.add(r, &it)
}

// respond are the rows of the screen to respond.
func (l *listing) respond(ctx context.Context) error {
	pv := l.out.Respond
	if pv.Push {
		l.push(ctx, pv.Head, pv.GitHubOID, pv.LocalOID, pv.PushRunsOf, pv.PushURL)
	}
	link := review.LinkOf(l.c, l.m)
	for i, x := range pv.Replies {
		th, r, err := l.draft(x.ThreadID)
		if err != nil {
			return err
		}
		row := readmodel.SendRow{Kind: readmodel.SendRowReply, Key: keyThread + x.ThreadID, At: i, Name: x.Label, By: x.WrittenBy,
			Agent: x.AuthorKind == string(actor.KindAgent), Memo: x.Memo, Thread: x.ThreadID, Wrote: r.UpdatedAt.UTC()}
		if x.Kind == string(outbox.KindComment) {
			row.Kind = readmodel.SendRowComment
		}
		if !x.CanSend {
			row.Why = whyText(x.Why)
		}
		// The record is of the draft as written, the screen shows it with the links to its
		// fixes: the draft must still be the one the screen was made of.
		body, err := l.p.local().replyBody(ctx, l.tx, link, th, r, pv.LocalOID, i18n.Default())
		if err != nil {
			return err
		}
		if r.ID != x.ReplyID || termsafe.TextOf(body) != x.Body {
			row.Why = ErrChanged
			l.add(row, nil)
			continue
		}
		it := review.SeenReplyItem(th.ID, x.NodeID, r.Body)
		if row.Kind == readmodel.SendRowComment {
			it = review.SeenCommentItem(th.ID, pv.PRNodeID, r.Body)
		}
		if pv.Push && row.Kind == readmodel.SendRowReply {
			switch err := l.p.linksOnGitHub(ctx, l.tx, th.ID, pv.LocalOID, pv.GitHubOID); {
			case errors.Is(err, ErrNeedsPush):
				row.NeedsPush = true
			case err != nil:
				return err
			}
		}
		l.add(row, &it)
	}
	for i, x := range pv.Resolves {
		row := readmodel.SendRow{Kind: readmodel.SendRowResolve, Key: keyResolve + x.ThreadID, At: i, Name: x.Label, Thread: x.ThreadID}
		if !x.CanSend {
			row.Why = whyText(x.Why)
		}
		l.add(row, nil)
	}
	for i, x := range pv.Reviewers {
		row := readmodel.SendRow{Kind: readmodel.SendRowRequest, Key: keyRequest + strings.ToLower(x.Login.String()), At: i, Name: x.Login,
			Agent: x.Source == readmodel.SourceAgent, Offer: x.Requested || x.Source == readmodel.SourceSettings && x.State == ""}
		switch {
		case x.Requested:
			row.Why = ErrAlreadyAsked
		case !x.CanPick():
			row.Why = whyText(x.Why)
		}
		l.add(row, nil)
	}
	return nil
}

// draft is the thread id with its live draft.
func (l *listing) draft(id string) (review.Thread, review.GHReply, error) {
	for _, th := range l.v.threads {
		if string(th.ID) != id {
			continue
		}
		r, _, err := l.tx.LiveReply(th.ID)
		return th, r, err
	}
	return review.Thread{}, review.GHReply{}, ErrChanged // gone since the screen was made
}

// respondClosed are the rows of the drafts and the commits here while the screen to respond
// does not open, for why.
func (l *listing) respondClosed(why error) error {
	push, ok, err := sendItemNow(context.Background(), l.tx, nil, l.c.ID, review.SendPush)
	if err != nil {
		return err
	}
	if ok && review.SeenDigest(push) != review.SeenDigest(review.SeenPushItem(l.m.Repo(), l.c.HeadBranch, l.read.Snapshot.HeadOID, l.read.Snapshot.HeadOID)) {
		l.add(readmodel.SendRow{Kind: readmodel.SendRowPush, Key: keyPush, At: -1, Name: termsafe.TextOf(l.c.HeadBranch), Why: why}, &push)
	}
	for _, th := range l.v.threads {
		it, ok, err := draftItemNow(l.tx, l.c, th)
		if err != nil {
			return err
		}
		if !ok || !th.IsGitHub() {
			continue
		}
		r, _, err := l.tx.LiveReply(th.ID)
		if err != nil {
			return err
		}
		row := readmodel.SendRow{Kind: readmodel.SendRowReply, Key: keyThread + string(th.ID), At: -1, Name: l.label(th), Why: why, Memo: r.Memo,
			By: termsafe.TextOf(string(r.WrittenBy)), Agent: r.WrittenBy.Kind() == actor.KindAgent, Thread: string(th.ID), Wrote: r.UpdatedAt.UTC()}
		if th.GH.Subject == review.SubjectConversation {
			row.Kind = readmodel.SendRowComment
		}
		l.add(row, &it)
	}
	return nil
}

// label names GitHub thread th as the screens do.
func (l *listing) label(th review.Thread) termsafe.Text { return labelIn(l.v, th) }

func labelIn(v *changeView, th review.Thread) termsafe.Text {
	if at := th.Current; !th.IsGitHub() && at != nil && th.Anchor != nil {
		return termsafe.TextOf(lineLabel(at.Path, th.Anchor.Side, at.StartLine, at.Line))
	}
	first := ""
	for _, cm := range v.comments[th.ID] {
		if cm.IsGitHub() {
			first = review.LoginOf(cm.Author)
			break
		}
	}
	return termsafe.TextOf(threadLabel(th, first))
}

// edit is the row of the rewrite; closed is why its screen did not open (nil: it did).
func (l *listing) edit(closed error) error {
	e, ok, err := l.tx.PREdit(l.c.ID)
	if err != nil || !ok {
		return err
	}
	r := readmodel.SendRow{Kind: readmodel.SendRowEdit, Key: keyEdit, At: -1, By: termsafe.TextOf(string(e.CreatedBy)),
		Agent: e.CreatedBy.Kind() == actor.KindAgent, Wrote: e.UpdatedAt.UTC()}
	pv := l.out.Edit
	if pv == nil {
		if closed == nil {
			return nil // it changes nothing on GitHub
		}
		r.Why = closed
		l.add(r, nil)
		return nil
	}
	r.Threads = pv.BodyThreads
	var title, body *review.SeenChange
	if pv.SetTitle {
		title = &review.SeenChange{Before: pv.BeforeTitle.String(), After: pv.AfterTitle.String()}
	}
	if pv.SetBody {
		body = &review.SeenChange{Before: pv.BeforeBody.String(), After: pv.AfterBody.String()}
	}
	it := review.SeenEditItem(pv.PRNodeID, title, body)
	l.add(r, &it)
	return nil
}

// artifact is the row of proposal d: pv its screen, or closed why it has none.
func (l *listing) artifact(d review.ArtifactDraft, pv *readmodel.ArtifactPreview, closed error) {
	r := readmodel.SendRow{Kind: readmodel.SendRowArtifact, Key: keyArtifact + d.Name, At: -1, Name: termsafe.TextOf(d.Name),
		By: termsafe.TextOf(string(d.ProposedBy)), Agent: d.ProposedBy.Kind() == actor.KindAgent, Wrote: d.UpdatedAt.UTC(), Why: closed}
	if pv == nil {
		l.add(r, nil)
		return
	}
	r.At = len(l.out.Artifacts)
	l.out.Artifacts = append(l.out.Artifacts, *pv)
	num, sha := 0, ""
	if b := pv.Confirm.Before; b != nil {
		num, sha = b.Number, b.SHA
	}
	it := review.SeenArtifactItem(pv.Confirm.PRNodeID, pv.Name.String(), pv.Body.String(), num, sha)
	l.add(r, &it)
}

// seen marks the rows the user saw as they are.
func (l *listing) seen() error {
	items := make([]review.SendItem, 0, len(l.items))
	for _, it := range l.items {
		items = append(items, it)
	}
	seen, err := sendSeenOf(l.tx, l.p.seen, l.c.ID, items...)
	if err != nil {
		return err
	}
	for i := range l.out.Rows {
		r := &l.out.Rows[i]
		r.Seen = r.Item != "" && seen[r.Item]
		r.RunsSeen = r.RunsDigest != "" && seen[review.SendPushRuns]
	}
	l.out.VerdictSeen = l.out.Verdict != "" && seen[review.SendVerdict]
	l.out.AskVerdict()
	return nil
}

// ops puts on the rows how the last approval of each stands when it was not sent, and adds
// a row for what is left of nothing in the list.
func (l *listing) ops() error {
	s, err := readOps(l.tx, l.c.ID)
	if err != nil {
		return err
	}
	at := map[string]int{}
	for i, r := range l.out.Rows {
		at[r.Key] = i
	}
	last := map[string]outbox.Op{}
	var keys []string
	for _, o := range allOps(s) {
		if !onList(o, l.c.ID) {
			continue
		}
		for _, k := range opKeys(o) {
			if _, ok := last[k]; !ok {
				keys = append(keys, k)
			}
			last[k] = o
		}
	}
	left := map[string]bool{}
	for _, k := range keys {
		o := last[k]
		op := rowOpOf(o, l.v)
		op.Replaced = replaced(s, o)
		if o.State == outbox.Discarded && !op.Replaced {
			l.gaveUp(k, o)
		}
		if !op.Stuck() {
			continue
		}
		i, ok := at[k]
		if !ok && o.Kind == outbox.KindResolve { // the resolve that goes with a reply
			i, ok = at[keyThread+o.Target]
		}
		switch {
		case ok && l.out.Rows[i].Op == nil:
			l.out.Rows[i].Op = &op
		case !ok && !op.Replaced && !left[o.ID]:
			left[o.ID] = true
			row := leftRow(op)
			if op.Kind == readmodel.SendRowStack {
				row.Key = keyStack
				if o.State == outbox.Failed {
					row.Why = nil // sent again as it was approved (RetryStack)
				}
			}
			l.out.Rows = append(l.out.Rows, row)
		}
	}
	return nil
}

// gaveUp notes that the user gave up o, the last operation of the row k (StopSending): the
// row is out until the user puts it in (design.md 2.4), unless what it sends is another by
// now.
func (l *listing) gaveUp(k string, o outbox.Op) {
	i := slices.IndexFunc(l.out.Rows, func(r readmodel.SendRow) bool { return r.Key == k })
	if i < 0 {
		return
	}
	r := l.out.Rows[i]
	if r.Wrote.After(o.UpdatedAt) {
		return
	}
	if o.PublishStack != nil {
		o, _ = o.PublishLayer(len(o.PublishStack.Layers)-1, outbox.KindCreatePR) // (the change's own is the last)
	}
	switch pv := l.out.Publish; {
	case k == keyPush && l.out.Respond != nil && (o.Respond == nil || o.Respond.HeadOID != l.out.Respond.LocalOID),
		k == keyPush && pv != nil && (o.Push == nil || o.Push.OID != pv.HeadOID),
		k == keyPublish && pv != nil && (o.Create == nil || termsafe.TextOf(o.Create.Title) != pv.Title || termsafe.TextOf(o.Create.Body) != pv.Body):
		return
	}
	l.out.Rows[i].GivenUp = true
}

// replaced reports whether o was thrown away by a later approval that did not take it, with
// why it had stopped.
func replaced(s opsState, o outbox.Op) bool {
	if o.State != outbox.Discarded || o.Result.Message == "" {
		return false
	}
	return slices.ContainsFunc(allOps(s), func(x outbox.Op) bool { return x.ApprovalID != o.ApprovalID && x.ApprovedAt.Equal(o.UpdatedAt) })
}

// allOps are every operation of s, the artifacts' too, in the order they were approved.
func allOps(s opsState) []outbox.Op {
	out := slices.Concat(s.all, s.artifacts)
	slices.SortStableFunc(out, func(a, b outbox.Op) int { return a.ApprovedAt.Compare(b.ApprovedAt) })
	return out
}

// onList reports whether the list of change id shows o: not a merge's, whose screen is its
// own, and layers published together on the list of the topmost only (every layer's change
// has the operation).
func onList(o outbox.Op, id review.ChangeID) bool {
	return outbox.InOrder(o.ApprovalKind) || o.ApprovalKind == outbox.ApprovalPublishStack && o.ChangeID == string(id)
}

// stuckOps are the operations held or failed the list of change id shows.
func stuckOps(s opsState, id review.ChangeID) []outbox.Op {
	return slices.DeleteFunc(allOps(s), func(o outbox.Op) bool {
		return !onList(o, id) || o.State != outbox.Held && o.State != outbox.Failed
	})
}

// opKeys are the keys of the rows o sends: one, but a review request's. That of a publishing
// with a stack is the pull request's until it is made, then the stack's.
func opKeys(o outbox.Op) []string {
	switch o.Kind {
	case outbox.KindPublishStack:
		if stackedAll(o) {
			return []string{keyStack}
		}
		return []string{keyPublish}
	case outbox.KindPush:
		return []string{keyPush}
	case outbox.KindCreatePR:
		return []string{keyPublish}
	case outbox.KindSubmitReview:
		return []string{keyReview}
	case outbox.KindReviewThread:
		if o.Review != nil && o.Review.Line != nil {
			return []string{keyThread + o.Review.Line.ThreadID}
		}
	case outbox.KindReviewBody:
		if o.Review != nil {
			return []string{keyReview}
		}
		return []string{keyThread + o.Target}
	case outbox.KindUpdatePR:
		return []string{keyEdit}
	case outbox.KindReply, outbox.KindComment:
		return []string{keyThread + o.Target}
	case outbox.KindResolve:
		return []string{keyResolve + o.Target}
	case outbox.KindPutArtifact:
		return []string{keyArtifact + outbox.ArtifactOf(o)}
	case outbox.KindRequest:
		var out []string
		for _, n := range outbox.RequestNames(o) {
			out = append(out, keyRequest+strings.ToLower(termsafe.String(n)))
		}
		return out
	}
	return []string{keyOther + string(o.Kind)}
}

// sendOpsOf are o as the list of change id shows it while it is sent: one, but a publishing
// with a stack is two, the pull request (with its push and its requests) and the stack. The
// stack has its own only while it may still be reached, or once the pull request is made.
func sendOpsOf(o outbox.Op, v *changeView, id review.ChangeID) []readmodel.SendOp {
	if o.Kind != outbox.KindPublishStack || o.ChangeID != string(id) {
		return []readmodel.SendOp{sendOpOf(o, v)}
	}
	pr := publishOpOf(o)
	switch {
	case !o.PublishStack.Stack:
		return []readmodel.SendOp{pr}
	case !stackedAll(o):
		if pr.Stuck() || o.State.Finished() {
			return []readmodel.SendOp{pr}
		}
		later := stackOpOf(o)
		later.State, later.Verify, later.Message = string(outbox.Pending), false, ""
		return []readmodel.SendOp{pr, later}
	}
	pr.State, pr.Verify, pr.Message = string(outbox.Done), false, ""
	return []readmodel.SendOp{pr, stackOpOf(o)}
}

// rowOpOf is o as the row it is of shows it (opKeys).
func rowOpOf(o outbox.Op, v *changeView) readmodel.SendOp {
	switch {
	case o.Kind != outbox.KindPublishStack || o.PublishStack == nil:
		return sendOpOf(o, v)
	case stackedAll(o):
		return stackOpOf(o)
	}
	return publishOpOf(o)
}

// publishOpOf is the making of the pull request of o, a publishing of several, whose change is
// the topmost's.
func publishOpOf(o outbox.Op) readmodel.SendOp {
	out := sendOpOf(o, nil)
	out.Kind, out.Asks, out.Warning = readmodel.SendRowPublish, string(outbox.KindCreatePR), termsafe.TextOf(o.Result.Warning)
	if ls := o.PublishStack.Layers; len(ls) > 0 {
		out.Name = termsafe.TextOf(ls[len(ls)-1].Title)
	}
	return out
}

// stackOpOf is the putting in a stack of o.
func stackOpOf(o outbox.Op) readmodel.SendOp {
	p, out := o.PublishStack, sendOpOf(o, nil)
	out.Kind, out.Stack = readmodel.SendRowStack, &readmodel.SendStack{Adds: p.AddTo > 0, Layers: len(p.Layers)}
	switch n := len(p.With); {
	case n == 0:
	case p.AddTo > 0:
		out.Stack.Of = p.With[0].Number // (With is from the bottom: what is over it is added too)
	default:
		out.Stack.Of = p.With[n-1].Number
	}
	if stackLeft(o) {
		out.Stack.Unasked = termsafe.TextsOf(o.Unasked())
	}
	return out
}

// sendOpOf is o as the list shows it; v (nil: not read) names its thread.
func sendOpOf(o outbox.Op, v *changeView) readmodel.SendOp {
	out := readmodel.SendOp{ID: o.ID, Kind: readmodel.SendRowOther, Asks: string(o.Kind), State: string(o.State), Verify: o.Verify,
		Message: termsafe.TextOf(o.Result.Message)}
	switch o.Kind {
	case outbox.KindPush:
		out.Kind = readmodel.SendRowPush
	case outbox.KindUpdatePR:
		out.Kind = readmodel.SendRowEdit
	case outbox.KindReply:
		out.Kind = readmodel.SendRowReply
	case outbox.KindCreatePR:
		out.Kind = readmodel.SendRowPublish
		if o.Create != nil {
			out.Name = termsafe.TextOf(o.Create.Title)
		}
	case outbox.KindSubmitReview:
		out.Kind = readmodel.SendRowReview
	case outbox.KindReviewThread:
		out.Kind = readmodel.SendRowLine
	case outbox.KindReviewBody:
		out.Kind = readmodel.SendRowComment
		if o.Review != nil {
			out.Kind = readmodel.SendRowReview
			return out
		}
	case outbox.KindComment:
		out.Kind = readmodel.SendRowComment
	case outbox.KindResolve:
		out.Kind = readmodel.SendRowResolve
	case outbox.KindRequest:
		out.Kind = readmodel.SendRowRequest
		var names []string
		for _, n := range outbox.RequestNames(o) {
			names = append(names, n)
		}
		out.Name = termsafe.TextOf(joined(names))
	case outbox.KindPutArtifact:
		out.Kind, out.Name = readmodel.SendRowArtifact, termsafe.TextOf(outbox.ArtifactOf(o))
	}
	if v == nil || o.Target == "" {
		return out
	}
	for _, th := range v.threads {
		if string(th.ID) == o.Target {
			out.Name = labelIn(v, th)
		}
	}
	return out
}

// leftRow is the row of op, of nothing else in the list: it is only given up.
func leftRow(op readmodel.SendOp) readmodel.SendRow {
	return readmodel.SendRow{Kind: op.Kind, Key: keyOther + op.ID, At: -1, Name: op.Name, Why: ErrOnlyLeft, Op: &op}
}

// nameLeft names the threads of out's rows, made without the change's.
func (p *Publish) nameLeft(ctx context.Context, c review.Change, out *readmodel.SendList) error {
	return p.store.View(ctx, func(tx ReadTx) error {
		v, err := loadView(tx, c)
		if err != nil {
			return err
		}
		s, err := readOps(tx, c.ID)
		if err != nil {
			return err
		}
		byID := map[string]outbox.Op{}
		for _, o := range allOps(s) {
			byID[o.ID] = o
		}
		for i := range out.Rows {
			if o, ok := byID[out.Rows[i].Op.ID]; ok {
				out.Rows[i].Name = rowOpOf(o, v).Name
			}
		}
		return nil
	})
}

// pick sets what goes at first (design.md 3.3), on the rows and on the screens.
func (l *listing) pick() {
	pv := l.out.Respond
	answered, aside := map[string]bool{}, map[string]bool{}
	for _, r := range l.out.Rows {
		if r.Memo {
			aside[r.Thread] = true
		}
	}
	for i := range l.out.Rows {
		r := &l.out.Rows[i]
		if r.Kind == readmodel.SendRowRequest || r.Why != nil || r.Memo || !r.AllSeen() || r.GivenUp {
			continue
		}
		switch r.Kind {
		case readmodel.SendRowPush:
			r.Picked = r.RunsDigest == "" // what runs is told, and is out until the user puts it in
		case readmodel.SendRowEdit:
			r.Picked = r.Threads == 0
		case readmodel.SendRowReply, readmodel.SendRowComment:
			r.Picked = !pv.BlockedBody(pv.Replies[r.At])
		case readmodel.SendRowResolve:
			r.Picked = !aside[r.Thread] // (its answer was set aside: not resolved without one unasked)
		case readmodel.SendRowArtifact, readmodel.SendRowStack:
			r.Picked = true
		}
	}
	push := slices.ContainsFunc(l.out.Rows, func(r readmodel.SendRow) bool { return r.Kind == readmodel.SendRowPush && r.Picked })
	for i := range l.out.Rows {
		r := &l.out.Rows[i]
		if r.NeedsPush && !push {
			r.Picked = false
		}
		if r.Picked && r.Thread != "" {
			answered[r.Thread] = true
		}
	}
	if pv == nil {
		return
	}
	for i := range l.out.Rows {
		r := &l.out.Rows[i]
		if r.Kind != readmodel.SendRowRequest || r.At < 0 {
			continue
		}
		x := &pv.Reviewers[r.At]
		if !x.Team {
			x.Left = l.unanswered(x.Login.String(), answered)
		}
		switch {
		case r.Why != nil, r.GivenUp:
		case r.Op != nil, x.Source == readmodel.SourceEarlier:
			r.Picked = true
		case x.Source == readmodel.SourceAgent:
			r.Picked = !l.out.Draft && x.Left == 0
		case x.State != "":
			r.Picked = x.Left == 0
		}
		x.Selected = r.Picked
	}
}

// unanswered counts login's threads on GitHub not resolved nor answered by what goes.
func (l *listing) unanswered(login string, answered map[string]bool) int {
	n := 0
	for _, th := range l.v.threads {
		if !th.IsGitHub() || th.GH.Gone || th.State == review.ThreadResolved || answered[string(th.ID)] ||
			th.GH.Subject == review.SubjectConversation {
			continue
		}
		if slices.ContainsFunc(l.v.comments[th.ID], func(cm review.Comment) bool {
			return cm.IsGitHub() && strings.EqualFold(review.LoginOf(cm.Author), login)
		}) {
			n++
		}
	}
	return n
}

// kept counts what is not sent.
func (l *listing) kept() {
	k := &l.out.Kept
	for _, th := range l.v.visible(actor.UserTUI) {
		if !th.IsGitHub() {
			k.Talks++
		}
	}
	for _, r := range l.out.Rows {
		if r.Memo {
			k.Memos++
		}
	}
	if pv := l.out.Respond; pv != nil {
		k.Lines = pv.LineMemos
		k.Talks = max(k.Talks-pv.LineMemos, 0)
	}
}

// lastSent are the operations of change id its progress looks at, when the last y was (zero:
// there was none), and whether an operation is of that y (yOf).
func lastSent(s opsState, id review.ChangeID) (ops []outbox.Op, at time.Time, of func(outbox.Op) bool) {
	// (What is left of a stack is told by the topmost layer's change only.)
	ops = slices.DeleteFunc(allOps(s), func(o outbox.Op) bool { return stackLeft(o) && !onList(o, id) })
	for _, o := range ops {
		if (onList(o, id) || !o.State.Finished()) && yOf(o).After(at) {
			at = yOf(o)
		}
	}
	return ops, at, func(o outbox.Op) bool { return yOf(o).Equal(at) }
}

// yOf is when the y that last sent o was: its approval, or a later one that sent it again.
func yOf(o outbox.Op) time.Time {
	if o.Result.Again.After(o.ApprovedAt) {
		return o.Result.Again
	}
	return o.ApprovedAt
}

// yNow is when the y that sends again an operation of change id now was: the last approval
// when nothing of it was sent yet, as the list approves first and then sends again, else now.
func yNow(s opsState, id review.ChangeID, now time.Time) time.Time {
	ops, at, of := lastSent(s, id)
	if slices.ContainsFunc(ops, func(o outbox.Op) bool { return of(o) && o.State == outbox.Pending }) {
		return at
	}
	return now
}

// sendProgress is how what the last y approved of change c stands, with anything older not
// finished.
func sendProgress(tx ReadTx, c review.Change, s opsState) (readmodel.SendProgress, error) {
	out := readmodel.SendProgress{Active: s.blocking || s.counted}
	ops, at, ofLast := lastSent(s, c.ID)
	out.At = at
	var v *changeView
	for _, o := range ops {
		if !ofLast(o) && o.State.Finished() || !onList(o, c.ID) && o.State.Finished() {
			continue
		}
		if op := sendOpOf(o, nil); o.Kind == outbox.KindPendingReview && !op.Stuck() {
			continue // (the user chose the replies that go on it, not itself)
		}
		if v == nil {
			var err error
			if v, err = loadView(tx, c); err != nil {
				return out, err
			}
		}
		for _, op := range sendOpsOf(o, v, c.ID) {
			op.Earlier = !ofLast(o)
			out.Ops = append(out.Ops, op)
		}
	}
	slices.SortStableFunc(out.Ops, func(a, b readmodel.SendOp) int { return sendRowOrder(a.Kind) - sendRowOrder(b.Kind) })
	return out, nil
}

// SendProgress is how what the last y approved of change changeRef stands: the store only.
func (p *Publish) SendProgress(ctx context.Context, by actor.Actor, changeRef string) (readmodel.SendProgress, error) {
	var out readmodel.SendProgress
	if err := actor.Check(by, actor.OpApproveAll); err != nil {
		return out, err
	}
	id, err := p.changeID(ctx, changeRef)
	if err != nil {
		return out, err
	}
	err = p.store.View(ctx, func(tx ReadTx) error {
		c, err := tx.Change(id)
		if err != nil {
			return err
		}
		s, err := readOps(tx, id)
		if err != nil {
			return err
		}
		out, err = sendProgress(tx, c, s)
		return err
	})
	return out, err
}

// PushDiff is the diff of what the push of change changeRef sends: from GitHub's head to the
// local one (or to the accepted fix), as the list's screen has them; before the pull request
// is made from is the base's commit (SendList.PushFrom). When either is another now, it is
// ErrChanged.
func (p *Publish) PushDiff(ctx context.Context, by actor.Actor, changeRef, from, to string) (readmodel.Diff, error) {
	if err := actor.Check(by, actor.OpApproveAll); err != nil {
		return readmodel.Diff{}, err
	}
	id, err := p.changeID(ctx, changeRef)
	if err != nil {
		return readmodel.Diff{}, err
	}
	if err := p.store.View(ctx, func(tx ReadTx) error {
		c, err := tx.Change(id)
		if err != nil {
			return err
		}
		if c.State == review.StateOpen && !c.IsTheirs() {
			if from != c.BaseOID || c.HeadOID != to {
				return ErrChanged
			}
			return nil
		}
		snap, ok, err := tx.PRSnapshot(id)
		if err != nil {
			return err
		}
		rs, err := tx.Requests(id)
		if err != nil {
			return err
		}
		oid := c.HeadOID
		if fix := acceptedFixOf(rs); fix != nil && fix.HeadOID == snap.HeadOID {
			oid = fix.AcceptedOID
		}
		if !ok || c.IsTheirs() || snap.HeadOID != from || oid != to {
			return ErrChanged
		}
		return nil
	}); err != nil {
		return readmodel.Diff{}, err
	}
	files, err := p.git.Diff(ctx, from, to)
	if err != nil {
		return readmodel.Diff{}, err
	}
	return readmodel.Diff{BaseOID: from, HeadOID: to, Files: readmodel.FromDiff(files)}, nil
}

// StopSending gives up what operation op of change changeRef has left (design-approve.md
// 4.2): one held or failed by itself (a reply with its resolve), while nothing of its approval waits; one that waits
// with everything the same y approved that is not sent. The drafts and the proposals stay.
// It gives how many operations were given up.
func (p *Publish) StopSending(ctx context.Context, by actor.Actor, changeRef, op string) (int, error) {
	if err := actor.Check(by, actor.OpDiscardApproval); err != nil {
		return 0, err
	}
	id, err := p.changeID(ctx, changeRef)
	if err != nil {
		return 0, err
	}
	now, n := p.now(), 0
	err = p.store.Update(ctx, func(tx Tx) error {
		s, err := readOps(tx, id)
		if err != nil {
			return err
		}
		ops := allOps(s)
		i := slices.IndexFunc(ops, func(o outbox.Op) bool { return o.ID == op })
		if i < 0 || !onList(ops[i], id) {
			return ErrNothingToDiscard
		}
		o, drop := ops[i], []outbox.Op{ops[i]}
		switch o.State {
		case outbox.Held, outbox.Failed:
			if slices.ContainsFunc(s.byApprov[o.ApprovalID], func(x outbox.Op) bool {
				return x.State == outbox.Pending || x.State == outbox.Sending || x.State == outbox.Waiting
			}) {
				return ErrStillSending
			}
			// The resolve held behind a reply is of the reply's row.
			for _, x := range s.byApprov[o.ApprovalID] {
				if x.Kind == outbox.KindResolve && x.ID != o.ID && x.State == outbox.Held && x.Target == o.Target && outbox.WaitsFor(x, o) {
					drop = append(drop, x)
				}
			}
		case outbox.Pending:
			// (those of its y, as the progress counts them)
			drop = slices.DeleteFunc(slices.Clone(ops), func(x outbox.Op) bool {
				return !onList(x, id) || !yOf(x).Equal(yOf(o)) || x.State.Finished() || x.State == outbox.Sending
			})
		case outbox.Sending, outbox.Waiting:
			return outbox.ErrSending
		default:
			return ErrNothingToDiscard
		}
		told := map[string]bool{}
		for _, x := range drop {
			if _, err := discardOp(tx, x, false, p.signer.Revoke, now); err != nil {
				return err
			}
			if x.Kind != outbox.KindPendingReview || sendOpOf(x, nil).Stuck() {
				n++ // (as sendProgress has them)
			}
			if told[x.ApprovalID] {
				continue
			}
			told[x.ApprovalID] = true
			if err := approvalRejected(tx, by, now, id, eventApproval(x.ApprovalKind)); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	return n, nil
}

// sendCount counts what change v's has to send, from the store alone (design-entry.md 2 章):
// a hint for the tabs. A record of the very content counts as seen whoever signed it.
func sendCount(tx ReadTx, v *changeView, s opsState, artifacts bool) (readmodel.SendCounts, error) {
	var out readmodel.SendCounts
	c := v.change
	making := !c.IsTheirs() && c.State == review.StateOpen
	if c.State == review.StateClosed {
		return out, nil
	}
	if making && s.linkAwaiting { // only the link, which the list has when it was asked for in a group
		live, err := tx.LiveGroupItemsFor(c.ID)
		if slices.ContainsFunc(live, func(it review.GroupItem) bool { return it.Kind == readmodel.ScreenLink }) {
			out.Add(readmodel.SendRowLink, false)
		}
		return out, err
	}
	snap, ok, err := tx.PRSnapshot(c.ID)
	if err != nil || !making && (!ok || snap.State != review.PROpen) {
		return out, err
	}
	prog, err := sendProgress(tx, c, s)
	if err != nil {
		return out, err
	}
	if out.Active = prog.Active; out.Active {
		out.Done, out.All = prog.Count()
		return out, nil
	}
	for _, o := range stuckOps(s, c.ID) {
		if stackLeft(o) {
			out.Add(readmodel.SendRowStack, false)
		}
		if o.State == outbox.Held {
			out.Held++
		} else {
			out.Failed++
		}
	}
	add := func(k readmodel.SendKind) func(review.SendItem, bool, error) error {
		return func(it review.SendItem, ok bool, err error) error {
			if err != nil || !ok {
				return err
			}
			rec, ok, err := tx.SendSeen(c.ID, it.Name())
			if err != nil {
				return err
			}
			out.Add(k, !ok || rec.Digest != review.SeenDigest(it))
			return nil
		}
	}
	if making {
		out.Add(readmodel.SendRowPush, false)
		if err := add(readmodel.SendRowPublish)(review.SeenPublishItem(v.repo, c.BaseBranch, c.HeadBranch, c.Title, c.Body), true, nil); err != nil {
			return out, err
		}
		names, _, err := proposals(tx, c.ID)
		for range names {
			out.Add(readmodel.SendRowRequest, false)
		}
		return out, err
	}
	if c.IsTheirs() {
		err := countReview(tx, v, s, &out, add)
		return out, err
	}
	rs, err := tx.Requests(c.ID)
	if err != nil {
		return out, err
	}
	head := c.HeadOID
	if fix := acceptedFixOf(rs); fix != nil && fix.HeadOID == snap.HeadOID {
		head = fix.AcceptedOID
	}
	if head != snap.HeadOID {
		out.Add(readmodel.SendRowPush, false)
	}
	if err := add(readmodel.SendRowEdit)(editItemNow(tx, c)); err != nil {
		return out, err
	}
	for _, th := range v.threads {
		if !th.IsGitHub() || th.GH.Gone {
			continue
		}
		if r := v.replies[th.ID]; r != nil && !r.Memo {
			it, ok := seenDraftItem(c, th, *r)
			if err := add(countedKind(c, th))(it, ok, nil); err != nil {
				return out, err
			}
		} else if th.ResolveOnSend && th.State != review.ThreadResolved {
			out.Add(readmodel.SendRowResolve, false)
		}
	}
	names, _, err := proposals(tx, c.ID)
	if err != nil {
		return out, err
	}
	asked := map[string]bool{}
	for _, r := range snap.Reviewers {
		low := strings.ToLower(r.Login)
		again := r.Insider && r.ID != "" && !strings.EqualFold(r.Login, snap.ViewerLogin) && (r.State == "CHANGES_REQUESTED" || r.State == "COMMENTED")
		if asked[low] = r.Requested || again; again && !r.Requested {
			out.Add(readmodel.SendRowRequest, false)
		}
	}
	for _, n := range names {
		if n.Team || !asked[strings.ToLower(n.Name)] && !strings.EqualFold(n.Name, snap.ViewerLogin) {
			out.Add(readmodel.SendRowRequest, false)
		}
	}
	if !artifacts {
		return out, nil
	}
	ds, err := tx.ArtifactDrafts(c.ID)
	if err != nil {
		return out, err
	}
	for _, d := range ds {
		if err := add(readmodel.SendRowArtifact)(artifactItemNow(tx, c, d.Name)); err != nil {
			return out, err
		}
	}
	return out, nil
}

// countedKind is the kind of the draft of thread th of change c.
func countedKind(c review.Change, th review.Thread) readmodel.SendKind {
	switch talk := th.IsGitHub() && th.GH.Subject == review.SubjectConversation; {
	case talk && c.IsTheirs():
		return readmodel.SendRowReview
	case talk:
		return readmodel.SendRowComment
	case th.IsGitHub():
		return readmodel.SendRowReply
	}
	return readmodel.SendRowLine
}

// SendCounts are sendCount of the changes ids by their id, for the dashboard: one that
// cannot be counted is left out.
func SendCounts(tx ReadTx, ids []string, artifacts bool) map[string]readmodel.SendCounts {
	out := map[string]readmodel.SendCounts{}
	for _, id := range ids {
		cid, err := review.ParseChangeID(id)
		if err != nil {
			continue
		}
		if n, err := sendCounts(tx, cid, artifacts); err == nil {
			out[id] = n
		}
	}
	return out
}

// sendCounts is sendCount of change id, in the list's order, with whether it can be merged.
func sendCounts(tx ReadTx, id review.ChangeID, artifacts bool) (readmodel.SendCounts, error) {
	none := readmodel.SendCounts{}
	c, err := tx.Change(id)
	if err != nil {
		return none, err
	}
	v, err := loadView(tx, c)
	if err != nil {
		return none, err
	}
	s, err := readOps(tx, c.ID)
	if err != nil {
		return none, err
	}
	n, err := sendCount(tx, v, s, artifacts)
	if err != nil {
		return none, err
	}
	slices.SortStableFunc(n.Kinds, func(a, b readmodel.SendKindCount) int { return sendRowOrder(a.Kind) - sendRowOrder(b.Kind) })
	if c.IsTheirs() || canMergeChange(c) != nil {
		return n, nil
	}
	snap, ok, err := tx.PRSnapshot(c.ID)
	if err != nil {
		return none, err
	}
	if ok && snap.State == review.PROpen && snap.HeadOID == c.HeadOID {
		why, _ := mergeReady(snap, c, s, nil)
		n.Merge = len(why) == 0
	}
	return n, nil
}
