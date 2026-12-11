package outbox

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/amasok/yugao/internal/i18n"
)

// Attacks on stage 3 of #46: what is sent to GitHub does not follow i18n.Default() (not even
// while another goroutine changes it), and what is shown in Japanese is what it was.

// Japanese words of "what changed", as they were before the pairs (the strings of main).
func TestChangesJapaneseIsAsItWas(t *testing.T) {
	i18n.SetDefaultForTests(t, i18n.Ja)
	a := Fingerprint{Owner: "o", Name: "n", PushURL: "u", BaseBranch: "main", BaseOID: "",
		HeadBranch: "x", HeadOID: "aaaaaaaaaa", Title: "t", Body: "b", ViewerID: "U_1", PushRuns: "p", TaskLink: "l", Lang: "ja"}
	b := Fingerprint{Owner: "o2", Name: "n", PushURL: "u2", BaseBranch: "main", BaseOID: "bbbbbbbbbb",
		HeadBranch: "x", HeadOID: "", Title: "t2", Body: "b2", Draft: true, ViewerID: "U_2", PushRuns: "q"}
	want := "リポジトリ|push 先|base が なし → bbbbbbb|head が aaaaaaa → なし|題|本文|draft|GitHub のアカウント|push のときに動くもの|Asana のタスク|本文の言語"
	if got := strings.Join(Changes(a, b), "|"); got != want {
		t.Errorf("Changes = %q\nwant      %q", got, want)
	}
	if got := strings.Join(ChangesIn(i18n.Ja, a, b), "|"); got != want {
		t.Errorf("ChangesIn(Ja) = %q", got)
	}
	wantEn := "repository|push destination|base none → bbbbbbb|head aaaaaaa → none|title|body|draft|GitHub account|what runs on push|Asana task|language of the body"
	if got := strings.Join(ChangesIn(i18n.En, a, b), "|"); got != wantEn {
		t.Errorf("ChangesIn(En) = %q\nwant         %q", got, wantEn)
	}
	// The function without a language follows i18n.Default().
	i18n.SetDefaultForTests(t, i18n.En)
	if got := strings.Join(Changes(a, b), "|"); got != wantEn {
		t.Errorf("Changes in English = %q", got)
	}
	if len(Changes(a, a)) != 0 || len(ChangesIn(i18n.En, a, a)) != 0 {
		t.Error("changes without a change")
	}
}

func TestRespondReviewMergeChangesJapaneseIsAsItWas(t *testing.T) {
	i18n.SetDefaultForTests(t, i18n.Ja)
	ra := RespondPayload{Owner: "o", Name: "n", Number: 1, PushURL: "u", Branch: "x", HeadOID: "aaaaaaa", GitHubOID: "",
		Push: true, PushRuns: "p", ThreadNodeID: "T1", ReplyID: "r", Body: "b"}
	rb := RespondPayload{Owner: "o", Name: "n", Number: 2, PushURL: "u2", Branch: "x", HeadOID: "", GitHubOID: "ccccccc",
		Push: true, PushRuns: "q", Mode: ModePending, PendingCommit: "d", ThreadNodeID: "T2", ReplyID: "r", Body: "c", Pending: true}
	want := "PR|push 先|手元の head が aaaaaaa → なし|GitHub の head が なし → ccccccc|push のときに動くもの|送り方|GitHub の下書きのレビュー|送り方|送り先のスレッド|返信の本文"
	if got := strings.Join(RespondChanges(KindReply, ra, rb), "|"); got != want {
		t.Errorf("RespondChanges = %q\nwant           %q", got, want)
	}
	if got := strings.Join(RespondChanges(KindResolve, ra, rb), "|"); !strings.HasSuffix(got, "GitHub の下書きのレビュー|解決するスレッド") {
		t.Errorf("resolve = %q", got)
	}
	rc := ra
	rc.Reviewers = []Reviewer{{ID: "U", Login: "u"}}
	if got := strings.Join(RespondChanges(KindRequest, ra, rc), "|"); got != "レビューを頼む人" {
		t.Errorf("request = %q", got)
	}

	line := ReviewLine{ThreadID: "t", ReplyID: "r", Path: "a.go", Line: 3, Side: "RIGHT", Body: "x"}
	multi := line
	multi.StartLine, multi.Line = 2, 5
	va := ReviewPayload{Owner: "o", Name: "n", Number: 1, HeadOID: "aaaaaaa", Mode: ModeSubmit, Event: "COMMENT",
		ReplyID: "r", Body: "b", Lines: []ReviewLine{line}, Line: &line, ThreadNodeID: "T1"}
	vb := va
	vb.HeadOID = ""
	vb.Lines = []ReviewLine{multi}
	vb.Line = &multi
	vb.Event = "APPROVE"
	if got := strings.Join(ReviewChanges(KindSubmitReview, va, vb), "|"); got != "head が aaaaaaa → なし|レビューの種類|行のコメント (a.go:3)" {
		t.Errorf("ReviewChanges submit = %q", got)
	}
	if got := strings.Join(ReviewChanges(KindReviewThread, va, vb), "|"); got != "head が aaaaaaa → なし|レビューの種類|行のコメント (a.go:3)" {
		t.Errorf("ReviewChanges thread = %q", got)
	}
	vb.Lines = nil
	if got := strings.Join(ReviewChanges(KindSubmitReview, va, vb), "|"); !strings.HasSuffix(got, "|行のコメント") {
		t.Errorf("lines gone = %q", got)
	}
	if got := strings.Join(ReviewChanges(KindReply, va, ReviewPayload{Owner: "o", Name: "n", Number: 1, HeadOID: "aaaaaaa", Mode: ModeSubmit, Event: "COMMENT", ReplyID: "r", Body: "other", Lines: va.Lines, Line: va.Line, ThreadNodeID: "T1"}), "|"); got != "返信の本文" {
		t.Errorf("reply = %q", got)
	}

	ma := MergePayload{Owner: "o", Name: "n", Number: 1, Branch: "x", HeadOID: "aaaaaaa", BaseBranch: "main", BaseRepo: "o/n", Method: "MERGE"}
	mb := MergePayload{Owner: "o", Name: "n", Number: 2, Branch: "x", HeadOID: "", BaseBranch: "dev", BaseRepo: "o/n", Method: "SQUASH"}
	if got := strings.Join(MergeChanges(ma, mb), "|"); got != "PR|手元の head が aaaaaaa → なし|base|merge の方法" {
		t.Errorf("MergeChanges = %q", got)
	}
	if got := strings.Join(MergeChangesIn(i18n.En, ma, mb), "|"); got != "PR|local head aaaaaaa → none|base|merge method" {
		t.Errorf("MergeChangesIn(En) = %q", got)
	}
}

