package app

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
)

// Attacks on stage 6 of #46: every reason of a FetchStopError, the wrapped errors, and the
// reader of a wrapped error in the two languages.
func TestFetchStopErrorEveryReason(t *testing.T) {
	t.Parallel()
	for _, r := range []outbox.FFReason{"", outbox.FFTooMany, outbox.FFNeedsConfirm, outbox.FFSettings, outbox.FFRunsChanged,
		outbox.FFRemoteMoved, outbox.FFNotTheRepository, outbox.FFReason("something new")} {
		for _, d := range []string{"", "core.fsmonitor"} {
			e := &FetchStopError{Reason: r, Detail: d}
			en, ja := i18n.Message(i18n.En, e), i18n.Message(i18n.Ja, e)
			if en == "" || i18n.HasJapanese(en) || !i18n.HasJapanese(ja) || en == ja {
				t.Errorf("reason %q detail %q: en %q ja %q", r, d, en, ja)
			}
		}
	}
}

// A wrapped error keeps errors.Is and errors.As and writes in the language asked, whatever
// the process's language is.
func TestWrappedErrorsKeepTheirLanguage(t *testing.T) {
	inner := []error{
		inputErr("title", errAskEmpty),
		changedBy(pushRunsWhat, errors.New("exit 1")),
		&keyedError{ErrUnfinished, i18n.Errorf(tSendingThenFF)},
		&pushRunsError{err: ErrChanged},
		mergeBlocked([]error{whyDraft, whyChecks, whyBlocked}),
		&ExistsError{ID: "c_1"},
		&WaitError{RetryAfter: 1500 * time.Millisecond, Why: tGitHubPaused},
		&BackoffError{RetryAfter: 61 * time.Second},
		&BackoffError{},
		&WaitError{},
	}
	for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
		i18n.SetDefaultForTests(t, l)
		for _, err := range inner {
			en, ja := i18n.Message(i18n.En, err), i18n.Message(i18n.Ja, err)
			if i18n.HasJapanese(en) || !i18n.HasJapanese(ja) {
				t.Errorf("default %v, %T: en %q ja %q", l, err, en, ja)
			}
			if err.Error() != i18n.Message(l, err) {
				t.Errorf("default %v, %T: Error() %q", l, err, err.Error())
			}
		}
	}
	i18n.SetDefaultForTests(t, i18n.Ja)

	var ie *InputError
	var mb *MergeBlockedError
	var wait *WaitError
	var fetch *FetchStopError
	for name, c := range map[string]struct {
		err error
		as  any
		is  error
	}{
		"input in input":   {inputErr("a", inputErr("b", errAskEmpty)), &ie, errAskEmpty},
		"blocked":          {mergeBlocked([]error{whyDraft}), &mb, nil},
		"wait":             {&WaitError{RetryAfter: time.Second, Why: tGitHubPaused}, &wait, nil},
		"fetch":            {&FetchStopError{Reason: outbox.FFSettings}, &fetch, nil},
		"exists":           {&ExistsError{ID: "c"}, &ie, review.ErrChangeExists},
		"unfinished keyed": {unfinishedFF(opsState{blocking: true}), nil, ErrUnfinished},
		"changed":          {changedBy(pushRunsWhat, errors.New("x")), nil, ErrChanged},
		"push runs":        {&pushRunsError{err: ErrChanged}, nil, ErrChanged},
	} {
		if c.is != nil && !errors.Is(c.err, c.is) {
			t.Errorf("%s: does not wrap %v", name, c.is)
		}
		// Wrapped once more by fmt, the typed error is still found.
		w := fmt.Errorf("outer: %w", c.err)
		if c.is != nil && !errors.Is(w, c.is) {
			t.Errorf("%s: wrapped by fmt, Is lost", name)
		}
		if c.as != nil && name != "exists" && !errors.As(w, c.as) {
			t.Errorf("%s: wrapped by fmt, As lost", name)
		}
	}
	if !errors.As(error(&ExistsError{ID: "c"}), new(*ExistsError)) {
		t.Error("ExistsError As")
	}
}

// Reasons of a MergeBlockedError made in English stay English and Japanese stay Japanese;
// asked for the other language it writes the other.
func TestMergeBlockedReasonsFollowTheMaker(t *testing.T) {
	i18n.SetDefaultForTests(t, i18n.En)
	e := mergeBlocked([]error{whyDraft, whyAgentTurn, whyUnpushed, whyGitHubAhead, whyHeadsDiffer, whyNoHead, whyUnfinished, whyChanges, whyBlocked})
	i18n.SetDefaultForTests(t, i18n.Ja)
	for _, r := range e.Reasons {
		if i18n.HasJapanese(r) {
			t.Errorf("a reason made in English: %q", r)
		}
	}
	if s := e.Localize(i18n.Ja); !i18n.HasJapanese(s) || s == e.Localize(i18n.En) {
		t.Errorf("Localize(Ja) = %q", s)
	}
	// With no why (a hand-made value), the Reasons are all there is.
	bare := &MergeBlockedError{Reasons: []string{"a", "b"}}
	if i18n.Message(i18n.En, bare) != "cannot merge: a; b" {
		t.Errorf("bare = %q", i18n.Message(i18n.En, bare))
	}
}
