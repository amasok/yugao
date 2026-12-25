package app

import (
	"strings"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/termsafe"
)

// What an approval compares the same way whatever the kind of its screen
// (openspec/changes/archive/2026-12-25-approval-flow design.md 2.3): the pull request the screen named, and a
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
// git and fail, and its error is the approval's. sent is that body, made of the store's
// draft now: what the approval sends ("" when it is not the same). The screen's text is
// only compared with it, never sent.
func sameDraft(r review.GHReply, found bool, th review.ThreadID, c review.ChangeID, shown termsafe.Text,
	body func() (string, error)) (sent string, same bool, err error) {
	if !found || r.State != review.ReplyDraft || r.ThreadID != th || r.ChangeID != c {
		return "", false, nil
	}
	now, err := body()
	if err != nil {
		return "", false, err
	}
	if now != shown.String() || markersLeft(now) {
		return "", false, nil
	}
	return now, true, nil
}

// errBodyMarkers is why a draft cannot go of which something still reads as a marker
// after the markers were taken out (Issue #399).
var errBodyMarkers = i18n.Errorf(tBodyMarkers)

// markersLeft reports whether body, what a draft sends but its marker, still has
// something that reads as a marker: a draft made so that taking the markers out leaves
// one. Sending takes them out again (outbox.WithMarker), so what goes would not be the
// body shown; its row says so (errBodyMarkers) instead of going, and sameDraft refuses it.
func markersLeft(body string) bool { return outbox.StripMarkers(body) != body }

// cannotGoAsShown is why body, what a draft sends but its marker, cannot go as the screen
// shows it, nil when it can: too long, a character the screen drops, or a marker left.
// The one rule of every screen's rows.
func cannotGoAsShown(body string) error {
	switch {
	case outbox.CheckSent(body) != nil:
		return outbox.ErrBodyTooLong
	case !shownAsSent(body):
		return errBodyUnshown
	case markersLeft(body):
		return errBodyMarkers
	}
	return nil
}

// errBodyUnshown is why a draft cannot go whose body the screen cannot show as it is sent
// (Issue #380).
var errBodyUnshown = i18n.Errorf(tBodyUnshown)

// shownAsSent reports whether the screen's text of body, what a draft sends, is body
// itself: sameDraft compares the two, so a draft of which it is false could never be
// approved, and its row says so (errBodyUnshown) instead of going. The store's text is
// safe, but what is sent is made of it (the markers are taken out), which can leave a
// character the screen drops: a U+FE0F that came right after a marker, now at the start
// of a line. What is sent is not changed to fit the screen.
func shownAsSent(body string) bool { return termsafe.Safe(body) }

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
