package app

import (
	"slices"
	"strings"
	"time"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// The sync's transaction (design.md 2.4 の 3-12) in two parts: planSync works out, from the
// rows as they are and what was read of GitHub, the writes in the order they are made;
// Sync.apply reads the rows, and writes the plan in one transaction. planSync touches no
// store, so the sync's rules (gone threads, held threads, the replies stacked on a pending
// review) are checked by tables of rows.

// syncState is what the sync's transaction reads of the store before it writes.
type syncState struct {
	change   review.Change
	meta     review.RepoMeta
	threads  []review.Thread  // the change's, in the order made
	comments []review.Comment // of every thread of the change, in the order written
	replies  []review.GHReply // the change's
	// old is the pull request as the reading before wrote it (zero: none).
	old review.PRSnapshot
	// posted are the node ids of the change's replies sent to GitHub (read when the change
	// has a thread: removeGone keeps those comments).
	posted map[string]bool
	// unfinished: the change has an operation still to be sent (read only when the pull
	// request was read merged and the change is the viewer's own). One of artifact_pr held
	// or failed is not counted (artifactSetAside): it does not keep the change open.
	unfinished bool
	// mergeOp: yugao was to merge the change (it has an operation of a merge; read as
	// unfinished is).
	mergeOp bool
	// keepHold: a thread the user holds back stays so on a new comment (autoOn.keepHold).
	keepHold bool
	// touch is what the check of the threads' commits found (scanTouched), by node id; nil
	// when it was not run.
	touch map[string]touchResult
}

// syncOpKind is a write of the sync's plan: each is one call of Tx.
type syncOpKind int

const (
	syncInsertThread     syncOpKind = iota + 1 // Tx.InsertGHThread(thread)
	syncUpdateGHThread                         // Tx.UpdateGHThread(thread)
	syncSetThreadChoices                       // Tx.SetThreadChoices(thread)
	syncUpdateThread                           // Tx.UpdateThread(thread)
	syncInsertComment                          // Tx.InsertGHComment(comment)
	syncUpdateComment                          // Tx.UpdateGHComment(comment)
	syncDeleteComment                          // Tx.DeleteComment(id)
	syncSetReplyPending                        // Tx.SetReplyPending(id, pending, at)
	syncPutSnapshot                            // Tx.PutPRSnapshot(snap)
	syncClearBackoff                           // Tx.ClearBackoff(), then the process's pause is forgotten
	syncSetDescription                         // Tx.SetDescription(id, &title, &body, at)
	syncSetHeadRepo                            // Tx.SetHeadRepo(id, headRepo)
	syncUpdateChange                           // Tx.UpdateChange(change)
	syncPutTouched                             // Tx.PutTouched(thread.ID, touched, checked)
	syncMerged                                 // mergedEvent(changeID, byYugao, at)
)

// syncOp is one write of the sync's plan: kind says which of its fields are used.
type syncOp struct {
	kind     syncOpKind
	thread   review.Thread
	comment  review.Comment
	id       string           // the reply written
	changeID review.ChangeID  // the change written
	cmID     review.CommentID // the comment deleted
	pending  review.PendingState
	at       time.Time
	snap     review.PRSnapshot
	title    string
	body     string
	headRepo string
	change   review.Change
	touched  string // the newest commit that changed the thread's lines ("" keeps the one written)
	checked  string // the head the thread's commits were checked up to
	byYugao  bool   // the merge was yugao's
}

// syncPlan is what a sync writes: before, then the marks of the threads that wait for an
// answer (worked out from the rows as written, Sync.writeAwaiting), then after.
type syncPlan struct {
	res    readmodel.SyncResult
	before []syncOp
	after  []syncOp
	// change is the change as the sync leaves it (closed when GitHub's pull request is).
	change review.Change
	// snap is the pull request as written.
	snap review.PRSnapshot
}

func (p *syncPlan) write(op syncOp) { p.before = append(p.before, op) }

// syncGuard checks the change as the transaction reads it (c, of repository m) against the
// one GitHub was read for (c0, link): it must still be published (another person's: open),
// with the same link (signature, number, node id, role), of a repository expect allows and
// on the same head (errStaleHead: the positions are worked out again).
func syncGuard(c0, c review.Change, m review.RepoMeta, link review.PRLink, expect expectRepo) error {
	if !c.Synced() || c.PRLinkSig != c0.PRLinkSig || review.LinkOf(c, m) != link {
		return review.ErrLinkUnverified
	}
	if !repoOK(m, expect) {
		return ErrRepoMismatch
	}
	if c.HeadOID != c0.HeadOID {
		return errStaleHead
	}
	return nil
}

// newerReading reports whether the reading written (old) is newer than read: an older one
// does not put it back. A read_at far ahead of this reading (written from a sandbox) is
// not a reading's.
func newerReading(old review.PRSnapshot, read review.PRRead) bool {
	return old.ReadAt.After(read.ReadAt) && !old.ReadAt.After(read.ReadAt.Add(maxReadAtAhead))
}

// planSync works out the writes of a sync (design.md 2.4 の 3-12) from the rows st and
// what was read of GitHub (read, its threads placed on the change's head as pos), at now.
// newID makes the ids of the new threads and comments. It writes nothing; on an error the
// plan is not to be written.
func planSync(st syncState, read review.PRRead, pos map[string]placed, now time.Time,
	newID func(prefix string) (string, error)) (syncPlan, error) {
	p := syncPlan{res: readmodel.SyncResult{Fresh: true, Complete: read.Complete, Dropped: read.Dropped}}
	c, m := st.change, st.meta
	ths := slices.Clone(st.threads)
	byThread := map[review.ThreadID][]review.Comment{}
	for _, cm := range st.comments {
		byThread[cm.ThreadID] = append(byThread[cm.ThreadID], cm)
	}
	byNode := map[string]*review.Thread{}
	var conv *review.Thread
	for i := range ths {
		th := &ths[i]
		switch {
		case !th.IsGitHub():
		case th.GH.Subject == review.SubjectConversation:
			conv = th
		case th.GH.NodeID != "":
			byNode[th.GH.NodeID] = th
		}
	}
	viewer := read.Snapshot.ViewerLogin
	total := len(ths)
	seenNodes := map[string]bool{}
	readComments := map[review.ThreadID]map[string]bool{} // thread id → the node ids read
	for _, t := range read.Threads {
		seenNodes[t.NodeID] = true
		th, exists := byNode[t.NodeID]
		if !exists {
			if total >= review.MaxThreadsPerChange {
				p.res.Complete = false
				continue
			}
			total++
			id, err := newThreadID(newID)
			if err != nil {
				return p, err
			}
			th = &review.Thread{ID: id, ChangeID: c.ID, State: review.ThreadOpen, Origin: review.OriginGitHub,
				CreatedBy: t.Comments[0].Author, CreatedAt: now, UpdatedAt: now}
			if !viewerWrote(t.Comments[0], viewer) {
				// One the viewer started is no news, as its comment is not (#90).
				p.res.NewThreads++
			}
		}
		th.Anchor, th.Outdated = t.Anchor, t.Outdated
		th.GH.NodeID, th.GH.Subject, th.GH.Path = t.NodeID, t.Subject, t.Path
		th.GH.CanReply, th.GH.CanResolve, th.GH.Gone = t.CanReply, t.CanResolve, false
		if th.GH.FirstComment == "" && (!exists || (t.Starter != "" && t.Starter == th.CreatedBy)) {
			// The first comment as first read, kept afterwards (review.StarterRecorded). A
			// thread made before it was recorded gets it only when its writer is the one
			// who started the thread as first copied: else its first comment may be
			// another now (deleted), and none is recorded, so it is not resolved.
			th.GH.FirstComment = t.FirstCommentID
		}
		ps := pos[t.NodeID]
		if !ps.keep || !exists {
			th.Current, th.GH.OutdatedLocal = ps.cur, ps.changed
		}
		if t.Anchor != nil && t.HeadLine == 0 {
			th.Current = nil
		}
		if !exists {
			if t.Resolved {
				th.State = review.ThreadResolved
			}
			p.write(syncOp{kind: syncInsertThread, thread: *th})
		}
		newOthers, err := p.planComments(th.ID, byThread[th.ID], t.Comments, viewer, now, newID)
		if err != nil {
			return p, err
		}
		readComments[th.ID] = nodeSet(t.Comments)
		if exists {
			th.SyncState(t.Resolved, newOthers, read.ReadAt, now)
			th.UpdatedAt = now
			p.write(syncOp{kind: syncUpdateGHThread, thread: *th})
			p.unhold(th, newOthers && !st.keepHold)
		}
		if r, ok := st.touch[t.NodeID]; ok && r.checked != "" {
			p.write(syncOp{kind: syncPutTouched, thread: *th, touched: r.touched, checked: r.checked})
		}
		byNode[t.NodeID] = th
	}
	// The conversation: one thread per change, made when there is something in it, and on
	// another person's pull request always: its draft is the review's body (#41), which the
	// first review may have with nothing yet in the conversation.
	if (len(read.Conversation) > 0 || c.IsTheirs()) && conv == nil && total < review.MaxThreadsPerChange {
		id, err := newThreadID(newID)
		if err != nil {
			return p, err
		}
		by := review.GitHubActor("")
		switch {
		case len(read.Conversation) > 0:
			by = read.Conversation[0].Author
		case read.Theirs != nil:
			by = review.GitHubActor(read.Theirs.Author.Login) // the pull request's, whose conversation it is
		}
		conv = &review.Thread{ID: id, ChangeID: c.ID, State: review.ThreadOpen, Origin: review.OriginGitHub,
			CreatedBy: by, CreatedAt: now, UpdatedAt: now,
			GH: review.GHThread{Subject: review.SubjectConversation, CanReply: true}}
		p.write(syncOp{kind: syncInsertThread, thread: *conv})
		total++
	}
	if len(read.Conversation) > 0 && conv == nil {
		p.res.Complete = false // no room for the conversation's thread
	}
	if conv != nil {
		newOthers, err := p.planComments(conv.ID, byThread[conv.ID], read.Conversation, viewer, now, newID)
		if err != nil {
			return p, err
		}
		readComments[conv.ID] = nodeSet(read.Conversation)
		// The conversation cannot be resolved; a new comment opens it again.
		if conv.State == review.ThreadResolved || (conv.State == review.ThreadAddressed && newOthers) {
			conv.State = review.ThreadOpen
		}
		// Marked gone when the change was taken off another pull request (UnlinkPR): it is
		// this one's now.
		conv.GH.Gone, conv.GH.CanReply = false, true
		conv.UpdatedAt = now
		p.write(syncOp{kind: syncUpdateGHThread, thread: *conv})
		p.unhold(conv, newOthers && !st.keepHold)
	}
	p.planPending(st.threads, st.replies, read, now)
	if p.res.Complete {
		p.planGone(ths, byThread, st.posted, seenNodes, readComments, read.ReadAt, now)
	} else {
		p.res.Warnings = append(p.res.Warnings, tPartlySynced.In(i18n.Default()))
	}
	if read.Dropped > 0 {
		p.res.Warnings = append(p.res.Warnings, tDroppedValues.N(i18n.Default(), read.Dropped, read.Dropped))
	}
	read.Snapshot.ResolvedBy = resolvedBy(st.old, read, seenNodes)
	read.Snapshot.Reviewers = withWithdrawn(st.old.Reviewers, read.Snapshot.Reviewers)
	p.planAfter(c, m, read, st, now)
	return p, nil
}

// resolvedBy is who resolved each thread, by its node id: as read, and for the threads a
// partial reading did not reach (not in seen), as the reading before (old) had it.
func resolvedBy(old review.PRSnapshot, read review.PRRead, seen map[string]bool) map[string]string {
	out := map[string]string{}
	if !read.Complete {
		for id, login := range old.ResolvedBy {
			if !seen[id] {
				out[id] = login
			}
		}
	}
	for _, t := range read.Threads {
		if t.Resolved && t.ResolvedBy != "" {
			out[t.NodeID] = t.ResolvedBy
		}
	}
	return out
}

// withWithdrawn is the reviewers read, each marked when their request for changes was
// dismissed (review.Reviewer.WithdrawnFrom), told by old, those the reading before had.
func withWithdrawn(old, read []review.Reviewer) []review.Reviewer {
	before := map[string]review.Reviewer{}
	for _, r := range old {
		before[r.ID] = r
	}
	out := slices.Clone(read)
	for i, r := range out {
		o, ok := before[r.ID]
		out[i].Withdrawn = r.WithdrawnFrom(o, ok)
	}
	return out
}

// planAfter is what is written after the awaiting marks: the reading, the end of the
// pause, and what GitHub's pull request says of the change itself.
func (p *syncPlan) planAfter(c review.Change, m review.RepoMeta, read review.PRRead, st syncState, now time.Time) {
	snap := read.Snapshot
	snap.ChangeID, snap.ReadAt, snap.SyncedAt, snap.Complete = c.ID, read.ReadAt, now, p.res.Complete
	// GitHub's title and body, NormalizeNL'd only and the body cut (#166, openspec/changes/archive/2026-12-15-pr-edit
	// design.md 3.3): one's own and another person's alike.
	snap.Title, snap.Body, snap.BodyCut = review.CopyPRText(read.RawTitle, read.RawBody)
	snap.TextRead = true
	p.snap = snap
	p.after = append(p.after, syncOp{kind: syncPutSnapshot, snap: snap}, syncOp{kind: syncClearBackoff})
	if c.IsTheirs() {
		// Another person's pull request: its title and body are GitHub's
		// (design-theirs.md 1.1), and it is done with once merged or closed (2.2).
		// Compared as the store gives them back (through termsafe), not to write them on
		// every sync.
		if t := read.Theirs; t != nil && (termsafe.String(t.Title) != c.Title || termsafe.String(t.Body) != c.Body) &&
			strings.TrimSpace(t.Title) != "" {
			p.after = append(p.after, syncOp{kind: syncSetDescription, changeID: c.ID, title: t.Title, body: t.Body, at: now})
		}
		// The head's repository of a fork (#42 の 5), kept also for a change taken in
		// before it was. A fork that is gone (no headRepository) or a name not of
		// GitHub's form leaves what was kept; the repository's own head clears it.
		if t := read.Theirs; t != nil && review.ValidRepoName(t.HeadRepo) {
			if fork := review.ForkHead(t.HeadRepo, m.Owner+"/"+m.Name); fork != c.HeadRepo {
				p.after = append(p.after, syncOp{kind: syncSetHeadRepo, changeID: c.ID, headRepo: fork})
			}
		}
		if snap.State != review.PROpen && c.CloseTheirs(now) {
			p.after = append(p.after, syncOp{kind: syncUpdateChange, change: c})
			p.res.Closed = true
		}
	}
	// The pull request merged on GitHub closes the change, unless something is still to
	// be sent (design.md 2.4 の 10). It copies GitHub's state, whoever synced.
	if snap.State == review.PRMerged && !c.IsTheirs() {
		wasOpen := c.State != review.StateClosed
		if st.unfinished {
			p.res.Warnings = append(p.res.Warnings, tMergedUnfinished.In(i18n.Default()))
		} else if c.CloseMerged(now) {
			p.after = append(p.after, syncOp{kind: syncUpdateChange, change: c})
			if wasOpen { // told once: by what closes it
				p.after = append(p.after, syncOp{kind: syncMerged, changeID: c.ID, byYugao: st.mergeOp, at: now})
			}
			p.res.Closed = true
		}
	}
	p.change = c
}

// unhold puts a held thread back to auto when someone other than the viewer wrote in it
// since (design.md 4.2: a new comment is not missed).
func (p *syncPlan) unhold(th *review.Thread, newOthers bool) {
	if !newOthers || th.Hold != review.HoldHold {
		return
	}
	th.Hold = review.HoldAuto
	p.write(syncOp{kind: syncSetThreadChoices, thread: *th})
}

// planComments copies the comments read of one thread (design.md 2.4 の 5): a new one
// comes in unseen and hidden from the agent; an edited one (its version changed) gets the
// new body, unseen and hidden again. A new comment of the viewer's own (what yugao sent as
// the viewer, or the viewer wrote on GitHub) comes in seen (#88): the user wrote it, so it
// is no news; it is hidden from the agent all the same until a hand-off. An edit of it
// makes it unseen like any other, as the editor may be someone else. res.NewComments
// counts only the new ones of others (#90). It reports whether a new comment of someone
// other than the viewer came in.
func (p *syncPlan) planComments(threadID review.ThreadID, have []review.Comment, read []review.GHCommentRead, viewer string,
	now time.Time, newID func(prefix string) (string, error)) (bool, error) {
	byNode := map[string]review.Comment{}
	for _, c := range have {
		if c.IsGitHub() && c.GH.NodeID != "" {
			byNode[c.GH.NodeID] = c
		}
	}
	count := len(have)
	newOthers := false
	for _, r := range read {
		cur, exists := byNode[r.NodeID]
		mine := viewerWrote(r, viewer)
		next := review.Comment{ThreadID: threadID, Author: r.Author, State: review.SentLocal, Body: r.Body,
			CreatedAt: r.CreatedAt, UpdatedAt: r.Version(), Origin: review.OriginGitHub,
			GH: review.GHComment{NodeID: r.NodeID, URL: r.URL, Kind: r.Kind, ReviewState: r.ReviewState, AuthorType: r.AuthorType,
				Insider: r.Insider, HiddenHTML: r.HiddenHTML, Truncated: r.Truncated}}
		if !exists {
			if count >= review.MaxCommentsPerThread {
				p.res.Complete = false
				continue
			}
			count++
			id, err := newCommentID(newID)
			if err != nil {
				return false, err
			}
			next.ID, next.Seen, next.AgentVisible, next.ImportedAt = id, mine, false, now
			p.write(syncOp{kind: syncInsertComment, comment: next})
			if !mine {
				p.res.NewComments++
				newOthers = true
			}
			continue
		}
		next.ID, next.GH.LocalAt = cur.ID, cur.GH.LocalAt
		next.Seen, next.AgentVisible, next.GH.Edited, next.ImportedAt = cur.Seen, cur.AgentVisible, cur.GH.Edited, cur.ImportedAt
		if !r.Version().Equal(cur.UpdatedAt) {
			// Edited on GitHub: what the user has not read is not shown to the agent
			// until it is handed off again.
			// The viewer's own one too: someone with write access may have edited it.
			// The edit came in now: a new reply to whoever looked before (imported_at).
			next.GH.Edited, next.Seen, next.AgentVisible, next.ImportedAt = true, false, false, now
		} else if sameGH(cur, next) {
			continue
		}
		p.write(syncOp{kind: syncUpdateComment, comment: next})
	}
	return newOthers, nil
}

// planPending tells where the replies stacked on the viewer's pending review are
// (openspec/changes/archive/2026-12-06-review-others design-pending.md 5 章): submitted (0) when what they made
// was read as a submitted comment (a reply) or review (a review body, by its review's node
// id); gone (2) when a complete reading found no pending review of the viewer's and not
// them either. Nothing is sent again. threads are the change's as read before the sync.
func (p *syncPlan) planPending(threads []review.Thread, rps []review.GHReply, read review.PRRead, now time.Time) {
	submitted := map[string]bool{}
	for _, t := range read.Threads {
		for _, cm := range t.Comments {
			submitted[cm.NodeID] = true
		}
	}
	for _, cm := range read.Conversation {
		submitted[cm.NodeID] = true
	}
	var lines map[review.ThreadID]*review.Thread // the local threads, as reopened here
	for _, r := range rps {
		if r.State != review.ReplyPosted || r.OnPending == review.NotPending || r.PostedNodeID == "" {
			continue
		}
		switch {
		case submitted[r.PostedNodeID]:
			p.write(syncOp{kind: syncSetReplyPending, id: r.ID, pending: review.NotPending, at: now})
		case r.OnPending == review.StackedPending && read.Complete && (read.Pending == nil || stackedBefore(r, read) && !read.Pending.Holds(r.PostedNodeID)):
			// None, or one made again (deleted in the browser and begun anew, #43): what was
			// stacked is not on it. A reply stacked after the reading began is not on what was
			// read: it is left to the next sync.
			p.write(syncOp{kind: syncSetReplyPending, id: r.ID, pending: review.GonePending, at: now})
			if lines == nil {
				lines = map[review.ThreadID]*review.Thread{}
				for _, th := range threads {
					if !th.IsGitHub() {
						lines[th.ID] = &th
					}
				}
			}
			p.reopenGoneLine(lines, r, now)
		}
	}
}

// reopenGoneLine opens again the local line thread of another person's pull request whose
// comment r, stacked on the pending review, never reached (#43): sending it resolved the
// thread, and a resolved one takes no new draft, so the comment could not be written again.
// lines are the change's local threads.
func (p *syncPlan) reopenGoneLine(lines map[review.ThreadID]*review.Thread, r review.GHReply, now time.Time) {
	th, ok := lines[r.ThreadID]
	if !ok || th.Anchor == nil || th.ChangeID != r.ChangeID || th.State != review.ThreadResolved {
		return
	}
	th.State, th.UpdatedAt = review.ThreadOpen, now
	p.write(syncOp{kind: syncUpdateThread, thread: *th})
}

// planGone handles what is no longer on GitHub, after a complete reading (design.md 2.4
// の 7): a GitHub thread not read is marked gone (it and its comments stay); a GitHub
// comment not read is removed from the threads not gone and the conversation, unless the
// outbox added it after the reading began or it is a reply sent from here (posted); a
// GitHub comment in a local thread is removed. ths are the threads as the sync left them,
// byThread their comments as read before it (the ones it adds are all read).
func (p *syncPlan) planGone(ths []review.Thread, byThread map[review.ThreadID][]review.Comment, posted map[string]bool,
	seen map[string]bool, readComments map[review.ThreadID]map[string]bool, readAt, now time.Time) {
	for _, th := range ths {
		if !th.IsGitHub() || th.GH.Subject == review.SubjectConversation || th.GH.NodeID == "" || seen[th.GH.NodeID] {
			continue
		}
		if !th.GH.Gone {
			th.GH.Gone, th.UpdatedAt = true, now
			p.write(syncOp{kind: syncUpdateGHThread, thread: th})
		}
	}
	for _, th := range ths {
		var keep map[string]bool
		switch {
		case !th.IsGitHub():
			keep = map[string]bool{} // none: a GitHub comment in a local thread is not GitHub's
		case th.GH.Subject == review.SubjectConversation:
			keep = readComments[th.ID]
		case th.GH.NodeID != "" && seen[th.GH.NodeID]:
			keep = readComments[th.ID]
		default:
			continue // gone: what was copied stays
		}
		for _, cm := range byThread[th.ID] {
			if !cm.IsGitHub() || keep[cm.GH.NodeID] {
				continue
			}
			if th.IsGitHub() && !cm.GH.LocalAt.IsZero() && cm.GH.LocalAt.After(readAt) {
				continue // the outbox added it after the reading began
			}
			if th.IsGitHub() && posted[cm.GH.NodeID] {
				continue
			}
			p.write(syncOp{kind: syncDeleteComment, cmID: cm.ID})
		}
	}
}
