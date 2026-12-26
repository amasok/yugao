package review

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/i18n"
)

func noJapanese(t *testing.T, what string, ss ...string) {
	t.Helper()
	for _, s := range ss {
		if s == "" || i18n.HasJapanese(s) {
			t.Errorf("%s: %q", what, s)
		}
	}
}

// In English the errors of the review's rules have no Japanese, and errors.Is and errors.As
// still find what they wrap (Issue #46, tasks.md 3.3). In Japanese they are as before.
func TestErrorsInEnglish(t *testing.T) {
	_, form := ParseReviewers([]string{"octocat", "bad name!"}, "o", 10)
	_, many := ParseReviewers([]string{"a", "b", "c"}, "o", 2)
	th := Thread{}
	hold := th.SetHold("x", time.Unix(0, 0))
	c := &Change{State: StatePublished}
	linked := c.CheckLinkable(true)
	errs := []error{
		ErrUserTurn, ErrAgentTurn, ErrNothingToHandOff, ErrChangeClosed, ErrChangePublished,
		ErrDescriptionPublished, ErrPRNotOpen, ErrPROpen, ErrSameBranch, ErrNoCommits, ErrNoOpenRound,
		ErrNotFound, ErrChangeExists, ErrAlreadyResolved, ErrAlreadyOpen, ErrResolveGitHub, ErrNotDraft,
		ErrNotYourDraft, ErrAlreadyAddressed, ErrTheirs, ErrTooManyTheirs, ErrOwnPR, ErrPRTooLarge,
		ErrBadPRNumber, ErrNotTheirs, ErrNoPR, ErrLinkUnverified, ErrNotPublished, ErrReplyTooLong,
		ErrNotGitHubThread, ErrCannotReply, ErrUserReply, ErrReplySending, ErrNoReply, ErrCannotResolve,
		ErrNotStarter, ErrStarterUnknown, ErrTooManyLineDrafts, ErrNotDraftable, ErrBodyEmpty,
		ErrBodyTooLong, ErrNotUTF8, ErrTitle, ErrDescription, ErrDescriptionUTF8, ErrMessageTooLong,
		ErrTooManyThreads, ErrTooManyComments, ErrReviewerForm, ErrReviewerOrg, ErrTooManyReviewers,
		ErrTooManyFixCommits, ErrTooManyLinks, ErrBadCommit,
		ErrBodyMoved, ErrBodyRange,
		form, many, hold, linked,
		&RateLimitedError{}, &BranchChangedError{Why: "head is x"},
	}
	for _, err := range errs {
		if err == nil {
			t.Fatal("no error")
		}
		noJapanese(t, "error", i18n.Message(i18n.En, err))
		if i18n.Message(i18n.Ja, err) == i18n.Message(i18n.En, err) {
			t.Errorf("the same in both: %q", err)
		}
	}
	if !errors.Is(many, ErrTooManyReviewers) {
		t.Errorf("%v does not wrap ErrTooManyReviewers", many)
	}
	if got, want := i18n.Message(i18n.En, many), "too many reviewers (up to 2)"; got != want {
		t.Errorf("en = %q, want %q", got, want)
	}
	if got, want := many.Error(), "レビュアーが多すぎます (2 件まで)"; got != want {
		t.Errorf("ja = %q, want %q", got, want)
	}
	var re *ReviewerError
	if !errors.As(form, &re) || !errors.Is(form, ErrReviewerForm) {
		t.Errorf("%v: not a ReviewerError of ErrReviewerForm", form)
	}
	if got, want := i18n.Message(i18n.En, form), `reviewer 2 "bad name!": the reviewer's name is not valid (a login or <org>/<team>)`; got != want {
		t.Errorf("en = %q, want %q", got, want)
	}
	if got, want := form.Error(), `2 件目 "bad name!": レビュアーの名前の形が違います (ログイン名か <組織>/<チーム>)`; got != want {
		t.Errorf("ja = %q, want %q", got, want)
	}
	if got := (&BranchChangedError{Why: "x"}).Error(); got != "PR のブランチが変わりました (x)" {
		t.Errorf("ja = %q", got)
	}
	i18n.SetDefaultForTests(t, i18n.En)
	if got := ErrNoPR.Error(); got != "the PR is not found on GitHub" {
		t.Errorf("Error() in English = %q", got)
	}
}

