package outbox

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/i18n"
)

// withLang sets the language of Error() and of the words written in i18n.Default() for one
// test, and puts Japanese back after it (the tests of this package are not parallel).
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

// In English the errors of sending have no Japanese, and errors.Is finds what they wrap
// (Issue #46, tasks.md 3.3). In Japanese they are as before.
func TestErrorsInEnglish(t *testing.T) {
	_, _, counted := CheckReviewers(nil, nil)
	errs := []error{
		ErrBadSignature, ErrNotPending, ErrNotSending, ErrNotFailed, ErrFinished, ErrSending,
		ErrBadToken, ErrBadLang, ErrSameBranch, ErrNotLoggedIn, ErrNoGH, ErrOffline, ErrTooManyOps,
		ErrBodyTooLong, ErrNothingToSend, ErrBadEvent, ErrReviewEmpty, ErrTooManyLines,
		ErrBadLine, ErrTooManyReviewOps, ErrBadMethod, ErrBadReviewers, ErrBadTaskLink, counted,
	}
	for _, err := range errs {
		noJapanese(t, "error", i18n.Message(i18n.En, err))
		if i18n.Message(i18n.Ja, err) == i18n.Message(i18n.En, err) {
			t.Errorf("the same in both: %q", err)
		}
	}
	if !errors.Is(counted, ErrBadReviewers) {
		t.Errorf("%v does not wrap ErrBadReviewers", counted)
	}
	if got, want := i18n.Message(i18n.En, counted), "the reviewers to request are not valid (1 to 50)"; got != want {
		t.Errorf("en = %q, want %q", got, want)
	}
	if got, want := counted.Error(), "レビューを頼む相手が正しくありません (1〜50)"; got != want {
		t.Errorf("ja = %q, want %q", got, want)
	}
	if got, want := i18n.Message(i18n.En, ErrTooManyOps), "up to 20 can be sent at once; remove some"; got != want {
		t.Errorf("en = %q, want %q", got, want)
	}
	withLang(t, i18n.En)
	if got := ErrOffline.Error(); got != "cannot reach GitHub" {
		t.Errorf("Error() in English = %q", got)
	}
}

// The words of what changed since the approval, in English, have no Japanese; the
// functions without a language write i18n.Default() (as before, in Japanese).
func TestChangesInEnglish(t *testing.T) {
	a := Fingerprint{Owner: "o", Name: "n", PushURL: "u", BaseBranch: "main", BaseOID: "",
		HeadBranch: "x", HeadOID: "aaaaaaaaaa", Title: "t", Body: "b", ViewerID: "U_1", PushRuns: "p", TaskLink: "l", Lang: "ja"}
	b := Fingerprint{Owner: "o2", Name: "n", PushURL: "u2", BaseBranch: "main", BaseOID: "bbbbbbbbbb",
		HeadBranch: "x", HeadOID: "cccccccccc", Title: "t2", Body: "b2", Draft: true, ViewerID: "U_2", PushRuns: "q"}
	en := ChangesIn(i18n.En, a, b)
	if len(en) != 11 {
		t.Fatalf("changes = %q", en)
	}
	noJapanese(t, "ChangesIn", en...)
	if en[2] != "base none → bbbbbbb" {
		t.Errorf("base = %q", en[2])
	}
	if got := strings.Join(Changes(a, b), "、"); got != strings.Join(ChangesIn(i18n.Ja, a, b), "、") || !strings.Contains(got, "base が なし → bbbbbbb") {
		t.Errorf("Changes = %q", got)
	}

	ra := RespondPayload{Owner: "o", Name: "n", Number: 1, PushURL: "u", Branch: "x", HeadOID: "aaaaaaa", GitHubOID: "",
		Push: true, PushRuns: "p", ThreadNodeID: "T1", ReplyID: "r", Body: "b", Reviewers: []Reviewer{{ID: "U", Login: "u"}}}
	rb := RespondPayload{Owner: "o", Name: "n", Number: 2, PushURL: "u2", Branch: "x", HeadOID: "bbbbbbb", GitHubOID: "ccccccc",
		Push: true, PushRuns: "q", Mode: ModePending, PendingCommit: "d", ThreadNodeID: "T2", ReplyID: "r", Body: "c", Pending: true}
	for _, k := range []Kind{KindReply, KindComment, KindReviewBody, KindResolve, KindRequest} {
		got := RespondChangesIn(i18n.En, k, ra, rb)
		if len(got) < 8 {
			t.Errorf("%s: %q", k, got)
		}
		noJapanese(t, string(k), got...)
		if strings.Join(RespondChanges(k, ra, rb), "|") != strings.Join(RespondChangesIn(i18n.Ja, k, ra, rb), "|") {
			t.Errorf("%s: RespondChanges is not Japanese", k)
		}
	}

	line := ReviewLine{ThreadID: "t", ReplyID: "r", Path: "a.go", Line: 3, Side: "RIGHT", Body: "x"}
	other := line
	other.Line = 4
	va := ReviewPayload{Owner: "o", Name: "n", Number: 1, HeadOID: "aaaaaaa", Mode: ModeSubmit, Event: "COMMENT",
		ReplyID: "r", Body: "b", Lines: []ReviewLine{line}, Line: &line, ThreadNodeID: "T1"}
	vb := ReviewPayload{Owner: "o", Name: "n", Number: 2, HeadOID: "bbbbbbb", Mode: ModePending, Event: "APPROVE",
		ReplyID: "r", Body: "c", Lines: []ReviewLine{other}, Line: &other, ThreadNodeID: "T2", Pending: true}
	for _, k := range []Kind{KindSubmitReview, KindReviewThread, KindReply, KindReviewBody} {
		got := ReviewChangesIn(i18n.En, k, va, vb)
		if len(got) < 6 {
			t.Errorf("%s: %q", k, got)
		}
		noJapanese(t, string(k), got...)
		if strings.Join(ReviewChanges(k, va, vb), "|") != strings.Join(ReviewChangesIn(i18n.Ja, k, va, vb), "|") {
			t.Errorf("%s: ReviewChanges is not Japanese", k)
		}
	}
	vb.Lines, vb.Line = nil, nil
	noJapanese(t, "lines", ReviewChangesIn(i18n.En, KindSubmitReview, va, vb)...)
	noJapanese(t, "line", ReviewChangesIn(i18n.En, KindReviewThread, va, vb)...)

	ma := MergePayload{Owner: "o", Name: "n", Number: 1, Branch: "x", HeadOID: "aaaaaaa", BaseBranch: "main", BaseRepo: "o/n", Method: "MERGE"}
	mb := MergePayload{Owner: "o", Name: "n", Number: 2, Branch: "x", HeadOID: "", BaseBranch: "dev", BaseRepo: "o/n", Method: "SQUASH"}
	got := MergeChangesIn(i18n.En, ma, mb)
	if len(got) != 4 || got[1] != "local head aaaaaaa → none" {
		t.Errorf("merge = %q", got)
	}
	noJapanese(t, "merge", got...)
	if MergeChanges(ma, mb)[1] != "手元の head が aaaaaaa → なし" {
		t.Errorf("MergeChanges = %q", MergeChanges(ma, mb))
	}
}

