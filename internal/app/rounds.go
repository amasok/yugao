package app

import (
	"context"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// The rounds of one's own pull request (openspec/changes/archive/2026-12-23-pr-followup design-respond.md 6
// 章): a round is what came between two sendings, counted by the sendings and not by the
// hand-offs (review.Round). They are only read, from the outbox, the comments, the
// conversation and the fix links: nothing is written for them.

// maxRoundFixes is how many fix commits a round names.
const maxRoundFixes = 3

// sending is an approval that opened the pull request (publish) or answered on it, all of
// whose operations are done: at is when the last of them ended (this computer's clock).
type sending struct {
	ops     []outbox.Op
	at      time.Time
	publish bool
}

// sendingsOf are the sendings among ops (a change's, in the order approved), the earliest
// first. An approval with an operation discarded or not finished is none.
func sendingsOf(ops []outbox.Op) []sending {
	at := map[string]int{}
	var all []sending
	for _, o := range ops {
		publish := o.ApprovalKind == outbox.ApprovalPublish || o.ApprovalKind == outbox.ApprovalPublishStack
		if !publish && o.ApprovalKind != outbox.ApprovalRespond {
			continue
		}
		i, ok := at[o.ApprovalID]
		if !ok {
			i = len(all)
			at[o.ApprovalID] = i
			all = append(all, sending{publish: publish})
		}
		all[i].ops = append(all[i].ops, o)
		if o.UpdatedAt.After(all[i].at) {
			all[i].at = o.UpdatedAt
		}
	}
	all = slices.DeleteFunc(all, func(s sending) bool {
		return slices.ContainsFunc(s.ops, func(o outbox.Op) bool { return o.State != outbox.Done })
	})
	slices.SortStableFunc(all, func(a, b sending) int { return a.at.Compare(b.at) })
	return all
}

// headSent is GitHub's head once an operation was done, and what it was before it (the same
// when the operation opened the pull request).
type headSent struct {
	at          time.Time
	before, oid string
}

// headsSent are the heads GitHub had by what was done of the approvals that opened the pull
// request or answered on it, the earliest first. An operation counts by itself: a push done
// reached GitHub though the rest of its approval was discarded, and an answer that pushed
// nothing (the branch was pushed by hand) went on GitHub's head as approved.
func headsSent(ops []outbox.Op, id review.ChangeID) []headSent {
	var out []headSent
	for _, o := range ops {
		i := layerOf(o, id)
		// A layer made is out though those above it, or the stack, were not.
		if o.State != outbox.Done && (i < 0 || i >= o.Result.Made) {
			continue
		}
		if l, ok := o.PublishLayer(i, outbox.KindCreatePR); ok {
			l.UpdatedAt = o.UpdatedAt // of several layers, the change's own
			o = l
		}
		h := headSent{at: o.UpdatedAt}
		switch p := o.Respond; {
		case o.ApprovalKind == outbox.ApprovalRespond && p != nil:
			h.before, h.oid = p.GitHubOID, p.GitHubOID
			if p.Push {
				h.oid = p.HeadOID
			}
		case o.ApprovalKind != outbox.ApprovalPublish:
		case o.Push != nil:
			h.before, h.oid = o.Push.OID, o.Push.OID
		case o.Create != nil:
			h.before, h.oid = o.Create.HeadOID, o.Create.HeadOID
		}
		if review.ValidOID(h.oid) {
			out = append(out, h)
		}
	}
	slices.SortStableFunc(out, func(a, b headSent) int { return a.at.Compare(b.at) })
	return out
}

// headAt is GitHub's head at t by heads: before all of them, what the first came on ("" for
// no heads).
func headAt(heads []headSent, t time.Time) string {
	oid := ""
	if len(heads) > 0 {
		oid = heads[0].before
	}
	for _, h := range heads {
		if !h.at.After(t) {
			oid = h.oid
		}
	}
	return oid
}

// sentHead is the head of change id last sent to GitHub by ops ("" for none).
func sentHead(ops []outbox.Op, id review.ChangeID) string {
	heads := headsSent(ops, id)
	if len(heads) == 0 {
		return ""
	}
	return heads[len(heads)-1].oid
}

// round is one round as the store has it: its fix commits are those of from..to that are
// linked, GitHub's heads by the sending before and by this one (none when to is "").
type round struct {
	readmodel.Round
	from, to string
}

// roundsIn is what planRounds reads of a change.
type roundsIn struct {
	sends    []sending
	heads    []headSent
	threads  []review.Thread
	comments map[review.ThreadID][]review.Comment
	messages []review.Message
	viewer   string // the pull request's viewer: whose comments are not others'
}

// planRounds are the rounds ended by the sendings after the one that opened the pull
// request: round k is from the sending before (or the beginning) to the k-th. The times
// compared are all this computer's: a comment's is when it was copied here, and one copied
// before that was kept has GitHub's, the only one there is.
func planRounds(in roundsIn) []round {
	var out []round
	var start time.Time
	github := map[review.ThreadID]bool{}
	for _, th := range in.threads {
		github[th.ID] = th.IsGitHub()
	}
	for _, s := range in.sends {
		if s.publish {
			start = s.at
			continue
		}
		within := func(t time.Time) bool { return t.After(start) && !t.After(s.at) }
		r := round{Round: readmodel.Round{N: len(out) + 1, SentAt: s.at.UTC(), Fixes: []string{}}}
		for id, cms := range in.comments {
			if !github[id] {
				continue
			}
			for _, c := range cms {
				if othersWords(c, in.viewer) && within(cameAt(c)) {
					r.Comments++
				}
			}
		}
		for _, m := range in.messages {
			if m.Kind == review.MessageSay && github[m.ThreadID] && within(m.CreatedAt) {
				r.Talk++
			}
		}
		for _, o := range s.ops {
			switch o.Kind {
			case outbox.KindReply, outbox.KindComment, outbox.KindReviewBody:
				r.Replies++
			}
			r.Pending = r.Pending || outbox.Stacked(o)
		}
		if from, to := headAt(in.heads, start), headAt(in.heads, s.at); from != to {
			r.from, r.to = from, to
		}
		out = append(out, r)
		start = s.at
	}
	return out
}

// othersWords reports whether c is a GitHub comment with words of someone other than
// viewer (an approval without a body has none).
func othersWords(c review.Comment, viewer string) bool {
	return c.IsGitHub() && !strings.EqualFold(review.LoginOf(c.Author), viewer) && strings.TrimSpace(c.Body) != ""
}

func cameAt(c review.Comment) time.Time {
	if c.ImportedAt.IsZero() {
		return c.CreatedAt
	}
	return c.ImportedAt
}

// readRounds reads the rounds of v's change (none on another person's pull request) that
// the sendings of ops ended.
func readRounds(tx ReadTx, v *changeView, ops []outbox.Op) ([]round, error) {
	sends := sendingsOf(ops)
	if v.change.IsTheirs() || !slices.ContainsFunc(sends, func(s sending) bool { return !s.publish }) {
		return nil, nil
	}
	msgs, err := tx.Messages(v.change.ID, "")
	if err != nil {
		return nil, err
	}
	return planRounds(roundsIn{sends: sends, heads: headsSent(ops, v.change.ID), threads: v.threads, comments: v.comments, messages: msgs, viewer: v.viewer}), nil
}

// withRoundFixes gives rs their fix commits, read from git outside any transaction: the
// commits each pushed that links has. A push whose commits do not read (gone with a
// rewritten history) names none.
func (q *Query) withRoundFixes(ctx context.Context, rs []round, links map[review.ThreadID][]review.FixLink) []readmodel.Round {
	fix := map[string]bool{}
	for _, ls := range links {
		for _, l := range ls {
			fix[l.OID] = true
		}
	}
	var out []readmodel.Round
	for _, r := range rs {
		if len(fix) > 0 && review.ValidOID(r.from) && review.ValidOID(r.to) {
			for _, oid := range q.pushedCommits(ctx, r.from, r.to) {
				switch {
				case !fix[oid]:
				case len(r.Fixes) >= maxRoundFixes:
					r.MoreFixes++
				default:
					r.Fixes = append(r.Fixes, review.Short(oid))
				}
			}
		}
		out = append(out, r.Round)
	}
	return out
}

// pushedCommits are the commits from..to, the oldest first (none when git does not read
// them). What two full object ids have between them does not change, so it is kept; so is
// that git does not read them (gone with a rewritten history), not to ask it each time.
func (q *Query) pushedCommits(ctx context.Context, from, to string) []string {
	if oids, ok := q.pushes.get(from, to); ok {
		return oids
	}
	cs, err := q.git.Commits(ctx, from, to)
	if err != nil && ctx.Err() != nil {
		return nil
	}
	oids := make([]string, len(cs))
	for i, c := range cs {
		oids[i] = c.OID
	}
	q.pushes.put(from, to, oids)
	return oids
}

// Rounds are the rounds of a change's pull request that were sent, the first first
// (design-respond.md 6.2): none for another person's pull request, and before the first
// answer.
func (q *Query) Rounds(ctx context.Context, changeRef string) ([]readmodel.Round, error) {
	id, err := q.changeID(ctx, changeRef)
	if err != nil {
		return nil, err
	}
	var rs []round
	var v *changeView
	if err := q.store.View(ctx, func(tx ReadTx) error {
		c, err := tx.Change(id)
		if err != nil {
			return err
		}
		if v, err = loadView(tx, c); err != nil {
			return err
		}
		ops, err := tx.OpsOfChange(id)
		if err != nil {
			return err
		}
		rs, err = readRounds(tx, v, ops)
		return err
	}); err != nil {
		return nil, err
	}
	return q.withRoundFixes(ctx, rs, v.links), nil
}

// pushMemo keeps the commits of the last pushes read (at most maxPushMemo).
type pushMemo struct {
	mu   sync.Mutex
	oids map[[2]string][]string
}

const maxPushMemo = 64

func (m *pushMemo) get(from, to string) ([]string, bool) {
	if m == nil {
		return nil, false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	oids, ok := m.oids[[2]string{from, to}]
	return oids, ok
}

func (m *pushMemo) put(from, to string, oids []string) {
	if m == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.oids == nil || len(m.oids) >= maxPushMemo {
		m.oids = map[[2]string][]string{}
	}
	m.oids[[2]string{from, to}] = oids
}
