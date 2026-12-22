package app

import (
	"strings"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
)

// The line drafts of the review of another person's pull request, once sent
// (openspec/changes/archive/2026-12-23-review-parity design.md 3.2, #278): sending resolves their local
// threads, which hold nothing but the draft sent. The user is not shown such a thread any
// more once the comment it became was copied back from GitHub. What the agents read and the
// records of the approvals keep it, and no row is deleted.

// sentText is a line comment's text as the draft sent and GitHub's copy of it are compared:
// without yugao's markers, its lines ended the same way and without the white space at its
// end (as outbox.WithMarker sends it).
func sentText(body string) string {
	return strings.TrimRight(review.StripMarkers(review.NormalizeNL(body)), " \t\r\n")
}

// arrivedLines are the texts of the line drafts sent whose comments GitHub gave back, all of
// them: as many of the GitHub threads that viewer started with a line comment sent from
// change c (it ends in the marker of one of ops, c's operations) and that are still there
// have the text as line drafts were sent with it. A comment of the same text sent from
// another clone, or from the change before this one, is not c's. rps are all the replies of
// c.
func arrivedLines(c review.Change, ths []review.Thread, comments map[review.ThreadID][]review.Comment, rps []review.GHReply, ops []outbox.Op, viewer string) map[string]bool {
	if !c.IsTheirs() {
		return nil
	}
	mine := map[string]bool{}
	for i := range ops {
		if k := ops[i].Kind; k == outbox.KindSubmitReview || k == outbox.KindReviewThread {
			mine[ops[i].Marker] = true
		}
	}
	line := map[review.ThreadID]bool{}
	here := map[string]int{}
	for _, th := range ths {
		if th.IsLineDraftThread(c) {
			line[th.ID] = true
			continue
		}
		if !th.IsGitHub() || th.GH.Gone || th.GH.Subject == review.SubjectConversation || !review.StartedBy(comments[th.ID], viewer) {
			continue
		}
		first := review.FirstOnGitHub(comments[th.ID])
		if token, ok := outbox.MarkerAtEnd(first.Body); ok && mine[token] {
			here[sentText(first.Body)]++
		}
	}
	sent := map[string]int{}
	for i := range rps {
		// Each one sent, not each thread's latest: a thread opened again may be sent again.
		if r := &rps[i]; line[r.ThreadID] && r.State == review.ReplyPosted && r.OnPending == review.NotPending {
			sent[sentText(r.Body)]++
		}
	}
	out := map[string]bool{}
	for text, n := range sent {
		if here[text] >= n {
			out[text] = true
		}
	}
	return out
}

// lineSent reports whether th is a line draft's thread that sending resolved: nothing is
// written on it but the draft sent, which reached GitHub (not stacked on the pending review,
// nor gone with it).
func (v *changeView) lineSent(th review.Thread) bool {
	r := v.posted[th.ID]
	return th.IsLineDraftThread(v.change) && th.State == review.ThreadResolved && len(v.comments[th.ID]) == 0 &&
		v.replies[th.ID] == nil && r != nil && r.OnPending == review.NotPending
}

// sentLine reports whether th is a line draft's thread the user is not shown any more: its
// draft was sent (lineSent) and GitHub's copy of it is here (arrivedLines), and the thread
// has no plan, talk with the agent or fix commit.
func (v *changeView) sentLine(th review.Thread) bool {
	if !v.lineSent(th) || len(v.links[th.ID]) > 0 {
		return false
	}
	if _, ok := v.plans[th.ID]; ok {
		return false
	}
	if t := v.talks[th.ID]; t.Says() > 0 || t.Requested || t.Taken || !t.FinishedAt.IsZero() {
		return false
	}
	return v.arrived[sentText(v.posted[th.ID].Body)]
}
