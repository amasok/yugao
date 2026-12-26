package app

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/anchor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/termsafe"
)

// StartInput is what starting a review takes. Head defaults to the current branch, Base to
// the repository's default branch.
type StartInput struct {
	Head, Base string
	Title      string
	Body       string
	// githubBase: Base is as GitHub names it, so its spelling is not checked against the
	// refs here (Git.CheckBase).
	githubBase bool
}

// StartReview starts the review of a branch (spec local-review: 変更のレビューを始める): the
// head is read from refs/heads/<head>, the turn is the user's. A head branch with a live
// change is refused with an *ExistsError naming it.
func (r *Review) StartReview(ctx context.Context, by actor.Actor, in StartInput) (review.Change, error) {
	if err := actor.Check(by, actor.OpStartReview); err != nil {
		return review.Change{}, err
	}
	c, meta, err := r.prepareStart(ctx, by, in)
	if err != nil {
		return review.Change{}, err
	}
	if err = r.store.Update(ctx, func(tx Tx) error { return insertStart(tx, c, meta) }); err != nil {
		return c, err
	}
	// A change started on another's branch records that layer's head from the start
	// (openspec/changes/archive/2026-12-25-stacked-prs design.md 3.1).
	r.recordUnder(ctx, c.ID)
	return c, nil
}

// prepareStart checks in and reads git for a new change by by (outside any transaction):
// the change to insert, and the repository's row to write if there is none yet.
func (d *deps) prepareStart(ctx context.Context, by actor.Actor, in StartInput) (review.Change, review.RepoMeta, error) {
	c, err := d.newChange(ctx, by, in)
	if err != nil {
		return c, review.RepoMeta{}, err
	}
	var m review.RepoMeta
	var ok bool
	if err := d.store.View(ctx, func(tx ReadTx) error {
		var err error
		m, ok, err = tx.RepoMeta()
		return err
	}); err != nil {
		return c, review.RepoMeta{}, err
	}
	if ok {
		return c, m, nil
	}
	remote, err := d.git.DefaultRemote(ctx)
	if err != nil {
		return c, review.RepoMeta{}, err
	}
	owner, name := d.git.Identity(ctx, remote)
	return c, review.RepoMeta{Owner: owner, Name: name, Remote: remote, UpdatedAt: c.CreatedAt}, nil
}

// insertStart inserts c (and m when the repository has no row yet), refusing a second
// live change of its head branch.
func insertStart(tx Tx, c review.Change, m review.RepoMeta) error {
	if live, ok, err := tx.LiveChangeByHead(c.HeadBranch); err != nil {
		return err
	} else if ok {
		return &ExistsError{ID: string(live.ID)}
	}
	if err := tx.InitRepoMeta(m); err != nil {
		return err
	}
	return tx.InsertChange(c)
}

// newChange checks in and reads git for the new change.
func (r *deps) newChange(ctx context.Context, by actor.Actor, in StartInput) (review.Change, error) {
	if err := review.ValidateTitle(in.Title); err != nil {
		return review.Change{}, inputErr("title", err)
	}
	if err := review.ValidateDescription(in.Body); err != nil {
		return review.Change{}, inputErr("body", err)
	}
	head := in.Head
	if head == "" {
		var err error
		if head, err = r.git.CurrentBranch(ctx); err != nil {
			return review.Change{}, inputErr("head", err)
		}
	}
	remote, err := r.remote(ctx)
	if err != nil {
		return review.Change{}, err
	}
	base, headOID, baseOID, err := checkBranches(ctx, r.git, remote, head, in.Base, !in.githubBase)
	if err != nil {
		return review.Change{}, err
	}
	id, err := r.newChangeID()
	if err != nil {
		return review.Change{}, err
	}
	now := r.now()
	return review.Change{
		ID: id, Role: review.RoleMine, BaseBranch: base, HeadBranch: head, StartOID: headOID, BaseOID: baseOID,
		HeadOID: headOID, Turn: review.TurnUser, State: review.StateOpen, Title: in.Title, Body: in.Body,
		CreatedBy: by, CreatedAt: now, UpdatedAt: now,
	}, nil
}

// checkBranches checks head and base (the default branch of remote when "") as a new
// change takes them, reading git only: both branches there, not the same, and head with
// commits base has not. With spelling, base must be in its branch's own spelling. It is
// the base and the oids of head and of their merge base.
func checkBranches(ctx context.Context, git Git, remote, head, base string, spelling bool) (string, string, string, error) {
	if err := git.CheckBranch(ctx, head); err != nil {
		return "", "", "", inputErr("head", err)
	}
	if base == "" {
		base = git.DefaultBranch(ctx, remote)
	}
	if err := git.CheckBranch(ctx, base); err != nil {
		return "", "", "", inputErr("base", err)
	}
	if head == base {
		return "", "", "", inputErr("head", review.ErrSameBranch)
	}
	headOID, err := git.BranchOID(ctx, head)
	if err != nil {
		return "", "", "", inputErr("head", err)
	}
	if spelling {
		if err := git.CheckBase(ctx, remote, base); err != nil {
			return "", "", "", inputErr("base", err)
		}
	}
	baseOID, err := git.MergeBase(ctx, remote, base, headOID)
	if err != nil {
		return "", "", "", inputErr("base", err)
	}
	if baseOID == headOID {
		return "", "", "", inputErr("head", review.ErrNoCommits)
	}
	return base, headOID, baseOID, nil
}