// The warnings of reading the fix commits and the words of what a body hides are written in
// i18n.Default(): in English they have no Japanese, and one more warning is singular.
func TestWordsInEnglish(t *testing.T) {
	i18n.SetDefaultForTests(t, i18n.En)
	var w Warnings
	commits := []LogCommit{
		{OID: "aaaaaaaaaa", Parents: []string{"p", "q"}, Trailers: []string{"thr_x"}},
		{OID: "bbbbbbbbbb", Parents: []string{"p"}, Trailers: []string{"not an id"}},
	}
	TrailerRefs(commits, &w)
	list := w.List()
	if len(list) != 2 {
		t.Fatalf("warnings = %q", list)
	}
	noJapanese(t, "warning", list...)
	if !strings.Contains(list[0], "aaaaaaa") || !strings.Contains(list[0], TrailerKey) {
		t.Errorf("merge warning = %q", list[0])
	}
	var more Warnings
	for range maxWarnings + 1 {
		more.AddText(tWarnMerge, "x", TrailerKey)
	}
	if got := more.List(); got[len(got)-1] != "1 more warning" {
		t.Errorf("more = %q", got[len(got)-1])
	}
	more.AddText(tWarnMerge, "x", TrailerKey)
	if got := more.List(); got[len(got)-1] != "2 more warnings" {
		t.Errorf("more = %q", got[len(got)-1])
	}

	body := "<!-- c -->\n\n[r]: https://example.com/a\n\n<details>x</details>\n![i](https://example.com/i.png)"
	parts := HiddenParts(body)
	if len(parts) != 4 {
		t.Fatalf("parts = %q", parts)
	}
	noJapanese(t, "hidden", parts...)
	if parts[0] != "HTML comments 1" || parts[2] != "<details> 1" {
		t.Errorf("parts = %q", parts)
	}
	if ja := HiddenPartsIn(i18n.Ja, body); ja[0] != "HTML のコメント 1" || ja[2] != "<details> 1" {
		t.Errorf("ja = %q", ja)
	}
	for _, why := range []i18n.Text{WhyNoUser, WhyNoTeam, WhyNotOrg, WhyUnconfirmed} {
		noJapanese(t, "why", why.In(i18n.En))
	}
}

// A BranchChangedError's Reason is written in the language it is shown in, whatever the
// language was when it was made (tasks.md 4.3).
func TestBranchChangedReasonLocalized(t *testing.T) {
	e := &BranchChangedError{Reason: ErrOtherPR}
	if got := e.Error(); got != "PR のブランチが変わりました (つないだ PR と違う PR です)" {
		t.Errorf("ja = %q", got)
	}
	if got := e.Localize(i18n.En); got != "the PR's branch changed (it is not the PR connected)" {
		t.Errorf("en = %q", got)
	}
	i18n.SetDefaultForTests(t, i18n.En)
	if got := e.Error(); got != "the PR's branch changed (it is not the PR connected)" {
		t.Errorf("Error in English = %q", got)
	}
	if got := e.Localize(i18n.Ja); got != "PR のブランチが変わりました (つないだ PR と違う PR です)" {
		t.Errorf("Localize(Ja) = %q", got)
	}
}

// The words for linking name the TUI's key B (L goes forward in the history since
// tui-redesign stage 2), in both languages.
func TestLinkWordsNameB(t *testing.T) {
	for _, err := range []error{ErrLinkUnverified, ErrLinkAwaiting, ErrLinkHeadLinked} {
		for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
			s := i18n.Message(l, err)
			if !strings.Contains(s, " B ") || strings.Contains(s, " L ") {
				t.Errorf("%v: %q", l, s)
			}
		}
	}
}
