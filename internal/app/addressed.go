package app

import (
	"context"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
)

var (
	errNothingAddressed = i18n.Errorf(tNothingAddressed)
	errMergeFix         = i18n.Errorf(tMergeFix)
)

// MarkAddressed says a thread is dealt with (the agent's): the thread becomes addressed,
// commits (each a whole oid or its start) are linked to it as its fix (spec local-review:
// 修正コミットの結び付け), and body, when given, is added as the agent's comment. The
// commits must be in the change's range (base..head, the head read again first) and not
// merges. An agent may not mark a thread it cannot read (one with only the user's drafts).
func (r *Review) MarkAddressed(ctx context.Context, by actor.Actor, threadRef string, commits []string, body string) (review.Thread, error) {
	if err := actor.Check(by, actor.OpMarkAddressed); err != nil {
		return review.Thread{}, err
	}
	if len(commits) == 0 && body == "" {
		return review.Thread{}, inputErr("body", errNothingAddressed)
	}
	if len(commits) > review.MaxFixCommits {
		return review.Thread{}, inputErr("commits", review.ErrTooManyFixCommits)
	}
	for _, c := range commits {
		if !review.ValidRev(c) {
			return review.Thread{}, inputErr("commits", review.ErrBadCommit)
		}
	}
	if body != "" {
		if err := review.ValidateCommentBody(body); err != nil {
			return review.Thread{}, inputErr("body", err)
		}
	}
	cmID, err := r.newCommentID()
	if err != nil {
		return review.Thread{}, err
	}
	// The thread first: a thread the agent may not read is refused before git is read.
	var th review.Thread
	if err := r.store.View(ctx, func(tx ReadTx) error {
		var err error
		th, _, err = r.addressable(tx, by, threadRef, body != "")
		return err
	}); err != nil {
		return review.Thread{}, err
	}
	var oids []string
	var head string
	if len(commits) > 0 {
		if _, err := r.refresh(ctx, by, th.ChangeID); err != nil {
			return review.Thread{}, err
		}
		if oids, head, err = r.fixCommits(ctx, th.ChangeID, commits); err != nil {
			return review.Thread{}, err
		}
	}
	err = r.store.Update(ctx, func(tx Tx) error {
		var c review.Change
		var err error
		if th, c, err = r.addressable(tx, by, threadRef, body != ""); err != nil {
			return err
		}
		if head != "" && c.HeadOID != head {
			return ErrHeadMoved
		}
		now := r.now()
		if err := th.MarkAddressed(now); err != nil {
			return err
		}
		if len(oids) > 0 {
			links, err := tx.FixLinks(th.ID)
			if err != nil {
				return err
			}
			linked := map[string]bool{}
			for _, l := range links {
				linked[l.OID] = true
			}
			n := len(links)
			for _, oid := range oids {
				if linked[oid] {
					continue
				}
				if n++; n > review.MaxLinksPerThread {
					return inputErr("commits", review.ErrTooManyLinks)
				}
				linked[oid] = true
				if err := tx.InsertFixLink(review.FixLink{ThreadID: th.ID, OID: oid, Source: review.LinkExplicit, LinkedBy: by, LinkedAt: now}); err != nil {
					return err
				}
			}
		}
		if body != "" {
			cm, err := review.NewComment(cmID, th.ID, by, body, c.Round, now)
			if err != nil {
				return inputErr("body", err)
			}
			if err := tx.InsertComment(cm); err != nil {
				return err
			}
		}
		if err := tx.UpdateThread(th); err != nil {
			return err
		}
		return returnTurn(tx, by, c.ID, now)
	})
	return th, err
}

// addressable loads the thread ref names for by to mark: one by may read, on a change that
// may still change, with room for a comment when it adds one.
func (r *Review) addressable(tx ReadTx, by actor.Actor, ref string, comment bool) (review.Thread, review.Change, error) {
	th, c, err := loadThread(tx, ref)
	if err != nil {
		return th, c, err
	}
	comments, err := tx.Comments(th.ID)
	if err != nil {
		return th, c, err
	}
	if ok, err := reaches(tx, th, c, comments, by); err != nil {
		return th, c, err
	} else if !ok {
		return th, c, inputErr("thread", ErrThreadNotFound)
	}
	if th.Question { // a talk only: nothing on it is dealt with by a commit
		return th, c, inputErr("thread", review.ErrQuestionThread)
	}
	if err := checkLocal(tx, c); err != nil {
		return th, c, err
	}
	if comment && len(comments) >= review.MaxCommentsPerThread {
		return th, c, review.ErrTooManyComments
	}
	return th, c, nil
}

// fixCommits are the whole oids of revs, each a commit of the change's range that is not a
// merge, and the head the range was read at.
func (d *deps) fixCommits(ctx context.Context, changeID review.ChangeID, revs []string) ([]string, string, error) {
	var c review.Change
	if err := d.store.View(ctx, func(tx ReadTx) error {
		var err error
		c, err = tx.Change(changeID)
		return err
	}); err != nil {
		return nil, "", err
	}
	log, err := d.git.Log(ctx, c.BaseOID, c.HeadOID)
	if err != nil {
		return nil, "", err
	}
	inRange := map[string]review.LogCommit{}
	for _, lc := range log {
		inRange[lc.OID] = lc
	}
	var oids []string
	seen := map[string]bool{}
	for _, rev := range revs {
		oid, err := d.git.ResolveCommit(ctx, rev)
		if err != nil {
			return nil, "", inputErr("commits", err)
		}
		lc, ok := inRange[oid]
		if !ok {
			return nil, "", inputErr("commits", i18n.Errorf(tCommitOutOfRange, review.Short(oid)))
		}
		if lc.IsMerge() {
			return nil, "", inputErr("commits", errMergeFix)
		}
		if !seen[oid] {
			seen[oid] = true
			oids = append(oids, oid)
		}
	}
	return oids, c.HeadOID, nil
}