// CheckStart checks, with git only and before any store is opened, that a review of head
// may be started on base (the repository's default branch when "": openspec/changes/
// cross-planned design.md 4.2 の 2; a pull request's own base: cross-organize
// design-read.md 8 章): the part of starting one that touches no store. The remote is the
// one git says to push to (a store's recorded one is checked again by StartReview).
//
// With spelling, base must be in its branch's own spelling (Git.CheckBase), as StartReview
// asks: for a start whose store is still to be made, so that none is made for a base it
// refuses. Not for GitHub's base, nor where a store may have another remote recorded.
func CheckStart(ctx context.Context, git Git, head, base string, spelling bool) error {
	remote, err := git.DefaultRemote(ctx)
	if err != nil {
		return err
	}
	_, _, _, err = checkBranches(ctx, git, remote, head, base, spelling)
	return err
}

// remote is the remote recorded in the store, or (before the first review) the one git
// says to push to.
func (d *deps) remote(ctx context.Context) (string, error) {
	return remoteOf(ctx, d.store, d.git)
}

// remoteOf is the remote recorded when the review started, or git's default before any.
func remoteOf(ctx context.Context, st ReadStore, git Git) (string, error) {
	var m review.RepoMeta
	var ok bool
	err := st.View(ctx, func(tx ReadTx) error {
		var err error
		m, ok, err = tx.RepoMeta()
		return err
	})
	if err != nil {
		return "", err
	}
	if ok {
		return m.Remote, nil
	}
	return git.DefaultRemote(ctx)
}

// CommentInput is what a new thread takes: on lines when Path is given, else on the whole
// change. Side defaults to RIGHT, StartLine to Line.
type CommentInput struct {
	Change    string
	Body      string
	Path      string
	Side      string
	StartLine int
	Line      int
	// HeadOID, when given, is the head whose diff the lines were read on: a line thread
	// is refused when the change's head has moved since (the TUI's input stays open).
	HeadOID string
	// About, when given, is the title or the body the thread is about (StartThread only,
	// #253): StartLine and Line are then the body's lines (none for the title), with no Path
	// and no Side, and Base is review.TextsDigest of the title and body they were read on.
	About review.BodyPart
	Base  string
	// Lane is the lane of the TUI the user starts a thread of talk from (StartThread, the
	// user's only): put on the change when it has none (#263). A comment puts none.
	Lane review.Lane
	// Mark is the mark of the sending (StartThread, the user's only): the same input sent
	// again with it makes one thread (send_mark.go). "" sends without one.
	Mark string
}

// lines are the lines in names, with the defaults (nil for none): not checked, of no commit.
func (in CommentInput) lines() *anchor.Anchor {
	if in.Path == "" {
		return nil
	}
	a := &anchor.Anchor{Path: in.Path, Side: anchor.Side(in.Side), StartLine: in.StartLine, Line: in.Line}
	if a.Side == "" {
		a.Side = anchor.Right
	}
	if a.StartLine == 0 {
		a.StartLine = a.Line
	}
	return a
}

// ErrDiffMoved is why a line comment read on an older diff is refused.
var ErrDiffMoved = i18n.Errorf(tDiffMoved)

var (
	errUnsafePath = i18n.Errorf(tUnsafePath)
	errLineNoPath = i18n.Errorf(tLineNoPath)
	errNoLine     = i18n.Errorf(tNoLine)
)

// AddComment makes a thread with its first comment. A line thread may only point at
// lines of the diff of the change's head (spec: 行のスレッドの位置は差分の中の行に限る).
// The user's comment is a draft; an agent's is sent at once.
func (r *Review) AddComment(ctx context.Context, by actor.Actor, in CommentInput) (review.Thread, error) {
	if err := actor.Check(by, actor.OpComment); err != nil {
		return review.Thread{}, err
	}
	if in.About != "" {
		return review.Thread{}, inputErr("about", errAboutComment)
	}
	th, c, err := r.prepareThread(ctx, by, in)
	if err != nil {
		return review.Thread{}, err
	}
	cmID, err := r.newCommentID()
	if err != nil {
		return review.Thread{}, err
	}
	err = r.store.Update(ctx, func(tx Tx) error {
		cur, err := checkNewThread(tx, th, c)
		if err != nil {
			return err
		}
		cm, err := review.NewComment(cmID, th.ID, by, in.Body, cur.Round, th.CreatedAt)
		if err != nil {
			return inputErr("body", err)
		}
		if err := tx.InsertThread(th); err != nil {
			return err
		}
		return tx.InsertComment(cm)
	})
	return th, err
}

var (
	tStartThreadTheirs = i18n.New("ほかの人の PR では、agent との会話のスレッドは差分の行にだけ立てられます",
		"on another person's pull request, a thread of talk with the agent is made only on lines of the diff")
	errStartThreadTheirs = i18n.Errorf(tStartThreadTheirs)
)