// Short is for a body sent to GitHub: "" stays "", in every language; ShortLabel is to show.
func TestShortAndShortLabel(t *testing.T) {
	for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
		withLang(t, l)
		if Short("") != "" || Short("abcdef0123") != "abcdef0" || Short("abc") != "abc" {
			t.Errorf("%v: Short = %q, %q", l, Short(""), Short("abcdef0123"))
		}
	}
	if ShortLabel(i18n.Ja, "") != "なし" || ShortLabel(i18n.En, "") != "none" || ShortLabel(i18n.En, "abcdef0123") != "abcdef0" {
		t.Errorf("ShortLabel = %q, %q", ShortLabel(i18n.Ja, ""), ShortLabel(i18n.En, ""))
	}
}

// What is kept with an operation is written in i18n.Default() when it is decided: in
// English it has no Japanese.
func TestKeptWordsInEnglish(t *testing.T) {
	withLang(t, i18n.En)
	p := MergePayload{PRNodeID: "PR_1", HeadOID: "aaaaaaa", BaseBranch: "main", BaseRepo: "o/n"}
	at := time.Unix(0, 0)
	for _, s := range []PRState{
		{},
		{Found: true, NodeID: "PR_1", State: "CLOSED"},
		{Found: true, NodeID: "PR_1", State: "OPEN", HeadOID: "bbbbbbb", BaseBranch: "main", BaseRepo: "o/n"},
	} {
		r, decided := MergeCheck(p, s)
		if !decided {
			t.Fatalf("%+v: not decided", s)
		}
		noJapanese(t, "merge check", r.Message)
	}
	r, _ := MergeCheck(p, PRState{Found: true, NodeID: "PR_1", State: "MERGED", HeadOID: "bbbbbbbbbb", At: at})
	if r.Result.Warning != "merged at another head (bbbbbbb) than the one approved" {
		t.Errorf("warning = %q", r.Result.Warning)
	}
	for _, why := range []i18n.Text{ErrPendingGone, ErrPendingBody, ErrPendingNoBody, ErrSentBefore, ErrSubmitPending,
		TaskNoWorktree, TaskBadForm, TaskBadGID, TaskInBody, TaskTooLong} {
		noJapanese(t, "why", why.In(i18n.En))
	}
	noJapanese(t, "unreadable", TaskUnreadable.F(i18n.En, "a symbolic link"))
	if _, why := TaskGID([]byte("[")); why != "cannot read .asana.json: not in the expected form" {
		t.Errorf("TaskGID why = %q", why)
	}
	if _, why := TaskGID([]byte(`{"task": "x"}`)); why != TaskBadGID.In(i18n.En) {
		t.Errorf("TaskGID why = %q", why)
	}
	col := CollateBody(Op{ID: "op_1", Marker: "abcdefghijABCDEFGHIJ01", Viewer: Viewer{ID: "U_me"}}, nil, nil, nil, at)
	if col.Why != ErrPendingGone.In(i18n.En) {
		t.Errorf("why = %q", col.Why)
	}
}

