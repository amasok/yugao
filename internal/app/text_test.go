package app

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

func withLang(t *testing.T, l i18n.Lang) {
	t.Helper()
	i18n.SetDefault(l)
	t.Cleanup(func() { i18n.SetDefault(i18n.Ja) })
}

// app's errors are pairs (Issue #46, openspec/changes/i18n/tasks.md 6.2): written in English
// they have no Japanese, in Japanese they are as before, and errors.Is and As still see what
// they wrap.
func TestErrorsInEnglish(t *testing.T) {
	ops := func(kind outbox.ApprovalKind, st outbox.State) opsState {
		o := outbox.Op{ApprovalKind: kind, State: st}
		return opsState{stuck: []outbox.Op{o}, all: []outbox.Op{o}}
	}
	errs := []error{
		ErrChangeNotFound, ErrThreadNotFound, ErrAmbiguous, ErrHeadMoved, ErrDiffMoved,
		ErrRevoked, ErrSendBusy, ErrUnfinished, ErrChanged, ErrTooManyPushRuns, ErrChangedSinceProof,
		ErrPRNotOpen, ErrGitHubAhead, ErrPendingHasBody, ErrTheirsPushed, ErrPendingExists,
		ErrNoPRLink, ErrNotPublished, ErrLookupTooSoon, ErrAskSelf, ErrAskBothTargets,
		ErrNoReviewRepo, ErrNoPlannedPlace, ErrBranchChanged, ErrRepoMismatch, ErrNoLinkKey,
		ErrNoOpenPR, ErrTheirsUnregistered, ErrTheirsRepoMismatch, ErrWebApproveNeedsProof,
		ErrWebRegistrationTimeout, ErrNoGit, ErrCrossSyncRunning,
		inputErr("question", errAskEmpty),
		&ExistsError{ID: "c_1"},
		&WaitError{RetryAfter: 3 * time.Second, Why: tGitHubPaused},
		&BackoffError{RetryAfter: time.Minute},
		&FetchStopError{Reason: outbox.FFSettings, Detail: "core.fsmonitor"},
		&FetchStopError{Detail: "x"},
		changedBy(pushRunsWhat, errors.New("exit 1")),
		unfinishedFF(opsState{blocking: true}),
		unfinishedFF(ops(outbox.ApprovalMerge, outbox.Held)),
		unfinishedFF(ops(outbox.ApprovalRespond, outbox.Failed)),
		mergeBlocked([]error{whyDraft, whyChecks}),
		i18n.Errorf(tNoOpenPROf, "feat", "main", ErrNoOpenPR),
		i18n.Errorf(tUnconfirmedName, review.WhyUnconfirmed, "octocat"),
		&MineStartError{Reason: MineNotOpen, Number: 1},
		&MineStartError{Reason: MineChanged, Number: 1},
		&MineStartError{Reason: MineLinked, Number: 1, ID: "c_1"},
		&MineStartError{Reason: MineNoBranch, Number: 1, Head: "feat/x"},
		&MineStartError{Reason: MineOtherRepo, Number: 1, Repo: "acme/api"},
	}
	for _, err := range errs {
		en, ja := i18n.Message(i18n.En, err), i18n.Message(i18n.Ja, err)
		if en == "" || i18n.HasJapanese(en) || !i18n.HasJapanese(ja) {
			t.Errorf("English %q, Japanese %q", en, ja)
		}
	}
	for _, c := range []struct {
		err, is error
	}{
		{ErrChangedSinceProof, ErrChanged},
		{ErrTheirsRepoMismatch, ErrRepoMismatch},
		{changedBy(pushRunsWhat, errors.New("exit 1")), ErrChanged},
		{unfinishedFF(opsState{blocking: true}), ErrUnfinished},
		{inputErr("question", errAskEmpty), errAskEmpty},
		{i18n.Errorf(tNoOpenPROf, "feat", "main", ErrNoOpenPR), ErrNoOpenPR},
		{&ExistsError{ID: "c_1"}, review.ErrChangeExists},
	} {
		if !errors.Is(c.err, c.is) {
			t.Errorf("%v does not wrap %v", c.err, c.is)
		}
	}
	var ie *InputError
	if err := error(inputErr("question", errAskEmpty)); !errors.As(err, &ie) || ie.Field != "question" {
		t.Error("an InputError is not found")
	}
	// Error() follows the language of now; Localize the one asked.
	withLang(t, i18n.En)
	if s := ErrChanged.Error(); i18n.HasJapanese(s) {
		t.Errorf("Error() in English: %q", s)
	}
	if s := mergeBlocked([]error{whyDraft}).Error(); !strings.HasPrefix(s, "cannot merge: ") {
		t.Errorf("MergeBlockedError in English: %q", s)
	}
}