// StartThread makes a local thread of one's own change whose first word is said to the
// agent (openspec/changes/archive/2026-12-22-review-layout design-local.md 3 章: the diff's c, the whole
// change's C, a new line of one's own pull request after it is published): the thread and
// its first say (on the thread, at its place) in one transaction, no comment. The place is
// checked as AddComment's, and the change's threads counted (review.MaxThreadsPerChange) in
// the same transaction: a refusal leaves nothing. The user's only; the turn and the round do
// not move. With in.About it is about the title or the body as the transaction reads them
// (aboutPlace), and the change's other such threads are moved onto them.
//
// On another person's pull request it makes a question only thread (review.Thread.Question,
// openspec/changes/archive/2026-12-24-chrome-ask design.md 3.2), on lines of the diff only, always a new one:
// a line draft's thread there is what is sent, and no question goes in it.
func (r *Review) StartThread(ctx context.Context, by actor.Actor, in CommentInput) (review.Thread, review.Message, error) {
	if err := actor.Check(by, actor.OpStartThread); err != nil {
		return review.Thread{}, review.Message{}, err
	}
	msgID, err := r.messageID(by, in.Mark)
	if err != nil {
		return review.Thread{}, review.Message{}, err
	}
	if in.Mark != "" {
		// Sent before, whatever became of the change's head since.
		if th, m, ok, err := r.startedBefore(ctx, msgID, by, in); err != nil || ok {
			return th, m, err
		}
	}
	th, c, err := r.prepareThread(ctx, by, in)
	if err != nil {
		return review.Thread{}, review.Message{}, err
	}
	if c.IsTheirs() {
		if th.Anchor == nil {
			return review.Thread{}, review.Message{}, inputErr("change", errStartThreadTheirs)
		}
		th.Question = true
	}
	m, err := review.NewMessage(msgID, th.ChangeID, by, review.MessageSay, in.Body, th.CreatedAt)
	if err != nil {
		return review.Thread{}, review.Message{}, inputErr("body", err)
	}
	m.ThreadID = th.ID
	if p := th.Current; p != nil {
		m.Path, m.Line = p.Path, p.Line
	}
	m.OnSideOf(th)
	err = r.store.Update(ctx, func(tx Tx) error {
		if in.Mark != "" { // written meanwhile by the same sending
			if was, wasM, ok, err := startedBefore(tx, msgID, by, th.ChangeID, in); err != nil || ok {
				th, m = was, wasM
				return err
			}
		}
		cur, err := checkNewThread(tx, th, c)
		if err != nil {
			return err
		}
		if in.About != "" {
			p, now, err := aboutPlace(tx, cur, in)
			if err != nil {
				return err
			}
			if err := moveBodyThreads(tx, cur, now, th.CreatedAt); err != nil {
				return err
			}
			th.About = &p
		}
		if err := tx.InsertThread(th); err != nil {
			return err
		}
		if err := tx.InsertMessage(m); err != nil {
			return err
		}
		return userSaid(tx, by, in.Lane, m.CreatedAt, m)
	})
	if err != nil {
		return review.Thread{}, review.Message{}, err
	}
	return th, m, nil
}

// checkNewThread is the change of new thread th as the transaction reads it, when th may be
// made on it: its round trip may go on, a line thread's diff did not move since c was read,
// and the change has room for one more thread.
func checkNewThread(tx Tx, th review.Thread, c review.Change) (review.Change, error) {
	cur, err := tx.Change(th.ChangeID)
	if err != nil {
		return cur, err
	}
	if err := checkLocal(tx, cur); err != nil {
		return cur, err
	}
	if th.Anchor != nil && (cur.HeadOID != c.HeadOID || cur.BaseOID != c.BaseOID) {
		return cur, ErrHeadMoved
	}
	ths, err := tx.Threads(th.ChangeID)
	if err != nil {
		return cur, err
	}
	if len(ths) >= review.MaxThreadsPerChange {
		return cur, review.ErrTooManyThreads
	}
	return cur, nil
}

// prepareThread is new thread in by `by` and its change as read, once its body and its
// place are checked: a line thread only on lines of the diff of the change's head.
func (r *Review) prepareThread(ctx context.Context, by actor.Actor, in CommentInput) (review.Thread, review.Change, error) {
	if err := review.ValidateCommentBody(in.Body); err != nil {
		return review.Thread{}, review.Change{}, inputErr("body", err)
	}
	if err := checkUserLane(by, in.Lane); err != nil {
		return review.Thread{}, review.Change{}, err
	}
	th, c, err := r.threadPlace(ctx, in)
	if err != nil {
		return review.Thread{}, review.Change{}, err
	}
	thID, err := r.newThreadID()
	if err != nil {
		return review.Thread{}, review.Change{}, err
	}
	now := r.now()
	th.ID, th.ChangeID, th.State, th.CreatedBy, th.CreatedAt, th.UpdatedAt = thID, c.ID, review.ThreadOpen, by, now, now
	return th, c, nil
}

// threadPlace is where a new thread of in goes (its anchor, base and place now; none for the
// whole change) and its change as read. Of one about the title or the body only the form is
// checked: its place is read in the transaction that writes it (aboutPlace).
func (r *Review) threadPlace(ctx context.Context, in CommentInput) (review.Thread, review.Change, error) {
	var a *anchor.Anchor
	switch {
	case in.About != "":
		if err := checkAbout(in); err != nil {
			return review.Thread{}, review.Change{}, err
		}
	case in.Path != "":
		if len(in.Path) > review.MaxPathBytes || !termsafe.Safe(in.Path) || strings.ContainsAny(in.Path, "\n\t") {
			return review.Thread{}, review.Change{}, inputErr("path", errUnsafePath)
		}
		if in.Line == 0 {
			return review.Thread{}, review.Change{}, inputErr("line", errNoLine)
		}
		a = in.lines()
	case in.Line != 0 || in.StartLine != 0 || in.Side != "":
		return review.Thread{}, review.Change{}, inputErr("path", errLineNoPath)
	}
	id, err := r.changeID(ctx, in.Change)
	if err != nil {
		return review.Thread{}, review.Change{}, err
	}
	var c review.Change
	if err := r.store.View(ctx, func(tx ReadTx) error {
		var err error
		if c, err = tx.Change(id); err != nil {
			return err
		}
		return checkLocal(tx, c)
	}); err != nil {
		return review.Thread{}, review.Change{}, err
	}
	if a != nil && in.HeadOID != "" && in.HeadOID != c.HeadOID {
		return review.Thread{}, review.Change{}, inputErr("line", ErrDiffMoved)
	}
	if a != nil {
		files, err := r.git.Diff(ctx, c.BaseOID, c.HeadOID)
		if err != nil {
			return review.Thread{}, review.Change{}, err
		}
		a.CommitOID = c.HeadOID
		if err := anchor.Validate(*a, files); err != nil {
			field := "line"
			if errors.Is(err, anchor.ErrNotInDiff) {
				field = "path"
			} else if errors.Is(err, anchor.ErrBadSide) {
				field = "side"
			}
			return review.Thread{}, review.Change{}, inputErr(field, err)
		}
	}
	th := review.Thread{Anchor: a}
	if a != nil {
		th.BaseOID = c.BaseOID
		th.Current = &review.Position{Path: a.Path, StartLine: a.StartLine, Line: a.Line}
	}
	return th, c, nil
}

