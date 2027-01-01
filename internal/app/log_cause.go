package app

import (
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// ForLog is what a server's log says of err, in l. One that has words of GitHub, of the
// network or of git in it is told as causeForLog has it; any other in its own words: a store
// that does not open, a key that does not read or a setting is put right by them.
func ForLog(l i18n.Lang, err error) termsafe.Text {
	switch from := fromOutside(err).(type) {
	case nil:
	case *layerError:
		return ForLog(l, from.err)
	default:
		return causeForLog(l, from)
	}
	return readmodel.MessageText(l, err)
}

// knownCauses are the errors a log names in their own words, which what wraps them follows
// with what was read (a branch, a login). Those of this package are keyedError's instead,
// which needs no name here.
var knownCauses = []error{outbox.ErrOffline, outbox.ErrNotLoggedIn, outbox.ErrNoGH, review.ErrLinkBaseDiffers}

// fromOutside is the error in err whose words are not yugao's own, nil when there is none.
// Those of GitHub, the network and git say of themselves what a log keeps (LogCause).
func fromOutside(err error) error {
	if err == nil {
		return nil
	}
	for _, known := range knownCauses {
		if err == known {
			return err
		}
	}
	in := func(errs ...error) error {
		for _, e := range errs {
			if from := fromOutside(e); from != nil {
				return from
			}
		}
		return nil
	}
	switch e := err.(type) {
	case interface{ LogCause() string }:
		return err
	case *review.BranchChangedError, *LinkBlockedError, *MergeBlockedError, *EditBlockedError:
		return err // names GitHub gave are among the reasons
	case *FetchStopError:
		return gitStopped(e.Reason)
	case *outbox.FFStop:
		return gitStopped(e.Reason)
	case *detailedError:
		return in(e.detail, e.error)
	case *keyedError:
		if e.hasValues() {
			return e // (causeForLog has the error it stands for)
		}
		return in(e.err, e.msg)
	case *layerError:
		return e // (ForLog goes on with what stopped the layer)
	case *i18n.Error:
		for _, a := range e.Args { // (those not at a %w too)
			if x, ok := a.(error); ok {
				if from := fromOutside(x); from != nil {
					return from
				}
			}
		}
	case interface{ Unwrap() []error }:
		return in(e.Unwrap()...)
	case interface{ Unwrap() error }:
		return in(e.Unwrap())
	}
	return nil
}

// gitStopped is what a log keeps of a fetch or a fast-forward that stopped for r with git's
// words as its detail, nil for one whose detail is of this computer (a setting, a path).
func gitStopped(r outbox.FFReason) error {
	if r == outbox.FFFailed || r == "" {
		return gitFailedError{}
	}
	return nil
}

// gitFailedError is git failing, its words left out.
type gitFailedError struct{}

func (gitFailedError) Error() string    { return "git: failed" }
func (gitFailedError) LogCause() string { return "git: failed" }

// detailedError is an error whose words have detail's in them as text.
type detailedError struct {
	error
	detail error
}

func (e *detailedError) Unwrap() error               { return e.error }
func (e *detailedError) Localize(l i18n.Lang) string { return i18n.Message(l, e.error) }
