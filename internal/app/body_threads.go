package app

import (
	"time"

	"github.com/amasok/yugao/internal/domain/anchor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// The threads on a pull request's title and body (#253, openspec/changes/archive/2026-12-23-body-threads
// design.md 3 章). The title and body are rewritten at many places; none of them moves the
// threads: a reading moves them in memory (bodyFollow), and only making a new thread writes
// where they are (moveBodyThreads).

var (
	tAboutPart      = i18n.New("指せるのは題 (title) か本文 (body) です", "a thread is about the title or the body")
	errAboutPart    = i18n.Errorf(tAboutPart)
	tAboutPlace     = i18n.New("題・本文のスレッドに path・side は付けられません", "a thread about the title or the body takes no path and no side")
	errAboutPlace   = i18n.Errorf(tAboutPlace)
	tAboutComment   = i18n.New("題・本文にはコメントではなく、agent との会話のスレッドを立てます", "the title and the body take a thread of talk with the agent, not a comment")
	errAboutComment = i18n.Errorf(tAboutComment)
	tAboutCut       = i18n.New("GitHub の PR の本文が大きすぎて全部を読めないので、題・本文のスレッドは立てられません",
		"the PR's body on GitHub is too large to be read whole, so no thread is made on its title or body")
	errAboutCut = i18n.Errorf(tAboutCut)
)

// bodyText is change c's title and body as they are now (design.md 3.1): the change's
// before its pull request; after it, each the proposal's of rewriting it when it changes
// it, else GitHub's as copied (the change's before the first copy). cut: GitHub's body was
// too large to be copied whole.
func bodyText(tx ReadTx, c review.Change) (t review.BodyTexts, cut bool, err error) {
	t = review.BodyTexts{Title: c.Title, Body: c.Body}
	if c.PRNumber == 0 {
		return t, false, nil
	}
	snap, ok, err := tx.PRSnapshot(c.ID)
	if err != nil {
		return t, false, err
	}
	if ok && snap.TextRead {
		t, cut = review.BodyTexts{Title: snap.Title, Body: review.CanonBody(snap.Body)}, snap.BodyCut
	}
	e, ok, err := tx.PREdit(c.ID)
	if err != nil || !ok {
		return t, cut, err
	}
	if e.Title != nil {
		t.Title = *e.Title
	}
	if e.Body != nil {
		t.Body = *e.Body
	}
	return t, cut, nil
}

// bodyFollow moves the threads about a change's title and body from the texts their stored
// lines are of to the texts now. The bodies' diff is made once, when a thread about the body is first moved.
type bodyFollow struct {
	from, now review.BodyTexts
	hunks     []anchor.Hunk
	made      bool
	base      string // now's digest, once asked for
	external  bool   // the pull request is opened: others may have written the texts on GitHub
}

// mark tells on a thread shown (nil about: not on the title or body) whose texts they may be.
func (f *bodyFollow) mark(about *readmodel.ThreadAbout) {
	if f != nil && about != nil {
		about.External = f.external
	}
}

// digest is review.TextsDigest of the texts now.
func (f *bodyFollow) digest() string {
	if f.base == "" {
		f.base = review.TextsDigest(f.now)
	}
	return f.base
}

// followBody is the bodyFollow of change c, whose threads are ths (nil when none is about
// its title or body).
func followBody(tx ReadTx, c review.Change, ths ...review.Thread) (*bodyFollow, error) {
	for _, th := range ths {
		if th.About == nil {
			continue
		}
		now, _, err := bodyText(tx, c)
		if err != nil {
			return nil, err
		}
		from, ok, err := tx.BodyTexts(c.ID)
		if err != nil {
			return nil, err
		}
		if !ok {
			from = now
		}
		return &bodyFollow{from: from, now: now, external: c.PRNumber != 0}, nil
	}
	return nil, nil
}

// thread is th with its place on the texts now (th itself when it is not about them). Only
// About is moved, in a copy: th.Outdated stays the store's.
func (f *bodyFollow) thread(th review.Thread) review.Thread {
	if f == nil || th.About == nil {
		return th
	}
	if !f.made && th.About.Part == review.PartBody {
		f.hunks, f.made = anchor.TextHunks(f.from.Body, f.now.Body), true
	}
	p := review.FollowBody(*th.About, f.hunks, f.now)
	th.About = &p
	return th
}

// checkAbout checks the form of a new thread's input about the title or the body.
func checkAbout(in CommentInput) error {
	switch {
	case !review.ValidBodyPart(in.About):
		return inputErr("about", errAboutPart)
	case in.Path != "" || in.Side != "":
		return inputErr("path", errAboutPlace)
	}
	return nil
}

// aboutPlace is where a new thread of in goes on change c's title or body as tx reads them,
// and those texts: refused when they are not the ones in was read on (in.Base).
func aboutPlace(tx ReadTx, c review.Change, in CommentInput) (review.BodyPlace, review.BodyTexts, error) {
	if c.IsTheirs() {
		return review.BodyPlace{}, review.BodyTexts{}, inputErr("change", errStartThreadTheirs)
	}
	now, cut, err := bodyText(tx, c)
	if err != nil {
		return review.BodyPlace{}, now, err
	}
	if cut {
		return review.BodyPlace{}, now, inputErr("about", errAboutCut)
	}
	if review.TextsDigest(now) != in.Base {
		return review.BodyPlace{}, now, inputErr("base", review.ErrBodyMoved)
	}
	p, err := review.NewBodyPlace(now, in.About, in.StartLine, in.Line)
	if err != nil {
		return review.BodyPlace{}, now, inputErr("line", err)
	}
	return p, now, nil
}

// moveBodyThreads writes change c's threads about its title and body at their places on the
// texts now, and now as the texts they are on (design.md 3.3 の 2).
func moveBodyThreads(tx Tx, c review.Change, now review.BodyTexts, at time.Time) error {
	ths, err := tx.Threads(c.ID)
	if err != nil {
		return err
	}
	from, ok, err := tx.BodyTexts(c.ID)
	if err != nil {
		return err
	}
	if ok && from == now {
		return nil
	}
	if ok {
		f := &bodyFollow{from: from, now: now}
		for _, th := range ths {
			if th.About == nil {
				continue
			}
			if p := *f.thread(th).About; p != *th.About {
				if err := tx.MoveBodyThread(th.ID, p); err != nil {
					return err
				}
			}
		}
	}
	return tx.PutBodyTexts(c.ID, now, at)
}