// Reply adds a comment to a thread. It does not change the thread's state: a reply of the
// user's opens the thread again when it is handed to the agent. An agent may not reply to
// a thread it cannot read (one with only the user's drafts).
func (r *Review) Reply(ctx context.Context, by actor.Actor, threadRef, body string) (review.Comment, error) {
	if err := actor.Check(by, actor.OpComment); err != nil {
		return review.Comment{}, err
	}
	if err := review.ValidateCommentBody(body); err != nil {
		return review.Comment{}, inputErr("body", err)
	}
	cmID, err := r.newCommentID()
	if err != nil {
		return review.Comment{}, err
	}
	var cm review.Comment
	err = r.store.Update(ctx, func(tx Tx) error {
		th, c, err := loadThread(tx, threadRef)
		if err != nil {
			return err
		}
		comments, err := tx.Comments(th.ID)
		if err != nil {
			return err
		}
		if ok, err := reaches(tx, th, c, comments, by); err != nil {
			return err
		} else if !ok {
			return inputErr("thread", ErrThreadNotFound)
		}
		if th.Question { // it has says only
			return inputErr("thread", review.ErrQuestionThread)
		}
		if err := checkLocal(tx, c); err != nil {
			return err
		}
		if len(comments) >= review.MaxCommentsPerThread {
			return review.ErrTooManyComments
		}
		if cm, err = review.NewComment(cmID, th.ID, by, body, c.Round, r.now()); err != nil {
			return inputErr("body", err)
		}
		if err := tx.InsertComment(cm); err != nil || !by.IsAgent() {
			return err
		}
		return returnTurn(tx, by, c.ID, cm.CreatedAt)
	})
	return cm, err
}

// commentID finds the comment ref names.
func commentID(tx ReadTx, ref string) (review.CommentID, error) {
	id, err := resolveID(tx, review.PrefixComment, ref, ErrCommentNotFound, review.ParseCommentID)
	if err != nil {
		return "", inputErr("comment", err)
	}
	return id, nil
}

// draftOf loads the comment ref names, which must be a draft of by's on a change that may
// still change.
func draftOf(tx ReadTx, by actor.Actor, ref string) (review.Comment, error) {
	id, err := commentID(tx, ref)
	if err != nil {
		return review.Comment{}, err
	}
	cm, err := tx.Comment(id)
	if errors.Is(err, review.ErrNotFound) {
		return cm, inputErr("comment", ErrCommentNotFound)
	}
	if err != nil {
		return cm, err
	}
	if !cm.VisibleTo(by) {
		return cm, inputErr("comment", ErrCommentNotFound)
	}
	if err := cm.CheckDraftOf(by); err != nil {
		return cm, err
	}
	th, err := tx.Thread(cm.ThreadID)
	if err != nil {
		return cm, err
	}
	c, err := tx.Change(th.ChangeID)
	if err != nil {
		return cm, err
	}
	return cm, checkLocal(tx, c)
}

// prStateOf is the state of the published change's pull request as the last sync read it
// ("" before the first sync, and for a change not published).
func prStateOf(tx ReadTx, c review.Change) (string, error) {
	if c.State != review.StatePublished {
		return "", nil
	}
	s, ok, err := tx.PRSnapshot(c.ID)
	if err != nil || !ok {
		return "", err
	}
	return s.State, nil
}

// checkLocal is nil when the change's local round trip may go on: open, or published with
// its pull request open (design.md 4.1).
func checkLocal(tx ReadTx, c review.Change) error {
	st, err := prStateOf(tx, c)
	if err != nil {
		return err
	}
	return c.CheckLocal(st)
}

// EditDraft sets the body of a draft of by's.
func (r *Review) EditDraft(ctx context.Context, by actor.Actor, commentRef, body string) (review.Comment, error) {
	if err := actor.Check(by, actor.OpEditDraft); err != nil {
		return review.Comment{}, err
	}
	var cm review.Comment
	err := r.store.Update(ctx, func(tx Tx) error {
		var err error
		if cm, err = draftOf(tx, by, commentRef); err != nil {
			return err
		}
		if err := cm.Edit(by, body, r.now()); err != nil {
			return inputErr("body", err)
		}
		return tx.UpdateComment(cm)
	})
	return cm, err
}

// DeleteDraft removes a draft of by's; a thread left with no comment goes with it. It
// reports whether the thread went.
func (r *Review) DeleteDraft(ctx context.Context, by actor.Actor, commentRef string) (threadDeleted bool, err error) {
	if err := actor.Check(by, actor.OpDeleteDraft); err != nil {
		return false, err
	}
	err = r.store.Update(ctx, func(tx Tx) error {
		cm, err := draftOf(tx, by, commentRef)
		if err != nil {
			return err
		}
		if err := tx.DeleteComment(cm.ID); err != nil {
			return err
		}
		rest, err := tx.Comments(cm.ThreadID)
		if err != nil {
			return err
		}
		if len(rest) > 0 {
			return nil
		}
		// A thread with a talk (a say on it) stays: only a thread of drafts alone goes
		// (openspec/changes/archive/2026-12-22-review-layout design-local.md 3 章).
		th, err := tx.Thread(cm.ThreadID)
		if err != nil {
			return err
		}
		talks, err := tx.ThreadTalks(th.ChangeID)
		if err != nil {
			return err
		}
		if talks[th.ID].Says() > 0 {
			return nil
		}
		// So does one with a draft an agent withdrew: the user may put it back.
		if has, err := hasWithdrawn(tx, th); err != nil || has {
			return err
		}
		threadDeleted = true
		return tx.DeleteThread(cm.ThreadID)
	})
	return threadDeleted, err
}

