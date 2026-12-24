package chromehost

import (
	"errors"
	"time"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/anchor"
	"github.com/amasok/yugao/internal/domain/review"
)

// ExtensionID is the one extension taken, decided by the key of its manifest.json
// (design-bridge.md 1 章; internal/chromeinstall's test checks that they go together).
const ExtensionID = "kenmfoaljighnhompkombfdpdehhbcfl"

// Origin is how Chrome names that extension to the host, its first argument.
const Origin = "chrome-extension://" + ExtensionID + "/"

// Kind is why a command was refused. The extension has the words for each (design.md 2.2).
type Kind string

const (
	KindBadRequest    Kind = "bad_request"    // not JSON, an unknown command or field, a value of another form
	KindNotRegistered Kind = "not_registered" // owner/name is not registered (or twice)
	KindNoChange      Kind = "no_change"      // the pull request is not on this computer
	KindManyChanges   Kind = "many_changes"   // two changes or more are linked to it: open it in the TUI
	KindStoreOld      Kind = "store_old"      // the store is an older yugao's: open it in the TUI
	KindStoreNew      Kind = "store_new"      // the store is a newer yugao's: read the extension again
	KindUnavailable   Kind = "unavailable"    // the repository cannot be opened
	KindClosed        Kind = "closed"         // the pull request is closed: only to read
	KindMoved         Kind = "moved"          // the diff is not the one checked
	KindPath          Kind = "path"           // no file of the diff has the hash
	KindOutside       Kind = "outside"        // the line is not in the diff's hunks
	KindText          Kind = "text"           // a line's text is not the local one
	KindNear          Kind = "near"           // a line next to it was not sent
	KindDiffTooLarge  Kind = "diff_too_large" // over the diff's bounds
	KindBody          Kind = "body"           // empty, or over 16 KiB
	KindDrafts        Kind = "drafts"         // the thread has drafts not handed to the agent
	KindNotShown      Kind = "not_shown"      // the thread is not shown to the agent
	KindNoThread      Kind = "no_thread"      // the change has no such thread
	KindNoItem        Kind = "no_item"        // after is not of the talk
	KindFull          Kind = "full"           // no room for another thread or message
	KindMarkUsed      Kind = "mark_used"      // the mark was used for another text or place
	KindRate          Kind = "rate"           // too many for now (RetryAfter)
	KindBusy          Kind = "busy"           // a check is running
	KindFailed        Kind = "failed"         // anything else
)

// Refusal is an error of a known kind. It holds nothing of the input and no path.
type Refusal struct {
	Kind       Kind
	RetryAfter time.Duration // of KindRate: when to try again (0: not known)
}

func (r *Refusal) Error() string { return string(r.Kind) }

func refuse(k Kind) error { return &Refusal{Kind: k} }

// kinds are the kinds of the use cases' errors, looked for in this order.
var kinds = []struct {
	err  error
	kind Kind
}{
	{app.ErrManyChangesOfPR, KindManyChanges},
	{app.ErrChangeNotFound, KindNoChange},
	{app.ErrThreadNotFound, KindNoThread},
	{app.ErrThreadHasDrafts, KindDrafts},
	{app.ErrThreadNotShown, KindNotShown},
	{app.ErrThreadNotReachable, KindNotShown},
	{app.ErrDiffMoved, KindMoved},
	{app.ErrHeadMoved, KindMoved},
	{app.ErrSendMarkUsed, KindMarkUsed},
	{app.ErrSendMark, KindBadRequest},
	{review.ErrChangeClosed, KindClosed},
	{review.ErrPRNotOpen, KindClosed},
	{review.ErrTooManyThreads, KindFull},
	{review.ErrTooManyMessages, KindFull},
	{anchor.ErrDiffTooLarge, KindDiffTooLarge},
	{anchor.ErrNotInDiff, KindPath},
	{anchor.ErrOutsideHunk, KindOutside},
}

// refusalOf is err as a Refusal: KindFailed for one not known.
func refusalOf(err error) *Refusal {
	var r *Refusal
	if errors.As(err, &r) {
		return r
	}
	for _, k := range kinds {
		if errors.Is(err, k.err) {
			return &Refusal{Kind: k.kind}
		}
	}
	return &Refusal{Kind: KindFailed}
}
