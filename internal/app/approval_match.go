package app

import (
	"strings"

	"github.com/amasok/yugao/internal/domain/review"
)

// What an approval compares the same way whatever the kind of its screen
// (openspec/changes/approval-flow design.md 2.3): the pull request the screen named, and a
// draft the screen showed. What only one kind compares (a branch's name, a commit, the
// base) stays in that kind's build.

// shownPR is the pull request a confirmation screen named: the values handed back with
// the approval, not trusted.
type shownPR struct {
	Owner, Name string
	Number      int
	NodeID      string
}

// samePR reports whether change c of repository m is still linked, by a link v checks
// out, to the pull request the screen named: the same owner and name (whatever the case),
// number and node id.
func samePR(v LinkVerifier, c review.Change, m review.RepoMeta, shown shownPR) bool {
	link := review.LinkOf(c, m)
	return linkVerified(v, c, m) && strings.EqualFold(link.Owner, shown.Owner) && strings.EqualFold(link.Name, shown.Name) &&
		link.Number == shown.Number && link.NodeID == shown.NodeID
}

// sameDraft reports whether r (found is whether the store has it) is still the draft the
// screen showed: a draft, of thread th of change c, sending the body shown. body makes
// what r sends now, and is asked only of a draft of that thread and change: it may read
// git and fail, and its error is the approval's.
func sameDraft(r review.GHReply, found bool, th review.ThreadID, c review.ChangeID, shown string, body func() (string, error)) (bool, error) {
	if !found || r.State != review.ReplyDraft || r.ThreadID != th || r.ChangeID != c {
		return false, nil
	}
	now, err := body()
	if err != nil {
		return false, err
	}
	return now == shown, nil
}

// draftBodyOf is sameDraft's body of a draft sent as it is written (draftBody).
func draftBodyOf(r review.GHReply) func() (string, error) {
	return func() (string, error) { return draftBody(r), nil }
}

// liveDrafts is the drafts of change c among replies, by thread: what a screen shows as
// its threads' replies. A thread has one draft at most.
func liveDrafts(replies []review.GHReply, c review.ChangeID) map[review.ThreadID]review.GHReply {
	live := map[review.ThreadID]review.GHReply{}
	for _, r := range replies {
		if r.State == review.ReplyDraft && r.ChangeID == c {
			live[r.ThreadID] = r
		}
	}
	return live
}
