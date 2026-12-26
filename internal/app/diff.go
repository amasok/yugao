package app

import (
	"context"
	"strings"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/anchor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// The ranges of a change's diff (design.md 5・6 章).
const (
	RangeAll         = "all"          // the merge-base to the head
	RangeSinceReview = "since_review" // the head the user last saw to the head
	RangeSent        = "sent"         // the head GitHub got by the last sending to the head
	RangeThread      = "thread"       // a thread's fix commits: the oldest's first parent to the newest
	// RangeTrunk is, of a layer of a stack, from where the lowest layer under it starts
	// to the head: the layers under it too (openspec/changes/archive/2026-12-25-stacked-prs design-local.md
	// 1 章). Of a change with no layer under it here, it is the whole change.
	RangeTrunk = "trunk"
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
	errBadRange         = i18n.Errorf(tBadRange)
	errThreadOnlyRange  = i18n.Errorf(tThreadOnlyRange)
	errRangeNeedsThread = i18n.Errorf(tRangeNeedsThread)
	errPathNotInDiff    = i18n.Errorf(tPathNotInDiff)
	errNotSent          = i18n.Errorf(tNotSent)
)

// DiffRange is a change's diff in a range (spec local-review: 前回からの差分, review-tui: 修正
// コミットを見る): the whole change, what changed since the user last handed it off (the
// whole change, with a note, when that head is not in the head's history), what changed
// since the user last sent to GitHub (likewise; refused before the first sending), or the fix
// commits of a thread as one diff (one viewer may read).
func (q *Query) DiffRange(ctx context.Context, viewer actor.Actor, in DiffInput) (readmodel.Diff, error) {
	rng := in.Range
	if rng == "" {
		rng = RangeAll
	}
	switch rng {
	case RangeAll, RangeSinceReview, RangeSent, RangeThread, RangeTrunk:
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
		if err := q.fixDiff(ctx, c, links, in.Path, keep, &out); err != nil {
			return readmodel.Diff{}, err
		}
		return out, nil
	case rng == RangeTrunk:
		if err := q.trunkDiff(ctx, in, keep, &out); err != nil {
			return readmodel.Diff{}, err
		}
		return out, nil
	case rng == RangeSinceReview:
		if out.BaseOID, out.Note, err = q.sinceReview(ctx, c); err != nil {
			return readmodel.Diff{}, err
		}
	case rng == RangeSent:
		if out.BaseOID, out.Note, err = q.sinceSent(ctx, c); err != nil {
			return readmodel.Diff{}, err
		}
	}
	files, err := q.rangeFiles(ctx, rng, out.BaseOID, c.HeadOID, in.Path, keep)
	if err != nil {
		return readmodel.Diff{}, err
	}
	if in.Path != "" && len(files) == 0 && out.BaseOID == c.BaseOID {
		return readmodel.Diff{}, inputErr("path", errPathNotInDiff)
	}
	if rng == RangeAll {
		// Not kept with the files (diffMemo): the marks move while the diff does not.
		if err := q.fillSeen(ctx, c.ID, files); err != nil {
			return readmodel.Diff{}, err
		}
	}
	out.Files = files
	return out, nil
}

// touchedWaitMax is the longest a diff waits for its files' commits: they are a part of the
// files' headings only, and the diff is not to wait for them as long as a git call may take
// (#273).
const touchedWaitMax = 3 * time.Second

// rangeFiles are the files of the diff base head that keep keeps (those of path), read for
// the range rng. But for the whole change, each has the newest commit of the range that
// changed it, when it reads in time (openspec/changes/local-canvas design-review.md 4.1):
// the diff is given without what does not. The diff of the same range, base, head and path as the
// last one read is the one kept (diffMemo).
func (q *Query) rangeFiles(ctx context.Context, rng, base, head, path string, keep func(anchor.File) bool) ([]readmodel.DiffFile, error) {
	if files, ok := q.diffs.get(rng, base, head, path); ok {
		return files, nil
	}
	all, err := q.git.Diff(ctx, base, head)
	if err != nil {
		return nil, err
	}
	kept := all[:0]
	for _, f := range all {
		if keep(f) {
			kept = append(kept, f)
		}
	}
	files := readmodel.FromDiff(kept)
	if rng != RangeAll && len(kept) > 0 {
		wait := q.touchedWait
		if wait <= 0 {
			wait = touchedWaitMax
		}
		tctx, cancel := context.WithTimeout(ctx, wait)
		defer cancel()
		touched, err := q.git.LastTouched(tctx, base, head)
		if err != nil && tctx.Err() != nil {
			return files, nil // not kept: the commits were not read for want of time
		}
		for i, f := range kept {
			// By the path itself, not the one shown.
			if c, ok := touched[f.Path]; ok {
				files[i].Commit = readmodel.FileCommitOf(c)
			}
		}
	}
	q.diffs.put(rng, base, head, path, files)
	return files, nil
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
	var want review.ChangeID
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
		if ok, err := reaches(tx, th, ch, cms, viewer); err != nil {
			return err
		} else if !ok || (want != "" && th.ChangeID != want) {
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
		out.Note = termsafe.TextOf(tNoteNoPlace.In(i18n.Default()))
		return nil
	case !review.ValidOID(from):
		out.Note = termsafe.TextOf(tNoteNoCommit.In(i18n.Default()))
		return nil
	}
	ok, err := q.git.HasCommit(ctx, from)
	if err != nil {
		return err
	}
	if !ok {
		out.Note = termsafe.TextOf(tNoteCommitGone.F(i18n.Default(), review.Short(from)))
		return nil
	}
	out.BaseOID = from
	if from == c.HeadOID {
		out.Note = termsafe.TextOf(tNoteNoPushSince.In(i18n.Default()))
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
		out.Note = termsafe.TextOf(tNoteFileSame.In(i18n.Default()))
		return nil
	}
	out.Files = readmodel.FromDiff(kept)
	return nil
}

// sinceReview is where "since the last review" starts: the head the user saw when last
// handing the change off, or the merge-base, with a note, when there is none or it is not
// in the head's history (the history was rewritten).
func (q *Query) sinceReview(ctx context.Context, c review.Change) (string, termsafe.Text, error) {
	if c.ReviewedOID == "" {
		return c.BaseOID, termsafe.TextOf(tNoteNotHandedYet.In(i18n.Default())), nil
	}
	return q.rangeFrom(ctx, c, c.ReviewedOID, tNoteRewritten)
}

// sinceSent is where "since the last sending" starts on one's own pull request
// (openspec/changes/archive/2026-12-23-pr-followup design-respond.md 7 章): the head last sent to
// GitHub (sentHead), or the merge-base, with a note, when that is not in the head's history.
func (q *Query) sinceSent(ctx context.Context, c review.Change) (string, termsafe.Text, error) {
	sent := ""
	if !c.IsTheirs() && c.PRNumber != 0 {
		if err := q.store.View(ctx, func(tx ReadTx) error {
			ops, err := tx.OpsOfChange(c.ID)
			sent = sentHead(ops, c.ID)
			return err
		}); err != nil {
			return "", "", err
		}
	}
	if sent == "" {
		return "", "", inputErr("range", errNotSent)
	}
	return q.rangeFrom(ctx, c, sent, tNoteSentRewritten)
}

// rangeFrom is from when it is in the history of c's head, or c's merge-base with the note
// gone (which takes from).
func (q *Query) rangeFrom(ctx context.Context, c review.Change, from string, gone i18n.Text) (string, termsafe.Text, error) {
	ok, err := q.git.HasCommit(ctx, from)
	if err != nil {
		return "", "", err
	}
	if ok {
		if ok, err = q.git.IsAncestor(ctx, from, c.HeadOID); err != nil {
			return "", "", err
		}
	}
	if !ok {
		return c.BaseOID, termsafe.TextOf(gone.F(i18n.Default(), review.Short(from))), nil
	}
	return from, "", nil
}

// fixDiff is the diff of the fix commits of links that are in the change's range, as one
// (design.md 3.3): from the first parent of the oldest to the newest (to the change's head
// when the newest does not have the oldest). It writes into out that base and head, the
// fix commits it has, the files, and a note of the fix commits left out and of the commits
// and merges in between that are not the thread's fixes (their changes are in it too).
func (q *Query) fixDiff(ctx context.Context, c review.Change, links []review.FixLink, path string, keep func(anchor.File) bool,
	out *readmodel.Diff) error {
	if len(links) == 0 {
		out.Note = termsafe.TextOf(tNoteNoFixes.In(i18n.Default()))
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
		notes = append(notes, tNoteFixesMissing.N(i18n.Default(), missing, missing))
	}
	defer func() { out.Note = termsafe.TextOf(strings.Join(notes, tReasonsJoin.In(i18n.Default()))) }()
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
			notes = append(notes, tNoteOtherCommits.N(i18n.Default(), other, other))
		}
		if len(merges) > 0 {
			notes = append(notes, tNoteMergesBetween.F(i18n.Default(), joined(merges)))
		}
	} else {
		head = c.HeadOID
		notes = append(notes, tNoteNotLinear.In(i18n.Default()))
	}
	files, err := q.rangeFiles(ctx, RangeThread, base, head, path, keep)
	if err != nil {
		return err
	}
	out.BaseOID, out.HeadOID, out.Files = base, head, files
	return nil
}
