package app

import (
	"context"
	"strings"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// What an agent changed when it rewrote a proposal (openspec/changes/archive/2026-12-23-pr-followup
// design-respond.md 3.5): the lines of a version against the version before it, from the texts
// kept (proposal_versions), without git.

// The limits of the diff of two versions: past either it is only said to be too big.
const (
	maxVersionLines = 2000 // of each version
	maxVersionEdits = 500  // lines removed and added
)

var tNoVersionBefore = i18n.New("前の版はありません", "there is no earlier version")

// ErrNoVersionBefore is asking the diff of a version with none kept before it, or of a
// version that is not there.
var ErrNoVersionBefore = i18n.Errorf(tNoVersionBefore)

// VersionDiff is what changed in version of the proposal of kind (reply or plan) of the thread
// threadRef names against the version kept before it. The versions' texts are the user's
// only (ProposalVersions): an agent asking is refused as the thread not found.
func (q *Query) VersionDiff(ctx context.Context, viewer actor.Actor, threadRef string, kind review.ProposalKind, version int) (readmodel.VersionDiff, error) {
	if !viewer.IsUser() {
		return readmodel.VersionDiff{}, inputErr("thread", ErrThreadNotFound)
	}
	texts := map[int]string{}
	err := q.store.View(ctx, func(tx ReadTx) error {
		th, _, err := loadThread(tx, threadRef)
		if err != nil {
			return err
		}
		vs, err := tx.ProposalVersions(th.ID, kind)
		if err != nil {
			return err
		}
		for _, v := range vs {
			texts[v.Version] = versionText(v.Body, v.Rewrite)
		}
		// The version of now, which is not among those kept.
		switch kind {
		case review.ProposalPlan:
			p, ok, err := tx.Plan(th.ID)
			if err != nil {
				return err
			}
			if ok {
				texts[p.Version] = versionText(p.Body, p.Rewrite)
			}
		case review.ProposalReply:
			r, ok, err := tx.LiveReply(th.ID)
			if err != nil {
				return err
			}
			if ok && r.State == review.ReplyDraft {
				texts[max(r.Version, 1)] = r.Body
			}
		}
		return nil
	})
	if err != nil {
		return readmodel.VersionDiff{}, err
	}
	after, ok := texts[version]
	from, older := 0, false
	for v := range texts {
		if v < version && v > from {
			from = v
		}
	}
	if !ok || from == 0 {
		return readmodel.VersionDiff{}, ErrNoVersionBefore
	}
	for v := range texts {
		older = older || v < from
	}
	// (outside the transaction: it may take a moment)
	out := readmodel.VersionDiff{Kind: string(kind), From: from, To: version, Older: older}
	out.Lines, out.Changed, out.TooBig = versionLines(texts[from], after)
	return out, nil
}

// versionText is what a version said: its text and, of a rewrite of the title or body
// (#253), the title and the body it proposed, so that a change in them is never left out.
func versionText(body string, rw *review.Rewrite) string {
	if rw == nil {
		return body
	}
	for _, s := range []*string{rw.Title, rw.Body} {
		if s != nil {
			body += "\n\n" + *s
		}
	}
	return body
}

// versionLines are the lines of before to after, kept, removed and added, and how many of
// them are not kept; tooBig when either is past the limits (then no lines).
func versionLines(before, after string) (out []readmodel.EditLine, changed int, tooBig bool) {
	// Counted before they are split: a text may be thousands of empty lines.
	if strings.Count(before, "\n") >= maxVersionLines || strings.Count(after, "\n") >= maxVersionLines {
		return nil, 0, true
	}
	a, b := strings.Split(before, "\n"), strings.Split(after, "\n")
	ops, ok := myers(a, b, maxVersionEdits)
	if !ok {
		return nil, 0, true
	}
	i, j := 0, 0
	for _, op := range ops {
		s := ""
		switch op {
		case '-':
			s = a[i]
			i, changed = i+1, changed+1
		case '+':
			s = b[j]
			j, changed = j+1, changed+1
		default:
			s = a[i]
			i, j = i+1, j+1
		}
		out = append(out, readmodel.EditLine{Op: string(op), Text: termsafe.TextOf(s)})
	}
	return out, changed, false
}

// myers is the shortest script that makes a into b (E. W. Myers, 1986): ' ' keeps a line,
// '-' removes one of a, '+' adds one of b. ok is false when it needs more than limit removed
// and added, so that its time is at most (len(a)+len(b))·limit and its memory limit².
func myers(a, b []string, limit int) (ops []byte, ok bool) {
	n, m := len(a), len(b)
	limit = min(limit, n+m)
	v := make([]int, 2*limit+3) // the furthest x on the diagonal k = x-y, at k+limit+1
	at := func(k int) *int { return &v[k+limit+1] }
	// down reports whether step d reaches diagonal k by adding a line (else by removing one).
	down := func(k, d int, prev func(k int) int) bool {
		return k == -d || (k != d && prev(k-1) < prev(k+1))
	}
	var trace [][]int // before step d, the diagonals -d..d
	for d := 0; d <= limit; d++ {
		trace = append(trace, append([]int(nil), v[limit+1-d:limit+2+d]...))
		for k := -d; k <= d; k += 2 {
			x := 0
			if down(k, d, func(k int) int { return *at(k) }) {
				x = *at(k + 1)
			} else {
				x = *at(k - 1) + 1
			}
			for x < n && x-k < m && x >= 0 && x-k >= 0 && a[x] == b[x-k] {
				x++
			}
			*at(k) = x
			if x >= n && x-k >= m {
				return backtrack(trace, n, m, down), true
			}
		}
	}
	return nil, false
}

// backtrack reads the script of myers back from its end.
func backtrack(trace [][]int, n, m int, down func(k, d int, prev func(k int) int) bool) []byte {
	var rev []byte
	x, y := n, m
	for d := len(trace) - 1; d > 0; d-- {
		prev := func(k int) int { return trace[d][k+d] }
		k := x - y
		op, pk := byte('-'), k-1
		if down(k, d, prev) {
			op, pk = '+', k+1
		}
		px := prev(pk)
		py := px - pk
		for x > px && y > py {
			rev = append(rev, ' ')
			x, y = x-1, y-1
		}
		rev = append(rev, op)
		x, y = px, py
	}
	for ; x > 0; x-- {
		rev = append(rev, ' ')
	}
	for i, j := 0, len(rev)-1; i < j; i, j = i+1, j-1 {
		rev[i], rev[j] = rev[j], rev[i]
	}
	return rev
}