// A line place in English is not translated: the path of a file with Japanese stays.
func TestLinePlaceKeepsThePath(t *testing.T) {
	line := ReviewLine{Path: "docs/設計 100%.md", Line: 3}
	other := line
	other.Line = 4
	va := ReviewPayload{Mode: ModeSubmit, Lines: []ReviewLine{line}, Line: &line}
	vb := ReviewPayload{Mode: ModeSubmit, Lines: []ReviewLine{other}, Line: &other}
	for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
		got := ReviewChangesIn(l, KindSubmitReview, va, vb)
		if len(got) != 1 || !strings.Contains(got[0], "(docs/設計 100%.md:3)") || strings.Contains(got[0], "%!") {
			t.Errorf("%v: %q", l, got)
		}
	}
}

// Short is for what GitHub gets: "" is "" and a short oid is as it is, in every language;
// ShortLabel is for the eyes, and 6 and 7 characters are the boundary of Short.
func TestShortBoundaries(t *testing.T) {
	for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
		i18n.SetDefaultForTests(t, l)
		for in, want := range map[string]string{"": "", "a": "a", "abcdef": "abcdef", "abcdefg": "abcdefg", "abcdefgh": "abcdefg"} {
			if got := Short(in); got != want {
				t.Errorf("%v: Short(%q) = %q, want %q", l, in, got, want)
			}
			wantLabel := want
			if in == "" {
				wantLabel = map[i18n.Lang]string{i18n.Ja: "なし", i18n.En: "none"}[l]
			}
			if got := ShortLabel(l, in); got != wantLabel {
				t.Errorf("%v: ShortLabel(%q) = %q, want %q", l, in, got, wantLabel)
			}
		}
	}
	// A label of another language than Default() does not depend on Default().
	i18n.SetDefaultForTests(t, i18n.En)
	if ShortLabel(i18n.Ja, "") != "なし" {
		t.Error("ShortLabel follows Default()")
	}
}