// HandOff hands the user's drafts to the agent and passes the turn (spec: エージェントに
// 渡す), all in one transaction. A thread that gets a reply of the user's opens again. The
// GitHub threads handed (those that need the agent once the drafts are sent, and those the
// user asked the agent about) show their GitHub comments to the agent from now on
// (design.md 4.3): those that come in later stay hidden until the next hand-off.
func (r *Review) HandOff(ctx context.Context, by actor.Actor, changeRef string) (review.Round, error) {
	if err := actor.Check(by, actor.OpHandOff); err != nil {
		return review.Round{}, err
	}
	id, err := r.changeID(ctx, changeRef)
	if err != nil {
		return review.Round{}, err
	}
	var round review.Round
	err = r.store.Update(ctx, func(tx Tx) error {
		c, err := tx.Change(id)
		if err != nil {
			return err
		}
		if err := checkLocal(tx, c); err != nil {
			return err
		}
		round, err = handOffTx(tx, by, c, false, r.now())
		return err
	})
	return round, err
}

// handOffTx is HandOff's work in tx on c, whose turn is the user's; again keeps the head the
// user saw (HandOffAgain).
func handOffTx(tx Tx, by actor.Actor, c review.Change, again bool, now time.Time) (review.Round, error) {
	v, err := loadView(tx, c)
	if err != nil {
		return review.Round{}, err
	}
	hasWork := false
	for _, th := range v.threads {
		for _, cm := range v.comments[th.ID] {
			if cm.State == review.Draft && cm.Author.IsUser() {
				hasWork = true
			}
		}
		if review.NeedsAgent(th, v.comments[th.ID], v.side(th.ID)) {
			hasWork = true
		}
	}
	reviewed := c.ReviewedOID
	round, err := c.HandOff(hasWork, now)
	if err != nil {
		return review.Round{}, err
	}
	if again {
		c.ReviewedOID = reviewed
	}
	handed := 0 // the threads the agent gets: a draft of the user's sent, or one it needs to answer
	for _, th := range v.threads {
		sent := false
		cms := v.comments[th.ID]
		needs := review.NeedsAgent(th, cms, v.side(th.ID))
		for i, cm := range cms {
			if cm.State != review.Draft || !cm.Author.IsUser() {
				continue
			}
			cm.Send(round.Number, now)
			if err := tx.UpdateComment(cm); err != nil {
				return review.Round{}, err
			}
			cms[i] = cm
			sent = true
		}
		if sent || needs {
			handed++
		}
		if sent && th.ReopenForUserReply(now) {
			if err := tx.UpdateThread(th); err != nil {
				return review.Round{}, err
			}
		}
		// A GitHub thread's comments go to the agent only when it is not held back (by
		// the user's n, or for having only bots' and outsiders' comments): a local
		// question on a held thread hands the question alone (design.md 4.2, 4.3).
		side := v.side(th.ID)
		// Within a handed thread, a comment of a bot or of someone who is not the
		// repository's goes only when the user gave the thread explicitly (#18).
		if th.IsGitHub() && !review.Held(th, cms, side.Viewer) && (sent || review.NeedsAgent(th, cms, side)) {
			if err := tx.ShowGitHubComments(th.ID, review.HandedComments(th, cms, side.Viewer)); err != nil {
				return review.Round{}, err
			}
		}
	}
	if err := tx.InsertRound(round); err != nil {
		return review.Round{}, err
	}
	if err := tx.UpdateChange(c); err != nil {
		return review.Round{}, err
	}
	return round, addEvent(tx, by, now, c.ID, review.Event{Kind: review.EventThreadHanded, Count: min(handed, review.MaxEventCount)})
}

// TakeBack takes the turn back from the agent, closing its round as taken back.
func (r *Review) TakeBack(ctx context.Context, by actor.Actor, changeRef string) error {
	if err := actor.Check(by, actor.OpTakeBack); err != nil {
		return err
	}
	id, err := r.changeID(ctx, changeRef)
	if err != nil {
		return err
	}
	return r.store.Update(ctx, func(tx Tx) error {
		c, err := tx.Change(id)
		if err != nil {
			return err
		}
		if err := takeBackTx(tx, &c, r.now()); err != nil {
			return err
		}
		return tx.UpdateChange(c)
	})
}

