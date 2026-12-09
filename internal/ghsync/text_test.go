package ghsync

import (
	"errors"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/github"
	"github.com/amasok/yugao/internal/i18n"
)

// withLang sets the language of what is written now (i18n.Default()) for one test, and puts
// Japanese back after it (the tests that change it are not parallel).
func withLang(t *testing.T, l i18n.Lang) {
	t.Helper()
	i18n.SetDefault(l)
	t.Cleanup(func() { i18n.SetDefault(i18n.Ja) })
}

func noJapanese(t *testing.T, what string, ss ...string) {
	t.Helper()
	for _, s := range ss {
		if s == "" || i18n.HasJapanese(s) {
			t.Errorf("%s: %q", what, s)
		}
	}
}

// branchCases are readings of a pull request that is no longer the one linked, one for each
// reason checkRead tells.
func branchCases() []github.PRReview {
	ok := github.PRDetail{ID: "PR_1", Number: 1, HeadRefName: "feat", BaseRefName: "main",
		HeadRepository: "octo/hello", BaseRepository: "octo/hello"}
	other, fork, base, head, into := ok, ok, ok, ok, ok
	other.ID = "PR_2"
	fork.HeadRepository = "evil/hello"
	base.BaseRepository = "evil/hello"
	head.HeadRefName = "other"
	into.BaseRefName = "dev"
	var out []github.PRReview
	for _, pr := range []github.PRDetail{other, fork, base, head, into} {
		out = append(out, github.PRReview{PR: pr})
	}
	return out
}

var branchLink = review.PRLink{Owner: "octo", Name: "hello", Number: 1, NodeID: "PR_1", Head: "feat", Base: "main"}

// A BranchChangedError made while the language is Japanese is written whole in English when
// shown in English, and the other way round: its reason is a pair with its arguments, not
// words joined in the language of when it was made (tasks.md 4.3, from stage 3's review).
func TestBranchChangedReasonFollowsTheLanguageShown(t *testing.T) {
	for _, got := range branchCases() {
		_, err := checkRead(got, branchLink)
		var bc *review.BranchChangedError
		if !errors.As(err, &bc) || bc.Reason == nil {
			t.Fatalf("checkRead(%+v) = %v, want a BranchChangedError with a Reason", got.PR, err)
		}
		en := i18n.Message(i18n.En, err)
		noJapanese(t, "in English", en)
		if !i18n.HasJapanese(i18n.Message(i18n.Ja, err)) {
			t.Errorf("in Japanese: %q", i18n.Message(i18n.Ja, err))
		}
	}
	// The values from GitHub are kept made safe, in both languages.
	got := branchCases()[1]
	got.PR.HeadRepository = "evil/\x1b[31mhello"
	_, err := checkRead(got, branchLink)
	for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
		if s := i18n.Message(l, err); strings.ContainsRune(s, 0x1b) || !strings.Contains(s, "evil/") {
			t.Errorf("%v: %q", l, s)
		}
	}
	if s := i18n.Message(i18n.Ja, err); !strings.Contains(s, "PR のブランチが変わりました (head が evil/") {
		t.Errorf("Japanese = %q", s)
	}
}

// What ghsync keeps (an operation's message, the reasons of a reading) is written in the
// language of when it was written: in English, no Japanese.
func TestKeptTextsInEnglish(t *testing.T) {
	withLang(t, i18n.En)
	users := []outbox.Reviewer{{ID: "U_1", Login: "alice"}, {ID: "U_2", Login: "bob"}, {ID: "U_me", Login: "me"}}
	teams := []outbox.TeamReviewer{{ID: "T_1", Slug: "core"}}
	failed, msg, note := dropped([]string{"U_1", "U_me", "T_1"}, "U_me", users, teams)
	if !failed {
		t.Fatal("not failed")
	}
	noJapanese(t, "dropped", msg, note)
	if !strings.Contains(msg, "@alice") || !strings.Contains(msg, "@me") || !strings.Contains(msg, "@bob") || !strings.Contains(note, "@core") {
		t.Errorf("dropped = %q, %q", msg, note)
	}
	noJapanese(t, "whyMissing", whyMissing("FORBIDDEN", true))
	noJapanese(t, "report", writeReport(errors.New("boom")).Message, clientReport(errors.New("x")).Message)
	for _, txt := range []i18n.Text{tNoCreate, tNoReview, tNoLineComment, tNoPending, tNoPendingBody, tNoMerge, tNoReply,
		tNoResolve, tNoRerequest, tNoRequest, tNoPushURL, tUnsure, tPushNotThere, tUpstreamRunsMove, tRunsChanged,
		tNoDraft, tPendingNotThisPR, tPendingOld, tRepoRenamed, tSearchFailed, tScopesNote} {
		s := say(txt)
		noJapanese(t, "say", s)
		if len([]rune(s)) > outbox.MaxMessage {
			t.Errorf("longer than a kept message may be: %q", s)
		}
	}
	noJapanese(t, "sayf", sayf(tRejected, "rejected"), sayf(tManyPRs, "#1, #2", 1), sayf(tPRExists, 3))
	for _, err := range []error{i18n.Errorf(tReadFailed, "x"), i18n.Errorf(tBadPRState), i18n.Errorf(tBadPRHead),
		i18n.Errorf(tBadViewer), i18n.Errorf(tBadPRBase), i18n.Errorf(tBadPR)} {
		noJapanese(t, "error", err.Error())
	}
}

// In Japanese the messages of the review requests GitHub did not take are as before.
func TestDroppedInJapanese(t *testing.T) {
	users := []outbox.Reviewer{{ID: "U_1", Login: "alice"}, {ID: "U_2", Login: "bob"}, {ID: "U_me", Login: "me"}}
	teams := []outbox.TeamReviewer{{ID: "T_1", Slug: "core"}}
	_, msg, note := dropped([]string{"U_1", "U_me", "T_1"}, "U_me", users, teams)
	wantNote := "チーム @core は依頼の一覧に見当たりません (GitHub の自動割り当てで個人に置き換わった可能性があります)"
	want := "@alice は協力者でないため、GitHub が依頼を受け付けませんでした。@me は PR を出した本人のため、GitHub が依頼を受け付けませんでした (@bob には頼みました)。" + wantNote
	if msg != want || note != wantNote {
		t.Errorf("dropped = %q, %q\nwant %q", msg, note, want)
	}
}