// A MergeBlockedError keeps its reasons in the language it was made in, and writes itself
// in the one asked.
func TestMergeBlockedLanguages(t *testing.T) {
	e := mergeBlocked([]error{whyDraft, whyBehind})
	if len(e.Reasons) != 2 || e.Reasons[1] != tWhyBehind.In(i18n.Ja) {
		t.Errorf("Reasons %q", e.Reasons)
	}
	if got, want := e.Localize(i18n.En), "cannot merge: "+tWhyDraft.In(i18n.En)+"; "+tWhyBehind.In(i18n.En); got != want {
		t.Errorf("Localize(En) = %q, want %q", got, want)
	}
	if got, want := e.Error(), "merge できません: "+tWhyDraft.In(i18n.Ja)+"。"+tWhyBehind.In(i18n.Ja); got != want {
		t.Errorf("Error() = %q, want %q", got, want)
	}
}

// The text handed to an agent has its headings in the language asked (design.md 4.6); the
// question and the material stay as they are.
func TestAskHeadingsInEnglish(t *testing.T) {
	d := readmodel.ChangeDetail{Body: "The body.",
		Commits: []readmodel.Commit{{OID: "0123456789abcdef", Subject: "Add a"}},
		Files:   []readmodel.FileSummary{{Path: "a.go", Status: "modified", Additions: 1}},
		PR:      &readmodel.PRState{Number: 7, Author: &readmodel.PRAuthor{Login: "octocat"}, HiddenHTML: true}}
	d.Title, d.External, d.PR.Body = "A title", true, "The body."
	diff := readmodel.Diff{Files: []readmodel.DiffFile{{Path: "a.go", Status: "modified", Binary: true}}}
	for _, l := range []i18n.Lang{i18n.En, i18n.Ja} {
		m := askMaterial{l: l}
		m.change(d)
		m.wholeDiff(d, diff)
		m.comments = []string{askComment(l, readmodel.Comment{Author: "octocat", Body: "Why?", External: true, Draft: true,
			GitHub: &readmodel.CommentGitHub{HiddenHTML: true}})}
		m.threadHead = tAskThreadHead.F(l, "t_1")
		m.rangeSection(d, readmodel.DiffFile{Path: "a.go"}, "RIGHT", 2, 4, RangeAll, readmodel.DiffHunk{}, nil)
		s := m.text("What is risky?", "00")
		if l == i18n.En && i18n.HasJapanese(s) {
			t.Errorf("English text has Japanese:\n%s", s)
		}
		if l == i18n.Ja && (!strings.Contains(s, "## 質問") || !strings.Contains(s, "2〜4")) {
			t.Errorf("Japanese text:\n%s", s)
		}
		if !strings.Contains(s, "What is risky?") || !strings.Contains(s, "The body.") || !strings.Contains(s, "YUGAO-MATERIAL-00") {
			t.Errorf("the question, the material or the marker is missing (%v):\n%s", l, s)
		}
	}
}

// What a sync, a read or a screen writes into its result is in the language of now.
func TestReadWordsInEnglish(t *testing.T) {
	withLang(t, i18n.En)
	for _, s := range []string{statusNoRepos(), statusOlder(), statusNewer(), statusTimeout(), plannedRepoRunning(),
		proposalWarning(-1), proposalWarning(2), changedAfter(joined([]string{"a", "b"})),
		changedAfterErr(ErrChanged), viewerChanged("a", "b"),
		ciWarning(review.PRSnapshot{Checks: review.Checks{State: "FAILURE"}})} {
		if s == "" || i18n.HasJapanese(s) {
			t.Errorf("%q", s)
		}
	}
}