// RequestReview gives the turn back to the user: the head is read again first (Refresh,
// whose warnings it returns), then the round is closed with that head and the agent's
// summary (spec: レビューを頼む). A lane (#221; "" for none) is put on the change. A round that
// came back by itself takes one request after that (lateRequest): the change returned then
// has the turn as it was, the agent's when the next round still waits for it.
func (r *Review) RequestReview(ctx context.Context, by actor.Actor, lane review.Lane, changeRef, message string) (review.Change, []string, error) {
	if err := actor.Check(by, actor.OpRequestReview); err != nil {
		return review.Change{}, nil, err
	}
	if err := checkLane(lane); err != nil {
		return review.Change{}, nil, err
	}
	if err := review.ValidateMessage(message); err != nil {
		return review.Change{}, nil, inputErr("message", err)
	}
	id, err := r.changeID(ctx, changeRef)
	if err != nil {
		return review.Change{}, nil, err
	}
	// Refused before reading git when it is not the agent's turn.
	if err := r.store.View(ctx, func(tx ReadTx) error {
		c, err := tx.Change(id)
		if err != nil {
			return err
		}
		if err := checkLocal(tx, c); err != nil {
			return err
		}
		if c.Turn != review.TurnAgent {
			if rd, err := lateRequest(tx, c); err != nil {
				return err
			} else if rd == nil {
				return review.ErrUserTurn
			}
		}
		return nil
	}); err != nil {
		return review.Change{}, nil, err
	}
	warnings, err := r.refresh(ctx, by, id)
	if err != nil {
		return review.Change{}, nil, err
	}
	var c review.Change
	err = r.store.Update(ctx, func(tx Tx) error {
		var err error
		if c, err = tx.Change(id); err != nil {
			return err
		}
		now := r.now()
		if late, err := lateRequest(tx, c); err != nil {
			return err
		} else if late != nil {
			return addRequest(tx, by, lane, &c, late, message, now)
		}
		rd, ok, err := tx.OpenRound(id)
		if err != nil {
			return err
		}
		var rp *review.Round
		if ok {
			rp = &rd
		}
		if err := c.RequestReview(rp, message, now); err != nil {
			return err
		}
		if err := tx.UpdateRound(rd); err != nil {
			return err
		}
		if err := tx.UpdateChange(c); err != nil {
			return err
		}
		if err := approvalQueued(tx, by, lane, now, c.ID, turnApproval(c)); err != nil {
			return err
		}
		return laneNow(tx, &c)
	})
	return c, warnings, err
}

// threadOp loads the thread ref names on a change that may still change, applies fn to it
// and saves it; then, when given, is run in the same transaction.
func (r *Review) threadOp(ctx context.Context, threadRef string, fn func(*review.Thread) error, then func(Tx, review.ChangeID) error) (review.Thread, error) {
	var th review.Thread
	err := r.store.Update(ctx, func(tx Tx) error {
		var c review.Change
		var err error
		if th, c, err = loadThread(tx, threadRef); err != nil {
			return err
		}
		if err := checkLocal(tx, c); err != nil {
			return err
		}
		if err := fn(&th); err != nil {
			return err
		}
		if err := tx.UpdateThread(th); err != nil || then == nil {
			return err
		}
		return then(tx, c.ID)
	})
	return th, err
}

// Resolve settles a thread (the user's).
func (r *Review) Resolve(ctx context.Context, by actor.Actor, threadRef string) (review.Thread, error) {
	if err := actor.Check(by, actor.OpResolve); err != nil {
		return review.Thread{}, err
	}
	now := r.now()
	return r.threadOp(ctx, threadRef, func(th *review.Thread) error { return th.Resolve(now) },
		func(tx Tx, id review.ChangeID) error { return returnTurn(tx, by, id, now) })
}

// Reopen opens an addressed or resolved thread again (the user's).
func (r *Review) Reopen(ctx context.Context, by actor.Actor, threadRef string) (review.Thread, error) {
	if err := actor.Check(by, actor.OpReopen); err != nil {
		return review.Thread{}, err
	}
	now := r.now()
	return r.threadOp(ctx, threadRef, func(th *review.Thread) error { return th.Reopen(now) }, nil)
}

// MarkSeen records that the user opened thread threadRef (openspec/changes/archive/2026-12-17-tui-redesign
// design-review.md 3.3): its seen_at is now, its fix (touched_oid) is looked at, and its
// GitHub comments not seen yet are seen. The user's state: only user:* (Can), never an agent.
func (r *Review) MarkSeen(ctx context.Context, by actor.Actor, threadRef string) error {
	if err := actor.Check(by, actor.OpMarkSeen); err != nil {
		return err
	}
	now := r.now()
	return r.store.Update(ctx, func(tx Tx) error {
		th, _, err := loadThread(tx, threadRef)
		if err != nil {
			return err
		}
		cms, err := tx.Comments(th.ID)
		if err != nil {
			return err
		}
		for _, c := range cms {
			if !c.IsGitHub() || c.Seen {
				continue
			}
			c.Seen = true
			if err := tx.UpdateGHComment(c); err != nil {
				return err
			}
		}
		return tx.PutSeen(th.ID, now)
	})
}

// MarkHeadSeen records that the user opened change changeRef's review screen on its head
// now (design-review.md 3.3), and returns the head recorded before ("" for none): what the
// screen shows as the head the user saw last. Only user:* (Can).
func (r *Review) MarkHeadSeen(ctx context.Context, by actor.Actor, changeRef string) (prev string, err error) {
	if err := actor.Check(by, actor.OpMarkHeadSeen); err != nil {
		return "", err
	}
	id, err := r.changeID(ctx, changeRef)
	if err != nil {
		return "", err
	}
	err = r.store.Update(ctx, func(tx Tx) error {
		c, err := tx.Change(id)
		if err != nil {
			return err
		}
		if prev, err = tx.SeenHead(id); err != nil {
			return err
		}
		if prev == c.HeadOID || !review.ValidOID(c.HeadOID) {
			return nil
		}
		return tx.PutSeenHead(id, c.HeadOID)
	})
	return prev, err
}

