package app

import (
	"bytes"
	"context"
	"strings"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/anchor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// The code above a review on the response screen (openspec/changes/archive/2026-12-04-review-response
// design.md 5.3, #24): the lines the thread was made on, read from the commit it was made
// on (not where the lines are now, which a fix may have changed and which is stale until
// the next sync), each changed since by a commit here marked.

const (
	// maxOriginFile is the largest file OriginCode reads.
	maxOriginFile = 1 << 20
	// maxOriginLines is the most lines OriginCode gives (the two before included).
	maxOriginLines = 40
	// originBefore is how many lines before the thread's are given.
	originBefore = 2
	// maxHeadLines is the most lines HeadCode gives (design-diff.md 2.5: 6 行まで).
	maxHeadLines = 6
)

// visibleThread is thread ref and its change, when viewer may read one of its comments.
func (q *Query) visibleThread(ctx context.Context, viewer actor.Actor, ref string) (review.Thread, review.Change, error) {
	var th review.Thread
	var c review.Change
	err := q.store.View(ctx, func(tx ReadTx) error {
		var err error
		if th, c, err = loadThread(tx, ref); err != nil {
			return err
		}
		cms, err := tx.Comments(th.ID)
		if err != nil {
			return err
		}
		if ok, err := reaches(tx, th, c, cms, viewer); err != nil {
			return err
		} else if !ok {
			return inputErr("thread", ErrThreadNotFound)
		}
		return nil
	})
	return th, c, err
}

// OriginCode is the code thread threadRef was made on, at the commit it was made on, as
// viewer may read it: a RIGHT line from that commit, a LEFT line from the merge-base it was
// made against. A RIGHT line a commit of the local branch changed or removed since is
// Changed. A thread with no position (a conversation's, a whole change's) has no lines.
func (q *Query) OriginCode(ctx context.Context, viewer actor.Actor, threadRef string) (readmodel.OriginCode, error) {
	out := readmodel.OriginCode{Lines: []readmodel.OriginLine{}}
	th, c, err := q.visibleThread(ctx, viewer, threadRef)
	if err != nil || th.Anchor == nil {
		return out, err
	}
	a := *th.Anchor
	oid, path := a.CommitOID, a.Path
	if a.Side == anchor.Left {
		// A GitHub thread records no merge-base of its own: the change's is the base its
		// diff was made against.
		oid = th.BaseOID
		if oid == "" {
			oid = c.BaseOID
		}
	}
	if missing, err := q.commitsHere(ctx, tOriginNoCommit, a.CommitOID, oid); missing != "" || err != nil {
		out.Missing = missing
		return out, err
	}
	if a.Side == anchor.Left {
		// The line's file on the merge-base: a renamed file's old name.
		files, err := q.git.Diff(ctx, oid, a.CommitOID)
		if err != nil {
			return out, err
		}
		path = anchor.OldPath(a.Path, files)
	}
	lines, missing := q.fileLines(ctx, tOriginNoFile, oid, path)
	if missing != "" {
		out.Missing = missing
		return out, nil
	}
	if a.StartLine < 1 || a.StartLine > len(lines) {
		out.Missing = tOriginNoLine.In(i18n.Default())
		return out, nil
	}
	from, to := max(1, a.StartLine-originBefore), min(a.Line, len(lines))
	to = min(to, from+maxOriginLines-1)

	// The local fixes: the diff of the thread's commit to the branch here (refs/heads, not
	// the head the change recorded at the last sync), when the branch is ahead of it (a
	// branch behind it did not fix anything). A diff that cannot be read leaves the lines
	// unmarked rather than hiding them.
	var fixes []anchor.File
	if a.Side == anchor.Right && !c.IsTheirs() { // another person's pull request has no branch here
		local, err := q.git.BranchOID(ctx, c.HeadBranch)
		if err == nil && local != oid {
			if ok, err := q.git.IsAncestor(ctx, oid, local); err == nil && ok {
				if files, err := q.git.Diff(ctx, oid, local); err == nil {
					fixes = files
				}
			}
		}
	}
	for i := from; i <= to; i++ {
		l := readmodel.OriginLine{N: i, Text: termsafe.VisibleText(strings.TrimSuffix(lines[i-1], "\r")),
			Target: i >= a.StartLine}
		if l.Target && fixes != nil {
			_, l.Changed = anchor.Follow(anchor.Anchor{Path: path, Side: anchor.Right, StartLine: i, Line: i, CommitOID: oid}, fixes)
		}
		out.Lines = append(out.Lines, l)
	}
	return out, nil
}

// HeadCode is the lines thread threadRef points at now on the change's head, as viewer may
// read it (openspec/changes/archive/2026-12-22-review-layout design-diff.md 2.5: a thread on a line outside
// the diff's hunks shows that line under its band): its line and the range's, the last
// maxHeadLines of them. Only a RIGHT thread with a place now has them: a LEFT line is not
// on the head, an outdated thread has no place there. The oid and the path are the
// change's head and the thread's place now, both from the record (nothing the caller
// names), read as OriginCode reads (a commit here, a file of maxOriginFile at most).
func (q *Query) HeadCode(ctx context.Context, viewer actor.Actor, threadRef string) (readmodel.OriginCode, error) {
	out := readmodel.OriginCode{Lines: []readmodel.OriginLine{}}
	th, c, err := q.visibleThread(ctx, viewer, threadRef)
	if err != nil || th.Anchor == nil || th.Anchor.Side != anchor.Right || th.Current == nil || th.Outdated {
		return out, err
	}
	cur := *th.Current
	if missing, err := q.commitsHere(ctx, tHeadNoCommit, c.HeadOID); missing != "" || err != nil {
		out.Missing = missing
		return out, err
	}
	lines, missing := q.fileLines(ctx, tHeadNoFile, c.HeadOID, cur.Path)
	if missing != "" {
		out.Missing = missing
		return out, nil
	}
	if cur.Line < 1 || cur.Line > len(lines) {
		out.Missing = tHeadNoLine.In(i18n.Default())
		return out, nil
	}
	from := max(1, cur.Line-maxHeadLines+1)
	if cur.StartLine > 0 {
		from = max(from, min(cur.StartLine, cur.Line))
	}
	for i := from; i <= cur.Line; i++ {
		out.Lines = append(out.Lines, readmodel.OriginLine{N: i, Text: termsafe.VisibleText(strings.TrimSuffix(lines[i-1], "\r")),
			Target: true})
	}
	return out, nil
}

// commitsHere is why no lines are read when one of oids is not a commit here ("" when all
// are): a commit not fetched, or missing in a partial clone.
func (q *Query) commitsHere(ctx context.Context, noCommit i18n.Text, oids ...string) (string, error) {
	for _, o := range oids {
		if o == "" {
			return noCommit.In(i18n.Default()), nil
		}
		ok, err := q.git.HasCommit(ctx, o)
		if err != nil {
			return "", err
		}
		if !ok {
			return noCommit.In(i18n.Default()), nil
		}
	}
	return "", nil
}

// fileLines is path's lines at commit oid (the last line's newline dropped), or why there
// are none: a file that is not there (noFile), of more than maxOriginFile bytes, or binary
// (a NUL in it). OriginCode and HeadCode read through it.
func (q *Query) fileLines(ctx context.Context, noFile i18n.Text, oid, path string) ([]string, string) {
	n, err := q.git.FileSize(ctx, oid, path)
	if err != nil {
		return nil, noFile.In(i18n.Default())
	}
	if n > maxOriginFile {
		return nil, tOriginTooLarge.In(i18n.Default())
	}
	data, err := q.git.File(ctx, oid, path, maxOriginFile)
	if err != nil || len(data) > maxOriginFile {
		return nil, noFile.In(i18n.Default())
	}
	if bytes.IndexByte(data, 0) >= 0 {
		return nil, tOriginBinary.In(i18n.Default())
	}
	lines := strings.Split(string(data), "\n")
	if len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	return lines, ""
}
