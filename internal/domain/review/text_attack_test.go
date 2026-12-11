package review

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/i18n"
)

// Attacks on stage 3 of #46: the counts of the warnings, the error types that carry words,
// and what they do with names that look like formats.

func TestWarningsMoreCountBoundaries(t *testing.T) {
	for _, tc := range []struct {
		extra  int
		ja, en string
	}{
		{0, "", ""},
		{1, "ほか 1 件の警告", "1 more warning"},
		{2, "ほか 2 件の警告", "2 more warnings"},
		{21, "ほか 21 件の警告", "21 more warnings"},
	} {
		for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
			i18n.SetDefaultForTests(t, l)
			var w Warnings
			for range maxWarnings + tc.extra {
				w.AddText(tWarnMerge, "abc", TrailerKey)
			}
			got := w.List()
			if tc.extra == 0 {
				if len(got) != maxWarnings {
					t.Errorf("%v extra 0: %d warnings", l, len(got))
				}
				continue
			}
			want := tc.ja
			if l == i18n.En {
				want = tc.en
			}
			if len(got) != maxWarnings+1 || got[maxWarnings] != want {
				t.Errorf("%v extra %d: last = %q, want %q (%d)", l, tc.extra, got[len(got)-1], want, len(got))
			}
		}
	}
}

// The warnings of the trailers in Japanese are the sentences they were.
func TestTrailerWarningsJapaneseIsAsItWas(t *testing.T) {
	i18n.SetDefaultForTests(t, i18n.Ja)
	var w Warnings
	TrailerRefs([]LogCommit{
		{OID: "aaaaaaaaaa", Parents: []string{"p", "q"}, Trailers: []string{"thr_x"}},
		{OID: "bbbbbbbbbb", Parents: []string{"p"}, Trailers: []string{"not an id"}},
	}, &w)
	got := w.List()
	want := []string{
		"merge のコミット aaaaaaa の " + TrailerKey + " は結びません",
		"コミット bbbbbbb の " + TrailerKey + ": \"not an id\" はスレッドの id の形ではないので結びません",
	}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("warnings = %q\nwant       %q", got, want)
	}
	// A value with a format verb in it is data, not a format.
	var w2 Warnings
	TrailerRefs([]LogCommit{{OID: "cccccccccc", Parents: []string{"p"}, Trailers: []string{"%s%d%!v(x)"}}}, &w2)
	for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
		i18n.SetDefaultForTests(t, l)
		var w3 Warnings
		TrailerRefs([]LogCommit{{OID: "cccccccccc", Parents: []string{"p"}, Trailers: []string{"%s%d%!v(x)"}}}, &w3)
		if got := w3.List(); len(got) != 1 || !strings.Contains(got[0], "%s%d%!v(x)") || strings.Contains(got[0], "%!(EXTRA") {
			t.Errorf("%v: %q", l, got)
		}
	}
	if len(w2.List()) != 1 {
		t.Errorf("w2 = %q", w2.List())
	}
}

// Too many trailers in English: the sentence takes the key and the number.
func TestTooManyTrailersWarningInEnglish(t *testing.T) {
	i18n.SetDefaultForTests(t, i18n.En)
	ts := make([]string, maxTrailerRefs+5)
	for i := range ts {
		ts[i] = fmt.Sprintf("th_%026d", i)
	}
	var w Warnings
	_, complete := TrailerRefs([]LogCommit{{OID: "aaaaaaaaaa", Parents: []string{"p"}, Trailers: ts}}, &w)
	if complete {
		t.Error("complete with too many")
	}
	got := w.List()
	if len(got) == 0 {
		t.Fatal("no warning")
	}
	noJapanese(t, "warning", got...)
	if want := fmt.Sprintf("too many %s; from number %d on they are not read", TrailerKey, maxTrailerRefs+1); got[0] != want {
		t.Errorf("warning = %q, want %q", got[0], want)
	}
}