// Close closes a change (the user's). Its threads stay, no longer to change, and the
// branch may start a new review.
func (r *Review) Close(ctx context.Context, by actor.Actor, changeRef string) error {
	if err := actor.Check(by, actor.OpClose); err != nil {
		return err
	}
	id, err := r.changeID(ctx, changeRef)
	if err != nil {
		return err
	}
	drop := 0 // the pull request whose refs to remove (another person's)
	err = r.store.Update(ctx, func(tx Tx) error {
		c, err := tx.Change(id)
		if err != nil {
			return err
		}
		if c.IsTheirs() {
			drop = c.PRNumber
		}
		// Not while something approved may still reach GitHub (aggregates.md, the change's 5).
		s, err := readOps(tx, id)
		if err != nil {
			return err
		}
		// (An artifact's operation held or failed does not count, as when the sync closes a
		// change merged on GitHub: nothing sends it unless the user asks again.)
		if s.unfinished() {
			return whyStackLeft(s.all, ErrUnfinished)
		}
		// A published change only when its pull request is not open on GitHub, or its link
		// does not check out (design.md 4.1), or GitHub changed its base (#367).
		st, err := prStateOf(tx, c)
		if err != nil {
			return err
		}
		m, _, err := tx.RepoMeta()
		if err != nil {
			return err
		}
		snap, ok, err := tx.PRSnapshot(c.ID)
		if err != nil {
			return err
		}
		_, moved := review.RemoteBase(c, snap, ok)
		if err := c.CheckClosable(st, linkVerified(r.verify, c, m), moved); err != nil {
			return err
		}
		if err := c.Close(r.now()); err != nil {
			return err
		}
		c.ClosedBy = string(by)
		return tx.UpdateChange(c)
	})
	if err == nil && drop > 0 && r.prRefs != nil {
		r.dropPRRefs(ctx, drop)
	}
	return err
}

// dropPRRefs removes refs/yugao/pr/<number>/ with the change (design-theirs.md 2.1),
// unless another open change of the pull request was started meanwhile. It holds the send
// lock (#43): a start of the pull request fetches and records its change holding it, so
// what is seen here is not one fetched but not yet recorded. When another process holds
// the lock the refs stay: the next sync or start of another person's pull request removes
// them (Sync.dropLeftRefs).
func (r *Review) dropPRRefs(ctx context.Context, number int) {
	unlock, err := r.prLock.LockSend(ctx)
	if err != nil {
		return
	}
	defer unlock()
	var live bool
	if r.store.View(ctx, func(tx ReadTx) error {
		var err error
		_, live, err = tx.LiveTheirs(number)
		return err
	}) == nil && !live {
		_ = r.prRefs.DropPRRefs(ctx, number)
	}
}

var errNothingToDescribe = i18n.Errorf(tNothingToDescribe)

// UpdateDescription sets a change's title and description (each only when given). A lane
// (#221; "" for none) is put on the change when it makes a proposal wait for approval.
func (r *Review) UpdateDescription(ctx context.Context, by actor.Actor, lane review.Lane, changeRef string, title, body *string) (review.Change, error) {
	if err := actor.Check(by, actor.OpUpdateDescription); err != nil {
		return review.Change{}, err
	}
	return r.describe(ctx, by, lane, changeRef, describeInput{title: title, body: body})
}

// SaveDescription is UpdateDescription from the user's input opened on shown: while the
// change still has that, the texts are recorded as seen (send_seen.go). They are written all
// the same when it has not.
func (r *Review) SaveDescription(ctx context.Context, by actor.Actor, lane review.Lane, changeRef string, title, body *string, shown TextsShown) (review.Change, error) {
	if err := actor.Check(by, actor.OpUpdateDescription); err != nil {
		return review.Change{}, err
	}
	return r.describe(ctx, by, lane, changeRef, describeInput{title: title, body: body, shown: &shown})
}

// describeInput is what describe writes, each when given: all of it, or nothing.
type describeInput struct {
	title, body *string
	shown       *TextsShown // SaveDescription's
	stack       *string     // ProposeStack's
}

// describe writes in on change changeRef, for a writer the caller checked.
func (r *Review) describe(ctx context.Context, by actor.Actor, lane review.Lane, changeRef string, in describeInput) (review.Change, error) {
	title, body, shown := in.title, in.body, in.shown
	texts := title != nil || body != nil
	if err := checkLane(lane); err != nil {
		return review.Change{}, err
	}
	switch {
	case in.stack != nil && !review.ValidStackChoice(*in.stack):
		return review.Change{}, inputErr("stack", review.ErrStackChoice)
	case in.stack == nil && !texts:
		return review.Change{}, inputErr("title", errNothingToDescribe)
	}
	if title != nil {
		if err := review.ValidateTitle(*title); err != nil {
			return review.Change{}, inputErr("title", err)
		}
	}
	if body != nil {
		if err := review.ValidateDescription(*body); err != nil {
			return review.Change{}, inputErr("body", err)
		}
	}
	id, err := r.changeID(ctx, changeRef)
	if err != nil {
		return review.Change{}, err
	}
	var c review.Change
	err = r.store.Update(ctx, func(tx Tx) error {
		var err error
		if c, err = tx.Change(id); err != nil {
			return err
		}
		if texts {
			if err := checkTalked(tx, by, c.ID); err != nil {
				return err
			}
		}
		if in.stack != nil {
			now := r.now()
			if err := proposeStack(tx, c, by, *in.stack, now); err != nil {
				return err
			}
			if c.UpdatedAt = now; !texts {
				return nil
			}
		}
		asShown := false
		if shown != nil {
			if asShown, err = shown.now(tx, c); err != nil {
				return err
			}
		}
		// Not on what was shown, nothing is recorded, even over texts seen before: a rewrite
		// seen of the title alone says nothing of the body on GitHub that is changed now.
		keep := func(write func() error) error {
			if !asShown {
				return write()
			}
			return r.keepSeenTexts(ctx, tx, by, c, title, body, true, write)
		}
		if !c.IsTheirs() && c.State == review.StatePublished {
			// After the pull request is opened, a proposal (openspec/changes/archive/2026-12-15-pr-edit
			// design.md 3.2): nothing is sent, the change is not changed.
			if err := keep(func() error {
				return proposeEdit(tx, c, by, lane, title, body, r.now())
			}); err != nil {
				return err
			}
			return laneNow(tx, &c)
		}
		return keep(func() error {
			if err := c.UpdateDescription(title, body, r.now()); err != nil {
				return err
			}
			return tx.SetDescription(c.ID, title, body, c.UpdatedAt)
		})
	})
	return c, err
}

