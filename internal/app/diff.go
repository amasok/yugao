package app

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/anchor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// The ranges of a change's diff (design.md 5・6 章).
const (
	RangeAll         = "all"          // the merge-base to the head
	RangeSinceReview = "since_review" // the head the user last saw to the head
	RangeThread      = "thread"       // a thread's fix commits: the oldest's first parent to the newest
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
// whole change, with a note, when that head is not in the head's history), or the fix
// commits of a thread as one diff (one viewer may read).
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
	c, th, links, err := q.diffSubject(ctx, viewer, in, rng)
	if err != nil {
		return readmodel.Diff{}, err
	}
	out := readmodel.Diff{BaseOID: c.BaseOID, HeadOID: c.HeadOID, Range: rng, Files: []readmodel.DiffFile{}, External: c.IsTheirs()}
	keep := func(f anchor.File) bool { return in.Path == "" || f.Path == in.Path || f.OldPath == in.Path }
	switch {
	case rng == RangeThread && c.IsTheirs():
		if err := q.sinceThread(ctx, c, th, keep, &out); err != nil {
			return readmodel.Diff{}, err
		}
		return out, nil
	case rng == RangeThread:
		if err := q.fixDiff(ctx, c, links, keep, &out); err != nil {
			return readmodel.Diff{}, err
		}
		return out, nil
	case rng == RangeSinceReview:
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
// thread in.Thread names (which must be in.Change's when that is given) with the thread and
// its links.
func (q *Query) diffSubject(ctx context.Context, viewer actor.Actor, in DiffInput, rng string) (review.Change, review.Thread,
	[]review.FixLink, error) {
	if rng != RangeThread {
		id, err := q.changeID(ctx, in.Change)
		if err != nil {
			return review.Change{}, review.Thread{}, nil, err
		}
		var c review.Change
		err = q.store.View(ctx, func(tx ReadTx) error {
			var err error
			c, err = tx.Change(id)
			return err
		})
		return c, review.Thread{}, nil, err
	}
	want := ""
	if in.Change != "" {
		var err error
		if want, err = q.changeID(ctx, in.Change); err != nil {
			return review.Change{}, review.Thread{}, nil, err
		}
	}
	var c review.Change
	var thread review.Thread
	var links []review.FixLink
	err := q.store.View(ctx, func(tx ReadTx) error {
		th, ch, err := loadThread(tx, in.Thread)
		if err != nil {
			return err
		}
		thread = th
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
	return c, thread, links, err
}

// sinceThread is, on another person's pull request, what changed in thread th's file since
// the thread was made (openspec/changes/archive/2026-12-06-review-others design-review.md 4.2): the diff of the
// commit its first comment was made on (GitHub's originalCommit) to the head, of the files
// whose path is the thread's. The thread's path (from GitHub) is compared, never given to git
// as a pathspec. A commit not here (gone with a force push) gives only a note.
func (q *Query) sinceThread(ctx context.Context, c review.Change, th review.Thread, keep func(anchor.File) bool,
	out *readmodel.Diff) error {
	path := th.GH.Path
	from := ""
	if th.Anchor != nil {
		path, from = th.Anchor.Path, strings.ToLower(th.Anchor.CommitOID)
	}
	switch {
	case !th.IsGitHub() || path == "":
		out.Note = "このスレッドにはファイルの位置がありません"
		return nil
	case !review.ValidOID(from):
		out.Note = "スレッドを立てたときのコミットが分かりません"
		return nil
	}
	ok, err := q.git.HasCommit(ctx, from)
	if err != nil {
		return err
	}
	if !ok {
		out.Note = "元のコミットが手元にありません (" + review.Short(from) + "。force push で消えたかもしれません)"
		return nil
	}
	out.BaseOID = from
	if from == c.HeadOID {
		out.Note = "スレッドを立てたあとの push はありません"
		return nil
	}
	all, err := q.git.Diff(ctx, from, c.HeadOID)
	if err != nil {
		return err
	}
	var kept []anchor.File
	for _, f := range all {
		if (f.Path == path || f.OldPath == path) && keep(f) {
			kept = append(kept, f)
		}
	}
	if len(kept) == 0 {
		out.Note = "スレッドを立てたあと、このファイルは変わっていません"
		return nil
	}
	out.Files = readmodel.FromDiff(kept)
	return nil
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

// fixDiff is the diff of the fix commits of links that are in the change's range, as one
// (design.md 3.3): from the first parent of the oldest to the newest (to the change's head
// when the newest does not have the oldest). It writes into out that base and head, the
// fix commits it has, the files, and a note of the fix commits left out and of the commits
// and merges in between that are not the thread's fixes (their changes are in it too).
func (q *Query) fixDiff(ctx context.Context, c review.Change, links []review.FixLink, keep func(anchor.File) bool, out *readmodel.Diff) error {
	if len(links) == 0 {
		out.Note = "このスレッドには修正コミットがありません"
		return nil
	}
	log, err := q.git.Log(ctx, c.BaseOID, c.HeadOID)
	if err != nil {
		return err
	}
	at := map[string]int{} // a commit's place in the range, oldest first
	for i, lc := range log {
		at[lc.OID] = i
	}
	fix := map[int]bool{}
	first, last, missing := -1, -1, 0
	for _, l := range links {
		i, ok := at[l.OID]
		if l.Lost || !ok || log[i].IsMerge() || len(log[i].Parents) == 0 {
			missing++
			continue
		}
		fix[i] = true
		if first < 0 || i < first {
			first = i
		}
		last = max(last, i)
	}
	var notes []string
	if missing > 0 {
		notes = append(notes, fmt.Sprintf("変更の範囲にない (履歴の書き換えで見失った) 修正コミット %d 個は出していません", missing))
	}
	defer func() { out.Note = strings.Join(notes, "。") }()
	if first < 0 {
		return nil
	}
	for i := first; i <= last; i++ {
		if fix[i] {
			out.FixCommits = append(out.FixCommits, log[i].OID)
		}
	}
	base, head := log[first].Parents[0], log[last].OID
	// The log is in date order: the oldest fix commit is not always an ancestor of the
	// newest (they may be on two lines merged later). Then the diff goes on to the change's
	// head, which has both.
	linear := first == last
	if !linear {
		if linear, err = q.git.IsAncestor(ctx, log[first].OID, head); err != nil {
			return err
		}
	}
	if linear {
		other, merges := 0, []string{}
		for i := first + 1; i < last; i++ {
			switch {
			case fix[i]:
			case log[i].IsMerge():
				merges = append(merges, review.Short(log[i].OID))
			default:
				other++
			}
		}
		if other > 0 {
			notes = append(notes, fmt.Sprintf("修正コミットのあいだにある、ほかのコミット %d 個の変更も含みます", other))
		}
		if len(merges) > 0 {
			notes = append(notes, fmt.Sprintf("修正コミットのあいだにマージ (%s) があるので、マージで入った変更も含みます", strings.Join(merges, "、")))
		}
	} else {
		head = c.HeadOID
		notes = append(notes, "修正コミットが一本の線の上にないので、最初の修正コミットの親から変更の head まで (ほかのコミットの変更も含めて) 出します")
	}
	all, err := q.git.Diff(ctx, base, head)
	if err != nil {
		return err
	}
	kept := all[:0]
	for _, f := range all {
		if keep(f) {
			kept = append(kept, f)
		}
	}
	out.BaseOID, out.HeadOID, out.Files = base, head, readmodel.FromDiff(kept)
	return nil
}