// The words of a name are data: a name with a format verb, with Japanese in it or empty goes
// through the error as it is, in both languages, and errors.As/Is keep working through an
// outer %w.
func TestReviewerErrorWithOddNames(t *testing.T) {
	for _, name := range []string{"", "%s", "%d%%", "日本語", "a\nb", "%[1]s %[2]d"} {
		re := &ReviewerError{Index: 4, Name: name, Err: ErrReviewerForm}
		wrapped := fmt.Errorf("input: %w", re)
		var got *ReviewerError
		if !errors.As(wrapped, &got) || !errors.Is(wrapped, ErrReviewerForm) {
			t.Errorf("%q: As/Is", name)
		}
		en, ja := re.Localize(i18n.En), re.Localize(i18n.Ja)
		if want := "reviewer 5 " + name + ": the reviewer's name is not valid (a login or <org>/<team>)"; en != want {
			t.Errorf("en = %q, want %q", en, want)
		}
		if want := "5 件目 " + name + ": レビュアーの名前の形が違います (ログイン名か <組織>/<チーム>)"; ja != want {
			t.Errorf("ja = %q, want %q", ja, want)
		}
		if i18n.Message(i18n.En, re) != en || i18n.Message(i18n.Ja, re) != ja {
			t.Errorf("%q: Message differs from Localize", name)
		}
	}
	// What a ReviewerError wraps is localized with it, even when it wraps a counted error.
	_, many := ParseReviewers([]string{"a", "b", "c"}, "o", 2)
	re := &ReviewerError{Index: 0, Name: "x", Err: many}
	if got := re.Localize(i18n.En); got != "reviewer 1 x: too many reviewers (up to 2)" {
		t.Errorf("nested = %q", got)
	}
	if !errors.Is(re, ErrTooManyReviewers) {
		t.Error("nested errors.Is")
	}
}

// A BranchChangedError keeps its Why as it was written, and a verb in it is not a format.
func TestBranchChangedErrorWhyIsData(t *testing.T) {
	e := &BranchChangedError{Why: "head is %s%d"}
	if got := e.Localize(i18n.En); got != "the PR's branch changed (head is %s%d)" {
		t.Errorf("en = %q", got)
	}
	if got := e.Localize(i18n.Ja); got != "PR のブランチが変わりました (head is %s%d)" {
		t.Errorf("ja = %q", got)
	}
	var target *BranchChangedError
	if !errors.As(fmt.Errorf("x: %w", e), &target) || target != e {
		t.Error("errors.As")
	}
	var rl *RateLimitedError
	if !errors.As(fmt.Errorf("x: %w", &RateLimitedError{}), &rl) {
		t.Error("errors.As rate limited")
	}
}

// The hidden parts in English or Japanese, with none, one and many.
func TestHiddenPartsCountsAndLanguages(t *testing.T) {
	if got := HiddenPartsIn(i18n.En, "plain text"); len(got) != 0 {
		t.Errorf("none = %q", got)
	}
	body := strings.Repeat("<!-- c -->", 3)
	if got := HiddenPartsIn(i18n.En, body); len(got) != 1 || got[0] != "HTML comments 3" {
		t.Errorf("en = %q", got)
	}
	if got := HiddenPartsIn(i18n.Ja, body); len(got) != 1 || got[0] != "HTML のコメント 3" {
		t.Errorf("ja = %q", got)
	}
	// HiddenParts follows i18n.Default() at the time of the call.
	i18n.SetDefaultForTests(t, i18n.En)
	if got := HiddenParts(body); got[0] != "HTML comments 3" {
		t.Errorf("default en = %q", got)
	}
}

// An unhandled language value (past the known ones) falls back and has no empty text.
func TestErrorsNeverEmptyInAnyLanguage(t *testing.T) {
	for _, l := range []i18n.Lang{i18n.Ja, i18n.En, i18n.Lang(99)} {
		for _, err := range []error{ErrNoPR, ErrBodyEmpty, &RateLimitedError{}, &BranchChangedError{}, &ReviewerError{Err: ErrReviewerOrg}} {
			if strings.TrimSpace(i18n.Message(l, err)) == "" {
				t.Errorf("%v: empty for %T", l, err)
			}
		}
	}
}