// proposeEdit puts the proposal of rewriting published change c's pull request's title
// and body (design.md 3.2 の 1〜4), in tx: refused while an approved rewrite is being sent,
// or before GitHub's title and body were copied; taken away when it changes nothing.
func proposeEdit(tx Tx, c review.Change, by actor.Actor, lane review.Lane, title, body *string, now time.Time) error {
	s, err := readOps(tx, c.ID)
	if err != nil {
		return err
	}
	if _, _, sending := editOps(s); sending {
		return review.ErrEditSending
	}
	snap, ok, err := tx.PRSnapshot(c.ID)
	if err != nil {
		return err
	}
	if !ok {
		return review.ErrEditNotRead
	}
	var cur *review.PREdit
	e, has, err := tx.PREdit(c.ID)
	if err != nil {
		return err
	}
	if has {
		cur = &e
	}
	next, err := review.ApplyEdit(cur, title, body, by, snap, now, termsafe.Safe)
	if err != nil {
		return err
	}
	if next.Empty() {
		if has {
			return tx.DeletePREdit(c.ID)
		}
		return nil
	}
	if err := tx.PutPREdit(next); err != nil {
		return err
	}
	return approvalQueued(tx, by, lane, now, c.ID, review.EventEditPR)
}

// DiscardEdit takes away the proposal of rewriting the change's pull request (design.md
// 3.2): nothing when there is none. Refused before the pull request is opened, while an
// approved rewrite is being sent, and for an agent on the user's proposal.
func (r *Review) DiscardEdit(ctx context.Context, by actor.Actor, changeRef string) error {
	if err := actor.Check(by, actor.OpUpdateDescription); err != nil {
		return err
	}
	id, err := r.changeID(ctx, changeRef)
	if err != nil {
		return err
	}
	return r.store.Update(ctx, func(tx Tx) error { return discardEditTx(tx, by, r.now(), id) })
}

// discardEditTx is DiscardEdit's work on change id in tx, by by at now (by's kind checked
// by the caller): also the discard of a group (Groups.Discard).
func discardEditTx(tx Tx, by actor.Actor, now time.Time, id review.ChangeID) error {
	c, err := tx.Change(id)
	if err != nil {
		return err
	}
	if err := c.CheckEditable(); err != nil {
		if errors.Is(err, review.ErrNotPublished) {
			return inputErr("change", i18n.Errorf(tEditNotPublished))
		}
		return err
	}
	if err := checkTalked(tx, by, id); err != nil {
		return err
	}
	s, err := readOps(tx, id)
	if err != nil {
		return err
	}
	if _, _, sending := editOps(s); sending {
		return review.ErrEditSending
	}
	e, ok, err := tx.PREdit(id)
	if err != nil || !ok {
		return err
	}
	if err := e.CheckWriter(by); err != nil {
		return err
	}
	if err := tx.DeletePREdit(id); err != nil {
		return err
	}
	return approvalRejected(tx, by, now, id, review.EventEditPR)
}

// maxProposeArgs bounds the names read from one call, before any is checked.
const maxProposeArgs = 4 * review.MaxReviewers

// ProposeReviewers replaces the change's proposals of reviewers with names
// (openspec/changes/archive/2026-12-05-request-reviewers design.md 7 章): logins and "<org>/<slug>" teams of
// the repository's owner, at most review.MaxReviewers. Nothing is asked of GitHub and
// nothing is sent: the user picks on a confirmation screen. Any name refused refuses all,
// and nothing is written. An empty list takes the proposals away. Any turn, not closed.
func (r *Review) ProposeReviewers(ctx context.Context, by actor.Actor, changeRef string, names []string) (review.Change, error) {
	if err := actor.Check(by, actor.OpProposeReviewers); err != nil {
		return review.Change{}, err
	}
	if len(names) > maxProposeArgs {
		return review.Change{}, inputErr("reviewers", i18n.Errorf(tTooManyProposeArgs, review.ErrTooManyReviewers, review.MaxReviewers))
	}
	id, err := r.changeID(ctx, changeRef)
	if err != nil {
		return review.Change{}, err
	}
	var c review.Change
	err = r.store.Update(ctx, func(tx Tx) error {
		var err error
		if c, err = tx.Change(id); err != nil {
			return err
		}
		if c.State == review.StateClosed {
			return review.ErrChangeClosed
		}
		if err := c.CheckOp(actor.OpProposeReviewers); err != nil {
			return err
		}
		m, _, err := tx.RepoMeta()
		if err != nil {
			return err
		}
		parsed, err := review.ParseReviewers(names, m.Owner, review.MaxReviewers)
		if err != nil {
			return inputErr("reviewers", err)
		}
		out := make([]string, 0, len(parsed))
		for i, n := range parsed {
			// Without a GitHub owner there is no organization to ask a team of.
			if n.Team && m.Owner == "" {
				return inputErr("reviewers", &review.ReviewerError{Index: i, Name: review.ShowName(n.Name), Err: review.ErrReviewerOrg})
			}
			out = append(out, n.Name)
		}
		return tx.SetProposedReviewers(c.ID, out, r.now())
	})
	return c, err
}