// What is sent to GitHub follows the explicit language given to ReplyBody and WithTaskLink
// (design-github.md 4 章), never i18n.Default(); the marker and the fingerprints do not
// move when i18n.Default() changes.
func TestSentIsTheSameInEveryLanguage(t *testing.T) {
	oid := strings.Repeat("a", 40)
	fp := Fingerprint{Owner: "o", Name: "n", PushURL: "https://github.com/o/n.git", BaseBranch: "main",
		BaseOID: strings.Repeat("b", 40), HeadBranch: "feat/x", HeadOID: oid, Title: "t", Body: "b", ViewerID: "U_1"}
	withTask := fp
	withTask.TaskLink = TaskURL("12")
	withJa := fp
	withJa.Lang = "ja"
	rp := RespondPayload{Owner: "o", Name: "n", Number: 1, PRNodeID: "PR_1", Branch: "feat/x", HeadOID: oid,
		ThreadNodeID: "PRRT_1", ReplyID: "rpl_1", Body: "done"}
	mp := MergePayload{Owner: "o", Name: "n", Number: 1, PRNodeID: "PR_1", Branch: "feat/x", HeadOID: oid,
		BaseBranch: "main", BaseRepo: "o/n", Method: "MERGE"}
	sent := func() []string {
		return []string{
			ReplyBody(i18n.En, "done", "o", "n", 1, []string{oid, ""}),
			ReplyBody(i18n.En, "", "o", "n", 1, []string{""}),
			WithTaskLink(i18n.En, "body", TaskURL("12")),
			WithTaskLink(i18n.En, "", TaskURL("12")),
			Marker("abcdefghijABCDEFGHIJ01"),
			fp.Digest(),
			withTask.Digest(),
			RespondDigest(KindReply, rp, "U_1"),
			MergeDigest(mp, "U_1"),
			ReplyBody(i18n.Ja, "done", "o", "n", 1, []string{oid, ""}),
			ReplyBody(i18n.Ja, "", "o", "n", 1, []string{""}),
			WithTaskLink(i18n.Ja, "body", TaskURL("12")),
			WithTaskLink(i18n.Ja, "", TaskURL("12")),
			withJa.Digest(),
		}
	}
	withLang(t, i18n.Ja)
	ja := sent()
	withLang(t, i18n.En)
	en := sent()
	if strings.Join(ja, "\n") != strings.Join(en, "\n") {
		t.Fatalf("ja = %q\nen = %q", ja, en)
	}
	for _, s := range ja[:9] {
		if i18n.HasJapanese(s) {
			t.Errorf("sent %q", s)
		}
	}
	if want := "done\n\nFixed in [aaaaaaa](https://github.com/o/n/pull/1/commits/" + oid + ")\nFixed in [](https://github.com/o/n/pull/1/commits/)"; ja[0] != want {
		t.Errorf("reply en = %q, want %q", ja[0], want)
	}
	if want := "done\n\n修正: [aaaaaaa](https://github.com/o/n/pull/1/commits/" + oid + ")\n修正: [](https://github.com/o/n/pull/1/commits/)"; ja[9] != want {
		t.Errorf("reply ja = %q, want %q", ja[9], want)
	}
	if ja[2] != "body\n\nAsana: https://app.asana.com/0/0/12" {
		t.Errorf("task line en = %q", ja[2])
	}
	if ja[11] != "body\n\nAsana のタスク: https://app.asana.com/0/0/12" {
		t.Errorf("task line ja = %q", ja[11])
	}
	// The fingerprint without a task's link or lang is the value it has had (an approval
	// queued by an earlier yugao still matches).
	if ja[5] != wantDigest {
		t.Errorf("Digest = %s, want %s", ja[5], wantDigest)
	}
	if ja[13] == ja[5] {
		t.Errorf("Digest with lang ja matches empty lang: %s", ja[13])
	}
}

const wantDigest = "5720bb6523991c0439b8ba5bcdfe29b646df03a351d90a6c2965aaee04d20943"
