package app

import (
	"context"

	"github.com/amasok/yugao/internal/domain/anchor"
	"github.com/amasok/yugao/internal/domain/review"
)

// The fix of a thread (openspec/changes/archive/2026-12-17-tui-redesign design-review.md 3.2): when the head
// moves, the commits from the head checked last (or the thread's own commit) to the new
// head are walked oldest first, the thread's lines followed through each commit's diff;
// the newest commit whose diff touches them is the thread's touched_oid. It runs git
// (outside any transaction) and writes nothing.

// maxTouchCommits is the most commits one check walks; the rest are left to the next.
const maxTouchCommits = 50

// maxTouchGit is the most times one check (a sync's, a refresh's, of all the threads)
// runs git; the threads not reached are left to the next check.
const maxTouchGit = 300

// touchTarget is a line thread to check: its original lines (RIGHT, on the commit it was
// made on) and the head its commits were checked up to ("" before the first check).
type touchTarget struct {
	anchor  anchor.Anchor
	checked string
}

// touchResult is what a check found: the newest commit that changed the lines ("" for
// none among those walked) and the commit the walk ended on.
type touchResult struct {
	touched string
	checked string
}

// touchable reports whether a thread at a (nil: none) can be checked: a RIGHT line on a
// commit.
func touchable(a *anchor.Anchor) bool {
	return a != nil && a.Side == anchor.Right && a.Line > 0 && review.ValidOID(a.CommitOID)
}

// scanTouched checks targets against head. A thread whose commits are not here, or whose
// start is not an ancestor of head (a force push), gets no touched commit: only checked
// moves on (to head) when the start is here. A diff git cannot give (too large) leaves that
// commit out. Only a cancel is an error.
func scanTouched[K comparable](ctx context.Context, git Git, targets map[K]touchTarget, head string) (map[K]touchResult, error) {
	out := map[K]touchResult{}
	if !review.ValidOID(head) || len(targets) == 0 {
		return out, nil
	}
	// spent says the check ran git maxTouchGit times: what it would read next is not read,
	// and the thread being checked is left as it was, for the next check.
	runs, spent := 0, false
	spend := func() bool {
		if runs >= maxTouchGit {
			spent = true
			return false
		}
		runs++
		return true
	}
	have := map[string]bool{}
	exists := func(oid string) bool {
		if ok, seen := have[oid]; seen {
			return ok
		}
		if !spend() {
			return false
		}
		ok, err := git.HasCommit(ctx, oid)
		have[oid] = err == nil && ok
		return have[oid]
	}
	type diffed struct {
		files []anchor.File
		ok    bool
	}
	diffs := map[[2]string]diffed{}
	diff := func(from, to string) ([]anchor.File, bool) {
		k := [2]string{from, to}
		if d, seen := diffs[k]; seen {
			return d.files, d.ok
		}
		if !spend() {
			return nil, false
		}
		files, err := git.Diff(ctx, from, to)
		diffs[k] = diffed{files, err == nil}
		return files, err == nil
	}
	type logged struct {
		commits []review.LogCommit
		ok      bool
	}
	logs := map[string]logged{}
	log := func(start string) ([]review.LogCommit, bool) {
		if l, seen := logs[start]; seen {
			return l.commits, l.ok
		}
		// IsAncestor runs git once and Log three times.
		for range 4 {
			if !spend() {
				return nil, false
			}
		}
		ok, err := git.IsAncestor(ctx, start, head)
		var cs []review.LogCommit
		if err == nil && ok {
			cs, err = git.Log(ctx, start, head)
		}
		logs[start] = logged{cs, err == nil && ok}
		return cs, err == nil && ok
	}
	check := func(t touchTarget) (touchResult, bool) {
		start := t.checked
		if !review.ValidOID(start) {
			start = t.anchor.CommitOID
		}
		if start == head || !exists(start) || !exists(head) {
			return touchResult{}, false
		}
		cur := t.anchor
		if start != t.anchor.CommitOID {
			// The lines on the commit checked last.
			if !exists(t.anchor.CommitOID) {
				return touchResult{}, false
			}
			files, ok := diff(t.anchor.CommitOID, start)
			if !ok {
				return touchResult{}, false
			}
			cur = followLines(cur, files)
		}
		commits, ok := log(start)
		if !ok {
			return touchResult{checked: head}, true
		}
		res := touchResult{checked: head}
		// Only when the file changed from start to head are the commits read one by one.
		if whole, ok := diff(start, head); !ok || anchor.NewSide(cur.Path, whole) == nil {
			return res, true
		}
		if len(commits) > maxTouchCommits {
			commits = commits[:maxTouchCommits]
			res.checked = commits[len(commits)-1].OID
		}
		for _, c := range commits {
			if len(c.Parents) == 0 {
				continue
			}
			files, ok := diff(c.Parents[0], c.OID)
			if !ok {
				continue
			}
			if _, outdated := anchor.Follow(cur, files); outdated {
				res.touched = c.OID
			}
			cur = followLines(cur, files)
		}
		return res, true
	}
	for k, t := range targets {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if !touchable(&t.anchor) {
			continue
		}
		res, ok := check(t)
		if spent {
			break // what git did not read is not known: this thread waits for the next check
		}
		if ok {
			out[k] = res
		}
	}
	return out, nil
}

// followLines moves lines a through files: where they are after them, or, when files
// touch them, the same lines of the file under its new name (what the next commits are
// compared with).
func followLines(a anchor.Anchor, files []anchor.File) anchor.Anchor {
	if m, outdated := anchor.Follow(a, files); !outdated {
		return m
	}
	if f := anchor.NewSide(a.Path, files); f != nil {
		a.Path = f.Path
		if f.Status != anchor.Deleted && !f.Binary {
			a = anchor.Shift(a, f.Hunks) // lines put above them move them down
		}
	}
	return a
}