// What is sent has no word of the pairs: with i18n.Default() changed by another goroutine
// all the time, ReplyBody (an empty oid too), WithTaskLink, Marker and the digests do not
// move.
func TestSentDoesNotMoveWhileTheLanguageChanges(t *testing.T) {
	oid := strings.Repeat("a", 40)
	fp := Fingerprint{Owner: "o", Name: "n", PushURL: "u", BaseBranch: "main", HeadBranch: "x", Title: "t", ViewerID: "U_1"}
	withTask := fp
	withTask.TaskLink = TaskURL("12")
	withJa := fp
	withJa.Lang = "ja"
	rp := RespondPayload{Owner: "o", Name: "n", Number: 1, Branch: "x", HeadOID: "", ThreadNodeID: "T", ReplyID: "r", Body: "b"}
	vp := ReviewPayload{Owner: "o", Name: "n", Number: 1, HeadOID: "", Mode: ModeSubmit, Event: "COMMENT", Body: "x"}
	sent := func() string {
		return strings.Join([]string{
			ReplyBody(i18n.En, "d", "o", "n", 1, []string{"", oid}),
			ReplyBody(i18n.En, "", "o", "n", 1, []string{""}),
			WithTaskLink(i18n.En, "", TaskURL("12")),
			WithTaskLink(i18n.En, "b", TaskURL("12")),
			ReplyBody(i18n.Ja, "d", "o", "n", 1, []string{"", oid}),
			ReplyBody(i18n.Ja, "", "o", "n", 1, []string{""}),
			WithTaskLink(i18n.Ja, "", TaskURL("12")),
			WithTaskLink(i18n.Ja, "b", TaskURL("12")),
			Marker("abcdefghijABCDEFGHIJ01"),
			fp.Digest(), withTask.Digest(), withJa.Digest(),
			RespondDigest(KindReply, rp, "U_1"),
			ReviewDigest(KindSubmitReview, vp, "U_1"),
			MergeDigest(MergePayload{Owner: "o", Name: "n", Number: 1, Method: "MERGE"}, "U_1"),
		}, "\x00")
	}
	i18n.SetDefaultForTests(t, i18n.Ja)
	want := sent()
	if i18n.HasJapanese(strings.Split(want, "\x00")[0]) {
		t.Fatalf("English ReplyBody has Japanese: %q", want)
	}
	stop := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; ; i++ {
			select {
			case <-stop:
				return
			default:
			}
			if i%2 == 0 {
				i18n.SetDefault(i18n.En)
			} else {
				i18n.SetDefault(i18n.Ja)
			}
		}
	}()
	for range 300 {
		if got := sent(); got != want {
			close(stop)
			wg.Wait()
			t.Fatalf("sent moved:\n%q\n%q", got, want)
		}
	}
	close(stop)
	wg.Wait()
}

// The reply with an empty oid among the fixes is "Fixed in [](url)" / "修正: [](url)" (the
// body is what is sent; "なし" and "none" are for the eyes only), independent of Default().
func TestReplyBodyEmptyOIDIsEmpty(t *testing.T) {
	for _, bodyLang := range []i18n.Lang{i18n.Ja, i18n.En} {
		wantHead := "Fixed in "
		if bodyLang == i18n.Ja {
			wantHead = "修正: "
		}
		for _, def := range []i18n.Lang{i18n.Ja, i18n.En} {
			i18n.SetDefaultForTests(t, def)
			got := ReplyBody(bodyLang, "x", "o", "n", 7, []string{""})
			if want := "x\n\n" + wantHead + "[](https://github.com/o/n/pull/7/commits/)"; got != want {
				t.Errorf("body=%v def=%v: %q, want %q", bodyLang, def, got, want)
			}
			if strings.Contains(got, "なし") || strings.Contains(got, "none") {
				t.Errorf("body=%v def=%v: label in the body: %q", bodyLang, def, got)
			}
		}
	}
}

func TestBodyLangParsing(t *testing.T) {
	if BodyLang(i18n.En) != "" || BodyLang(i18n.Ja) != "ja" {
		t.Errorf("BodyLang = %q / %q", BodyLang(i18n.En), BodyLang(i18n.Ja))
	}
	if l, ok := ParseBodyLang(""); !ok || l != i18n.En {
		t.Errorf("ParseBodyLang(\"\") = %v, %v", l, ok)
	}
	if l, ok := ParseBodyLang("ja"); !ok || l != i18n.Ja {
		t.Errorf("ParseBodyLang(\"ja\") = %v, %v", l, ok)
	}
	for _, bad := range []string{"en", "fr", "JA", "ja-JP", " ja", "ja\x00", "en\n"} {
		if ValidBodyLang(bad) {
			t.Errorf("ValidBodyLang(%q) = true", bad)
		}
	}
}

// errors.Is finds the sentinel through %w of the pair, and through one more %w of a caller,
// in both languages; the same error is a different text in each.
func TestErrorsWrapInBothLanguages(t *testing.T) {
	for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
		i18n.SetDefaultForTests(t, l)
		_, _, counted := CheckReviewers(nil, nil)
		if !errors.Is(fmt.Errorf("ctx: %w", counted), ErrBadReviewers) {
			t.Errorf("%v: counted does not wrap ErrBadReviewers", l)
		}
		wrapped := fmt.Errorf("send: %w", ErrOffline)
		if !errors.Is(wrapped, ErrOffline) || errors.Is(wrapped, ErrNoGH) {
			t.Errorf("%v: errors.Is", l)
		}
		var target interface{ Localize(i18n.Lang) string }
		if !errors.As(wrapped, &target) {
			t.Errorf("%v: errors.As Localizer", l)
		} else if target.Localize(i18n.En) != "cannot reach GitHub" || target.Localize(i18n.Ja) != "GitHub につながりません" {
			t.Errorf("%v: %q / %q", l, target.Localize(i18n.En), target.Localize(i18n.Ja))
		}
	}
}
