package app

import (
	"context"
	"errors"
	"fmt"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/anchor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// The ranges of a change's diff (design.md 5・6 章).
const (
	RangeAll         = "all"          // the merge-base to the head
	RangeSinceReview = "since_review" // the head the user last saw to the head
	RangeThread      = "thread"       // each fix commit of a thread
)

// DiffInput is what a diff takes: the change (or, with the range thread, the thread whose
// fix commits to show), the range (all when "") and the one file to show ("" for all).
type DiffInput struct {
	Change string
	Range  string
	Thread string
	Path   string
}

var (
	errBadRange         = errors.New("range は all・since_review・thread のどれかです")
	errThreadOnlyRange  = errors.New("thread は range: thread のときだけ指定します")
	errRangeNeedsThread = errors.New("range: thread には thread (スレッドの id) が要ります")
	errPathNotInDiff    = errors.New("差分にないファイルです")
)

// DiffRange is a change's diff in a range (spec local-review: 前回からの差分, review-tui: 修正
// コミットを見る): the whole change, what changed since the user last handed it off (the
// whole change, with a note, when that head is not in the head's history), or each fix
// commit of a thread (one viewer may read).
func (q *Query) DiffRange(ctx context.Context, viewer actor.Actor, in DiffInput) (readmodel.Diff, error) {
	rng := in.Range
	if rng == "" {
		rng = RangeAll
	}
	switch rng {
	case RangeAll, RangeSinceReview, RangeThread:
	default:
		return readmodel.Diff{}, inputErr("range", errBadRange)
	}
	if rng != RangeThread && in.Thread != "" {
		return readmodel.Diff{}, inputErr("thread", errThreadOnlyRange)
	}
	if rng == RangeThread && in.Thread == "" {
		return readmodel.Diff{}, inputErr("thread", errRangeNeedsThread)
	}
	c, links, err := q.diffSubject(ctx, viewer, in, rng)
	if err != nil {
		return readmodel.Diff{}, err
	}
	out := readmodel.Diff{BaseOID: c.BaseOID, HeadOID: c.HeadOID, Range: rng, Files: []readmodel.DiffFile{}}
	keep := func(f anchor.File) bool { return in.Path == "" || f.Path == in.Path || f.OldPath == in.Path }
	switch rng {
	case RangeThread:
		out.Files, out.Note, err = q.fixDiff(ctx, c, links, keep)
		return out, err
	case RangeSinceReview:
		if out.BaseOID, out.Note, err = q.sinceReview(ctx, c); err != nil {
			return readmodel.Diff{}, err
		}
	}
	files, err := q.git.Diff(ctx, out.BaseOID, c.HeadOID)
	if err != nil {
		return readmodel.Diff{}, err
	}
	kept := files[:0]
	for _, f := range files {
		if keep(f) {
			kept = append(kept, f)
		}
	}
	if in.Path != "" && len(kept) == 0 && out.BaseOID == c.BaseOID {
		return readmodel.Diff{}, inputErr("path", errPathNotInDiff)
	}
	out.Files = readmodel.FromDiff(kept)
	return out, nil
}

// diffSubject is the change in.Change names, or with the range thread the change of the
// thread in.Thread names (which must be in.Change's when that is given) with its links.
func (q *Query) diffSubject(ctx context.Context, viewer actor.Actor, in DiffInput, rng string) (review.Change, []review.FixLink, error) {
	if rng != RangeThread {
		id, err := q.changeID(ctx, in.Change)
		if err != nil {
			return review.Change{}, nil, err
		}
		var c review.Change
		err = q.store.View(ctx, func(tx Tx) error {
			var err error
			c, err = tx.Change(id)
			return err
		})
		return c, nil, err
	}
	want := ""
	if in.Change != "" {
		var err error
		if want, err = q.changeID(ctx, in.Change); err != nil {
			return review.Change{}, nil, err
		}
	}
	var c review.Change
	var links []review.FixLink
	err := q.store.View(ctx, func(tx Tx) error {
		th, ch, err := loadThread(tx, in.Thread)
		if err != nil {
			return err
		}
		cms, err := tx.Comments(th.ID)
		if err != nil {
			return err
		}
		if !anyVisible(cms, viewer) || (want != "" && th.ChangeID != want) {
			return inputErr("thread", ErrThreadNotFound)
		}
		c = ch
		links, err = tx.FixLinks(th.ID)
		return err
	})
	return c, links, err
}

// sinceReview is where "since the last review" starts: the head the user saw when last
// handing the change off, or the merge-base, with a note, when there is none or it is not
// in the head's history (the history was rewritten).
func (q *Query) sinceReview(ctx context.Context, c review.Change) (string, string, error) {
	if c.ReviewedOID == "" {
		return c.BaseOID, "まだエージェントに渡していないので、全体の差分を出します", nil
	}
	ok, err := q.git.HasCommit(ctx, c.ReviewedOID)
	if err != nil {
		return "", "", err
	}
	if ok {
		if ok, err = q.git.IsAncestor(ctx, c.ReviewedOID, c.HeadOID); err != nil {
			return "", "", err
		}
	}
	if !ok {
		return c.BaseOID, fmt.Sprintf("前回見た head (%s) が今の head の履歴にないので、全体の差分を出します", review.Short(c.ReviewedOID)), nil
	}
	return c.ReviewedOID, "", nil
}

// fixDiff is the diff of each fix commit of links that is in the change's range (each
// against its parent), its files marked with the commit, and a note of those left out.
func (q *Query) fixDiff(ctx context.Context, c review.Change, links []review.FixLink, keep func(anchor.File) bool) ([]readmodel.DiffFile, string, error) {
	out := []readmodel.DiffFile{}
	if len(links) == 0 {
		return out, "このスレッドには修正コミットがありません", nil
	}
	log, err := q.git.Log(ctx, c.BaseOID, c.HeadOID)
	if err != nil {
		return nil, "", err
	}
	inRange := map[string]review.LogCommit{}
	for _, lc := range log {
		inRange[lc.OID] = lc
	}
	missing, more, shown := 0, 0, 0
	for _, l := range links {
		lc, ok := inRange[l.OID]
		if l.Lost || !ok || lc.IsMerge() || len(lc.Parents) == 0 {
			missing++
			continue
		}
		if shown >= review.MaxFixCommits {
			more++
			continue
		}
		shown++
		files, err := q.git.Diff(ctx, lc.Parents[0], lc.OID)
		if err != nil {
			return nil, "", err
		}
		kept := files[:0]
		for _, f := range files {
			if keep(f) {
				kept = append(kept, f)
			}
		}
		for _, f := range readmodel.FromDiff(kept) {
			f.Commit = lc.OID
			out = append(out, f)
		}
	}
	var note string
	if missing > 0 {
		note = fmt.Sprintf("変更の範囲にない (履歴の書き換えで見失った) 修正コミット %d 個は出していません", missing)
	}
	if more > 0 {
		if note != "" {
			note += "。"
		}
		note += fmt.Sprintf("修正コミットが多いので、%d 個目からは出していません", review.MaxFixCommits+1)
	}
	return out, note, nil
}
